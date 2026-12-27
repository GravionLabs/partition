#!/usr/bin/env bash
# Prints the commit a push to release/next is compared with (docs/gate.md, "The pushes to release/next"): the newest
# ancestor of HEAD whose run of ci.yml for a push to release/next ended green. It prints nothing when there is none
# or the runs cannot be read: everything then runs. It needs a full clone, GITHUB_REPOSITORY and gh with a token
# that may read Actions.
set -euo pipefail

runs="repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?branch=release/next&event=push&status=success&per_page=100"
if ! green=$(gh api "$runs" --jq '.workflow_runs[].head_sha'); then
	echo "last-green: the runs of ci.yml cannot be read" >&2
	exit 0
fi
# HEAD itself is left out: a run that is run again would compare it with itself. awk reads to the end, so that git
# is not stopped by a closed pipe.
git rev-list --topo-order --skip=1 HEAD |
	awk 'NR == FNR { green[$0] = 1; next } ($0 in green) && !found { print; found = 1 }' <(printf '%s\n' "$green") -
