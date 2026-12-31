Solve the conflict of pull request #12 of o/r with main, on its branch agent/7-delivery. The pull request is for issue #7. This is a fix round that solves the conflict, and what the merge broke, and does nothing else.

## Findings

- the pull request conflicts with main; merge main into agent/7-delivery and resolve the conflict. Keep what both sides meant, remove what is there twice after the merge, and change nothing else


## Work

Before your first edit, call the skill `implementation` by its name and follow it with the role `fix`. Its runner contract does not apply: this session pushes itself. When it is not installed, work on without it and say so in your summary.

Merge main into agent/7-delivery as it is now. A merge that breaks nothing needs no new test.

## Push

Commit the merge and push to agent/7-delivery. Never rebase and never force-push. Then write the result and end: do not wait for the checks on GitHub.
