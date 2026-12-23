#!/bin/sh
# Refuses values that would open Keycloak or the sign-in further than meant.
set -eu

fail() {
	echo "$1" >&2
	exit 1
}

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
