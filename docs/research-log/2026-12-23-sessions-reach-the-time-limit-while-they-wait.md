## 2026-12-23 A session reaches its time limit mostly while it waits

- Hypothesis: baseline
- Source: the sessions from 2026-12-20 to 2026-12-23, as given in #241
- Observation: of 920 sessions, 6 reached `time_limit` (1 hour), all of GravionLabs/cartouche, and most of that time they waited: #312 had its pull request open and waited for CI, #309 waited for CI and merged new commits of the base again and again, #201 waited for the load of the machine to drop, #192, #262 and #271 repeated tests many times. After five of them a new session ran, and four of those were done in 5 to 16 minutes. A session did not know when it would be stopped.
- Consequence: the prompts of `implement` and `fix` end the session once its work is pushed and its result written, bring the base in at most once and repeat a failed test only to tell flaky from broken. Every session is told when it is stopped. A new session on the pushed state is fast enough, so continuing a stopped conversation is not built. A failure that only CI shows now costs a fix session.
- Issues: #241
