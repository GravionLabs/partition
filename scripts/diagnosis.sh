#!/usr/bin/env bash
# Temporary: reproduces the browser tests that wait in vain (#801).
set -uo pipefail
(cd web && npm ci && npm run build) >/dev/null
docker compose --project-name diag --file deploy/compose.test.yaml up --detach --wait
export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$(docker compose --project-name diag --file deploy/compose.test.yaml port postgres 5432)/partition_test?sslmode=disable"
nproc; free -m; google-chrome --version
(ip -ts monitor link address route > /tmp/net.log 2>&1) &
packages=(./...)
[[ $VARIANT == together* ]] || packages=($(go list ./... | grep -v /partition/deploy$))
go test -race -timeout 30m "${packages[@]}" > /tmp/out.log 2>&1
echo "=== $VARIANT exit $?"
grep -E "^(ok|FAIL)" /tmp/out.log
grep -nE -A90 -e "^ *--- FAIL" /tmp/out.log | cut -c1-300 | head -150
grep -E "inet " /tmp/net.log | cut -c1-120
grep -oE "\[[^]]*\]" /tmp/net.log | cut -c12-20 | uniq -c
exit 0
