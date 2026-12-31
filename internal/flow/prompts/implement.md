Deliver issue #{item} of {repo} as a pull request into {base}. Its acceptance criteria are the scope. Work on the branch {branch}.

{shared:skill}

Only when the issue itself says to stop, or something it needs is missing outside this repository and you checked it, write a result with the field `blocked` instead of `number` and `head_commit`: what is missing and what a person has to do. A hard task, a red test or a question the code answers is no such case.

## Push and open the pull request

{shared:base-once} Commit, push {branch} and open the pull request into {base} with a title in Conventional Commits, without the level of the issue such as `[PBI]`, and `Closes #{item}` in its body; when the branch has an open one, go on with that. Do not merge it. {shared:end}
