#!/bin/sh
# Builds "Partition Worker.app", the launcher with which a LaunchAgent runs the
# worker on macOS (docs/services.md). It needs the Xcode Command Line Tools
# alone. It writes into the named folder only: it installs and enables nothing.
# Building again replaces the app, and macOS may then ask for the permission
# again.
# Usage: build-app.sh <directory>
set -eu

fail() {
	echo "build-app: $1" >&2
	exit 1
}

if [ $# -ne 1 ] || [ -z "$1" ]; then
	echo "usage: build-app.sh <directory>" >&2
	exit 2
fi
[ "$(uname -s)" = Darwin ] || fail "the app is for macOS only; this system is $(uname -s)"
# /usr/bin/clang is there also without the tools and only offers to install them.
clang=$(command -v clang) || clang=
if [ -z "$clang" ] || { [ "$clang" = /usr/bin/clang ] && ! xcode-select -p >/dev/null 2>&1; }; then
	fail "clang is missing; install the Xcode Command Line Tools with: xcode-select --install"
fi

source=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
mkdir -p -- "$1"
target=$(CDPATH='' cd -- "$1" && pwd)

# Built beside the target and moved there when it is complete: a failure leaves
# an earlier app as it was, and the file of a running launcher is not written to.
stage=$(mktemp -d "$target/.build-app.XXXXXX")
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
app="$stage/Partition Worker.app"
mkdir -p "$app/Contents/MacOS"
cp "$source/Info.plist" "$app/Contents/Info.plist"
"$clang" -Wall -Wextra -Werror -O2 -o "$app/Contents/MacOS/partition-worker" "$source/launcher.c"
codesign --force --sign - --identifier io.gravionlabs.partition-worker "$app"
codesign --verify --strict "$app"

rm -rf "$target/Partition Worker.app"
mv "$app" "$target/"
echo "$target/Partition Worker.app"
