Review pull request #{pull} of {repo} at commit {head} against the acceptance criteria of issue #{item} and the rules of the repository.

Change nothing and push nothing. Answer `approve` when every criterion is met and nothing blocks a merge, else `changes` with one finding per point to fix. Name the commit you reviewed.

Read the change, and run only the tests that show a criterion, each by its name, and what this task asks you to take back. Run nothing else: not the gate the repository names in its AGENTS.md, not its full suite, not its end-to-end tests, not a release build. The checks of the pull request run them, and nothing is merged before they are green; do not wait for them. Where this task leaves you the choice between the gate and the tests that matter, take the tests.

Say in the `note` of a criterion what you did not run, for example an end-to-end test that shows it.

## Design

Look also at the design of the change: whether its new code stands where its responsibility is, and whether the limits and boundaries the repository states are kept. Design blocks, so that the verdict is `changes`, in these two cases only:

- A limit or boundary that the repository states is broken. The finding names it and where it is stated.
- The change adds a second responsibility to a file, type or function. The finding names both responsibilities and the place where the new one belongs.

Everything else on design goes into the note of the review, the `summary` of your result: it is no finding and does not block. Matters of taste are of this sort.

Judge what the change adds or makes worse, not the old code around it. In a later round, after a review asked for changes, raise no new finding of the kind `design` on code that was there in the first round.
