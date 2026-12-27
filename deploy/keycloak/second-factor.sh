#!/bin/bash
# Brings a realm "partition" that exists to the sign-in of realm-partition.json,
# in which every account needs a one-time password: an account that has none is
# asked to set it up at its next sign-in. No account, role, link or session is
# touched. Running it again changes nothing. The service `second-factor` of
# compose.keycloak.yaml runs it after the database is saved.
#
#   second-factor.sh <administrator of the master realm>
#
# kcadm.sh asks for the password of the administrator.
set -euo pipefail

KCADM=${KCADM:-/opt/keycloak/bin/kcadm.sh}
SERVER=${KC_SERVER:-http://keycloak:8080}
REALM=partition
BROWSER="partition browser"
FORMS="$BROWSER forms"

# shellcheck source=deploy/keycloak/admin.sh
. "${ADMIN:-/admin.sh}"
[ $# -eq 1 ] || fail "usage: second-factor.sh <administrator>"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

forms="authentication/flows/$(encoded "$FORMS")/executions"

# Asks for the password unless KC_CLI_PASSWORD has it.
"$KCADM" config credentials --config "$work/kcadm.config" --server "$SERVER" --realm master --user "$1"

# Without the action an account without a one-time password could not set one up
# and would be locked out.
kc update authentication/required-actions/CONFIGURE_TOTP -r "$REALM" -s enabled=true >/dev/null

# The flow that provider.sh has made already in a realm with further providers.
has authentication/flows alias "$BROWSER" ||
	kc create authentication/flows/browser/copy -r "$REALM" -s "newName=$BROWSER" >/dev/null

# The one-time password form of the flow itself, not one of a flow inside it.
has "$forms" level,providerId 0,auth-otp-form ||
	kc create "$forms/execution" -r "$REALM" -s provider=auth-otp-form >/dev/null
executions=$(rows "$forms" level,providerId,id,displayName)
while IFS=, read -r level provider id name; do
	[ "$level" = 0 ] || continue
	if [ "$provider" = auth-otp-form ]; then
		require "$FORMS" "$id" REQUIRED
	fi
done <<<"$executions"

# The copy of the flow of Keycloak asks for a second factor only of an account
# that has one. With the required form beside it, such a flow would ask twice.
# It goes off after the form is required, so no moment asks for less.
while IFS=, read -r level provider id name; do
	[ "$level" = 0 ] && [ -z "$provider" ] || continue
	if has "authentication/flows/$(encoded "$name")/executions" providerId auth-otp-form; then
		require "$FORMS" "$id" DISABLED
	fi
done <<<"$executions"

# Last, so the realm never signs in with a flow that is not finished.
kc update "realms/$REALM" -s "browserFlow=$BROWSER" >/dev/null
echo "every account of the realm $REALM needs a one-time password at its next sign-in"
