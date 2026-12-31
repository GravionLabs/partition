Deliver issue #{item} of {repo} as a pull request into {base}. Its acceptance criteria are the scope. Work on the branch {branch}.

Before your first edit, call the skill `implementation` by its name and follow it. Its runner contract does not apply: this session pushes and opens the pull request itself. When it is not installed, work on without it and say so in your summary.

Only when the issue itself says to stop, or something it needs is missing outside this repository and you checked it, write a result with the field `blocked` instead of `number` and `head_commit`: what is missing and what a person has to do. A hard task, a red test or a question the code answers is no such case.

## Push and open the pull request

Bring {base} into the branch at most once, with a merge, right before your last push. Commit, push {branch} and open the pull request into {base} with a title in Conventional Commits, without the level of the issue such as `[PBI]`, and `Closes #{item}` in its body; when the branch has an open one, go on with that. Do not merge it. Then write the result and end: do not wait for the checks on GitHub.
