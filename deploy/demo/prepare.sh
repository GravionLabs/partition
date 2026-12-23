#!/bin/sh
# Makes, at the first start only, the passwords and the configuration of the
# demo in its volumes. Each file is readable by the one user that needs it. No
# password is printed.
set -eu

case "${PORT:?}" in
*[!0-9]* | "") echo "PARTITION_DEMO_PORT must be a port number" >&2; exit 1 ;;
esac

password() { head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n'; }

# secret <file> <user id>: a new password of that user, unless it is there.
secret() {
	if [ ! -s "/demo/secrets/$1" ]; then
		(umask 077 && password >"/demo/secrets/$1")
	fi
	chown "$2" "/demo/secrets/$1"
}

chmod 0755 /demo/secrets /demo/tls /demo/config /demo/state
secret postgres 999          # postgres
secret keycloak-db 1000      # keycloak
secret keycloak-admin 1000
secret login 1000
# pgx reads the password of the dispatcher from this file.
(umask 077 && printf 'postgres:5432:*:partition:%s\n' "$(cat /demo/secrets/postgres)" >/demo/secrets/pgpass)
chown 65532 /demo/secrets/pgpass

sed "s/__PORT__/$PORT/g" /demo/partition.yaml >/demo/config/partition.yaml
# cert init of the dispatcher's image and the account step write here.
chown 65532:65532 /demo/tls
chown 1000:1000 /demo/state
