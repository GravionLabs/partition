#!/usr/bin/env bash
# The gate of this repository (.agents/config.json): the web app, the site, format, vet, tests
# with the race detector, which needs cgo and a C compiler.
# With Docker the tests get a throwaway Postgres (deploy/compose.test.yaml).
# Usage: verify.sh                      everything, with PARTITION_TEST_FULL=1
#        verify.sh --changed [<base>]   what the difference to <base> reaches,
#                                       uncommitted files included; <base> is by
#                                       default the merge base with origin/release/next
#        verify.sh --changed --local [<base>]
#                                       the narrower selection of a session: what a
#                                       change only reaches through the embedded app
#                                       or a started binary is left to the checks of
#                                       the pull request; CI does not use it
# The selection is scripts/select with the rules of scripts/changed-paths.json.
# PARTITION_GATE_SELECTOR is a folder that holds other ones in place of scripts/:
# CI passes those of the base commit.
set -euo pipefail

usage() {
	echo "usage: verify.sh [--changed [--local] [<base>]]" >&2
	exit 2
}
changed=0 base='' local_only=()
if [[ $# -gt 0 ]]; then
	[[ "$1" == --changed ]] || usage
	shift
	if [[ "${1:-}" == --local ]]; then
		local_only=(--local)
		shift
	fi
	[[ $# -le 1 && "${1:-}" != --* ]] || usage
	changed=1 base=${1:-}
fi
cd "$(dirname "$0")/.."

all=1 web=all site=1 packages=(./...) only=()
if ((changed)); then
	selector=${PARTITION_GATE_SELECTOR:-scripts}
	# Anything but a clear "all=0" means everything.
	if plan=$(go run "$selector/select/main.go" --rules "$selector/changed-paths.json" --base "$base" ${local_only[@]+"${local_only[@]}"}) &&
		[[ $'\n'"$plan"$'\n' == *$'\nall=0\n'* ]]; then
		all=0 web=none packages=() only=()
		while IFS='=' read -r key value; do
			case $key in
			web) web=$value ;;
			site) site=$value ;;
			package) packages+=("$value") ;;
			only) only+=("$value") ;;
			esac
		done <<<"$plan"
	else
		echo "verify: everything runs"
	fi
fi
if ((all)); then
	export PARTITION_TEST_FULL=1
fi

# The web app first: the Go tests then run with the app embedded.
if [[ "$web" != none ]]; then
	if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
		if [[ "$web" == build ]]; then
			(cd web && npm ci && npm run build)
		else
			(cd web && npm ci && npm run lint && npm test && npm run build)
		fi
	else
		echo "verify: Node.js is not available; the web app in web/ is not built, linted or tested"
	fi
fi

# The public site: its tests, and the build, which fails on a dead link or a missing
# picture. A plan without a word on the site leaves it in.
if [[ "$site" != 0 ]]; then
	if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
		(cd site && npm ci && npm test && npm run build)
	else
		echo "verify: Node.js is not available; the site in site/ is not built or tested"
	fi
fi

# The files of the repository only: npm packages may hold Go files.
unformatted=$(git ls-files -z --cached --others --exclude-standard '*.go' | xargs -0 gofmt -l)
if [[ -n "$unformatted" ]]; then
	echo "gofmt: these files are not formatted:" >&2
	echo "$unformatted" >&2
	exit 1
fi
go vet ./...

if [[ ${#packages[@]} -eq 0 && ${#only[@]} -eq 0 ]]; then
	echo "verify: no Go test runs for this change"
	exit 0
fi

unset PARTITION_TEST_DATABASE_URL
if docker info >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
	# A run that was killed did not remove its containers (docs/running.md).
	go run ./scripts/leftovers || echo "verify: could not remove what stopped test runs left behind" >&2
	compose=(docker compose --project-name "partition-test-$$" --file deploy/compose.test.yaml)
	trap '"${compose[@]}" down --volumes >/dev/null 2>&1 || echo "verify: could not remove the test database" >&2' EXIT
	"${compose[@]}" up --detach --wait
	address=$("${compose[@]}" port postgres 5432)
	export PARTITION_TEST_DATABASE_URL="postgres://partition:partition@$address/partition_test?sslmode=disable"
else
	echo "verify: Docker is not available; tests that need Postgres are skipped"
fi

# The tests of deploy start a demo, and the race detector slows them and the
# random runs past the 10 minutes go test allows a package by default, on the
# runner of CI above all.
#
# deploy and scripts start and stop containers. They come last, one package after
# the other: on Linux each container changes the networks of the machine, upon
# which Chrome gives up every request that is open (ERR_NETWORK_CHANGED), and the
# browser tests of other packages, or of deploy itself, would fail by it. A test of
# scripts/select finds the packages that use containers; name a new one below.
#
# The heavy tests of deploy take turns with those of other runs on the machine
# (docs/running.md), and the wait counts against its time limit.
listed=''
if [[ ${#packages[@]} -gt 0 ]]; then
	listed=$(go list "${packages[@]}")
fi
beside=() alone=()
while IFS= read -r package; do
	case $package in
	'') ;;
	*/partition/deploy | */partition/scripts) alone+=("$package") ;;
	*) beside+=("$package") ;;
	esac
done <<<"$listed"
failed=0
if [[ ${#beside[@]} -gt 0 ]]; then
	go test -race -timeout 30m "${beside[@]}" || failed=1
fi
# The packages of which only some tests run, one after the other, so that those
# with containers are alone here too.
for entry in ${only[@]+"${only[@]}"}; do
	package=${entry%%=*} limit=30m
	[[ "$package" != ./deploy ]] || limit=60m
	go test -race -timeout "$limit" -run "${entry#*=}" "$package" || failed=1
done
if [[ ${#alone[@]} -gt 0 ]]; then
	go test -race -timeout 60m -p 1 "${alone[@]}" || failed=1
fi
exit "$failed"
