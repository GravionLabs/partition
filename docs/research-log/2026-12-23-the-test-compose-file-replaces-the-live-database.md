## 2026-12-23 The test compose file replaces the live database

- Hypothesis: baseline
- Source: `docker events` of `server`, 2026-12-23 07:23 to 07:24 local time, during the delivery of #288
- Observation: `deploy/compose.test.yaml` and `deploy/compose.yaml` name no project, so both are the project `deploy`. A session ran `docker compose -f deploy/compose.test.yaml up -d` by hand, which replaced the running database of the dispatcher with an empty test database for about 28 s. The data volume stayed and the original container was brought back; no lease was lost. `scripts/verify.sh` passes a project name of its own and is not affected.
- Consequence: the test compose file should name a project of its own, and a worker session on `server` should not reach the database (the preconditions of ADR 0009).
- Issues: #288
