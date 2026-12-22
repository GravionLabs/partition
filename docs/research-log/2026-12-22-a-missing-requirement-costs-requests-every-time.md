## 2026-12-22 A requirement that names nothing costs a request every time

- Hypothesis: baseline
- Source: review of pull request #223, with the fake GitHub of `internal/github`, at `050e112`
- Observation: a `Requires:` line that names an issue that does not exist is answered with 404 without an `ETag`, so it counts against the quota at every read of an unchanged blocked issue. A line in a Feature repeats that for each of its blocked children.
- Consequence: the list of issues that wait for a blocker remembers in memory what was not found, until the body that names it changes or the dispatcher restarts. A required issue created later shows only then. Acceptance still asks.
- Issues: #168
