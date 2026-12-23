#!/bin/sh
# Makes the database "keycloak" and its user in the Postgres of partition, if
# they are missing. The user is no superuser and cannot connect to the database
# "partition". A password of an existing user is not changed.
set -eu

# Postgres belongs to another project, so wait for it here.
tries=0
until pg_isready --quiet; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		echo "no Postgres at $PGHOST; start deploy/compose.yaml first" >&2
		exit 1
	fi
	sleep 2
done

# \getenv keeps the password out of the arguments of the process.
psql --no-psqlrc --quiet --set=ON_ERROR_STOP=1 <<'SQL'
\getenv password KEYCLOAK_DB_PASSWORD
SELECT format('CREATE ROLE keycloak LOGIN PASSWORD %L', :'password')
 WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'keycloak') \gexec
SELECT 'CREATE DATABASE keycloak OWNER keycloak'
 WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'keycloak') \gexec
-- Every role may connect to a database until this is taken away.
REVOKE CONNECT, TEMPORARY ON DATABASE partition FROM PUBLIC;
REVOKE CONNECT, TEMPORARY ON DATABASE keycloak FROM PUBLIC;
SQL
