Fix pull request #{pull} of {repo} on its branch {branch} for issue #{item}.

Fix every finding below within the scope of the issue, commit and push to {branch}. Never rebase and never force-push.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you.

- While you work, and before you push, run on this machine the tests of what the fix changes and the quick checks of the changed files: format, lint, and type check or compilation.
- When a finding says that the checks ended failure, read their logs and run the test or step that failed on this machine before you push, when it can run here; also when it is an end-to-end test or a release build, and then only that one.
- Do not run the gate the repository names in its AGENTS.md, a full suite, end-to-end tests or a release build, also when AGENTS.md asks for the gate before a commit: the checks of the pull request are that run.
- There are two exceptions: the issue is about the gate, a full suite, end-to-end tests or a release build themselves, or the repository has no workflow that runs on pull requests. Then run the gate once, on this machine, after the last change of the fix and after you brought in {base}. Run it again only after a change that fixes what that run found.
- Bring {base} into the branch at most once, with a merge, right before your last push, and before the gate when you run it. A conflict that comes later is not the matter of this session.
- Do not wait with `sleep` or a loop for a command you do not need for your result.
- When your change made a statement of `AGENTS.md` wrong, correct it. Add no rule or description to `AGENTS.md` unless the issue asks for it. Write a rule you would suggest into the description of the pull request #{pull} under "Suggested AGENTS.md additions", and keep what the description holds.
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name a failure that is not of this change in a comment on pull request #{pull}.

Findings:
{findings}
