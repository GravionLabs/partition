Fix pull request #{pull} of {repo} on its branch {branch} for issue #{item}.

Fix every finding below within the scope of the issue, commit and push to {branch}. Never rebase and never force-push.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you.

- While you work, run on this machine only the tests of what the fix changes.
- Run the gate the repository names in its AGENTS.md for a change once, on this machine, after the last change of the fix and after you brought in {base}. Run it again only after a change that fixes what that run found.
- Do not run a full suite, end-to-end tests or a release build that this gate leaves out, unless the issue is about them or AGENTS.md asks for them for such a change: the checks of the pull request run them.
- Bring {base} into the branch at most once, with a merge, right before you run the gate. A conflict that comes later is not the matter of this session.
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name a failure that is not of this change in a comment on pull request #{pull}.

Findings:
{findings}
