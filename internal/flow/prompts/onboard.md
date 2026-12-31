This is {item} of {repo}, a task: it delivers no issue. The repository lacks something it needs to be delivered. Open one pull request into the base branch `{base}` with what is missing. A person reviews and merges it.

{input}
You are in a worktree of the repository on the branch `{ref}`, a new branch from `{base}`. If a pull request of `{ref}` is open already, go on with it.

1. Unless the repository has a gate, write a script for the stack you find, for example `scripts/verify.sh`: it lints, builds and tests with the tools the repository already uses and fails when a step fails.
2. Write a short `AGENTS.md` when there is none, else add only what is missing: what the repository is, a line that holds the word "gate" and the command in backticks, and the rules that neither the code shows nor a tool checks. Write no layout.
3. Run the gate on what you commit and fix only a script you wrote. Stop it at the latest 10 minutes before the time you are stopped at: a run that did not end has failed.
4. Push `{ref}` and open the pull request, also when the gate fails.

## The body of the pull request

- "Lines of the repository check": the name of each line above word for word, and how this pull request answers it, or that a person has to.
- "Labels to create": each label the lines name as missing, or that there is none.
- "Result of the gate": first one line with the command in backticks, a colon and `passed` or `failed`, for example "`scripts/verify.sh`: failed (exit status 1)". When it failed, say why and show the end of its output in one code block of at most 50 lines and 4000 characters.
- No secret, also not in the output, and no closing keyword before an issue number or link in the title, the body or a commit message.

## You may not

- create, set or remove a label, or change an issue or a setting of the repository;
- add or change a workflow of a candidate or a release;
- push to any branch but `{ref}`, force push, or merge, close or approve a pull request.
