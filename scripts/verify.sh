#!/usr/bin/env bash
# The gate of this repository (.agents/config.json): format, vet, tests.
# With Docker the tests get a throwaway Postgres (deploy/compose.test.yaml).
set -euo pipefail
cd "$(dirname "$0")/.."

unformatted=$(gofmt -l .)
if [[ -n "$unformatted" ]]; then
	echo "gofmt: these files are not formatted:" >&2
	echo "$unformatted" >&2
	exit 1
fi
go vet ./...

unset PARTITION_TEST_DATABASE_URL
if docker info >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
	compose=(docker compose --project-name "partition-test-$$" --file deploy/compose.test.yaml)
	trap '"${compose[@]}" down --volumes >/dev/null 2>&1 || echo "verify: could not remove the test database" >&2' EXIT
	"${compose[@]}" up --detach --wait
	address=$("${compose[@]}" port postgres 5432)
	export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$address/partition_test?sslmode=disable"
else
	echo "verify: Docker is not available; tests that need Postgres are skipped"
fi

go test ./...
