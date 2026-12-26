#!/usr/bin/env bash
# Takes the pictures of the web app, by default into docs/images/, from a demo
# with invented data. git ignores that folder: no picture is committed. After a
# change of the web app (web/) or of the data of the demo (internal/demo/), take
# the pages whose look the change altered, look at them and show them in the pull
# request. A release takes all of them (.github/workflows/release.yml). The
# pictures are taken with the locale en-US and the time zone UTC, not those of
# the machine. The clock of the demo and of its pages is fixed, so that two runs
# show the same times.
# Usage: screenshots.sh [<page>...]
# The pages are control-room, control-room-empty, first-steps, board, items, releases, intake, intake-open,
# intake-handover, flow-list, flows, workers, tasks, dashboard,
# settings, settings-workers, settings-worker, item-handed-over, item-flow and item-merged-by-person; each is taken light and dark, wide and narrow.
# Without a page all are taken. No other file of the target is written.
# Needs Docker with Compose, Go, Chrome and, to build the image, Node.js with
# npm. It starts a demo in a project of its own on a free port and removes it
# again, also when it fails; a demo that already runs is not touched.
# PARTITION_DEMO_IMAGE is an image to run instead of building one,
# PARTITION_CHROME the Chrome, PARTITION_SCREENSHOTS_PROJECT the Compose project,
# which must not exist, and PARTITION_SCREENSHOTS_DIR where the pictures go.
# It takes turns with the other heavy tests of deploy on this machine (the demo
# and the image) and waits for them; PARTITION_TURN_FILE names another file of
# the turn, for tests, and PARTITION_TURN_HELD is set by a caller that has the
# turn.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
# The pages of picturePages in deploy/screenshots_test.go; a test compares them.
pages="control-room control-room-empty first-steps board items releases intake intake-open intake-handover flow-list flows workers tasks dashboard settings settings-workers settings-worker item-handed-over item-flow item-merged-by-person"
for name in "$@"; do
	known=
	for page in $pages; do
		[[ "$name" != "$page" ]] || known=1
	done
	if [[ -z "$known" ]]; then
		echo "screenshots: no page \"$name\"; the pages are: $pages" >&2
		exit 2
	fi
done
fail() {
	echo "screenshots: $*" >&2
	exit 1
}

command -v go >/dev/null || fail "go is needed"
if ! docker compose version >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
	fail "Docker with Compose is not available"
fi
chrome=${PARTITION_CHROME:-}
for name in google-chrome chromium chromium-browser; do
	[[ -n "$chrome" ]] || chrome=$(command -v "$name" || true)
done
[[ -n "$chrome" ]] || fail "no Chrome on the PATH; name one with PARTITION_CHROME"

# The turn is a lock on a file this script keeps open until it ends. The default
# is that of internal/turn; a test compares them.
if [[ -z "${PARTITION_TURN_HELD:-}" ]]; then
	turn=${PARTITION_TURN_FILE:-/tmp/partition-deploy.lock}
	# For every user of the machine. Another one may make it at the same moment.
	[[ -e "$turn" ]] || (umask 000 && : >>"$turn") 2>/dev/null || true
	exec 9<"$turn"
	(cd "$repo" && go run ./scripts/turn "$turn" "screenshots.sh, process $$ in $repo" <&9)
fi

project=${PARTITION_SCREENSHOTS_PROJECT:-partition-screenshots-$$-$RANDOM}
filter=label=com.docker.compose.project=$project
# What exists is not ours to remove.
left="$(docker ps --all --quiet --filter "$filter")$(docker volume ls --quiet --filter "$filter")$(docker network ls --quiet --filter "$filter")"
[[ -z "$left" ]] || fail "the project $project exists already"

port=
for _ in {1..50}; do
	candidate=$((20000 + RANDOM % 12000))
	if ! (exec 3<>"/dev/tcp/127.0.0.1/$candidate") 2>/dev/null; then
		port=$candidate
		break
	fi
done
[[ -n "$port" ]] || fail "no free port"

export PARTITION_DEMO_PROJECT=$project PARTITION_DEMO_PORT=$port
# The fixed time of the data, the dispatcher and the pages.
export PARTITION_DEMO_CLOCK=2026-01-15T14:00:00Z
built=
if [[ -z "${PARTITION_DEMO_IMAGE:-}" ]]; then
	# A name of its own, so that the image of a demo of a person stays.
	built=$project:local
	export PARTITION_DEMO_BUILD_TAG=$built
fi

pictures=$(mktemp -d)
cleanup() {
	status=$?
	trap - EXIT
	# Shown only when it fails: what went wrong stays at the end of the output,
	# which the release workflow quotes.
	if ! removal=$(PARTITION_DEMO_IMAGE=${PARTITION_DEMO_IMAGE:-$built} bash "$repo/scripts/demo.sh" down --volumes --timeout 5 2>&1); then
		printf '%s\nscreenshots: could not remove the project %s\n' "$removal" "$project" >&2
		status=1
	fi
	[[ -z "$built" ]] || docker image rm --force "$built" >/dev/null 2>&1 || true
	rm -rf "$pictures"
	exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

started=$(bash "$repo/scripts/demo.sh")
address=$(sed -n 's/^ *Address: *//p' <<<"$started")
user=$(sed -n 's/^ *User: *//p' <<<"$started")
password=$(sed -n 's/^ *Password: *//p' <<<"$started")

(cd "$repo" && PARTITION_CHROME=$chrome PARTITION_PICTURES_ADDRESS=$address PARTITION_PICTURES_USER=$user \
	PARTITION_PICTURES_PASSWORD=$password PARTITION_PICTURES_DIR=$pictures PARTITION_PICTURES_PAGES="$*" \
	PARTITION_PICTURES_CLOCK=$PARTITION_DEMO_CLOCK \
	go test -count=1 -run '^TestTakeScreenshots$' ./deploy) >&2

out=${PARTITION_SCREENSHOTS_DIR:-$repo/docs/images}
mkdir -p "$out"
cp "$pictures"/*.png "$out"/
echo "screenshots: the pictures are in $out" >&2
