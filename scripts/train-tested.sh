#!/usr/bin/env bash
# Says whether a green merge train spares HEAD, a push to release/next, its gate (docs/gate.md, "The merges of a green
# train"). It prints one line, or nothing when the gate has to run:
#   tested <run>    the tree of HEAD is the one this run of ci.yml tested for a push to partition/train/**
#   step <run>      the tree of HEAD is that of a commit between the base and the tested commit of this run
# The trees are the proof, read from GitHub by the run and its commit: the branch of the train may be deleted. What
# cannot be read spares nothing. It needs a full clone, GITHUB_REPOSITORY and gh with a token that may read Actions
# and contents.
set -euo pipefail

# How many commits of a train are read before its base has to come.
most=100
id='^[0-9a-f]{40}$'

# The runs are filtered here and not by GitHub: its index of the status may lag behind the end of a run.
runs="repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?event=push&per_page=100"
if ! green=$(gh api "$runs" --jq '.workflow_runs[]
	| select(.conclusion == "success" and .event == "push" and (.head_branch | startswith("partition/train/")))
	| "\(.head_sha) \(.head_commit.tree_id) \(.html_url)"'); then
	echo "train-tested: the runs of ci.yml cannot be read" >&2
	exit 0
fi
tree=$(git rev-parse 'HEAD^{tree}')
while read -r _ tested run; do
	if [[ "$tested" == "$tree" ]]; then
		echo "tested $run"
		exit 0
	fi
done <<<"$green"

landed=$(git log --format=%T HEAD)
while read -r commit tested run; do
	# A train whose tested tree is in the history is over: HEAD is none of its steps.
	if [[ ! "$commit" =~ $id || ! "$tested" =~ $id ]] || grep -qxF "$tested" <<<"$landed"; then
		continue
	fi
	found=false
	for ((n = 0; n < most; n++)); do
		# The first parents lead back to the commit of the base the train was built on, which is no step.
		if git merge-base --is-ancestor "$commit" HEAD 2>/dev/null; then
			if [[ "$found" == true ]]; then
				echo "step $run"
				exit 0
			fi
			break
		fi
		if ! read -r at commit < <(gh api "repos/$GITHUB_REPOSITORY/git/commits/$commit" --jq '"\(.tree.sha) \(.parents[0].sha)"') ||
			[[ ! "$at" =~ $id || ! "$commit" =~ $id ]]; then
			echo "train-tested: a commit of the train of $run cannot be read" >&2
			break
		fi
		[[ "$at" != "$tree" ]] || found=true
	done
done <<<"$green"
