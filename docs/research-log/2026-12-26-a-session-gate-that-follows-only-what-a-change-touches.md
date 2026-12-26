## 2026-12-26 What a session's gate leaves to CI saves time only for changes without Go

- Hypothesis: baseline
- Source: the selection of `scripts/select` and its rules of #843, applied to the files of the 20 merges into `release/next` up to `d074d0aa`, with the packages of that commit; one web change (a line in `web/src/app/app.ts`) timed with `scripts/verify.sh --changed` and `--changed --local` on a 12-core machine, `GOFLAGS=-count=1`, the error budget of the web build raised for the measurement only
- Observation: Go packages tested, as CI and `--changed` select them, and with `--local`:

  | Merge | Before | With `--local` |
  | :--- | --: | :--- |
  | #839 | 19 | 19 |
  | #840 | 1 | 1 |
  | #835 | 10 | 9 |
  | #807 | 10 | 9 |
  | #834 | 20 | 20 |
  | #831 | 9 | 7 |
  | #819 | 21 | 21 |
  | #823 | 21 | 21 |
  | #821 | 10 | 8 |
  | #810 | everything | everything |
  | #815 | 10 | 5, and 2 tests of `cmd/partition`, 18 of `internal/dispatcher` |
  | #820 | 18 | 18 |
  | #818 | 8 | 7 |
  | #817 | 17 | 17 |
  | #814 | 10 | 8 |
  | #774 | everything | everything |
  | #790 | 21 | 21 |
  | #780 | 8 | 6 |
  | #803 | 21 | 21 |
  | #806 | 17 | 17 |

  Duration of the web change: 325 s (`internal/dispatcher` 240 s, `cmd/partition` 169 s, `deploy` 30 s, the web app included) before, 52 s with `--local`. No Chrome was on the `PATH`, so both runs skipped the browser tests. A second run of the full selection with `PARTITION_CHROME` took 706 s in `internal/dispatcher` and 247 s in `cmd/partition` and was stopped after 15 minutes, before the end; the same run with `--local` was not measured. The browser tests stay in the narrower run, so the gain on a machine with Chrome is smaller than these two figures say and is not known.
  Most of these merges also changed Go files that `internal/dispatcher`, `cmd/partition` or `deploy` depend on, and those still run.
- Consequence: the gain is in changes of the web app alone, and in `deploy` and `scripts` where only the binary reaches them. A test that is red only in CI starts a fix session: a week after `--local` became the gate, count the pull requests whose `verify` failed in a test that `--local` left out, in a new entry.
- Issues: #843, #680
