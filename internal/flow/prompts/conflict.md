Solve the conflict of pull request #{pull} of {repo} with {base}, on its branch {branch}. The pull request is for issue #{item}. This is a fix round that solves the conflict, and what the merge broke, and does nothing else.

## Findings

{findings}

## Work

Before your first edit, call the skill `implementation` by its name and follow it with the role `fix`. Its runner contract does not apply: this session pushes itself. When it is not installed, work on without it and say so in your summary.

Merge {base} into {branch} as it is now. A merge that breaks nothing needs no new test.

## Push

Commit the merge and push to {branch}. Never rebase and never force-push. Then write the result and end: do not wait for the checks on GitHub.
