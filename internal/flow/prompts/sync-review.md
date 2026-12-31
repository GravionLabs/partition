Review pull request #{pull} of {repo} at commit {head}. A session opened it into the release branch `{base}` to resolve a conflict: it merges the head of the default branch, {default}, into the head of the release branch, {release}. Once you approve and the checks are green, the dispatcher merges this commit without a person.

Nothing of either side may be lost or be there twice, and nothing else may be changed. Compare the merge commit with both its parents (`git show --remerge-diff <merge>`), and every further commit (`git log {release}..{head} --not {default}`): it may only fix what the merge broke.

Change nothing and push nothing. Answer `approve` when that holds, else `changes` with one finding per point. Name the commit you reviewed.
