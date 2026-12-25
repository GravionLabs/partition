Deliver issue #{item} of {repo} as a pull request into {base}.

Read the issue with its acceptance criteria; they are the scope. Work on the branch {branch}, implement the change with tests, commit with Conventional Commits and push. Open the pull request into {base} with `Closes #{item}` in its body. Do not merge it.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you, and another session fixes what they find.

- While you work, run on this machine only the tests of what you change.
- Run the gate the repository names in its AGENTS.md for a change once, on this machine, after your last change and after you brought in {base}. Run it again only after a change that fixes what that run found.
- Do not run a full suite, end-to-end tests or a release build that this gate leaves out, unless the issue is about them or AGENTS.md asks for them for such a change: the checks of the pull request run them.
- Bring {base} into the branch at most once, with a merge, right before you run the gate. A conflict that comes later is not the matter of this session.
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name in the pull request a failure that is not of this change.
