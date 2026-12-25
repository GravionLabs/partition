## 2026-12-25 The tests of deploy reached the time limit of go test

- Hypothesis: baseline
- Source: the candidate run of `release-2` ([run](https://github.com/GravionLabs/partition/actions/runs/51793597411)) and the runs of CI of the same day on `release/next`
- Observation: `go test` stopped the package `deploy` after 10 minutes, its default limit, while `TestDemoStartsAndSignsIn` was running. On the same commit CI had passed with the package at 540 s; earlier commits of the day took 377 to 405 s.
- Consequence: the gate allows a package 20 minutes. The limit of 15 minutes of the job in the workflows stays and the gate is close to it: the time of the tests of `deploy` has to come down.
- Issues: #588
