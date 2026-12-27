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
# The pages are those of deploy/page_*_test.go, a file per page of the web app;
# a name that is none is answered with the list. Each is taken light and dark,
# wide and narrow. Without a page all are taken, and the diagrams of
# docs/diagrams/ are drawn into the same folder (diagrams.sh). No other file of
# the target is written.
# Needs Docker with Compose, Go, Chrome and, to build the image, Node.js with
# npm. It starts a demo in a project of its own on a free port and removes it
# again, also when it fails; a demo that already runs is not touched.
# A run that fails prints, before that removal, the last 200 lines of the log of
# each container of its demo, with passwords, tokens and queries removed, and
# ends with what failed once more.
# PARTITION_DEMO_IMAGE is an image to run instead of building one,
# PARTITION_CHROME the Chrome, PARTITION_SCREENSHOTS_PROJECT the Compose project,
# which must not exist, and PARTITION_SCREENSHOTS_DIR where the pictures go.
# It takes turns with the other heavy tests of deploy on this machine (the demo
# and the image) and waits for them; PARTITION_TURN_FILE names another file of
# the turn, for tests, and PARTITION_TURN_HELD is set by a caller that has the
# turn.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
# The names of the pictures, from the lines {"name", "/path", … of the files of
# the pages, in the order of their names.
pages=$(
	export LC_ALL=C
	sed -n 's/^[[:space:]]*{"\([a-z-]*\)", "\/.*/\1/p' "$repo"/deploy/page_*_test.go | tr '\n' ' '
)
pages=${pages% }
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
# The output of the step that runs, to end a failed run with it.
cause=
# What the logs of the demo may hold and the output must not: passwords (those of
# the demo are 48 hex digits), tokens and the queries of addresses.
redact() {
	sed -E \
		-e 's#://[^/ "@]+@#://[removed]@#g' \
		-e "s#\?[^ \"']*=[^ \"']*#?[removed]#g" \
		-e 's#eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_.-]+#[removed]#g' \
		-e 's#[0-9a-fA-F]{48,}#[removed]#g' \
		-e "s#(password) +'[^']*'#\1 '[removed]'#gI" \
		-e 's#(bearer|basic) +[A-Za-z0-9._~+/=-]+#\1 [removed]#gI' \
		-e "s#(password|passwd|secret|token)([\"']?[=:] *[\"']?)[^ \"',&}]+#\1\2[removed]#gI"
}
cleanup() {
	status=$?
	trap - EXIT
	if [[ $status -ne 0 ]]; then
		# A log that cannot be read, or not in time, must not stop the removal.
		if ! PARTITION_DEMO_IMAGE=${PARTITION_DEMO_IMAGE:-$built} timeout 60 bash "$repo/scripts/demo.sh" \
			logs --no-color --timestamps --tail 200 2>&1 | redact >&2; then
			echo "screenshots: could not read the logs of the demo" >&2
		fi
	fi
	# Shown only when it fails.
	if ! removal=$(PARTITION_DEMO_IMAGE=${PARTITION_DEMO_IMAGE:-$built} bash "$repo/scripts/demo.sh" down --volumes --timeout 5 2>&1); then
		printf '%s\nscreenshots: could not remove the project %s\n' "$removal" "$project" >&2
		status=1
	fi
	[[ -z "$built" ]] || docker image rm --force "$built" >/dev/null 2>&1 || true
	# Last: what went wrong stays at the end of the output, which the release
	# workflow quotes.
	[[ $status -eq 0 || ! -f "$cause" ]] || tail -n "$lines" "$cause" | redact >&2 || true
	rm -rf "$pictures"
	exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Its standard error is shown as it comes and kept.
cause=$pictures/demo.log lines=15
started=$({ bash "$repo/scripts/demo.sh" 2>&1 1>&3 | tee "$cause" >&2; } 3>&1)
address=$(sed -n 's/^ *Address: *//p' <<<"$started")
user=$(sed -n 's/^ *User: *//p' <<<"$started")
password=$(sed -n 's/^ *Password: *//p' <<<"$started")

cause=$pictures/test.log lines=+1
(cd "$repo" && PARTITION_CHROME=$chrome PARTITION_PICTURES_ADDRESS=$address PARTITION_PICTURES_USER=$user \
	PARTITION_PICTURES_PASSWORD=$password PARTITION_PICTURES_DIR=$pictures PARTITION_PICTURES_PAGES="$*" \
	PARTITION_PICTURES_CLOCK=$PARTITION_DEMO_CLOCK \
	go test -count=1 -run '^TestTakeScreenshots$' ./deploy) 2>&1 | tee "$cause" >&2
cause=

# Without a page all pictures of a release are taken, so also the diagrams.
if [[ $# -eq 0 ]]; then
	cause=$pictures/diagrams.log
	PARTITION_SCREENSHOTS_DIR=$pictures bash "$repo/scripts/diagrams.sh" 2>&1 | tee "$cause" >&2
	cause=
fi

out=${PARTITION_SCREENSHOTS_DIR:-$repo/docs/images}
mkdir -p "$out"
cp "$pictures"/*.png "$out"/
echo "screenshots: the pictures are in $out" >&2
