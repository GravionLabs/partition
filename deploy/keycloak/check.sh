#!/bin/sh
# Refuses values that would open Keycloak or the sign-in further than meant.
# Without an argument, the values of the start; with "provider", the settings of
# the further identity providers (provider.sh). No value of a secret is printed.
set -eu

fail() {
	echo "$1" >&2
	exit 1
}

# given <name>...: one of the variables has a value.
given() {
	for name in "$@"; do
		eval "value=\${$name:-}"
		[ -z "$value" ] || return 0
	done
	return 1
}

# complete <provider> <name>...: every variable has a value.
complete() {
	provider=$1
	shift
	for name in "$@"; do
		given "$name" || fail "the settings of $provider are incomplete: set $name"
	done
}

# plain <name>...: the values go into JSON as they are.
plain() {
	for name in "$@"; do
		eval "value=\${$name:-}"
		case "$value" in
		*[\"\\]* | *[[:cntrl:]]*) fail "$name must not have a quote, a backslash or a control character" ;;
		esac
	done
}

check_providers() {
	if given ENTRA_TENANT_ID ENTRA_CLIENT_ID ENTRA_CLIENT_SECRET ENTRA_ADMIN_GROUP ENTRA_OPERATOR_GROUP; then
		complete "Entra ID" ENTRA_TENANT_ID ENTRA_CLIENT_ID ENTRA_CLIENT_SECRET
		# One tenant: "common" or "organizations" would let in any organization.
		printf '%s' "$ENTRA_TENANT_ID" | tr '\n' ' ' |
			grep -Eq '^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$' ||
			fail "ENTRA_TENANT_ID must be the id of one tenant (a GUID)"
		plain ENTRA_CLIENT_ID ENTRA_ADMIN_GROUP ENTRA_OPERATOR_GROUP
	fi

	if given OIDC_ISSUER OIDC_CLIENT_ID OIDC_CLIENT_SECRET OIDC_CLIENT_AUTH_METHOD OIDC_NAME OIDC_SCOPES OIDC_GROUPS_CLAIM OIDC_ADMIN_GROUP OIDC_OPERATOR_GROUP; then
		complete "the OpenID Connect provider" OIDC_ISSUER OIDC_CLIENT_ID OIDC_CLIENT_SECRET
		plain OIDC_ISSUER OIDC_CLIENT_ID OIDC_NAME OIDC_SCOPES OIDC_GROUPS_CLAIM OIDC_ADMIN_GROUP OIDC_OPERATOR_GROUP
		case "${OIDC_CLIENT_AUTH_METHOD:-}" in
		"" | client_secret_basic | client_secret_post) ;;
		*) fail "OIDC_CLIENT_AUTH_METHOD must be client_secret_basic or client_secret_post" ;;
		esac
		check_issuer
	fi
}

check_issuer() {
	issuer=$(printf '%s' "$OIDC_ISSUER" | tr '\n' ' ')
	# Only compose.standin.yaml sets PARTITION_PROVIDER_STANDIN, never the setup
	# for operation.
	if [ "${PARTITION_PROVIDER_STANDIN:-}" = 1 ] &&
		printf '%s' "$issuer" | grep -Eq '^http://localhost:[0-9]+/realms/entra-stub$'; then
		return
	fi
	printf '%s' "$issuer" |
		grep -Eq '^https://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]+)?(/[A-Za-z0-9._~-]+)*/?$' ||
		fail "OIDC_ISSUER must be the https address of the issuer, without a user, a query or a wildcard"
}

case "${1:-}" in
provider)
	check_providers
	exit 0
	;;
"") ;;
*) fail "unknown argument '$1'" ;;
esac

case "${KEYCLOAK_BIND_ADDRESS:-}" in
*[!0-9.]*) ;;
10.*.*.* | 192.168.*.* | 172.1[6-9].*.* | 172.2[0-9].*.* | 172.3[01].*.* | 127.*.*.*) address=ok ;;
esac
[ "${address:-}" = ok ] ||
	fail "KEYCLOAK_BIND_ADDRESS must be a private IPv4 address of server, not '${KEYCLOAK_BIND_ADDRESS:-}'"

case "${KEYCLOAK_HOSTNAME:-}" in
"" | *[!A-Za-z0-9.-]*) fail "KEYCLOAK_HOSTNAME must be the name of server alone, not '${KEYCLOAK_HOSTNAME:-}'" ;;
esac

# https://<name>[:<port>] and nothing else: no wildcard, no path, no user.
printf '%s' "${PARTITION_WEB_URL:-}" | tr '\n' ' ' |
	grep -Eq '^https://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]+)?$' ||
	fail "PARTITION_WEB_URL must be https://<name>[:<port>] without a path or a wildcard, not '${PARTITION_WEB_URL:-}'"
