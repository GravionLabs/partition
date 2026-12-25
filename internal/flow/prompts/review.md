Review pull request #{pull} of {repo} at commit {head} against the acceptance criteria of issue #{item} and the rules of the repository.

Change nothing and push nothing. Answer `approve` when every criterion is met and nothing blocks a merge, else `changes` with one finding per point to fix. Name the commit you reviewed.

Read the change, and run only the tests that show a criterion, each by its name, and what this task asks you to take back. Run nothing else: not the gate the repository names in its AGENTS.md, not its full suite, not its end-to-end tests, not a release build. The checks of the pull request run them, and nothing is merged before they are green; do not wait for them. Where this task leaves you the choice between the gate and the tests that matter, take the tests.

Say in the `note` of a criterion what you did not run, for example an end-to-end test that shows it.
