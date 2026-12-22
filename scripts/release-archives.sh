#!/usr/bin/env bash
# Builds the release archives: partition-<version>-<os>-<arch>.tar.gz with the binary, LICENSE and README.md,
# and a SHA-256 file for each.
# Usage: release-archives.sh <version> <directory>
# The web app must be built before. PARTITION_RELEASE_WITHOUT_APP=1 allows archives without it, for tests.
# PARTITION_RELEASE_PLATFORMS ("os/arch ...") builds other platforms than the four of a release.
set -euo pipefail

if [[ $# -ne 2 || -z "$1" || -z "$2" ]]; then
	echo "usage: release-archives.sh <version> <directory>" >&2
	exit 2
fi
version=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."

if command -v sha256sum >/dev/null; then
	sha256=(sha256sum)
else
	sha256=(shasum -a 256)
fi

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

# The binary embeds the web app as it was built (web/, npm run build). A release
# without it would only say that the app is missing.
if [[ ! -f internal/web/static/app/index.html && -z "${PARTITION_RELEASE_WITHOUT_APP:-}" ]]; then
	echo "release-archives: the web app is not built; run npm ci and npm run build in web/ first" >&2
	exit 1
fi

for platform in ${PARTITION_RELEASE_PLATFORMS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64}; do
	os=${platform%/*}
	arch=${platform#*/}
	archive=partition-$version-$os-$arch.tar.gz
	dir=$stage/$os-$arch
	mkdir "$dir"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-X main.version=$version" -o "$dir/partition" ./cmd/partition
	cp LICENSE README.md "$dir/"
	# Without the variable tar on macOS adds a ._ file for each file.
	COPYFILE_DISABLE=1 tar -czf "$out/$archive" -C "$dir" partition LICENSE README.md
	(cd "$out" && "${sha256[@]}" "$archive" >"$archive.sha256")
	echo "$out/$archive"
done
