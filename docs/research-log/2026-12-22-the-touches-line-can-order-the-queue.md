## 2026-12-22 The `Touches:` line can order the queue, its effect is not yet measured

- Hypothesis: baseline
- Source: #121; the store tests of the claim against Postgres 18
- Observation: three things.
  - Conflicts were the largest disturbance of the run of 2026-12-22: 9, and GravionLabs/cartouche#44 took 11 sessions. Issues named their files in `Touches:`, and nothing read the line.
  - A folder at the root of a package is often named and would hold nearly everything back, so overlap is a preference weighted by the depth of the shared path, not a lock.
  - Two claims at the same moment do not see each other's lease and could both start items that share a file. The claims that compare paths therefore run one at a time.
- Consequence: the claim prefers the item that overlaps least. Whether this lowers the conflicts is open: compare the conflicts per merged item of `partition report` in a later run with the run of 2026-12-22.
- Issues: #121
