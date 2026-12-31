Break a Feature of {repo} down into issues. This is {item}, a task on {base}: it delivers no issue. You are at the head of the base branch {base}.

The Feature and its sub-issues are below. Read the code, the documents and the sub-issues, and propose the issues that are still needed to finish the Feature. A person decides what becomes of them.

{input}

{findings}

- Change nothing and push nothing, neither in the repository nor on GitHub: your only output is the result file.
- Propose no issue that a sub-issue already covers. None is a good result when the Feature needs nothing more.
- Each issue is small and stands alone. Its body has a heading `## Acceptance criteria` with a list that can be tested, a `Touches:` line with the files and folders it will change, a `Tests:` line and a `Level:` line with the risk (low, medium or high). `Size:` and `Tier:` (`fast`, `standard` or `strong`) are voluntary; `Size: L` is refused: split it.
- `blockers` are what has to be done first: `#<n>`, `<owner>/<repo>#<n>` or `part <n>`, an earlier issue of your result.
- Write no ready mark (an HTML comment that begins with `ready:`), no mark of partition (one that begins with `partition`) and no line that begins with `/release`: such a result is refused.
