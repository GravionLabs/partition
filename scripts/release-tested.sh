#!/usr/bin/env bash
# Says whether HEAD, a push to main, needs no gate because its release pull request tested the same tree as a whole
# (docs/gate.md, "The tree of a release"). It prints the address of the run that did, or nothing when the gate has to
# run. All of this has to hold:
#   - HEAD is the merge of one pull request into main
#   - its tree is that of the head of the pull request
#   - the newest run of ci.yml for that head as a pull request into main ran everything and its verify is green
# The job verify of ci.yml says the last one by two of its steps, named below. In doubt, also when GitHub does not
# answer, nothing is printed. It needs GITHUB_REPOSITORY and gh with a token that may read Actions and contents.
set -euo pipefail

# The first ran in every run for a pull request into main and is skipped in one for another base. The second ran only
# after a green gate of all parts whose tree was that of the head.
into='A pull request into main'
whole='Everything was tested for main'

api="repos/$GITHUB_REPOSITORY"
id='^[0-9a-f]{40}$'
unknown() {
	echo "release-tested: $1; the gate runs" >&2
	exit 0
}

commit=$(git rev-parse HEAD)
tree=$(git rev-parse 'HEAD^{tree}')
head=$(gh api "$api/commits/$commit/pulls?per_page=100" --jq ".[]
	| select(.base.ref == \"main\" and .merged_at != null and .merge_commit_sha == \"$commit\") | .head.sha") ||
	unknown "the pull requests of $commit cannot be read"
# More than one is no answer either.
[[ "$head" =~ $id ]] || unknown "$commit is not known as the merge of one pull request into main"

tested=$(gh api "$api/git/commits/$head" --jq .tree.sha) || unknown "the commit $head cannot be read"
[[ "$tested" == "$tree" ]] || unknown "the tree of $commit is not that of the head $head"

# By the start of the last attempt, so that an older run that was run again counts as the newer one.
runs=$(gh api "$api/actions/workflows/ci.yml/runs?head_sha=$head&event=pull_request&per_page=100" --jq "[.workflow_runs[]
	| select(.head_sha == \"$head\" and .event == \"pull_request\")] | sort_by(.run_started_at) | reverse[]
	| \"\(.id) \(.status) \(.html_url)\"") || unknown "the runs of ci.yml for $head cannot be read"
while read -r run status url; do
	[[ "$run" =~ ^[0-9]+$ && "$status" == completed && -n "$url" ]] || unknown "there is no ended run of ci.yml for $head"
	said=$(gh api "$api/actions/runs/$run/jobs?per_page=100" --jq "def step(\$name): [.steps[] | select(.name == \$name) | .conclusion][0] // \"none\";
		.jobs[] | select(.name == \"verify\" or .name == \"light\")
		| \"\(.name) \(.conclusion) \(step(\"$into\")) \(step(\"$whole\"))\"") || unknown "the jobs of $url cannot be read"
	case $said in
	'verify success success success')
		echo "$url"
		exit 0
		;;
	# For another base: it says nothing about this one.
	'verify '*' skipped skipped' | 'light '*' skipped skipped') ;;
	*) unknown "$url did not test everything for main" ;;
	esac
done <<<"$runs"
unknown "no run of ci.yml for $head was for a pull request into main"
