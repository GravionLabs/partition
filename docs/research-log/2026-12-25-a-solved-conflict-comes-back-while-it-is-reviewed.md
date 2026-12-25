## 2026-12-25 A solved conflict comes back while it is reviewed

- Hypothesis: baseline
- Source: the event log of GravionLabs/partition on 2026-12-25 until 13:50 UTC, read without writing; the merges of the base into the branches of 158 pull requests opened since 2026-12-24, done again with `git merge-tree`
- Observation: the base moves faster than a conflict is solved.
  - 62 sessions solved conflicts of 30 items, and 32 of them were followed by another conflict of the same item. The base got a merge about every 10 minutes; from the last conflict of an item to its merge it took 22 minutes (median). From the first session to the merge: 79 minutes with a conflict, 32 without (medians).
  - #679 was approved four times and refused for a conflict each time, then handed over.
  - 136 of 274 merges of the base conflicted: 66 in pictures of `docs/images/`, 33 of them in nothing else, and 38 in `docs/running.md`. Without both, 94 still conflict.
  - The order by `Touches:` did not count for 66 of 85 first sessions, since they had waited for more than an hour.
- Consequence: an item with a conflict is merged before others that change the same files, for at most 30 minutes after its last conflict, and the overlap counts for jobs that waited up to six hours. Not shown yet: whether fewer conflicts follow one another; compare the conflicts per merged item of `partition report` and the number of `item.merge_waits`.
- Issues: #764, #765, #121, #732
