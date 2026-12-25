#!/usr/bin/env bash
# Temporary: reproduces the browser tests that wait in vain (#801).
set -uo pipefail
(cd web && npm ci && npm run build) >/dev/null
docker compose --project-name diag --file deploy/compose.test.yaml up --detach --wait
export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$(docker compose --project-name diag --file deploy/compose.test.yaml port postgres 5432)/partition_test?sslmode=disable"
nproc; free -m; google-chrome --version
go test -race -c -o /tmp/d.test ./internal/dispatcher
go test -race -c -o /tmp/f.test ./internal/flow
run() { (cd internal/dispatcher && GOTRACEBACK=all timeout 600 /tmp/d.test -test.run 'EveryPagePasses|ControlRoomInABrowser|MotionIsReduced' -test.count="$1") 2>&1 | grep -vE 'TLS handshake error' | cut -c1-600; }
echo "=== alone"; SECONDS=0; run 3; echo "alone: $SECONDS s"
echo "=== under load"
(cd internal/flow && for _ in 1 2 3; do /tmp/f.test -test.count=1 >/dev/null 2>&1; done) &
(while :; do uptime; sleep 20; done) &
SECONDS=0; run 4; echo "load: $SECONDS s"
kill $(jobs -p) 2>/dev/null
exit 0
