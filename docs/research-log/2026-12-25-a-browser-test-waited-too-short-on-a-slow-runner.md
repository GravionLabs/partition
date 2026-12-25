## 2026-12-25 A browser test waited too short on a slow runner

- Hypothesis: baseline
- Source: the run of CI of [7ea87cb9](https://github.com/GravionLabs/partition/actions/runs/51800945479)
- Observation: `TestTheControlRoomInABrowser` did not see its list of 199 items within 30 s; the change was one color of another page. The gate of the same hour took up to 13 minutes 21 seconds of the 15 its job had.
- Consequence: the test waits two minutes for the list. The job may take 45 minutes since #756.
- Issues: #588
