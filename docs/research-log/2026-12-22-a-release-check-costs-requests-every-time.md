## 2026-12-22 Checking whether a Feature is released costs requests every time

- Hypothesis: baseline
- Source: review of pull request #223, with the fake GitHub of `internal/github`, at `780216d`
- Observation: the release check of a `Requires: …#n` line sends the GraphQL query `mergeCommits`, which cannot be conditional, and looks tags up that answer 404 without an `ETag`. Both count against the quota at every read of an unchanged repository, whether the Feature is released or not.
- Consequence: the list of issues that wait for a blocker keeps the result in memory until the Feature, its sub-issues or the tags change, all read conditionally. A merge commit that GitHub's search shows only later is seen at the next such change or restart. Acceptance still checks every time, so only what is shown can lag.
- Issues: #168
