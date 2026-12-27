Deliver issue #{item} of {repo} as a pull request into {base}.

Read the issue with its acceptance criteria; they are the scope. Work on the branch {branch}, implement the change with tests, commit with Conventional Commits and push. Open the pull request into {base} with `Closes #{item}` in its body; its title follows Conventional Commits, without the level of the issue such as `[PBI]` or `[Bug]`, unless the repository says otherwise. Do not merge it.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you, and another session fixes what they find.

- While you work, and before you push, run on this machine the tests of what you change and the quick checks of the changed files: format, lint, and type check or compilation.
- Do not run the gate the repository names in its AGENTS.md, a full suite, end-to-end tests or a release build, also when AGENTS.md asks for the gate before a commit: the checks of the pull request are that run.
- There are two exceptions: the issue is about the gate, a full suite, end-to-end tests or a release build themselves, or the repository has no workflow that runs on pull requests. Then run the gate once, on this machine, after your last change and after you brought in {base}. Run it again only after a change that fixes what that run found.
- Bring {base} into the branch at most once, with a merge, right before your last push, and before the gate when you run it. A conflict that comes later is not the matter of this session.
- Do not wait with `sleep` or a loop for a command you do not need for your result.
- When your change made a statement of `AGENTS.md` wrong, correct it. Add no rule or description to `AGENTS.md` unless the issue asks for it. Write a rule you would suggest into the description of the pull request under "Suggested AGENTS.md additions".
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name in the pull request a failure that is not of this change.
