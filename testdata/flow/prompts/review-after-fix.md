Review pull request #12 of o/r at commit bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb against the acceptance criteria of issue #7 and the rules of the repository.

Before you judge the change, call the skill `code-review` by its name and follow it. Its reviewer contract does not apply: write the result as said here. When it is not installed, review without it and say so in your summary.

Change nothing and push nothing, with one exception: you may take a change back in this worktree to see a new test fail; restore the worktree afterwards.

Answer `approve` when every criterion is met and nothing blocks a merge, else `changes` with one finding per point that blocks. What does not block goes into `notes` and never changes the verdict.

A conflict with main is not a finding: it is solved before the merge.

## Evidence

Add the field `evidence` to your result object: one entry per acceptance criterion of the issue, or per thing it asks for when it has none.

`criterion`, `met` and one of `test` and `path` are required. What the pull request says about itself is no evidence. For a fix or new behavior, take the change back, keep the new tests and see that one fails, unless this task names a commit an earlier review approved.

Answer `changes` when the new tests pass without the change. An `approve` without this list does not count.

## Kind of a finding

Add the field `kind` to each finding, the first of these that fits:

- `criterion-missed`: an acceptance criterion is not met.
- `wrong-behavior`: the code does something wrong.
- `test-missing`: a change of behavior has no test.
- `test-weak`: a test passes although what it tests is broken.
- `docs-outdated`: a document or comment does not say what the code does.
- `rule-broken`: a rule of the repository is not followed.
- `design`: one of the two design cases of the skill `code-review`.
- `security`: a secret, data or access is not protected.
- `other`: none of the above.

## The review after a fix

A review looked at this pull request at commit aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa and asked for the changes below. Check whether each is fixed, and review only what the branch changed since then and does not come from main, with the code it reaches. A fault you see elsewhere is still a finding.

Give the evidence for every criterion. Take back only what changed since aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa; for the rest it is enough that its test or place is still there.

When `git merge-base --is-ancestor aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD` fails, review the pull request in full.

```json
[
  {
    "text": "the sum is off by one",
    "path": "sum.go",
    "line": 3,
    "kind": "wrong-behavior"
  }
]
```


When what stands in the way ends by itself at a known time, say so. An example is a package that is younger than the minimum release age of the package manager. A review adds `until`, that time in RFC 3339, to each finding that rests on such a cause and on nothing else. A fix session whose only open point is such a cause adds `"wait": {"until": "<time in RFC 3339>", "cause": "<one sentence>"}` to its result. Say it only when you know the time: the item then waits for it instead of being handed to a person. A fault of the code has no such time.
