#!/usr/bin/env bash
# Temporary: reproduces the browser tests that wait in vain (#801).
set -uo pipefail
(cd web && npm ci && npm run build) >/dev/null
docker compose --project-name diag --file deploy/compose.test.yaml up --detach --wait
export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$(docker compose --project-name diag --file deploy/compose.test.yaml port postgres 5432)/partition_test?sslmode=disable"
nproc; free -m; google-chrome --version
go test -race -c -o /tmp/d.test ./internal/dispatcher
run() { (cd internal/dispatcher && GOTRACEBACK=all timeout 600 /tmp/d.test -test.run 'EveryPagePasses|ControlRoomInABrowser|MotionIsReduced' -test.count="$1") 2>&1 | grep -vE 'TLS handshake error' | cut -c1-600; }
ts() { while IFS= read -r l; do echo "$(date -u +%T) $l"; done; }
echo "=== beside the packages of the gate"
(ip -ts monitor link address route > /tmp/net.log 2>&1) &
(while :; do echo "$(date -u +%T) load $(cut -d' ' -f1-3 /proc/loadavg) free $(free -m | awk '/Mem/{print $7}') chrome $(pgrep -c chrome)"; sleep 5; done > /tmp/mem.log) &
(go test -race -timeout 30m ./deploy ./internal/flow ./cmd/partition ./internal/worker > /tmp/beside.log 2>&1; echo "beside done $(date -u +%T)") &
beside=$!
SECONDS=0
for round in 1 2 3 4 5 6; do
  echo "--- round $round $(date -u +%T)"; run 1 | ts '%H:%M:%S' 2>/dev/null || run 1
  kill -0 $beside 2>/dev/null || break
done
echo "beside: $SECONDS s"
echo "=== memory"; awk 'NR%6==1' /tmp/mem.log
echo "=== kernel"; sudo dmesg -T | grep -iE "oom|killed|segfault|conntrack|out of" | tail -20
echo "=== network"; wc -l /tmp/net.log; grep -E "inet " /tmp/net.log | cut -c1-150 | tail -80
echo "=== others"; grep -E "^(ok|FAIL|---)" /tmp/beside.log
kill $(jobs -p) 2>/dev/null
exit 0
