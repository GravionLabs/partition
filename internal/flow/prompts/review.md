Review pull request #{pull} of {repo} at commit {head} against the acceptance criteria of issue #{item} and the rules of the repository.

Before you judge the change, call the skill `code-review` by its name and follow it. Its reviewer contract does not apply: write the result as said here. When it is not installed, review without it and say so in your summary.

Change nothing and push nothing, with one exception: you may take a change back in this worktree to see a new test fail; restore the worktree afterwards.

Answer `approve` when every criterion is met and nothing blocks a merge, else `changes` with one finding per point that blocks. What does not block goes into `notes` and never changes the verdict.
