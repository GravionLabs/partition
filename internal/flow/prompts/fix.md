Fix pull request #{pull} of {repo} on its branch {branch} for issue #{item}.

Fix every finding below within the scope of the issue, run the checks the repository names in its AGENTS.md, its gate among them, on this machine, commit and push to {branch}. Never rebase and never force-push.

Then write the result and end. Do not wait for the checks on GitHub: they are followed without you.

- Bring {base} into the branch at most once, with a merge, right before the last run of the gate. A conflict that comes later is not the matter of this session.
- Repeat a failed test only as often as is needed to tell a flaky one from a broken one. Name a failure that is not of this change in a comment on pull request #{pull}.

Findings:
{findings}
