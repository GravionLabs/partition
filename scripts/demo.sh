#!/usr/bin/env bash
# The demo of partition on the own machine (docs/running.md, "A demo"), never
# for operation.
# Usage: demo.sh                      build the image, start the demo and print
#                                     its address and login
#        demo.sh <compose command>    on the demo, such as stop or down --volumes
# Starting needs Docker with Compose, Go and Node.js with npm.
# PARTITION_DEMO_PORT is the port (8449), PARTITION_DEMO_PROJECT the Compose
# project (partition-demo), PARTITION_DEMO_IMAGE an image to run instead of
# building one, PARTITION_DEMO_BUILD_TAG the name of the image that is built
# (partition-demo:local).
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
port=${PARTITION_DEMO_PORT:-8449}
export PARTITION_DEMO_PORT=$port
# The project is named here and no env file is read, so that neither
# COMPOSE_PROJECT_NAME nor the deploy/.env of an instance can lead elsewhere.
compose=(docker compose --project-name "${PARTITION_DEMO_PROJECT:-partition-demo}"
	--env-file /dev/null --file "$repo/deploy/compose.demo.yaml")

if [[ $# -gt 0 && "$1" != up ]]; then
	exec "${compose[@]}" "$@"
fi
if [[ $# -gt 1 ]]; then
	echo "usage: demo.sh [up | <compose command>]" >&2
	exit 2
fi

if ! docker compose version >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
	echo "demo: Docker with Compose is not available" >&2
	exit 1
fi

if [[ -z "${PARTITION_DEMO_IMAGE:-}" ]]; then
	for tool in go npm; do
		if ! command -v "$tool" >/dev/null; then
			echo "demo: $tool is needed to build the image" >&2
			exit 1
		fi
	done
	echo "demo: building the web app and the image; the first time takes some minutes" >&2
	(cd "$repo/web" && npm ci --no-audit --no-fund && npm run build) >&2
	archives=$(mktemp -d)
	trap 'rm -rf "$archives"' EXIT
	arch=$(docker version --format '{{.Server.Arch}}')
	tag=${PARTITION_DEMO_BUILD_TAG:-partition-demo:local}
	PARTITION_RELEASE_PLATFORMS=linux/$arch bash "$repo/scripts/release-archives.sh" demo "$archives" >&2
	bash "$repo/scripts/build-image.sh" demo "$archives" "$tag" >&2
	export PARTITION_DEMO_IMAGE=$tag
fi

# What is finished in the demo lies within today.
export PARTITION_DEMO_SINCE_MIDNIGHT=$((10#$(date +%H) * 60 + 10#$(date +%M)))m

"${compose[@]}" up --detach --wait --wait-timeout 600

password=$("${compose[@]}" run --rm -T --no-deps --entrypoint cat prepare /demo/secrets/login)
cat <<END

The demo of partition runs. Its data is invented; it is not for operation.

  Address:  https://localhost:$port
  User:     demo
  Password: $password

The certificate is made by the demo itself, so the browser warns once.
Stop it with:    scripts/demo.sh stop
Remove it with:  scripts/demo.sh down --volumes
END
