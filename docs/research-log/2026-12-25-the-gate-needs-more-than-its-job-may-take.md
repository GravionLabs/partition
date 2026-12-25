## 2026-12-25 The gate needs nearly the time its job may take

- Hypothesis: baseline
- Source: the runs of CI of [#762](https://github.com/GravionLabs/partition/actions/runs/51801071611) and of [7ea87cb9](https://github.com/GravionLabs/partition/actions/runs/51800945479)
- Observation: `verify` of #762 took 13 minutes 21 seconds of the 15 its job may take; the package `deploy` alone took 678 s. On 7ea87cb9 `TestTheControlRoomInABrowser` did not see its list of 199 items within 30 s; that change was one color of another page.
- Consequence: the job may take 30 minutes and the test waits two minutes for the list. This only keeps a candidate from failing for time; the tests of `deploy` still have to become faster.
- Issues: #588
