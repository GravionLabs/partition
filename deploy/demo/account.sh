#!/bin/bash
# Makes the account that signs in to the demo, or sets its password again, and
# writes its id to /demo/state/account. No password is in an argument or in the
# output.
set -euo pipefail

KCADM=/opt/keycloak/bin/kcadm.sh
USERNAME=demo
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

kc() { "$KCADM" "$@" --config "$work/kcadm.config"; }

export KC_CLI_PASSWORD
KC_CLI_PASSWORD=$(cat /demo/secrets/keycloak-admin)
for ((tries = 0; ; tries++)); do
	if kc config credentials --server http://keycloak:8080 --realm master --user partition-bootstrap-admin 2>"$work/errors"; then
		break
	fi
	if ((tries >= 120)); then
		cat "$work/errors" >&2
		echo "Keycloak does not answer" >&2
		exit 1
	fi
	sleep 2
done

id=$(kc get users -r partition -q "username=$USERNAME" -q exact=true --fields id --format csv --noquotes)
if [ -z "$id" ]; then
	id=$(kc create users -r partition -i -s "username=$USERNAME" -s enabled=true \
		-s firstName=Demo -s lastName=User -s email=demo@localhost.invalid -s emailVerified=true)
fi
kc update "users/$id/reset-password" -r partition -n -f - <<-END
	{"type": "password", "temporary": false, "value": "$(cat /demo/secrets/login)"}
END
kc add-roles -r partition --uid "$id" --rolename partition-operator
# The demo signs in with the printed password only: its data is invented and it
# listens on loopback, so no second factor is asked for, as it is in operation.
kc update realms/partition -s browserFlow=browser
printf '%s\n' "$id" >/demo/state/account
