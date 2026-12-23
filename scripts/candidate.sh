#!/usr/bin/env bash
# The steps of .github/workflows/candidate.yml that decide and write (ADR 0008). It runs in a full clone at the head
# of the base, with origin/main and all tags, and never runs code of the commit.
#   candidate.sh check <commit>    refuses a commit that is not on the base; says whether it changes workflow files
#                                  against main, whether its candidate exists, and the range of its notes
#   candidate.sh merge <commit>    checks out what a release of the commit would be on main, for its version
#   candidate.sh files <version> <directory>              checks the files of a candidate
#   candidate.sh publish <commit> <version> <directory> <notes>    makes the pre-release candidate/<version>
#   candidate.sh prune             keeps the last 5 candidates; never touches a release
# check writes key=value lines to $GITHUB_OUTPUT (stdout when unset). check, publish and prune need gh and
# GITHUB_REPOSITORY; publish and prune a token that may write contents.
set -euo pipefail

keep=5

fail() {
	echo "::error::$*" >&2
	exit 1
}

# releases prints id, tag, draft, number of files and time of every candidate, one per line. The time is last:
# a draft has none.
releases() {
	gh api --paginate "repos/$GITHUB_REPOSITORY/releases?per_page=100" --jq '.[]
		| select(.prerelease and (.tag_name | startswith("candidate/")))
		| "\(.id) \(.tag_name) \(.draft) \(.assets | length) \(.published_at // "")"'
}

# workflows prints name and content id of the workflow files of a commit. The dispatcher compares the same
# (changesWorkflows in internal/github): both have to agree on where the candidate is.
workflows() {
	git ls-tree "$1" .github/workflows/ | awk -F'[ \t]' '{ print $4, $3 }' | LC_ALL=C sort
}

check() {
	local commit=$1 changes=false exists=false list last
	[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "The commit has to be a full commit id."
	git cat-file -e "$commit^{commit}" 2>/dev/null || fail "There is no commit $commit on the base."
	git merge-base --is-ancestor "$commit" HEAD || fail "$commit is not on the base."

	if [[ -n "$(LC_ALL=C comm -23 <(workflows "$commit") <(workflows origin/main))" ]]; then
		changes=true
	else
		list=$(releases)
		while read -r _ tag draft files _; do
			if [[ -n "$tag" && "$draft" == false && "$files" -gt 0 &&
				"$(git rev-parse --quiet --verify "refs/tags/$tag^{commit}" || true)" == "$commit" ]]; then
				exists=true
				echo "The candidate of $commit is there: $tag" >&2
			fi
		done <<<"$list"
	fi

	# The tag of the last release is on main and no ancestor of the base, so it is named.
	last=$(git tag --list 'v*' --sort=-version:refname | awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/ && !n++')
	{
		echo "workflows=$changes"
		echo "exists=$exists"
		echo "range=${last:+$last..}$commit"
	} >>"${GITHUB_OUTPUT:-/dev/stdout}"
}

# merge: on the base itself GitVersion does not see the last release, whose tag is on main, and counts from the first.
merge() {
	local merged
	merged=$(GIT_AUTHOR_NAME=candidate GIT_AUTHOR_EMAIL=candidate@localhost \
		GIT_COMMITTER_NAME=candidate GIT_COMMITTER_EMAIL=candidate@localhost \
		git commit-tree "$1^{tree}" -p origin/main -p "$1" -m "Merge the candidate")
	git checkout --quiet --detach "$merged"
}

files() {
	local version=$1 directory=$2 want got sha256=(sha256sum)
	# It becomes a tag: nothing but a candidate of the next release.
	[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+-rc[0-9]+$ ]] || fail "\"$version\" is no version of a candidate."
	want=$(for platform in darwin-amd64 darwin-arm64 linux-amd64 linux-arm64; do
		echo "partition-$version-$platform.tar.gz"
		echo "partition-$version-$platform.tar.gz.sha256"
	done)
	got=$(cd "$directory" && find . -mindepth 1 | sed 's|^\./||' | LC_ALL=C sort)
	[[ "$got" == "$want" ]] || fail "The build gave other files than the four archives: $(tr '\n' ' ' <<<"$got")"
	command -v sha256sum >/dev/null || sha256=(shasum -a 256)
	(cd "$directory" && "${sha256[@]}" -c ./*.sha256) || fail "An archive does not match its SHA-256 file."
}

publish() {
	local commit=$1 version=$2 directory=$3 notes=$4 tag=candidate/$2 there list
	files "$version" "$directory"
	there=$(git rev-parse --quiet --verify "refs/tags/$tag^{commit}" || true)
	[[ -z "$there" || "$there" == "$commit" ]] || fail "$tag is on $there, not on $commit; nothing is published."

	# What a run that broke off left. The runs of this workflow wait for each other.
	list=$(releases)
	while read -r id name draft _; do
		if [[ "$draft" == true ]]; then
			echo "Removing the unfinished draft $name."
			gh api --method DELETE "repos/$GITHUB_REPOSITORY/releases/$id"
		elif [[ "$name" == "$tag" ]]; then
			echo "$tag is published already."
			return
		fi
	done <<<"$list"

	# GitHub makes the tag when the draft is published: there is no tag without its files.
	gh release create "$tag" "$directory"/* --repo "$GITHUB_REPOSITORY" --draft --prerelease --latest=false \
		--target "$commit" --title "Candidate $version" --notes-file "$notes"
	gh release edit "$tag" --repo "$GITHUB_REPOSITORY" --draft=false --prerelease --latest=false
	there=$(gh api "repos/$GITHUB_REPOSITORY/git/ref/tags/$tag" --jq .object.sha)
	[[ "$there" == "$commit" ]] || fail "$tag was made on $there, not on $commit."
}

prune() {
	local list
	list=$(releases)
	awk '$3 == "false" { print $5, $2 }' <<<"$list" | LC_ALL=C sort -r | awk -v keep="$keep" 'NR > keep { print $2 }' |
		while read -r tag; do
			echo "Removing the old candidate $tag."
			gh release delete "$tag" --repo "$GITHUB_REPOSITORY" --yes --cleanup-tag </dev/null
		done
}

case "${1:-} $#" in
"check 2" | "merge 2" | "files 3" | "publish 5" | "prune 1") "$@" ;;
*)
	echo "usage: candidate.sh check <commit> | merge <commit> | files <version> <directory> |" \
		"publish <commit> <version> <directory> <notes> | prune" >&2
	exit 2
	;;
esac
