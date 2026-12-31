Fix pull request #{pull} of {repo} on its branch {branch} for issue #{item}. This is a fix round: fix every finding within the scope of the issue.

## Findings

{findings}

## Work

Before your first edit, call the skill `implementation` by its name and follow it with the role `fix`. Its runner contract does not apply: this session pushes itself. When it is not installed, work on without it and say so in your summary.

## Push

Bring {base} into the branch at most once, with a merge, right before your last push. Commit and push to {branch}. Never rebase and never force-push. Then write the result and end: do not wait for the checks on GitHub.
