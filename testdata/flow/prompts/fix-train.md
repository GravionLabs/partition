Fix pull request #12 of o/r on its branch agent/7-delivery for issue #7. This is a fix round: fix every finding within the scope of the issue.

## Findings

- the merge train was red: `CI`; its run https://github.com/o/r/actions/runs/52 tested aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa merged with main; the jobs that failed: `browser`; the log of that run says what failed, read it with `gh run view <number of the run> --log-failed`; the checks of the pull request leave out what failed there, so they may be green


## Work

Before your first edit, call the skill `implementation` by its name and follow it. When it is not installed, work on without it and say so in your summary. Your role is `fix`.

## Push

Bring main into the branch at most once, with a merge, right before your last push. Commit and push to agent/7-delivery. Never rebase and never force-push. Then write the result and end: do not wait for the checks on GitHub.


When what stands in the way ends by itself at a known time, say so. An example is a package that is younger than the minimum release age of the package manager. A review adds `until`, that time in RFC 3339, to each finding that rests on such a cause and on nothing else. A fix session whose only open point is such a cause adds `"wait": {"until": "<time in RFC 3339>", "cause": "<one sentence>"}` to its result. Say it only when you know the time: the item then waits for it instead of being handed to a person. A fault of the code has no such time.
