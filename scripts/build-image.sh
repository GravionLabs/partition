#!/usr/bin/env bash
# Builds the image of the dispatcher (Dockerfile) for the platform of the Docker
# daemon from the binary of a release archive.
# Usage: build-image.sh <version> <directory> [<image>]
# <directory> holds partition-<version>-linux-<arch>.tar.gz and its SHA-256 file,
# as release-archives.sh writes them or a release has them. <image> is
# partition:<version> by default.
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 || -z "$1" || -z "$2" ]]; then
	echo "usage: build-image.sh <version> <directory> [<image>]" >&2
	exit 2
fi
version=$1
image=${3:-partition:$version}
dir=$(cd "$2" && pwd)
repo=$(cd "$(dirname "$0")/.." && pwd)

if command -v sha256sum >/dev/null; then
	sha256=(sha256sum)
else
	sha256=(shasum -a 256)
fi

arch=$(docker version --format '{{.Server.Arch}}')
archive=partition-$version-linux-$arch.tar.gz
for file in "$archive" "$archive.sha256"; do
	if [[ ! -f "$dir/$file" ]]; then
		echo "build-image: $dir/$file is missing" >&2
		exit 1
	fi
done
(cd "$dir" && "${sha256[@]}" -c "$archive.sha256" >/dev/null)

# The build context holds the binary alone, in the folder of its platform.
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT
mkdir "$context/$arch"
tar -xzf "$dir/$archive" -C "$context/$arch" partition
docker build --platform "linux/$arch" --tag "$image" --file "$repo/Dockerfile" "$context"
echo "$image"
