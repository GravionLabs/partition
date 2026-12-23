## 2026-12-23 Reviews with evidence are dearer and slower, the rounds moved in opposite directions

- Hypothesis: baseline
- Source: the event log, read on 2026-12-23 at 16:30 UTC: the `job.result` events with a verdict, grouped by item. "After" is every item with at least one review whose result has `evidence`. Before: 2026-12-22 07:36 UTC to 2026-12-23 01:07 UTC. After: 2026-12-22 22:35 UTC to 2026-12-23 16:20 UTC.
- Observation: a review became dearer and slower in both repositories. The rounds, here the reviews per item, moved in opposite directions: fewer in GravionLabs/cartouche, more in GravionLabs/partition, and the share of `changes` moved the same way as the rounds in each. Not every "before" result has a recorded cost.

  | Repository | | Items | Reviews | Reviews per item | Share `changes` | USD per review | Minutes per review |
  | :-- | :-- | --: | --: | --: | --: | --: | --: |
  | GravionLabs/cartouche | before | 117 | 245 | 2.09 | 41 % | 0.36 | 2.0 |
  | GravionLabs/cartouche | after | 41 | 61 | 1.49 | 21 % | 0.91 | 9.8 |
  | GravionLabs/partition | before | 47 | 75 | 1.60 | 31 % | 0.74 | 2.3 |
  | GravionLabs/partition | after | 30 | 59 | 1.97 | 42 % | 0.91 | 5.9 |

  What the figures do not show:
  - The issues before and after differ in kind and size, so a difference is not the effect of the evidence alone.
  - An item counted as "after" may hold reviews without evidence, so the "after" rows are not only reviews that were asked for it.
  - Faults that got through were not compared, so whether the dearer review finds more is not known.

- Consequence: this closes the open measurement of rounds, time and cost per review in the entry "2026-12-22 A check of the evidence at the protocol would lose the review it judges" of [research-log.md](../research-log.md), which #142 asks for. The figures give no count of approvals that lacked their evidence and no cost of taking back a change. Nothing changes in the design.
- Issues: #142, #135, #326
