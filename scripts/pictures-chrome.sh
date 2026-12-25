#!/usr/bin/env bash
# The Chrome of the pictures (scripts/screenshots.sh): that of a pinned image, so
# that the same pages give the same pixels, with the same fonts, on every
# machine. It runs as linux/amd64, as on CI, and is driven like a local Chrome,
# over the file descriptors 3 and 4. screenshots.sh sets
# PARTITION_PICTURES_NETWORK, the network of the demo, PARTITION_PICTURES_PORT,
# the port the demo is known by, and PARTITION_PICTURES_LABEL, to find the
# container again.
# Usage: pictures-chrome.sh <flags of Chrome>...
#        pictures-chrome.sh --available   succeeds when the image can run here
set -euo pipefail

# mcr.microsoft.com/playwright:v1.66.0-noble, its image for linux/amd64.
image=mcr.microsoft.com/playwright@sha256:53d5d5e3cd8179ce4918b00797931f5bc2c4ea4963349bef423e6d43628308e9

if [[ "${1:-}" == --available ]]; then
	exec docker run --rm --platform linux/amd64 --network none "$image" true
fi

exec docker run --rm --interactive --init --platform linux/amd64 \
	--network "${PARTITION_PICTURES_NETWORK:?}" --label "${PARTITION_PICTURES_LABEL:?}" \
	"$image" bash -c 'exec /ms-playwright/chromium-*/chrome-linux64/chrome "$@" 3<&0 4>&1 1>&2' chrome \
	--host-resolver-rules="MAP localhost:${PARTITION_PICTURES_PORT:?} proxy:8443" "$@" <&3 >&4
