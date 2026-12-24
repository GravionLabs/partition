## 2026-12-24 The first run of the Go tests with the race detector reports 15 races, all in one test helper

- Hypothesis: baseline
- Source: one run each without and with `-race` at commit `329744dfb5bab3590e67c011645507abf5b1cebd`, Go 1.26.8, linux/amd64 (Ubuntu 26.04.1, 16 CPUs), against the Postgres 18 of `deploy/compose.test.yaml` with a project name of its own and a fresh database for each run; the web app built before with `npm ci && npm run build` (Node.js 26.13.1), Docker 29.10.2 and Google Chrome present, `PARTITION_LIVE` and the `PARTITION_*` variables of the worker service unset. The command: `PARTITION_TEST_FULL=1 PARTITION_TEST_DATABASE_URL=<url> go test -race -count=1 -timeout=30m -json ./...`; the run without the detector is the same without `-race`
- Observation: `go test` took 355 s without `-race` and ended with exit status 0, and 348 s with `-race` and ended with exit status 1. Before each, `go test [-race] -run '^$' ./...` compiled into an empty `GOCACHE`, in 24 s without and 37 s with it; those times are not in the two above. The machine had other work (1-minute load average 15 to 22 at the start and end of the two runs), one run each: the totals do not show that `-race` costs nothing. Both totals are close to that of the slowest package, `deploy` (353 s and 347 s). Other packages took longer with `-race`: `internal/flow` 315 s instead of 118 s, `cmd/partition` 331 s instead of 154 s, `internal/dispatcher` 305 s instead of 231 s; without `-timeout`, a package is stopped after 600 s. One package failed, `cmd/partition`, only through `TestSignalsStopAWorkerThatWaitsForTheExchange`, whose subtest `interrupt` failed with `race detected during execution of test`; a second run of this test alone reported 15 races again. The races are listed below. No package or test failed without `-race`. What was skipped is listed below, the same in both runs
- Consequence: a gate with `-race` fails at this commit until the helper in `cmd/partition/restart_test.go` is changed. From the code, not tested by a change: `startWorker` writes `w.jobs` without `w.mu` before it starts the worker process, and the handler `serve` reads it under `w.mu`; only the start of a child process orders the two, which the detector does not see. No report names a race in code outside of the tests. The run says nothing about the `partition` binaries that tests build and start (`cmd/partition`, `scripts`): they are built without `-race`. A gate is sized from a run on the machine that runs it, with the time of its slowest packages
- Issues: #467, #135

Data races, each a write by the test and a later read by the handler of its HTTP server; the lines are those of `cmd/partition/restart_test.go`:

| # | Package | Test | Read by | Written by |
| :- | :------ | :--- | :------ | :--------- |
| 1 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 90 | `startWorker`, line 162 |
| 2 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 163 |
| 3 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 163 |
| 4 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 163 |
| 5 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 163 |
| 6 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 163 |
| 7 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 8 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 9 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 10 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 11 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 12 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 164 |
| 13 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 165 |
| 14 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 165 |
| 15 | `cmd/partition` | `TestSignalsStopAWorkerThatWaitsForTheExchange/interrupt` | `(*startedWorker).serve`, line 114 (in `protocol.Encode`) | `startWorker`, line 165 |

Packages with no test files, which `go test` marks as skipped: `internal/browsertest`, `internal/demo`, `internal/events`, `internal/logs/logstest`, `internal/signin/signintest`, `internal/webauth/webauthtest`, `schema`.

Skipped tests, in packages that otherwise ran:

| Package | Test | Reason |
| :------ | :--- | :----- |
| `cmd/partition` | `TestReleaseArchivesNeedTheWebApp` | the web app is built |
| `deploy` | `TestSignInThroughTheStandIn` | `PARTITION_STANDIN=1` is not set |
| `deploy` | `TestTakeScreenshots` | runs through `scripts/screenshots.sh` only |
| `docs` | `TestLivePlannedIssuesAreOpen` | live test, `PARTITION_LIVE=1` is not set |
| `internal/github` | `TestLivePinaxRefreshesTheSandbox` | live test, `PARTITION_LIVE=1` is not set |
| `internal/github` | `TestLiveTheSandboxIsReachable` | live test, `PARTITION_LIVE=1` is not set |
| `internal/store/storetest` | `TestChild` | a child process that `TestTemplateOfAnotherRun` starts |
