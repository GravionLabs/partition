## 2026-12-30 A delivery needs half the session time, and most handovers are workflow files

- Hypothesis: baseline
- Source: `partition report --format json` for three periods: before the Feature (2026-12-23 00:00 to 2026-12-25 06:30 UTC), while it was built (2026-12-26 23:00 to 2026-12-28 20:00) and after its last change (2026-12-28 20:00 to 2026-12-30 17:00; #1213 is in 0.18.0, installed on 2026-12-28 at 19:47 local time, 0.19.0 followed); the events `checks.completed` with the conclusion `failure` of the same periods, each head of an item once
- Observation: the goal of #680, at most half of 33.8 session minutes per merged item, is reached; two guard figures are more than 20 % worse.

  | Figure | before | while built | after |
  | :-- | --: | --: | --: |
  | Merged by partition / by hand | 350 / 18 | 359 / 108 | 240 / 14 |
  | Session minutes per merged item | 32.5 | 13.9 | 15.6 |
  | of them implement / review / fix | 15.8 / 10.9 / 5.6 | 7.6 / 3.5 / 2.3 | 7.4 / 4.9 / 3.3 |
  | Accepted to merged, median | 1h10m | 1h05m | 25m16s |
  | Waited for the first session, median | 19m48s | 21m41s | 43s |
  | Conflicts per merged item | 0.22 | 0.22 | 0.21 |
  | Handovers per merged item, also by hand | 0.05 | 0.29 | 0.07 |
  | Handover rate | 4.3 % | 26.5 % | 6.4 % |
  | Heads with red checks per merged item, also by hand | 0.21 | 0.35 | 0.48 |
  | Faults after the merge per merged item | 0 | 0 | 0.004 |

  - The 33.8 minutes of #680 were computed by hand; the report gives 32.5 for the same period. Half of either is met.
  - **Handovers** per merged item are 45 % above the period before. 9 of the 19 have the code `workflow_files`; without them it would be 0.04. Since 2026-12-28 00:00 they are 36 of 55, and a person merged all 36 pull requests. The period before has no codes to compare with.
  - **Red checks** are more than twice as many. Since #923 a session runs the tests of its change and leaves the gate to the checks, so a fault it would have found itself now shows there; that this is the whole cause is not shown. cartouche and nixe have most of them. 15 of the 123 heads passed later without a change. The minutes of the fix sessions these heads led to are in the 15.6.
  - Faults count only when a bug issue names its cause: 24 bug issues of the period after name none, so 0.004 is a lower bound.
- Consequence: the time a delivery takes is no longer the problem, and what costs a person time are workflow files. #1279, which lets the accepted issue release them, removes about half of the handovers. The red checks are the price of the shorter sessions, and are looked at per repository before more is taken out of a session.
- Issues: #680, #1114, #1279, #923
