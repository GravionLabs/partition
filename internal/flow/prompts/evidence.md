## Evidence

Add the field `evidence` to your result object: one entry per acceptance criterion of the issue, or per thing it asks for when it has none.

`criterion`, `met` and one of `test` and `path` are required. What the pull request says about itself is no evidence. For a fix or new behavior, take the change back, keep the new tests and see that one fails, unless this task names a commit an earlier review approved.

Answer `changes` when the new tests pass without the change. An `approve` without this list does not count.
