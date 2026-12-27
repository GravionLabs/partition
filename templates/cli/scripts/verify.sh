#!/usr/bin/env bash
# The gate of this repository (.agents/config.json): format, vet and the tests.
# It needs Go and nothing else.
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted=$(gofmt -l .)
if [[ -n "$unformatted" ]]; then
	echo "gofmt: these files are not formatted:" >&2
	echo "$unformatted" >&2
	exit 1
fi
go vet ./...
go test ./...
