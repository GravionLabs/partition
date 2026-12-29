#!/usr/bin/env bash
# The gate of this repository (.agents/config.json): the web app, the site, format, vet, the
# linter, tests with the race detector, which needs cgo and a C compiler. With everything
# selected it also runs govulncheck (tools/go.mod), which needs the network for its
# vulnerability database.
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
#        verify.sh --changed --pull [<base>]
#                                       the selection of a pull request into
#                                       release/next: the packages that build images
#                                       and start containers are left to the run after
#                                       the merge, unless the change is about them
#        verify.sh --changed --light [<base>]
#                                       the light check of a pull request that goes by
#                                       the merge train: what --pull selects, without a
#                                       database, containers and the race detector; what it leaves
#                                       out is left to the train, and it says what. In
#                                       doubt everything runs, as without --light
#        verify.sh --part <part> [...]  one part of any of these: dispatcher
#                                       (internal/dispatcher), flow (internal/flow),
#                                       cmd (cmd/partition), containers (deploy and
#                                       scripts) or rest (every other package, the web
#                                       app, the site, format, vet, lint and
#                                       govulncheck). The parts
#                                       together run what the gate without one runs;
#                                       CI runs each on a runner of its own.
#        verify.sh --parts <file> --changed [--pull | --light] [<base>]
#                                       runs nothing: writes the selection to <file> and
#                                       prints the parts that have something to run
#        verify.sh [--part <part>] --plan <file>
#                                       what the selection in <file> names, so that the
#                                       parts of one run in CI share one selection
#        verify.sh --vulnerabilities    govulncheck alone: what CI runs for a release
#                                       whose tree was tested before
# One run at a time on a machine: after the selection, and before the first
# install, lint, build or test, a run waits for the turn of the gate (scripts/turn),
# says for whom and then goes on by itself. PARTITION_GATE_TURN_FILE names another
# file of the turn, for tests.
# The selection is scripts/select with the rules of scripts/changed-paths.json.
# PARTITION_GATE_SELECTOR is a folder that holds other ones in place of scripts/:
# CI passes those of the base commit.
set -euo pipefail

parts=(dispatcher flow cmd containers rest)
usage() {
	echo "usage: verify.sh [--part $(IFS='|' && echo "${parts[*]}")] [--changed [--local | --pull | --light] [<base>] | --plan <file>]" >&2
	echo "       verify.sh --parts <file> --changed [--pull | --light] [<base>]" >&2
	echo "       verify.sh --vulnerabilities" >&2
	exit 2
}
changed=0 base='' narrower=() part='' parts_to='' plan_from='' vulnerabilities=0
# For those who wait for the turn of this run.
arguments=$*
if [[ "${1:-}" == --vulnerabilities ]]; then
	[[ $# -eq 1 ]] || usage
	vulnerabilities=1
	shift
elif [[ "${1:-}" == --part ]]; then
	# A name that is not known would run nothing and pass.
	for known in "${parts[@]}"; do
		if [[ "${2:-}" == "$known" ]]; then part=$known; fi
	done
	[[ -n "$part" ]] || usage
	shift 2
elif [[ "${1:-}" == --parts ]]; then
	[[ -n "${2:-}" && "${3:-}" == --changed && "${4:-}" != --local ]] || usage
	parts_to=$2
	[[ "$parts_to" == /* ]] || parts_to=$PWD/$parts_to
	shift 2
fi
if [[ "${1:-}" == --plan ]]; then
	[[ $# -eq 2 && -n "$2" ]] || usage
	plan_from=$2
	[[ "$plan_from" == /* ]] || plan_from=$PWD/$plan_from
	changed=1
elif [[ $# -gt 0 ]]; then
	[[ "$1" == --changed ]] || usage
	shift
	if [[ "${1:-}" == --local || "${1:-}" == --pull || "${1:-}" == --light ]]; then
		narrower=("$1")
		shift
	fi
	[[ $# -le 1 && "${1:-}" != --* ]] || usage
	changed=1 base=${1:-}
fi
cd "$(dirname "$0")/.."

everything() {
	all=1 light=0 web=all site=1 packages=(./...) only=()
}
everything
if ((changed)); then
	if [[ -n "$plan_from" ]]; then
		plan=$(<"$plan_from")
	else
		selector=${PARTITION_GATE_SELECTOR:-scripts}
		plan=$(go run "$selector/select/main.go" --rules "$selector/changed-paths.json" --base "$base" ${narrower[@]+"${narrower[@]}"}) || plan=''
	fi
	# Anything but a clear "all=0", and a line that is not known, mean everything.
	if [[ $'\n'"$plan"$'\n' == *$'\nall=0\n'* ]]; then
		all=0 web=none packages=() only=() unknown=''
		while IFS= read -r line; do
			value=${line#*=}
			case $line in
			all=0) ;;
			light=1) light=1 ;;
			web=all | web=build | web=none) web=$value ;;
			site=0 | site=1) site=$value ;;
			package=?*) packages+=("$value") ;;
			only=?*=?*) only+=("$value") ;;
			*) unknown=$line ;;
			esac
		done <<<"$plan"
		if [[ -n "$unknown" ]]; then
			echo "verify: the selection says \"$unknown\", which is not known" >&2
			everything
		fi
	fi
	if ((all)); then
		plan=all=1
		echo "verify: everything runs" >&2
	fi
fi
if ((all)); then
	export PARTITION_TEST_FULL=1
fi

# The part of a package, named by its import path or by ./<folder>. A package
# no line names, such as a new one, is in rest: every package has exactly one.
part_of() {
	local folder=${1#./}
	case ${folder#*/partition/} in
	internal/dispatcher) echo dispatcher ;;
	internal/flow) echo flow ;;
	cmd/partition) echo cmd ;;
	deploy | scripts) echo containers ;;
	*) echo rest ;;
	esac
}
in_part() {
	[[ -z "$part" || "$(part_of "$1")" == "$part" ]]
}

# What the selection tests, by import path; a package it does not find ends the gate here.
names=''
if [[ -n "$part$parts_to" && $all -eq 0 && ${#packages[@]} -gt 0 ]]; then
	names=$(go list "${packages[@]}")
fi
# has_work says whether a part has something to run. rest always has: format, vet and the linter.
has_work() {
	local package entry
	if ((all)) || [[ "$1" == rest ]]; then return 0; fi
	while IFS= read -r package; do
		if [[ -n "$package" && "$(part_of "$package")" == "$1" ]]; then return 0; fi
	done <<<"$names"
	for entry in ${only[@]+"${only[@]}"}; do
		if [[ "$(part_of "${entry%%=*}")" == "$1" ]]; then return 0; fi
	done
	return 1
}

if [[ -n "$parts_to" ]]; then
	printf '%s\n' "$plan" >"$parts_to"
	reached=()
	for name in "${parts[@]}"; do
		if has_work "$name"; then reached+=("$name"); fi
	done
	echo "${reached[*]}"
	exit 0
fi

# Of the tests of which only some run, those of the part stay.
if [[ -n "$part" ]]; then
	entries=(${only[@]+"${only[@]}"})
	only=()
	for entry in ${entries[@]+"${entries[@]}"}; do
		if in_part "${entry%%=*}"; then only+=("$entry"); fi
	done
fi

# The site, the lint and tests of the web app, format, vet and the Go linter belong
# to rest. The other parts build the app for their tests, and end here when they have none.
if [[ -n "$part" && "$part" != rest ]]; then
	site=0
	[[ "$web" != all ]] || web=build
	# Its tests that use the app need the database too.
	((!light)) || web=none
	if ! has_work "$part"; then
		echo "verify: the part $part has nothing to run for this change"
		exit 0
	fi
fi

# The turn is a lock on a file this script keeps open until it ends, and so does
# what it starts. It is not that of the heavy tests of deploy, which this run may
# start.
turn=${PARTITION_GATE_TURN_FILE:-/tmp/partition-gate.lock}
# For every user of the machine. Another one may make it at the same moment.
[[ -e "$turn" ]] || (umask 000 && : >>"$turn") 2>/dev/null || true
exec 8<"$turn"
go run ./scripts/turn -gate "$turn" "verify.sh${arguments:+ $arguments}, process $$ in $PWD" <&8

# A known vulnerability the code reaches stops a release. -show verbose also prints
# those the code does not reach; they do not fail it. It ends with 3 for a reached one.
check_vulnerabilities() {
	local status=0 report
	report=$(go tool -modfile=tools/go.mod govulncheck -show verbose ./... 2>&1) || status=$?
	printf '%s\n' "$report"
	if ((status == 3)); then
		echo "verify: govulncheck: the code reaches a known vulnerability (above)" >&2
		exit 1
	elif ((status != 0)); then
		case $report in
		*'fetching vulnerabilities'* | *'creating client'*)
			echo "verify: govulncheck could not load its vulnerability database, so the module is not checked" >&2
			;;
		*) echo "verify: govulncheck failed with status $status, so the module is not checked" >&2 ;;
		esac
		exit 1
	fi
}
if ((vulnerabilities)); then
	check_vulnerabilities
	exit 0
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

if [[ -z "$part" || "$part" == rest ]]; then
	# The files of the repository only: npm packages may hold Go files.
	unformatted=$(git ls-files -z --cached --others --exclude-standard '*.go' | xargs -0 gofmt -l)
	if [[ -n "$unformatted" ]]; then
		echo "gofmt: these files are not formatted:" >&2
		echo "$unformatted" >&2
		exit 1
	fi
	go vet ./...
	# Nothing else in the light check links the binaries.
	((!light)) || go build ./...
	# What vet does not report, with a baseline that only shrinks (docs/gate.md).
	go run ./scripts/lint
	# Only with everything selected, as a vulnerability can appear without any change.
	((!all)) || check_vulnerabilities
fi

listed=''
if [[ ${#packages[@]} -gt 0 ]]; then
	listed=$(go list "${packages[@]}")
fi
beside=() alone=()
while IFS= read -r package; do
	[[ -z "$package" ]] || in_part "$package" || continue
	case $package in
	'') ;;
	*/partition/deploy | */partition/scripts) alone+=("$package") ;;
	*) beside+=("$package") ;;
	esac
done <<<"$listed"
if [[ ${#beside[@]} -eq 0 && ${#alone[@]} -eq 0 && ${#only[@]} -eq 0 ]]; then
	echo "verify: no Go test runs for this change"
	exit 0
fi

unset PARTITION_TEST_DATABASE_URL
race=(-race)
if ((light)); then
	race=()
	echo "verify: the light check starts no database and no containers: tests that need one are skipped and left to the merge train"
	echo "verify: the light check runs the Go tests without the race detector, which the merge train uses"
elif docker info >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
	# A run that was killed did not remove its containers (docs/gate.md).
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
# (docs/gate.md), and the wait counts against its time limit.
failed=0
if [[ ${#beside[@]} -gt 0 ]]; then
	go test ${race[@]+"${race[@]}"} -timeout 30m "${beside[@]}" || failed=1
fi
# The packages of which only some tests run, one after the other, so that those
# with containers are alone here too.
for entry in ${only[@]+"${only[@]}"}; do
	package=${entry%%=*} limit=30m
	[[ "$package" != ./deploy ]] || limit=60m
	go test ${race[@]+"${race[@]}"} -timeout "$limit" -run "${entry#*=}" "$package" || failed=1
done
if [[ ${#alone[@]} -gt 0 ]]; then
	go test ${race[@]+"${race[@]}"} -timeout 60m -p 1 "${alone[@]}" || failed=1
fi
exit "$failed"
