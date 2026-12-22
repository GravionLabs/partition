## Evidence

Go through the acceptance criteria of the issue one by one; when it has none, take each thing it asks for as one. Find for each the test or the place in the code that meets it. What the pull request says about itself is no evidence.

- Run the gate the repository names in its AGENTS.md, or at least the tests that matter for the criteria.
- For a fix or new behavior, take back the change in this worktree, keep the new tests, and see that a new test fails. This is the only thing you may change: commit nothing of it, and restore the worktree afterwards.
- What you could not run or take back, say so in the `note` of the criterion. Never claim to have seen what you did not see.
- When this task names a commit that an earlier review approved, take back nothing. For what was approved then it is enough that its test or place is still there now.

Add the field `evidence` to your result object, also when the shape you were given elsewhere does not name it: a list with one entry per criterion, each in this shape:

`{"criterion": "<number and short name>", "met": true or false, "test": "<name of the test>", "path": "<file>", "symbol": "<function, type or section in the file>", "note": "<what you ran, whether a new test failed without the change, what could not be run>"}`

Every value but `met` is one string. `criterion` and `met` are required, and so is `test` or `path`; leave out what does not apply. A criterion about a document names the file and the section.

Answer `changes` with a finding when a criterion is not met, or when the new tests pass without the change. An `approve` does not count when this list is missing, when a criterion in it is not met, or when an entry names neither a test nor a file.
