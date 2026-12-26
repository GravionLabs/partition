## 2026-12-26 A repeated load of the dashboard no longer waits for the log

- Hypothesis: baseline
- Source: the five requests of one load of the dashboard (trends, totals of both periods, report of both periods) sent at the same time, on a development machine with 12 cores, load average 4 to 7 over the last minutes and 16 to 19 over the last quarter of an hour; a throwaway Postgres 18 with 100,000 synthetic events (2,000 items of 50 events, no sessions, no leases); three rounds each, at `origin/release/next` of this day (`d074d0aa`) and with the change of #836, by a test that is not committed. A repeated load is 60 s later on the clock of the dispatcher, the refresh of the page.
- Observation: the durations until the last of the five answers of a load was there:

  | Load | Before | After |
  | :--- | :--- | :--- |
  | first, nothing kept | 395 to 438 ms | 256 to 281 ms |
  | repeated after 60 s | 358 to 389 ms | 2 ms |

  Before, a load read the log five times, the repeated one as often as the first, as an answer was kept for 30 s only. After, a load reads it twice, once per period, and a repeated load is answered from memory while the log is read beside it. The data is smaller per event than that of `server` (no sessions), so these times are not those of the issue, which measured 1 to 8 s on `server` with about as many events and a load of 26 to 31; `server` was not measured again.
- Consequence: what a person waits for is the first load of a period, such as after midnight or after a start of the dispatcher. The figures can be up to 10 minutes old, and the page says of when they are.
- Issues: #836, #583
