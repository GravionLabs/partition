#!/usr/bin/env bash
# Checks and pushes the image of the dispatcher (Dockerfile) for linux/amd64 and
# linux/arm64, from the two Linux archives of a release (release.yml).
# Usage: publish-image.sh check <version> <directory>
#        publish-image.sh push <version> <directory> <image> [--latest]
# check builds the image of each platform, pushes nothing and runs `partition
# version` in each; a platform that is not the machine's needs emulation.
# push pushes <image>:<version> and only then, with --latest, moves <image>:latest
# to it. Both fail unless each image holds the binary of its archive.
set -euo pipefail

usage() {
	echo "usage: publish-image.sh check <version> <directory>" >&2
	echo "       publish-image.sh push <version> <directory> <image> [--latest]" >&2
	exit 2
}

mode=${1:-}
version=${2:-}
[[ -n "$version" && -n "${3:-}" ]] || usage
case $mode in
check) [[ $# -eq 3 ]] || usage ;;
push) [[ $# -eq 4 && -n "$4" || $# -eq 5 && -n "$4" && "$5" == --latest ]] || usage ;;
*) usage ;;
esac
dir=$(cd "$3" && pwd)
repo=$(cd "$(dirname "$0")/.." && pwd)
platforms=(amd64 arm64)
# BuildKit of the builder that makes one image of two platforms.
buildkit=moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c

if command -v sha256sum >/dev/null; then
	sha256=(sha256sum)
else
	sha256=(shasum -a 256)
fi

# The build context holds the two binaries alone.
work=$(mktemp -d)
container=
cleanup() {
	[[ -z "$container" ]] || docker rm --force "$container" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

for arch in "${platforms[@]}"; do
	archive=partition-$version-linux-$arch.tar.gz
	for file in "$archive" "$archive.sha256"; do
		if [[ ! -f "$dir/$file" ]]; then
			echo "publish-image: $dir/$file is missing" >&2
			exit 1
		fi
	done
	(cd "$dir" && "${sha256[@]}" -c "$archive.sha256" >/dev/null)
	mkdir -p "$work/context/$arch"
	tar -xzf "$dir/$archive" -C "$work/context/$arch" partition
done

# holds_archive <image> <arch>: the binary in the image is that of the archive.
holds_archive() {
	container=$(docker create --platform "linux/$2" "$1")
	docker cp "$container:/usr/local/bin/partition" "$work/from-image-$2"
	docker rm "$container" >/dev/null
	container=
	if ! cmp -s "$work/from-image-$2" "$work/context/$2/partition"; then
		echo "publish-image: the binary in $1 ($2) is not that of the archive" >&2
		exit 1
	fi
}

if [[ $mode == check ]]; then
	for arch in "${platforms[@]}"; do
		image=partition-check:$version-$arch
		docker build --platform "linux/$arch" --tag "$image" --file "$repo/Dockerfile" "$work/context"
		got=$(docker run --rm --network none --platform "linux/$arch" "$image" version)
		if [[ "$got" != "partition $version" ]]; then
			echo "publish-image: partition version in $image prints \"$got\", not \"partition $version\"" >&2
			exit 1
		fi
		holds_archive "$image" "$arch"
		echo "$image: $got"
	done
	exit 0
fi

image=$4
builder=partition-release
docker buildx inspect "$builder" >/dev/null 2>&1 ||
	docker buildx create --name "$builder" --driver docker-container --driver-opt "image=$buildkit" >/dev/null
# Without provenance the index lists the two platforms and nothing else.
docker buildx build --builder "$builder" --platform linux/amd64,linux/arm64 --provenance=false \
	--tag "$image:$version" --file "$repo/Dockerfile" --push "$work/context"
for arch in "${platforms[@]}"; do
	docker pull --quiet --platform "linux/$arch" "$image:$version" >/dev/null
	holds_archive "$image:$version" "$arch"
done
echo "pushed $image:$version"
if [[ "${5:-}" == --latest ]]; then
	docker buildx imagetools create --tag "$image:latest" "$image:$version"
	echo "pushed $image:latest"
fi
