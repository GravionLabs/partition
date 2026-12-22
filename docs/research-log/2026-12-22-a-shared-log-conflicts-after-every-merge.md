## 2026-12-22 A log that every pull request appends to conflicts after every merge

- Hypothesis: baseline
- Source: issue #162: the pull requests #159 and #160 on 2026-12-22, each with an entry at the end of [research-log.md](../research-log.md)
- Observation: #159 and #160 conflicted right after two merges, though a union of both sides was correct. GitHub ignores the merge driver `union`, so an attribute does not help. Each conflict costs a fix session and another review.
- Consequence: a finding is a file of its own in this folder, without an index, and the old log is closed. A test holds the names and the lines of the files and the number of entries of the old log.
- Issues: #95, #159, #160, #162
