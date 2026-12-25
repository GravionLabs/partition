#!/usr/bin/env bash
# Temporary: reproduces the browser tests that wait in vain (#801).
set -uo pipefail
(cd web && npm ci && npm run build) >/dev/null
docker compose --project-name diag --file deploy/compose.test.yaml up --detach --wait
export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$(docker compose --project-name diag --file deploy/compose.test.yaml port postgres 5432)/partition_test?sslmode=disable"
nproc; free -m; google-chrome --version
go test -race -c -o /tmp/d.test ./internal/dispatcher
run() { (cd internal/dispatcher && GOTRACEBACK=all timeout 600 /tmp/d.test -test.run 'EveryPagePasses|ControlRoomInABrowser|MotionIsReduced' -test.count="$1") 2>&1 | grep -vE 'TLS handshake error' | cut -c1-600; }
echo "=== alone"; SECONDS=0; run 2; echo "alone: $SECONDS s"
echo "=== with containers that come and go"
(while :; do docker network create diag-net >/dev/null; docker run --rm --network diag-net postgres:18 true; docker network rm diag-net >/dev/null; sleep 3; done) &
SECONDS=0; run 2; echo "containers: $SECONDS s"
kill $(jobs -p) 2>/dev/null
exit 0
