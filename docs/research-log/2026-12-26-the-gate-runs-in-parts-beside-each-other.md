## 2026-12-26 The gate runs in parts beside each other

- Hypothesis: baseline
- Source: before, the job `verify` in 64 runs of pull requests, 2026-12-26 06:00 to 18:00 UTC ([#924](https://github.com/GravionLabs/partition/issues/924)); after, one run of `ci.yml` that runs everything, [51996823122](https://github.com/GravionLabs/partition/actions/runs/51996823122) at commit `e707e55c`
- Observation: on one runner a run took about 20 minutes in the median, the longest 30. In five parts the run took 12 minutes 0 seconds from its start to the end of `verify`. The jobs took: `dispatcher` 11 min 43 s, `cmd` 8 min 46 s, `containers` 8 min 41 s, `flow` 5 min 42 s, `rest` 5 min 38 s. Alone on a runner `internal/dispatcher` took 606 s (665 s before, sharing the cores), `cmd/partition` 431 s (457 s), `internal/flow` 274 s (536 s) and `deploy` 414 s (388 s).
- Consequence: the checks of a pull request take as long as the part `dispatcher`, just under the 12 minutes aimed at. It gains little by being alone: a shorter gate needs its tests split over two runners or made faster. These are the figures of one run.
- Issues: #924, #680
