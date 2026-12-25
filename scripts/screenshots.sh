#!/usr/bin/env bash
# Takes the pictures of the web app in docs/images/ from a demo with invented
# data, or compares them with the pages. After a change of the web app (web/) or
# of the data of the demo (internal/demo/), name the pages whose look the change
# altered and commit only their pictures. After a conflict in a picture, take the
# file of the base and retake your own pages. The pictures are taken with the
# locale en-US, the time zone UTC and a fixed clock, by the Chrome and fonts of a
# pinned image (scripts/pictures-chrome.sh), not by those of the machine.
# Usage: screenshots.sh [<page>...]
#        screenshots.sh --check   take all pages, write nothing to docs/images/
#                                 and fail when a committed picture differs; the
#                                 gate runs it (scripts/verify.sh)
# The pages are control-room, board, items, releases, intake, flow-list, flows,
# dashboard, workers, tasks, settings, item-handed-over, item-flow and
# item-merged-by-person; each is taken light and dark, wide and narrow.
# Without a page all are taken. No other file of the target is written.
# Needs Docker with Compose, Go and, to build the image, Node.js with npm.
# Without them or without the pinned Chrome, --check says so and skips; on CI
# (CI is set) it fails. It starts a demo in a project of its own on a free port
# and removes it again, also when it fails; a demo that already runs is not
# touched.
# PARTITION_DEMO_IMAGE is an image to run instead of building one,
# PARTITION_PICTURES_CHROME another Chrome than the pinned one, for a look and
# not for a picture to commit (--check ignores it),
# PARTITION_SCREENSHOTS_PROJECT the Compose project, which must not exist, and
# PARTITION_SCREENSHOTS_DIR where the pictures go and are compared with.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
# The pages of picturePages in deploy/screenshots_test.go; a test compares them.
pages="control-room board items releases intake flow-list flows dashboard workers tasks settings item-handed-over item-flow item-merged-by-person"
check=
if [[ "${1:-}" == --check ]]; then
	[[ $# -eq 1 ]] || { echo "screenshots: --check takes no page" >&2; exit 2; }
	check=1
	shift
fi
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

# A check that cannot run says so; on CI, where all of it is there, that fails.
unavailable() {
	[[ -n "$check" && -z "${CI:-}" ]] || fail "$*"
	echo "screenshots: skipped, the pictures are not compared: $*" >&2
	exit 0
}

command -v go >/dev/null || unavailable "go is needed"
if ! docker compose version >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
	unavailable "Docker with Compose is not available"
fi
if [[ -z "${PARTITION_DEMO_IMAGE:-}" ]] && ! command -v npm >/dev/null; then
	unavailable "npm is needed to build the image"
fi
chrome=
[[ -n "$check" ]] || chrome=${PARTITION_PICTURES_CHROME:-}
if [[ -z "$chrome" ]]; then
	chrome=$repo/scripts/pictures-chrome.sh
	bash "$chrome" --available >&2 || unavailable "the pinned Chrome cannot run here"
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
built=
if [[ -z "${PARTITION_DEMO_IMAGE:-}" ]]; then
	# A name of its own, so that the image of a demo of a person stays.
	built=$project:local
	export PARTITION_DEMO_BUILD_TAG=$built
fi

pictures=$(mktemp -d)
# What the pinned Chrome needs, and the clock of the demo and its pages.
export PARTITION_PICTURES_NETWORK=${project}_inside PARTITION_PICTURES_PORT=$port
export PARTITION_PICTURES_LABEL=partition.pictures=$project
export PARTITION_DEMO_CLOCK=2026-01-15T14:00:00Z
cleanup() {
	status=$?
	trap - EXIT
	# A Chrome that still runs would hold the network of the demo.
	left=$(docker ps --all --quiet --filter "label=$PARTITION_PICTURES_LABEL")
	[[ -z "$left" ]] || docker rm --force $left >/dev/null 2>&1 || true
	if ! PARTITION_DEMO_IMAGE=${PARTITION_DEMO_IMAGE:-$built} bash "$repo/scripts/demo.sh" down --volumes --timeout 5 >&2; then
		echo "screenshots: could not remove the project $project" >&2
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

out=${PARTITION_SCREENSHOTS_DIR:-$repo/docs/images}
against= kept=
if [[ -n "$check" ]]; then
	against=$out
	kept=${TMPDIR:-/tmp}/partition-pictures-$project
fi
if ! (cd "$repo" && PARTITION_PICTURES_CHROME=$chrome PARTITION_PICTURES_ADDRESS=$address PARTITION_PICTURES_USER=$user \
	PARTITION_PICTURES_PASSWORD=$password PARTITION_PICTURES_DIR=$pictures PARTITION_PICTURES_PAGES="$*" \
	PARTITION_PICTURES_CLOCK=$PARTITION_DEMO_CLOCK PARTITION_PICTURES_AGAINST=$against PARTITION_PICTURES_KEEP=$kept \
	go test -count=1 -timeout 30m -run '^TestTakeScreenshots$' ./deploy) >&2; then
	[[ -z "$check" ]] || echo "screenshots: the check failed; a picture named above is renewed with scripts/screenshots.sh <page>" >&2
	exit 1
fi

if [[ -n "$check" ]]; then
	echo "screenshots: the pictures in $out match the pages" >&2
	exit 0
fi
mkdir -p "$out"
cp "$pictures"/*.png "$out"/
echo "screenshots: the pictures are in $out" >&2
