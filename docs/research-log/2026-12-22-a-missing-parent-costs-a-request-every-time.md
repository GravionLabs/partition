## 2026-12-22 Asking for the parent of an issue without one costs a request every time

- Hypothesis: baseline
- Source: `gh api` on #168, #90 and #32 of this repository, 2026-12-22, and `gh api -i .../issues/32/parent`
- Observation: `GET .../issues/{n}/parent` of an issue without a parent answers 404 without an `ETag`, so it cannot be asked conditionally and counts against the quota every time. The issue itself carries `parent_issue_url` when it has a parent, and leaves the field out, with `sub_issues_summary` present, when it has none.
- Consequence: the list of issues that wait for a blocker reads `Requires:` at every interval and does not ask for a parent the issue does not name. Acceptance still asks, so a wrong reading of the two fields could only affect what is shown.
- Issues: #168
