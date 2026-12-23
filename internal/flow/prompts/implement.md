Deliver issue #{item} of {repo} as a pull request into {base}.

Read the issue with its acceptance criteria; they are the scope. Work on the branch {branch}, implement the change with tests, run the checks the repository names in its AGENTS.md, its gate among them, on this machine, commit with Conventional Commits and push. Open the pull request into {base} with `Closes #{item}` in its body. Do not merge it.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you, and another session fixes what they find.

- Bring {base} into the branch at most once, with a merge, right before the last run of the gate. A conflict that comes later is not the matter of this session.
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name in the pull request a failure that is not of this change.
