#!/usr/bin/env bash
# The gate of this repository (.agents/config.json): the web app, format, vet, tests.
# With Docker the tests get a throwaway Postgres (deploy/compose.test.yaml).
set -euo pipefail
cd "$(dirname "$0")/.."

# The web app first: the Go tests then run with the app embedded.
if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
	(cd web && npm ci && npm run lint && npm test && npm run build)
else
	echo "verify: Node.js is not available; the web app in web/ is not built, linted or tested"
fi

# The files of the repository only: npm packages may hold Go files.
unformatted=$(git ls-files -z --cached --others --exclude-standard '*.go' | xargs -0 gofmt -l)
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
