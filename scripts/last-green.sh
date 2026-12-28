#!/usr/bin/env bash
# Prints the commit a push to release/next is compared with (docs/gate.md, "The pushes to release/next"): the newest
# ancestor of HEAD whose run of ci.yml for a push to release/next ended green with a green check verify. A commit
# inside a merge train has a green run without that check, as nothing tested it. It prints nothing when there is none
# or the runs cannot be read: everything then runs. It needs a full clone, GITHUB_REPOSITORY and gh with a token
# that may read Actions.
set -euo pipefail

runs="repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?branch=release/next&event=push&status=success&per_page=100"
if ! green=$(gh api "$runs" --jq '.workflow_runs[] | "\(.head_sha) \(.id)"'); then
	echo "last-green: the runs of ci.yml cannot be read" >&2
	exit 0
fi
# HEAD itself is left out: a run that is run again would compare it with itself. awk reads to the end, so that git
# is not stopped by a closed pipe.
ancestors=$(git rev-list --topo-order --skip=1 HEAD |
	awk 'NR == FNR { if ($1) run[$1] = $2; next } $0 in run { print $0, run[$0] }' <(printf '%s\n' "$green") -)
while read -r commit run; do
	[[ -n "$commit" ]] || continue
	if ! verify=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/jobs?per_page=100" \
		--jq '.jobs[] | select(.name == "verify") | .conclusion'); then
		echo "last-green: the jobs of the run $run cannot be read" >&2
		exit 0
	fi
	if [[ "$verify" == success ]]; then
		echo "$commit"
		exit 0
	fi
done <<<"$ancestors"
