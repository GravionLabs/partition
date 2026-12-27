#!/bin/sh
# Saves the database of Keycloak into the directory /backup, before
# second-factor.sh changes the realm. It fails without a dump, and then the
# change does not run. The file has mode 0600 and the owner of the directory.
set -eu
dir=${BACKUP_DIR:-/backup}
umask 077

[ -d "$dir" ] || {
	echo "set KEYCLOAK_BACKUP_DIR in deploy/.env to a directory that exists; nothing was changed" >&2
	exit 1
}
part=$(mktemp "$dir/keycloak-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX")
trap 'rm -f "$part"' EXIT
if ! pg_dump --format=custom --file="$part" keycloak || [ ! -s "$part" ]; then
	echo "the database of Keycloak could not be saved; nothing was changed" >&2
	exit 1
fi
chown "$(stat -c %u:%g "$dir")" "$part"
mv "$part" "$part.dump"
echo "the database of Keycloak is saved as $(basename "$part").dump"
