#!/bin/bash
# Adds the further identity providers of the settings to the realm "partition",
# or brings them up to date: Entra ID as "entra", any other OpenID Connect
# provider as "oidc". Without settings it changes nothing. Running it again
# changes nothing. It deletes no account, link or session.
#
#   provider.sh <administrator of the master realm>
#
# kcadm.sh asks for the password of the administrator. The secret of a provider
# reaches Keycloak on standard input, so it is in no argument and no output.
set -euo pipefail

KCADM=${KCADM:-/opt/keycloak/bin/kcadm.sh}
CHECK=${CHECK:-/check.sh}
SERVER=${KC_SERVER:-http://keycloak:8080}
REALM=partition
# The accounts that came from a provider have this role; the sign-in with a
# password of Keycloak refuses them.
MARK=partition-provider-account
FIRST="partition first broker login"
BROWSER="partition browser"
FORMS="$BROWSER forms"
DENY="partition no password for provider accounts"

fail() {
	echo "$1" >&2
	exit 1
}

sh "$CHECK" provider
aliases=()
[ -z "${ENTRA_TENANT_ID:-}" ] || aliases+=(entra)
[ -z "${OIDC_ISSUER:-}" ] || aliases+=(oidc)
if [ ${#aliases[@]} -eq 0 ]; then
	echo "no provider is set; nothing was changed"
	exit 0
fi
[ $# -eq 1 ] || fail "usage: provider.sh <administrator>"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# json <text>: the text as the content of a JSON string.
json() {
	local text=${1//\\/\\\\}
	printf '%s' "${text//\"/\\\"}"
}

# hidden <text>: the text without the secrets.
hidden() {
	local text=$1 secret
	for secret in "${ENTRA_CLIENT_SECRET:-}" "${OIDC_CLIENT_SECRET:-}"; do
		[ -n "$secret" ] || continue
		text=${text//"$(json "$secret")"/***}
		text=${text//"$secret"/***}
	done
	printf '%s\n' "$text"
}

# kc runs kcadm.sh and prints its output; on a failure without the secrets.
kc() {
	local out
	if ! out=$("$KCADM" "$@" --config "$work/kcadm.config" 2>"$work/errors"); then
		hidden "$out$(cat "$work/errors")" >&2
		return 1
	fi
	printf '%s\n' "$out"
}

# rows <path> <fields>: the entries as lines of comma-separated values.
rows() {
	kc get "$1" -r "$REALM" --fields "$2" --format csv --noquotes
}

# lookup <path> <name field> <name>: the id of the entry with that name.
lookup() {
	local list id name
	list=$(rows "$1" "id,$2")
	while IFS=, read -r id name; do
		if [ "$name" = "$3" ]; then
			printf '%s' "$id"
			return
		fi
	done <<<"$list"
}

# has <path> <field> <value>: an entry has that value.
has() {
	local list
	list=$(rows "$1" "$2")
	grep -qxF -- "$3" <<<"$list"
}

encoded() {
	printf '%s' "${1// /%20}"
}

# require <flow> <execution id> <requirement>
require() {
	kc update "authentication/flows/$(encoded "$1")/executions" -r "$REALM" -n -f - >/dev/null <<-END
		{"id": "$2", "requirement": "$3"}
	END
}

# The first sign-in through a provider makes an account or is refused: nothing
# is joined with an account that has the same email or user name.
first_sign_in() {
	local path="authentication/flows/$(encoded "$FIRST")/executions" id
	has authentication/flows alias "$FIRST" ||
		kc create authentication/flows -r "$REALM" -s "alias=$FIRST" -s providerId=basic-flow \
			-s topLevel=true -s builtIn=false >/dev/null
	has "$path" providerId idp-create-user-if-unique ||
		kc create "$path/execution" -r "$REALM" -s provider=idp-create-user-if-unique >/dev/null
	id=$(lookup "$path" providerId idp-create-user-if-unique)
	require "$FIRST" "$id" REQUIRED
}

# A copy of the browser sign-in that denies a provider account after the form of
# user name and password. Without this, a person could set a password on the
# account page and keep their roles after they left the organization.
no_password() {
	local all="authentication/flows/$(encoded "$BROWSER")/executions"
	local forms="authentication/flows/$(encoded "$FORMS")/executions"
	local sub="authentication/flows/$(encoded "$DENY")/executions"
	local condition deny

	has roles name "$MARK" ||
		kc create roles -r "$REALM" -s "name=$MARK" -s "description=Signs in through its provider only" >/dev/null
	has authentication/flows alias "$BROWSER" ||
		kc create authentication/flows/browser/copy -r "$REALM" -s "newName=$BROWSER" >/dev/null
	has "$all" displayName "$DENY" ||
		kc create "$forms/flow" -r "$REALM" -s "alias=$DENY" -s type=basic-flow -s provider=registration-page-form >/dev/null
	has "$sub" providerId conditional-user-role ||
		kc create "$sub/execution" -r "$REALM" -s provider=conditional-user-role >/dev/null
	has "$sub" providerId deny-access-authenticator ||
		kc create "$sub/execution" -r "$REALM" -s provider=deny-access-authenticator >/dev/null

	condition=$(lookup "$sub" providerId conditional-user-role)
	deny=$(lookup "$sub" providerId deny-access-authenticator)
	local executions
	executions=$(rows "$sub" providerId,authenticationConfig)
	if ! grep -q '^conditional-user-role,.' <<<"$executions"; then
		kc create "authentication/executions/$condition/config" -r "$REALM" -f - >/dev/null <<-END
			{"alias": "partition provider account", "config": {"condUserRole": "$MARK", "negate": "false"}}
		END
	fi
	require "$DENY" "$condition" REQUIRED
	require "$DENY" "$deny" REQUIRED
	require "$BROWSER" "$(lookup "$all" displayName "$DENY")" CONDITIONAL
	kc update "realms/$REALM" -s "browserFlow=$BROWSER" >/dev/null
}

# mapper <alias> <name> <type> <config as JSON members>
mapper() {
	local path="identity-provider/instances/$1/mappers" id
	id=$(lookup "$path" name "$2")
	local body="\"name\": \"$2\", \"identityProviderAlias\": \"$1\", \"identityProviderMapper\": \"$3\", \"config\": {\"syncMode\": \"FORCE\", $4}"
	if [ -z "$id" ]; then
		kc create "$path" -r "$REALM" -f - >/dev/null <<<"{$body}"
	else
		kc update "$path/$id" -r "$REALM" -n -f - >/dev/null <<<"{\"id\": \"$id\", $body}"
	fi
}

# group_role <alias> <role> <claim> <group>: who signs in gets the role when the
# claim names the group and loses it when not. A group that is no longer named
# keeps its mapper with a value no claim has, so the role goes at the next
# sign-in. A group that was never named has no mapper.
group_role() {
	local group=$4
	if [ -z "$group" ]; then
		[ -n "$(lookup "identity-provider/instances/$1/mappers" name "$2")" ] || return 0
		group="no group is named"
	fi
	local claims="[{\"key\": \"$3\", \"value\": \"$group\"}]"
	mapper "$1" "$2" oidc-advanced-role-idp-mapper \
		"\"are.claim.values.regex\": \"false\", \"claims\": \"$(json "$claims")\", \"role\": \"$2\""
}

# found <name>: a value of the discovery document as Keycloak read it.
found() {
	sed -n "s/^ *\"$1\" : \"\\(.*\\)\",\\{0,1\\}\$/\\1/p" <<<"$discovered"
}

# provider <alias> <name on the button> <issuer> <client id> <secret> <scopes>
#   <how the secret is sent to the token address>
provider() {
	local discovered url
	discovered=$(kc create identity-provider/import-config -r "$REALM" -o -f - <<-END
		{"providerId": "oidc", "fromUrl": "${3%/}/.well-known/openid-configuration"}
	END
	) || fail "the discovery document of the issuer of $1 cannot be read"
	[ "$(found issuer)" = "$3" ] || fail "the provider $1 names the issuer '$(found issuer)', not '$3'"
	for url in authorizationUrl tokenUrl jwksUrl; do
		[ -n "$(found $url)" ] || fail "the discovery document of $1 lacks $url"
	done

	local body
	body=$(
		cat <<-END
			{"alias": "$1", "displayName": "$2", "providerId": "oidc", "enabled": true,
			 "trustEmail": false, "storeToken": false, "addReadTokenRoleOnCreate": false,
			 "authenticateByDefault": false, "linkOnly": false,
			 "firstBrokerLoginFlowAlias": "$FIRST",
			 "config": {
			  "issuer": "$3",
			  "authorizationUrl": "$(found authorizationUrl)",
			  "tokenUrl": "$(found tokenUrl)",
			  "jwksUrl": "$(found jwksUrl)",
			  "userInfoUrl": "$(found userInfoUrl)",
			  "clientId": "$4",
			  "clientSecret": "$(json "$5")",
			  "clientAuthMethod": "$7",
			  "defaultScope": "$6",
			  "useJwksUrl": "true", "validateSignature": "true",
			  "pkceEnabled": "true", "pkceMethod": "S256",
			  "syncMode": "FORCE"
			 }}
		END
	)
	if has identity-provider/instances alias "$1"; then
		kc update "identity-provider/instances/$1" -r "$REALM" -n -f - >/dev/null <<<"$body"
	else
		kc create identity-provider/instances -r "$REALM" -f - >/dev/null <<<"$body"
	fi
	mapper "$1" "$MARK" oidc-hardcoded-role-idp-mapper "\"role\": \"$MARK\""
}

# Asks for the password unless KC_CLI_PASSWORD has it.
"$KCADM" config credentials --config "$work/kcadm.config" --server "$SERVER" --realm master --user "$1"

first_sign_in
no_password
for alias in "${aliases[@]}"; do
	case $alias in
	entra)
		provider entra Microsoft "https://login.microsoftonline.com/${ENTRA_TENANT_ID,,}/v2.0" \
			"$ENTRA_CLIENT_ID" "$ENTRA_CLIENT_SECRET" "openid profile email" client_secret_post
		group_role entra partition-admin groups "${ENTRA_ADMIN_GROUP:-}"
		group_role entra partition-operator groups "${ENTRA_OPERATOR_GROUP:-}"
		;;
	oidc)
		provider oidc "${OIDC_NAME:-Organization}" "$OIDC_ISSUER" \
			"$OIDC_CLIENT_ID" "$OIDC_CLIENT_SECRET" "${OIDC_SCOPES:-openid profile email}" \
			"${OIDC_CLIENT_AUTH_METHOD:-client_secret_basic}"
		group_role oidc partition-admin "${OIDC_GROUPS_CLAIM:-groups}" "${OIDC_ADMIN_GROUP:-}"
		group_role oidc partition-operator "${OIDC_GROUPS_CLAIM:-groups}" "${OIDC_OPERATOR_GROUP:-}"
		;;
	esac
	echo "the provider $alias is set up in the realm $REALM"
done
