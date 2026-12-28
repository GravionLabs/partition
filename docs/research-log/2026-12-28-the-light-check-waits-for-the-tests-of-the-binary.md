## 2026-12-28 The light check is held up by the tests that build and restart the binary

- Hypothesis: baseline
- Source: runs [52339862228](https://github.com/GravionLabs/partition/actions/runs/52339862228) and [52341126723](https://github.com/GravionLabs/partition/actions/runs/52341126723) of a workflow that only the branch of #1075 had, on `ubuntu-latest`, each part once with and once without the race detector, for a change of `internal/flow/default.go` and `web/src/app/app.ts`, which reaches nearly everything. The trains are the runs of `ci.yml` for a push to `partition/train/release/next/*` up to 2026-12-28 17:00 UTC; the pull requests of each are its merge commits.
- Observation: times are those of the whole job, with the set-up, in minutes. The whole gate is that of train 16 (run 52326187142). In `rest` the tests of `scripts/select` were red, as they were not adapted yet, and in `cmd` with the race detector `TestTheExchangedWorkerFindsTheFakeGh` was red once; both ran to their end.

  | Part | Whole gate | Light, with the race detector | Light, without |
  | :-- | --: | --: | --: |
  | `containers` | 14:07 | left out | left out |
  | `cmd` | 12:48 | 11:42 | 5:42 to 7:04 |
  | `dispatcher` | 6:54 | 0:52 to 1:11 | 1:12 |
  | `rest` | 6:26 | 6:27 | 5:37 |
  | `flow` | 2:45 | 1:50 to 1:55 | 0:34 to 0:49 |

  The job `select` before them took 11 to 18 s. In `cmd` nearly all of the time is 13 tests that build the binary and restart real workers and dispatchers one after the other, 319 of 350 s on `laptop`: `TestSignalsStopTheHelperToo` 69 s, `TestUpdateGoesBackWhenAProcessDoesNotComeUp` 41 s, `TestUpdateGoesBackThroughTheManager` 36 s, `TestABuiltWorker…` 24 to 28 s each. In `rest` it is lint, tests and build of the web app and the site (1:35), `go build`, `go vet` and the linter (2:00) and the Go tests (1:50).

  Of 20 trains 14 were green, 5 red (8, 10, 11, 12 and 13) and one still ran. 15 held one pull request and 5 held two; of the red ones 2 held one and 3 held two. Most trains so tested the same change a second time.
- Consequence: the light check runs without the race detector, which cost `cmd` about 5 minutes; the train still runs it. A change that reaches the binary has its light check after about 6 minutes, not after the 3 that were aimed at; one that does not reach `cmd/partition` waits for `rest`. The next step is to have the tests that restart built processes share their binaries and run beside each other, which shortens the train too.
- Issues: #1075, #1198
