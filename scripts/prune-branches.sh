#!/usr/bin/env bash
# Deletes the branches whose pull request is merged and that are still at the merged commit: the local ones, or
# with --remote those on GitHub. Everything else stays: main, release/next, the head or base of an open pull
# request, a branch that moved on or has no merged pull request, and a local one a worktree has checked out.
# Usage: prune-branches.sh [--remote] [--dry-run]
# It needs gh with a login or GH_TOKEN. Each line names the commit: git branch <name> <commit> brings it back.
set -euo pipefail

remote=''
dry=''
for arg in "$@"; do
	case $arg in
	--remote) remote=1 ;;
	--dry-run) dry=1 ;;
	*)
		echo "usage: prune-branches.sh [--remote] [--dry-run]" >&2
		exit 2
		;;
	esac
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The branches are read before the pull requests: one that gets a pull request in between is seen as open.
if [[ -n $remote ]]; then
	git ls-remote --heads origin | sed 's#refs/heads/##' >"$work/branches"
else
	git fetch --prune --quiet origin
	git for-each-ref --format='%(if)%(worktreepath)%(then)%(else)%(objectname)%09%(refname:short)%(end)' refs/heads |
		sed '/^$/d' >"$work/branches"
fi

# A merged pull request beyond the limit only leaves its branch; the open ones have to be complete.
{
	printf '%s\n' main release/next
	gh pr list --state open --limit 1000 --json headRefName,baseRefName --jq '.[] | .headRefName, .baseRefName'
} >"$work/keep"
gh pr list --state merged --limit 1000 --json headRefName,headRefOid,isCrossRepository \
	--jq '.[] | select(.isCrossRepository | not) | "\(.headRefOid)\t\(.headRefName)"' >"$work/merged"

awk -F'\t' '
	FILENAME == ARGV[1] { keep[$0]; next }
	FILENAME == ARGV[2] { merged[$0]; next }
	($0 in merged) && !($2 in keep)
' "$work/keep" "$work/merged" "$work/branches" >"$work/delete"

failed=0
while IFS=$'\t' read -r commit name; do
	if [[ -n $dry ]]; then
		echo "would delete $name $commit"
	elif [[ -n $remote ]]; then
		# The lease refuses a branch that moved since it was read.
		if git push --quiet "--force-with-lease=refs/heads/$name:$commit" origin ":refs/heads/$name" </dev/null; then
			echo "deleted $name $commit"
		else
			# Someone else may have deleted it since it was read. Only ls-remote's 2 says that it is gone.
			found=0
			git ls-remote --exit-code --quiet origin "refs/heads/$name" >/dev/null </dev/null || found=$?
			if [[ $found -eq 2 ]]; then
				echo "already gone $name $commit"
			else
				failed=1
			fi
		fi
	elif git branch --quiet -D -- "$name"; then
		echo "deleted $name $commit"
	else
		failed=1
	fi
done <"$work/delete"
echo "$(wc -l <"$work/delete" | tr -d ' ') merged branches found"
exit "$failed"
