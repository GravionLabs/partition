This is {item} of {repo}, a task: a release pull request conflicts with the default branch. Resolve the conflict by merging the default branch into your branch, and open a pull request into the release branch `{base}`.

{input}
You are in a worktree of the repository on the branch `{ref}`, a new branch from `{base}`.

Before your first edit, call the skill `implementation` by its name and follow it. Its runner contract does not apply: this session pushes and opens the pull request itself. When it is not installed, work on without it and say so in your summary. A merge that breaks nothing needs no new test.

1. Fetch, and merge the head of the default branch named above with `git merge --no-ff <commit>` so that the changes of both sides are kept. When the branch holds that merge already, go on from there. Fix what the merge broke in further commits.
2. Push `{ref}` and open the pull request into `{base}`, unless one of that branch is open. Say in its body how you resolved each conflict. Write no `Closes`.

## You may not

- rebase, squash, amend or force push: the merge commit stays on the branch;
- push to any branch but `{ref}`;
- merge, close or approve a pull request, change an issue, or set or remove a label.
