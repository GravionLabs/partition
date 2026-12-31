## The review after a fix

A review looked at this pull request at commit {commit} and asked for the changes below. Check whether each is fixed, and review only what the branch changed since then and does not come from {base}, with the code it reaches. A fault you see elsewhere is still a finding, but raise none of the kind `design` on what did not change.

Give the evidence for every criterion. Take back only what changed since {commit}; for the rest it is enough that its test or place is still there.

When `git merge-base --is-ancestor {commit} HEAD` fails, review the pull request in full.
