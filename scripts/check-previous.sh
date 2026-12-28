#!/usr/bin/env bash
# Runs the last release against the schema of the working tree, to check a
# migration before it is marked compatible: register, pull, heartbeat, result.
# Run it by hand and name the run in the pull request. It needs Go, Docker with
# Compose and curl, and downloads the release from GitHub without a token.
#
#   scripts/check-previous.sh [version]
set -euo pipefail
cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
compose=(docker compose --project-name "partition-previous-$$" --file deploy/compose.test.yaml)
dispatcher=
cleanup() {
	if [[ -n "$dispatcher" ]]; then kill "$dispatcher" 2>/dev/null || true; wait "$dispatcher" 2>/dev/null || true; fi
	"${compose[@]}" down --volumes >/dev/null 2>&1 || echo "check-previous: could not remove the database" >&2
	rm -rf "$tmp"
}
trap cleanup EXIT

fail() {
	echo "check-previous: $*" >&2
	if [[ -s "$tmp/dispatcher.log" ]]; then cat "$tmp/dispatcher.log" >&2; fi
	exit 1
}

echo "Building the working tree and downloading the release."
go build -o "$tmp/new" ./cmd/partition
cp "$tmp/new" "$tmp/old"
"$tmp/old" update --force --allow-unsigned ${1:+--version "$1"} >/dev/null
previous=$("$tmp/old" version)
echo "Checking $previous against the schema of the working tree."

"${compose[@]}" up --detach --wait >/dev/null 2>&1 || fail "no database"
address=$("${compose[@]}" port postgres 5432)
export PARTITION_DATABASE_URL="postgres://partition:partition@$address/partition_test?sslmode=disable"
"$tmp/new" db migrate >/dev/null

# A release may refuse migrations it does not know. Their records go, their
# changes of the schema stay: that is what is checked. A release without
# db pending does not look at them.
if ! pending=$("$tmp/old" db pending 2>"$tmp/pending.err"); then
	grep -q 'unknown command "db pending"' "$tmp/pending.err" || fail "db pending of $previous: $(cat "$tmp/pending.err")"
	pending=
fi
while read -r kind set number; do
	case "$kind $set" in
	"unknown store") query="DELETE FROM partition_migrations WHERE version = $((number))" ;;
	"unknown river") query="DELETE FROM river_migration WHERE line = 'main' AND version = $((number))" ;;
	"missing "*) fail "$previous has a migration the working tree has not: $set $number" ;;
	*) continue ;;
	esac
	echo "New since $previous: $set $number"
	"${compose[@]}" exec -T postgres psql -q -v ON_ERROR_STOP=1 -U partition -d partition_test -c "$query" </dev/null
done <<<"$pending"

"$tmp/old" user create check >/dev/null
"$tmp/old" user grant check owner/repo >/dev/null
token=$("$tmp/old" token create check worker 2>/dev/null)
"$tmp/old" cert init --host 127.0.0.1 --cert "$tmp/d.crt" --key "$tmp/d.key" >/dev/null
# A release that keeps the repositories in the store gets it there, one before
# reads it from the file.
repos='repos: [{repo: owner/repo, base: main, user: check}]'
if "$tmp/old" settings repo add owner/repo --base main --user check --by check >/dev/null 2>&1; then
	"$tmp/old" settings repo on owner/repo --by check >/dev/null
	repos=
fi
cat >"$tmp/partition.yaml" <<YAML
$repos
flows: {standard: {flow: default}}
routes: [{policy: standard}]
YAML
port=$((20000 + RANDOM % 20000))
"$tmp/old" dispatch --listen "127.0.0.1:$port" --config "$tmp/partition.yaml" \
	--cert "$tmp/d.crt" --key "$tmp/d.key" >"$tmp/dispatcher.log" 2>&1 &
dispatcher=$!

# post <exchange> <body>; the token goes through a file, not the arguments.
printf 'Authorization: Bearer %s\n' "$token" >"$tmp/header"
post() {
	curl --silent --show-error --fail-with-body --max-time 30 --cacert "$tmp/d.crt" \
		--header "@$tmp/header" --header 'Content-Type: application/json' \
		--data "$2" "https://127.0.0.1:$port/v1/$1"
}
expect() { [[ "$2" == *"$3"* ]] || fail "$1 answered: $2"; }

register='{"protocol_version":1,"name":"worker","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1}'
answer=
for _ in $(seq 50); do
	answer=$(post register "$register" 2>/dev/null) && break
	kill -0 "$dispatcher" 2>/dev/null || fail "the dispatcher of $previous does not run"
	sleep 0.2
done
expect register "$answer" '"accepted":true'
echo "register: ok"

"$tmp/old" task start red-base owner/repo --cause check >/dev/null
pull='{"protocol_version":1,"free_slots":1,"accounts":[{"harness":"claude","account":"a","at_limit":false}]}'
for _ in $(seq 150); do
	answer=$(post pull "$pull") || fail "pull answered: $answer"
	[[ "$answer" == *'"lease_id"'* ]] && break
	sleep 0.2
done
expect pull "$answer" '"lease_id"'
lease=$(sed -E 's/.*"lease_id":"([^"]+)".*/\1/' <<<"$answer")
fencing=$(sed -E 's/.*"fencing_token":([0-9]+).*/\1/' <<<"$answer")
echo "pull: ok"

held="\"protocol_version\":1,\"lease_id\":\"$lease\",\"fencing_token\":$fencing"
answer=$(post heartbeat "{$held,\"note\":\"check\"}") || fail "heartbeat answered: $answer"
expect heartbeat "$answer" '"status":"ok"'
echo "heartbeat: ok"

answer=$(post result "{$held,\"outcome\":\"failed\",\"summary\":\"check\"}") || fail "result answered: $answer"
expect result "$answer" '"status":"ok"'
echo "result: ok"

# The reaction to the result writes too; it has a moment for that.
sleep 2
kill -0 "$dispatcher" 2>/dev/null || fail "the dispatcher of $previous ended"
if grep -E 'level=ERROR' "$tmp/dispatcher.log" >&2; then fail "the dispatcher of $previous logged errors"; fi
echo "$previous runs on the schema of the working tree."
