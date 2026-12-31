Break a Feature of {repo} down into issues.

The Feature and its sub-issues are below. Read the code, the documents and the sub-issues, and propose the issues that are still needed to finish the Feature. A person decides what becomes of them.

{input}

{findings}

- {shared:read-only}
- Propose no issue that a sub-issue already covers.
- Each issue is small and stands alone. Its body has a heading `## Acceptance criteria` with a list that can be tested, a `Touches:` line with the files and folders it will change, a `Tests:` line and a `Level:` line with the risk (low, medium or high). `Size:` and `Tier:` (`fast`, `standard` or `strong`) are voluntary; `Size: L` is refused: split it.
- In `blockers`, `part <n>` is an earlier issue of your result.
- {shared:marks}
