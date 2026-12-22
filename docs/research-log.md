# Research log

Findings of the second study, [ADR 0003](adr/0003-scope-and-exit-criteria-of-the-second-study.md). **This file is closed**: its entries stay, and no new one is added. A new finding is a file of its own, `docs/research-log/<YYYY-MM-DD>-<slug>.md`, in the [entry format](#entry-format) below, in the folder [research-log/](research-log/); there is no index. The names start with the date, so `ls docs/research-log/` lists them in order and `cat docs/research-log/*.md` prints them. An entry, here or there, is corrected by a new one that names it, not rewritten. The log of the first study is [study-1/research-log.md](study-1/research-log.md).

## Entry format

```markdown
## <YYYY-MM-DD> <short title>

- Hypothesis: H1 | H2 | H3 | H4 (or "baseline")
- Source: <what was read, run or measured, with an exact ref, commit or time span>
- Observation: <what is the case>
- Consequence: <what this changes in the design or the measurement>
- Issues: <#n, …>
```

## 2026-12-19 Baseline: the owner's core quota is used up with two machines

- Hypothesis: baseline
- Source: `gh api rate_limit` on `server`, 2026-12-19 06:30 UTC
- Observation: core 5,000 of 5,000 used, reset at 06:40 UTC; GraphQL 287 of 5,000; search 0 of 30. Two machines were working. No deliver loop ran as a separate process on `server` at that time, so the callers were other processes with the owner's `gh` login (poimen-server's polling, agent sessions, the other machine). Which ones is not visible.
- Consequence: H2 is the first thing to answer; the proxy's call log (#38) is built before any optimization.
- Issues: #32, #38

## 2026-12-19 The study is reframed: the loop is the main caller

- Hypothesis: baseline
- Source: Objective #32, `## Why now` and `## Decisions`, 2026-12-19; corrects the consequence of the entry "Baseline: the owner's core quota is used up with two machines"
- Observation: the measurement of 2026-12-19 shows the deliver loop itself as the main caller: about 1,000 calls an hour in one run, about 30 % answered 304.
- Consequence: a caching proxy would save little and is parked (#51). The dispatcher is built first. ADR 0003 is rewritten with new hypotheses; H2 in the entry above meant the proxy's call log and no longer applies.
- Issues: #32, #51, #54

## 2026-12-19 An agent-events event has no free field for an event id

- Hypothesis: baseline
- Source: `schema/v0/core.schema.json` of GravionLabs/agent-events at v0.4.2 (commit 4a58fb6)
- Observation: the core identifies an event by `run` and `seq`; `id` inside an event is the id of an `attention`. An id per event, as the protocol needs it to store a resent batch once, has no place in the event without extending a core field.
- Consequence: `events` wraps each event as `{id, event}` ([protocol.md](protocol.md)); events stay plain agent-events.
- Issues: #42

## 2026-12-19 `SKIP LOCKED` alone does not keep two jobs of one item apart

- Hypothesis: H1
- Source: `TestParallelClaimsNeverDoubleTake` in `internal/store` (8 workers, 12 items with 3 jobs each), run with the partial unique index `leases_live_item` removed
- Observation: without the index, 30 of 36 jobs were leased at once, up to three per item. A claim's `NOT EXISTS` check on live leases sees only committed leases, and `FOR UPDATE SKIP LOCKED` lets concurrent claims take different jobs of the same item. With the index the test leases exactly one job per item; the losing claim gets a unique violation and retries.
- Consequence: the no-double-take guarantee rests on the database constraint, not on the query; the store keeps one live lease per item and per job as unique indexes ([store.md](store.md)).
- Issues: #43

## 2026-12-19 A refused result is a conflict, and it is kept in the log

- Hypothesis: H1
- Source: `TestAStaleResultIsRefusedAndLogged` and `TestResultCompletesTheJobWithItsEvent` in `internal/dispatcher`; acceptance criteria of #44
- Observation: after an expiry the same job runs under a new lease with a larger fencing token. A result of the old lease, also one with the old token on the new lease, is refused; the job keeps running under the new lease. Until #44 the protocol answered such a result with status 200 and `lease_lost`, like `heartbeat` and `events`, and the store kept no trace of it.
- Consequence: `result` answers a refusal with 409 and the body `lease_lost`, and the store appends it as `job.result_refused`, so a double take that fencing stopped is visible in the log ([protocol.md](protocol.md)). `heartbeat` and `events` keep status 200.
- Issues: #44

## 2026-12-19 A job names neither a time limit nor an account

- Hypothesis: baseline
- Source: `schema/protocol/pull.schema.json` and `register.schema.json`; acceptance criteria of #49
- Observation: a session of a job has no time limit, and no account although `register` lets a harness list several. The headless worker takes the limit from its own configuration (`time_limit`, default 1 h) and allows one account per harness.
- Consequence: a flow cannot bound a session per job or choose an account. Both would be new optional fields if the flow or poimen-server needs them ([worker.md](worker.md)).
- Issues: #49

## 2026-12-19 A forwarded session run needs the partition profile

- Hypothesis: baseline
- Source: `schema/protocol/partition-profile.schema.json`, checked by `events` for every event of a batch
- Observation: every `run.started` must declare `partition@1`, also that of a run a session writes to `AGENT_EVENTS_DIR`, which knows nothing of partition.
- Consequence: the headless worker adds the profile to those lines before it forwards them ([worker.md](worker.md)); a second worker has to do the same.
- Issues: #49

## 2026-12-19 One key per acceptance cannot express a second acceptance of the same text

- Hypothesis: baseline
- Source: the keys of #45 and `internal/github` at that change
- Observation: `item.accepted` is keyed by the body hash. After `item.withdrawn` (label removed, issue closed), accepting the unchanged text again gives the same key, so the append is a duplicate and the item stays withdrawn in the log.
- Consequence: the owner changes the body to have the item accepted again. A blocker added after the acceptance does not withdraw, so it cannot strand an item. A lasting fix needs a key with a part that both paths read and that changes with each acceptance (for example the id of the label event).
- Issues: #45

## 2026-12-19 The end of the checks of a commit is read from the check suites

- Hypothesis: baseline
- Source: the check suites API of GitHub as documented, `internal/github` at #45; not measured against live checks
- Observation: a check run or suite that completes does not say that the others have. GitHub creates a check suite for every app that may write checks, and one without check runs never completes. The open pull request list carries no check state.
- Consequence: `checks.completed` waits for every suite of the head that has check runs, and the reader spends one conditional request per open pull request and interval. A suite that appears late gives a second event with another conclusion at most; the flow confirms with `PullState` before a merge.
- Issues: #45

## 2026-12-19 A lease expiry that requeues the job bypasses the flow's budget

- Hypothesis: baseline
- Source: `ExpireLeases` in `internal/store` at #43, and the budget of the default flow in #46
- Observation: the store returned an expired job to the queue. The flow of the item counts a lost lease as a new session and may hand the item over instead; with the job back in the queue, a sixth session would start anyway, and a requeue next to the flow's own would give two jobs of one item.
- Consequence: an expiry discards the job, and only the flow enqueues the session again ([flow.md](flow.md)). Whatever decides the budget has to own every enqueue.
- Issues: #43, #46

## 2026-12-19 A failed tracker write retried after every event of its item loops on its own events

- Hypothesis: baseline
- Source: the reaction loop of #46, `TestAFailedTrackerWriteIsRecordedAndTriedAgainOnTheNextEvent`
- Observation: the decision that asks for a write also appends `item.step_changed` and `tracker.write`, and the failure is an event of the item too. Retrying after each handled event tried one write three times in one pass; retrying after a failure event would loop while the tracker is down.
- Consequence: the loop does the due writes once per pass, after the item has caught up, and a pass of failure events alone does none ([flow.md](flow.md)).
- Issues: #46

## 2026-12-19 A tracker call inside a transaction can undo the record of its own write

- Hypothesis: baseline
- Source: review of #46, `TestATrackerSlowerThanTheQueryTimeoutHandsOverOnce`
- Observation: the tracker writes ran in one transaction with the query timeout of 10 s, which also recorded their outcomes. A GitHub call takes up to 20 s and may wait for a rate-limit reset; past the timeout, or when a later record failed, the rollback removed the `tracker.write_done` of a comment GitHub had accepted, and the next event posted the handover comment again. A failure past the timeout could not be recorded at all.
- Consequence: the loop holds the item's lock on a connection of its own (`HoldItem`), calls the tracker with no open transaction and records each outcome in its own transaction right after the call, with a context that has not run out. A crash between a call and its record still repeats that one write; only an idempotent tracker write would close that gap.
- Issues: #46

## 2026-12-19 A lock held on one connection deadlocks a small pool when its holder needs a second

- Hypothesis: baseline
- Source: CI of #46 on a 4-core runner, `TestOneItemIsDecidedByOneGoroutineAtATime` and `TestATrackerFailureAfterTheQueryTimeoutIsRecorded`
- Observation: pgxpool defaults to max(4, cores) connections. Four goroutines on one item: one held the item's lock on a connection (`HoldItem`) and read and recorded on further pool connections, while three waited in `LockItem` on the rest of the pool. No connection came free until every query timeout ran out. The same run showed that the `tracker.write_done` of a mirror counted as a new event and tried a failed handover of the same pass a second time.
- Consequence: everything under `HoldItem` runs on the held connection (`Held.InTx`), and the outcomes of writes never make writes due. The concurrency test now runs on a pool with one connection per goroutine, so it fails the same way on every machine.
- Issues: #46

## 2026-12-19 The app may merge into delivery-sandbox without bypassing a ruleset

- Hypothesis: baseline
- Source: `gh api repos/GravionLabs/delivery-sandbox/rulesets/29877334` and `…/branches/main/protection` with the owner's login, 2026-12-19, for #48
- Observation: `main` has no branch protection and no ruleset. The only ruleset, `release (trial #1834)`, covers `refs/heads/release/**`, requires the status check `test` and lets only the repository role admin bypass it. The installation's own permissions could not be read with the owner's login.
- Consequence: the merge needs Contents and Pull requests write on the app and no bypass entry; on a `release/*` base GitHub itself refuses a merge before `test` is green, a second guard behind the gate `checks-green` ([github-app.md](github-app.md)). Whether the installation grants both permissions shows at the first merge token.
- Issues: #48

## 2026-12-19 A merge call that fails says nothing about whether GitHub merged

- Hypothesis: baseline
- Source: the merge step of #48, `TestAFailedMergeCallIsCheckedWithASecondRead`, `TestAMergeRequestOpenAtARestartIsReadBeforeItIsDone`
- Observation: a timed-out `PUT …/merge` or a stop between the call and its record leaves open whether the base changed. Trying again blindly cannot merge a second commit, since the call pins the head with `sha`, but it records a failure for a merge that happened, and a red check on the base is not visible in the events of the pull request at all.
- Consequence: every merge starts with one read of the pull request and its base, and a failed call is followed by a second read before an outcome is recorded; a request without an outcome is done again after a restart, read first. Retries and the wait for checks are timers in the log, so a restart neither loses nor doubles them.
- Issues: #48

## 2026-12-20 Checks can complete before the flow knows the pull request

- Hypothesis: baseline
- Source: the review-off path of #66, the fixture "checks that completed before the implement result are not waited for again"
- Observation: the event source gives `checks.completed` to the item as soon as the pull request is open, which can be before the implement session ends. The flow skips it, since it learns the pull request from the result, and the event is not delivered again. With review on, the read before the merge finds the checks later; without a merge there is no such read, and green checks would be reported as timed out.
- Consequence: with review off the default flow keeps the conclusions that arrive before the result, by head.
- Issues: #66

## 2026-12-21 Checks that completed before the implement result delayed the merge with review on

- Hypothesis: baseline
- Source: compare run partition-3, GravionLabs/compare-partition-3#6 (pull request #12 there), 2026-12-21; follow-up of "Checks can complete before the flow knows the pull request"
- Observation: the entry above held that with review on the read before the merge finds the checks later. It does so only when a merge is asked for. The flow skipped the early `checks.completed` with review on, the approval at 04:43:01 UTC found no checks of the head, moved to `merge` and set the `checks` timer, and the merge came only when it fired at 05:43, an hour after the checks were green at 04:40:34.
- Consequence: the default flow keeps early conclusions by head with review on too; the approval of a head whose checks completed asks for the merge at once (red ones are refused by the read and give a fix). A fix of `default` v1, no v2. The merge read stays the gate.
- Issues: #84

## 2026-12-20 The pinax reader saves calls of partition, not quota, and sends more requests in total

- Hypothesis: baseline
- Source: the branch of #70 with pinax v0.15.0, `Source.Reconcile` with each reader against GitHub with an installation token and an event log in memory, 2026-12-20; four reconciles in a row per repository, the fourth counted (issues and pull requests)
- Observation: an unchanged reconcile:

  | Repository | `rest`: calls of partition (304) | `pinax`: calls of partition (304) | `pinax`: `rest_calls` / `graphql_points` |
  | :-- | :-- | :-- | :-- |
  | `GravionLabs/delivery-sandbox` | 2 (2) | 1 (1) | 4 / 0 |
  | `GravionLabs/partition` | 8 (8) | 7 (7) | 7 / 0 |
  | `GravionLabs/skills` | 39 (39) | 30 (30) | 12 / 0 |

  Both readers appended the same number of events (0, 2, 13). In `GravionLabs/skills` pinax ruled out two blocked candidates: 9 calls less (the list, and per candidate the issue, comments, permission and blockers). `rest_calls` includes the requests answered `304`; pinax does not say how many were. The first reconcile of `GravionLabs/skills` took 59 calls with `rest`, and 50 calls plus a full refresh of 33 REST calls and 44 GraphQL points with `pinax`.
- Consequence: with an unchanged repository neither reader costs REST quota in partition, and pinax adds requests, a first copy and, once a day, a full resync. The gain is in candidates that would be read without a `304`: after a restart or a change. `rest` stays the default.
- Issues: #69, #70

## 2026-12-20 Smoke test of docs/running.md: one issue from accepted to merged in two minutes

- Hypothesis: H2
- Source: `release/next` at a794924, installed on `server` by hand per [running.md](running.md), reader only (`reconcile: 1m`), one worker on `server` with one slot, `accept_label: agent:auto`; GravionLabs/delivery-sandbox#74 (a pure function with tests), pull request #75 there; events 1–46 of the store, read with `psql`
- Observation: accepted by the reader at 18:47:47 UTC, implement session from 18:47:55 (17 s), review session approved at 18:48:30, checks completed and pull request merged by the dispatcher at 18:49:54; one counted session. Events 1–46 by source: 9 from the reader (for #74: `item.accepted`, `pull_request.opened`, `checks.completed`, `pull_request.merged`, later `item.withdrawn` when the issue was closed; 4 of pull requests #76 and #77 there), 16 from the worker (two runs of `run.started`, `partition.job`, `progress`, three `step.started`, `progress`, `run.finished`), 19 from the dispatcher (`item.step_changed`, `tracker.write`, `timer.set`, `job.leased`, `job.result`, `item.merge_*`). The issue stayed open: `Closes #74` closes only on the default branch, and the sandbox had no workflow that closes issues merged into `release/next` (added there in PR #76). The release PR `release/next` → `main` (#77 there, body `Closes #3` … `Closes #74`) created an item `delivery-sandbox#3` in step `new` that was never accepted.
- Consequence: the path accepted → implement → review → merge works on `server` with the reader alone; the acceptance criterion "smoke test" of #40 is met. A repository needs the release-branch workflow of GravionLabs/ci so a merged issue closes. A pull request into another branch must not create an item (#78). A display needs a read side instead of `psql` (#79).
- Issues: #40, #78, #79

## 2026-12-20 A release pull request created an item that was never accepted

- Hypothesis: baseline
- Source: the release pull request `release/next` → `main` of `GravionLabs/delivery-sandbox` (#77 there), whose body closes many issues
- Observation: it gave the item `delivery-sandbox#3` in step `new`, an issue closed in November that was never accepted. The event source mapped a pull request to an item whatever its base, and the reaction loop stored a row for every item with an event.
- Consequence: a pull request delivers an item only into the base of its repository, and an item row exists only once the item has an `item.accepted`; rows stored before stay.
- Issues: #78

## 2026-12-22 Two machines deliver six issues at the same time without a double take

- Hypothesis: H1
- Source: `release/next` at 2f70231 on both machines, run by hand per [running.md](running.md), reader only (`reconcile: 1m`), `accept_label: agent:auto`; one worker on `server` (tag `linux`) and one on `mac` (tag `macos`), one slot each; GravionLabs/delivery-sandbox#83 alone, then #78 to #82 together, pull requests #84 to #89 there; events after position 1579 of the store, 2026-12-22 03:43 to 03:59 UTC
- Observation: all six were merged by the dispatcher with one counted session each: 12 jobs, 12 leases, 12 accepted results, no lease loss, no refused result, no fix and no handover. No item had two sessions at once, while both machines worked at the same time.

  | Issue | Label | Worker | Implement | Review | Accepted to merged |
  | :-- | :-- | :-- | --: | --: | --: |
  | #83 (alone) | – | `mac` | 23 s | 27 s | 1:10 min |
  | #78 | `needs:macos` | `mac` | 56 s | 16 s | 2:32 min |
  | #79 | `needs:macos` | `mac` | 46 s | 22 s | 2:52 min |
  | #80 | `needs:linux` | `server` | 105 s | 19 s | 4:01 min |
  | #81 | `needs:linux` | `server` | 110 s | 29 s | 4:29 min |
  | #82 | – | `mac` | 22 s | 15 s | 3:25 min |

  A job waited up to 110 s for a free slot. For #83 the reader took 55 s from the label to `item.accepted`, and the job was leased 2 s later.
- Consequence: H1 holds for a short run; the matching of `needs:<tag>` works with two machines. This is an interim result of #40, not its measurement day: a full working day and a lease loss provoked with `mac` asleep are still open. With one slot per worker the wait for a slot is a large part of the time of an item.
- Issues: #40

## 2026-12-22 The run costs the owner few GitHub calls, and most of its tokens are the start of the sessions

- Hypothesis: H2
- Source: the run of the entry before. Dispatcher: its `github calls` and `github events` log lines, 03:39 to 04:19 UTC. Sessions: the `gh` wrapper log of both machines, by worktree `partition-job-<n>`. Tokens: the Claude Code transcripts of the 12 sessions, at the API list prices of 2026-12-22
- Observation:
  - Dispatcher: 252 calls with the app, 161 of them answered `304`. An idle dispatcher makes 30 calls in 10 minutes, all `304`. The reader wrote 36 new events and dropped 76 duplicates.
  - Sessions: 58 `gh` commands with the owner's login (36 on `mac`, 22 on `server`, 4 of those the local `gh auth token`), about 5 per session. A command can send more than one request. None looked for work.
  - Owner's quota: 350 of 5,000 core requests used at about 04:20 UTC in the current window, with the owner's other work included.
  - Tokens: 2.19 USD for six issues, 0.30 to 0.45 USD each: 0.76 USD for implement (`claude-sonnet-5-6`), 1.43 USD for review (`claude-opus-5-6`). About 75 % of it is cache writes (269,409 tokens), the context every session loads anew.
- Consequence: nothing in this run is near the limit of 2,500 core requests an hour; the exact use per hour is still to be measured, since the logs hold the owner's other work too and give estimates. For small issues the start of a session costs more than its work, and the review on the strong tier costs about twice the implementation. The token cost is a comparison value; a subscription is not billed per token. partition records no tokens: `run.finished` has no usage, so they had to be read from the transcripts.
- Issues: #40

## 2026-12-22 macOS blocks a worker started from poimen although the Local Network permission is on

- Hypothesis: baseline
- Source: the worker on `mac`, started by hand, and a small Go program that dials the dispatcher, run in a poimen 0.82.0 terminal; the macOS unified log (`UserEventAgent`, `nehelper`), 2026-12-22 07:29 to 07:36 UTC
- Observation: the worker logged `register failed` with `connect: no route to host`. In the same minute `nc` and `curl` on `mac` reached the dispatcher, and the Go program failed three times out of three. For the same attempts macOS logged both `Local network allowed by preference for poimen` and `Got local network blocked notification`. The blocked attempts were attributed to a `poimen-app` process that no longer ran when it was looked up; `poimen-server`, the parent of the terminals, had kept running while the app was restarted. No process checked in the chain from `poimen-server` to the shell was sandboxed. The same worker, started from Terminal.app, connected.
- Consequence: the error names the network, but the cause is on `mac`: a worker there is started from Terminal.app when poimen is blocked, and [running.md](running.md) says so. Why the permission has no effect is open; a stale state of the long-running `poimen-server` is a guess, to be tested with a reboot of `mac`. For the measurement day of #40 the app that starts the worker is to be noted.
- Issues: #40

## 2026-12-22 With six sessions at once, items were handed over for conflicts and a restart, not for wrong work

- Hypothesis: baseline
- Source: the run on GravionLabs/cartouche, two workers with two and four slots, `default` v1; events after position 1957 of the store, 2026-12-22 up to 11:30 UTC, 43 items merged
- Observation: three items were handed over. #29: its session was cancelled by a restart of the worker, and `cancelled` was a final handover. #77 and #110: other merges had moved the base, and solving the conflicts used up the budget of 5 sessions. The merge refused 8 times because of a conflict, on 7 items, and always after a full review that had to be repeated. Jobs were taken in the order they came: #22 was built in 1.5 minutes and then waited 7 minutes for its review behind newer issues.
- Consequence: `default` v2. A cancelled session runs again (#97), fixes and reviews run before new issues (#99), and conflicts are looked for before a review and have a budget of their own (#96). Not shown yet: whether handovers for conflicts end with it; the next run has to tell. GitHub starts no checks for a pull request with a conflict, so v1 could wait for them until the timeout; the merge now judges the conflict first.
- Issues: #96, #97, #99

## 2026-12-22 A second user needed one condition in the claim and no change of the protocol

- Hypothesis: H4
- Source: `Store.ClaimJob`, and tests with two users who are both granted one repository, in the store and over the dispatcher API (#87)
- Observation: the claim compared the repository grant of the worker's user, but not the user the job names. With two users in one repository the workers of one took the jobs of the other, with the other's budget and on their own account. The tests before gave each user a repository of their own and did not show it. The job names its user since the first version, so the fix is one condition in the query. Messages, schemas and the worker stay as they are.
- Consequence: H4 holds in tests: a worker gets only the jobs its user may take, and a second user needs no change of the protocol. A job for a user without a running worker waits. Not shown yet: two real users in operation.
- Issues: #87
## 2026-12-22 The harness names tokens and cost only when a session ends by itself

- Hypothesis: baseline
- Source: one session of `claude -p --output-format stream-json --verbose` on `mac`, and the code of #101
- Observation: the last line, `result`, has the turns, the cost in US dollars and, per model, the input, output and cache tokens, also those of subagents. A session that is stopped writes no such line. The lines of its answers name input and cache tokens; their output tokens are those of an answer that has only begun.
- Consequence: a job result carries `usage`. A stopped session reports its duration and the input it is known to have read, and no output, turns or cost; a report has to show such sessions as incomplete and not as cheap. The addition is an optional field, so the version of the protocol stays, and workers and dispatcher can be updated in any order.
- Issues: #101
## 2026-12-22 A second flow needs no change of the protocol, the worker or the store

- Hypothesis: H3
- Source: the pull request of #86, which adds `draft` v1; its contract fixtures, and `TestTwoFlowsOfOneRepositoryAreDeliveredByTheSameWorkerCalls` in `internal/dispatcher`, which delivers two items of one repository on two flows over the HTTP API, against Postgres
- Observation:
  - Added: `internal/flow/draft.go`, its fixtures in `testdata/flow/draft-v1/` and one entry in `flow.Builtin()`. A label route chooses it, with the routes that existed before.
  - Changed: the check of `partition.yaml` took every registered gate for every flow. A flow now says whether a policy may add gates (`PolicyGates`, optional like `OptionalSteps`), so gates under `draft` are refused.
  - Not changed: the `Flow` interface, the protocol and its schemas, the worker, the store, the reaction loop, the contract test, and what `default` v1 and v2 decide.
  - `draft` reuses the decision helpers of `default` in the same package. A flow in another package or language would have to write its own.
- Consequence: H3 holds in tests: the flow is replaced per label from configuration alone. Not shown: a real repository delivered with `draft`, and a flow whose sessions return a result shape the protocol does not have; that one would change the protocol.
- Issues: #86

## 2026-12-22 A handover that cannot be taken back makes a person finish the work and blurs the figures

- Hypothesis: baseline
- Source: the run on GravionLabs/cartouche; the handovers of #41, #77, #82 and #110 on `default` v1, finished by hand
- Observation: for each of the four, what was left was a conflict with the base, for #82 also two missing views in a test. After the repair a person had to run the gate, wait for the checks and merge, which the flow does for every other item. The items stay on `handover` in the store although they are merged, so a report would count them as not delivered.
- Consequence: `default` v3. A person gives an item back and the flow reviews and merges as ever; a pull request a person merges ends the item as merged, and the step change from `handover` shows that it was by hand. The approval from before does not count again. Removing the label `agent:handover` does not give an item back: the reader sees that a label is gone, but not who removed it, and the rights of the store are by user.
- Issues: #98

## 2026-12-22 The event log holds the figures of a run; only the cost was missing

- Hypothesis: baseline
- Source: `partition report --since 2026-12-22 --repo GravionLabs/cartouche` on a copy of the store, taken 12:49 UTC; the median checked with a query of its own
- Observation: 54 items merged by partition and 5 by hand, of 5 handovers one was not merged: #29, whose issue was closed and continued as #91. Median time from accepted to merged 15:02 min. 63 implement, 122 review and 62 fix sessions, 9 conflicts, no lease loss, no double take. `mac` ran 1.9 sessions at a time on average (peak 4), `server` 1.2 (peak 2). No cost is known: every session ran before the workers reported it.
- Consequence: no figure had to be stored in addition; the report reads the log. The slots are not full on average, so more items or fewer dependencies among them would help more than more slots. The cost is known from the next start of the workers on.
- Issues: #102, #40

## 2026-12-22 The issues that wait for a merged one lose minutes, and a merged item gives no event to retry a write on

- Hypothesis: baseline
- Source: the run on GravionLabs/cartouche, 65 merges on 2026-12-22, as given in #119; `TestAFailedCloseIsTriedAgainByTimeAndNotInALoop` and `TestACloseCutOffByAStopIsDoneAfterTheRestart` in `internal/dispatcher`
- Observation: from the merge into `release/next` to the closed issue in the log it took 134 s in the median and 248 s for one in ten, because a workflow closes the issue and the reader sees it at a later read. A close by the dispatcher cannot rely on the rule that a failed tracker write is tried again after the next event of the item: once merged, an item may get none, and a stop between the request and the call leaves no event at all.
- Consequence: the dispatcher closes the issue after its own merge (`close_issues`, off by default) and wakes the reader. An open close is found in the log on every pass and tried again by time. The other writes keep their rule. Not measured yet: the same time in operation with the setting on.
- Issues: #119, #95

## 2026-12-22 A flaky test on the base hands over work that has nothing to do with it

- Hypothesis: baseline
- Source: the handover comment on GravionLabs/cartouche#194, 2026-12-22 16:25 UTC; the cause as named in #117 and #122; the code of `mergeOutcome` and `result` in `internal/flow`
- Observation: a flaky test had turned `release/next` of GravionLabs/cartouche red. The checks of the pull request of #194 were red as well, and the flow hands an item over at once when both are. Every later item with a red check would have been handed over for the same reason, for as long as the base was red. In the same way one failed session, for example one without a valid result file, ended an item without a second try.
- Consequence: `default` v4. An approved head with red checks on a red base stays in the step `merge` and asks again every 5 minutes, at most `base_timeout_minutes` (default 120); a green head is merged, and a head still red on a green base gets a fix session. A failed session runs once more and counts as the first did; the second failure in a row hands over with both reasons. Not shown yet: v4 has not run on a real repository, so neither how often a base turns green within the time nor how often a second try succeeds is known. The wait does not repair a base and does not run a flaky check again: the app may only read Actions. A flaky test of the pull request alone still costs a fix session.
- Issues: #117

## 2026-12-22 One account limit would have handed over every item its sessions worked on

- Hypothesis: baseline
- Source: the code of `internal/worker`, read for #116; tests with a harness script that prints the limit message. Not seen in a run
- Observation: a session stopped by the limit of its account was reported `failed`, which hands its item over; four slots on one account would hand over four items at once. Two gaps let the account look available again: a session that began before the limit and succeeded after it lifted the mark, and a pull already on its way could take the job the result had just freed.
- Consequence: such a session is `cancelled` and runs again, uncounted from `default` v2 on. The mark holds until the reset time, and the result waits for the pull on its way. The protocol and the flows stay as they are. The third `cancelled` in a row still hands an item over, whatever ended the sessions.
- Issues: #116

## 2026-12-22 A second acceptance needs its own key before a flow can follow a withdrawal

- Hypothesis: baseline
- Source: #118; the keys in `internal/events` and `ObserveItem` in `internal/github`; corrects the consequence of the entry "One key per acceptance cannot express a second acceptance of the same text"
- Observation: `item.withdrawn` was in the log since #45, but no flow followed it: an item whose issue was closed was built, reviewed and merged all the same. Setting the label again gave no event, because the key held only the hash of the text. A withdrawal can also arrive between a merge that was asked for and its call, between the call and its record, and while a session runs or waits for a worker; a changed text gives the withdrawal and the new acceptance in one read.
- Consequence: the key of an acceptance after a withdrawal ends with the position of that withdrawal in the log. The id of the label event, as proposed then, is not needed. `default` v4 hands a withdrawn item over, starts it anew after a new acceptance and waits for what is in flight before it does. The check right before the merge call is in the reaction loop, since a flow decides only on the next event. Not shown yet: a withdrawal on a real repository. One that reaches the log during the merge call itself comes too late and leaves the item merged.
- Issues: #118, #45
## 2026-12-22 What waits for an issue can be counted at its acceptance with few reads

- Hypothesis: baseline
- Source: `GET /repos/GravionLabs/cartouche/issues/210/dependencies/blocking` with the owner's login, read once for #120
- Observation: the route lists the issues that wait directly, six for #210, with an ETag. Each issue in it, and the issue itself, has `issue_dependencies_summary` with the number it blocks, so an issue that blocks none needs no read, and a walk asks only the issues that block others.
- Consequence: the reader counts once, right before the acceptance, at most 20 conditional reads, and the number goes with `item.accepted` into the job. The order is one of the queue, so no flow changes. The number is not counted again and may be old. Not measured yet: how much earlier waiting issues start in operation.
- Issues: #120, #95

## 2026-12-22 A flow that sees one item needs a claim to repair what a repository shares

- Hypothesis: H3
- Source: #122; the handover of GravionLabs/cartouche#194 as described there; the contract fixtures in `testdata/flow/default-v5/`, `TestARedBaseIsRepairedByOneItemWhileTheOtherWaits` and `TestTwoItemsAtTheSameTimeGetOneClaim` in `internal/dispatcher`, against Postgres
- Observation:
  - None of the steps that repaired #194 needed a decision of a person: read the logs, run two checks again, open an issue, give the item back. The result shape `verdict` can say how such a session ended, so the protocol, its schemas and the worker stay as they are.
  - A red base belongs to every item of a repository, and a flow decides from one. Without an answer from outside each waiting item would start a session for the same base.
  - A repair can itself fail. Handing over then would make a red base worse than the wait of v4 for every item in turn, for example with a `gh` login that has expired.
- Consequence: `default` v5 with the role `repair`; v4 is unchanged, since items may already run on it. A flow asks the dispatcher for a claim on a name, the answer is an event of the item, and the flow stays a function of its item and its events. The claim is in the log, without a new table. The repair of a base comes before the wait, and one without a verdict falls back to the wait. An approval of a repair approves no code. Not shown yet: a repair on a real repository, so neither how often one gives an item back nor what it costs is known; the limits of the prompt are rules for the session, which has the rights of the worker's login.
- Issues: #122, #117, #95
## 2026-12-22 Most base commits that GitHub calls failed only had cancelled checks

- Hypothesis: baseline
- Source: the checks of the last 40 commits of `release/next` of GravionLabs/cartouche, read with GraphQL for #126; the handover of GravionLabs/cartouche#210 as given there
- Observation: `statusCheckRollup.state` was `FAILURE` for 23 of the 40. In 18 of them no check had failed, some were `CANCELLED`, because the next merge came before they ended. In 5 a check had failed, in some of them beside a run of the same name that passed. The combined state does not tell these apart. The same query can count the checks by state (`checkRunCountsByState`, `statusContextCountsByState`), over all checks and at a cost of one point.
- Consequence: the base is red only with a check that failed, timed out, could not start or requires action; cancelled, stale and skipped checks alone leave it unknown ([github-app.md](github-app.md)). A red head on such a base gets a fix session instead of a handover or a wait. The head keeps its rule: a cancelled check is not green.
- Issues: #126, #117

## 2026-12-22 A stopped session blocked its branch on one machine only, and nobody saw why

- Hypothesis: baseline
- Source: the fix session of GravionLabs/cartouche#188 on `mac`, 2026-12-22, as described in #132; the code of `internal/worker`; tests with real git repositories
- Observation:
  - A restart cancelled the session after it had committed. The worker kept its worktree on the branch and refused the branch from then on, so the next session failed one second after its lease and the item was handed over. On another machine it would have started. The summary named no cause.
  - Git calls a branch in use also when a rebase or bisect began on it, although HEAD is detached, and `git checkout --detach` refuses during a merge. Detaching a kept worktree with it would have left these cases blocked.
- Consequence: unpushed commits get the local branch `partition/kept/<job>-<lease>` before anything moves, the worktree is detached and stays with its changes, and the branch of the item is reset ([worker.md](worker.md#kept-branches)). Tests stop the worker after each git command that changes something and find every commit again. The summary of a failed preparation names its cause in a fixed sentence, without a path or output of git. The protocol and the flows stay as they are. Nothing removes kept branches and worktrees, so they add up; how many is not known. Not shown yet: a kept branch in operation.
- Issues: #132, #95
## 2026-12-22 GraphQL does not name the old path of a renamed file, and a removed file does not name the head

- Hypothesis: baseline
- Source: #92; the type `PullRequestChangedFile` of the GraphQL schema; `GET /repos/{repo}/pulls/{n}/files` of GravionLabs/skills#1971 and #1974, read with the owner's login; `mergeOutcome` in `internal/flow` and `TestEveryVersionHandsOverAPullRequestThatChangesWorkflowFiles` in `internal/dispatcher`, against Postgres
- Observation:
  - A file moved out of `.github/workflows/` shows in GraphQL only with its new path and `RENAMED`. REST has `previous_filename`.
  - The REST list does not say which commit it is of. The `contents_url` of each file names the head, except for a removed file, where it names a commit of the base. `changedFiles` of GraphQL equals the length of the list (88 and 104, the latter on two pages) at no further cost.
  - `default` v1 to v5 hand an item over at once for a refusal reason they do not know, with the reason and its text, and v5 starts no repair session for it.
- Consequence: the dispatcher refuses the merge itself with the reason `workflow_files`, and no flow version is needed. It costs one REST request per 100 changed files right before a merge. With `close_issues` the merge of a person closes the issue after this refusal, which it did not before; every other merge of a person still closes nothing. On v1 and v2 a handover is final, so such an item does not end as merged. Not shown yet: that GitHub refuses such a merge with the token of the dispatcher, and a handover for this reason on a real repository.
- Issues: #92, #119

## 2026-12-22 A check of the evidence at the protocol would lose the review it judges

- Hypothesis: H3
- Source: #142; `report` in `internal/worker/job.go`, `result` in `internal/dispatcher/server.go` and `leaseLost` in `internal/flow` at 5f32323; the fixtures in `testdata/flow/default-v6/`; `TestEvidenceOfAnotherShapeIsTakenAndJudgedByTheFlow` in `internal/dispatcher`, against Postgres
- Observation:
  - A worker drops a result that is answered with 400 and only logs it. The lease expires and the flow starts the session again. A review counts against no budget, so a shape that an old worker lets pass and a new dispatcher refuses would repeat a review without end and without a trace of its verdict.
  - The schema of `verdict` at 5f32323 allows fields it does not know, and worker and dispatcher pass the result on as it is. So `evidence` goes through an old worker and an old dispatcher unchanged.
  - An old worker tells its session a shape without `evidence`. Only the prompt of the job can ask for it there.
- Consequence: `default` v6 asks for the evidence itself, with the shape, on top of the review prompt of any policy, and judges it; the schema describes the shape and refuses nothing. An approval that does not show every criterion runs the review once more and then goes to a person.
- Not measured yet: the comparison #142 asks for, rounds, time and cost per review of at least 10 items with those before. v6 has not run, so there are no figures, neither for how often an approval lacks its evidence nor for what it costs to take back a change. `partition report` gives the review rounds per item, and the `usage` in `job.result` the time and cost of each review; a later entry has to compare them. Also not shown: that a session on an old worker follows the prompt against the shape it is told, and that the evidence a session gives is true.
- Issues: #142, #135

## 2026-12-22 One day in operation: 79 items merged by two machines without a double take

- Hypothesis: H1, H2
- Source: the store on `server`, read with `psql` in a read-only session, events of 2026-12-22 from 03:39 to 18:12 UTC, while the dispatcher was running; the `gh` call logs of both machines, by worktree `partition-job-<n>`. `mac` had 4 slots and `server` 2 at the end. The day covers several versions of partition and `default` v1 to v5, and includes the runs of the earlier entries of this date
- Observation:
  - Items: 73 of GravionLabs/cartouche and 6 of GravionLabs/delivery-sandbox merged by the dispatcher. Accepted to merged in cartouche: 17:11 min in the median, 40:51 min for one in ten or longer, 2:20:40 h at most.
  - Sessions: 365 ended, 359 of them succeeded, 4 cancelled and 2 failed. By role, with those still running: 179 review, 96 implement, 94 fix. `mac` finished 221 and `server` 144; the peak was 4 and 2 at a time, all slots of each. No session ran from 03:59 to 07:22 and from 08:20 to 08:47.
  - Leases: no two leases of one item overlap. None expired and no result was refused, so the loss of a lease was not seen.
  - Handovers: 11 on 10 items. 4 for a used budget, 4 for a red base, and one each for a cancelled session, a worktree that could not be prepared and the time limit of a session. 3 were given back; 8 items were with a person at the end.
  - Cost: known for 59 of the 365 sessions, 47.40 USD. The others ran before the workers reported it, so this is not the cost of the day.
  - GitHub: the sessions ran at most 491 `gh` commands in an hour (10:00 to 11:00 UTC). All `gh` commands of both machines, with the owner's other work, were at most 1,659 in an hour (12:00 to 13:00 UTC). The counts include commands answered by a local cache.
  - #86 of cartouche has two `item.merge_done` for one merge: a second request was already in the log, and its read found the pull request merged. Only the first names a commit.
- Consequence: H1 holds for a day in operation, except for the lease loss, which is shown in tests only. H2 is not settled: a `gh` command can send several requests, and the `X-RateLimit-*` headers were not recorded per hour. Both stay with #40. A count of `item.merge_done` is not a count of merges; it has to count items.
- Issues: #40, #50

## 2026-12-22 Seq serves TLS itself and is free for one person; its compose file has not run

- Hypothesis: baseline
- Source: #146; [HTTPS](https://datalust.co/docs/https-tlsssl), [raw events](https://datalust.co/docs/posting-raw-events), [retention](https://datalust.co/docs/retention-policies) and [pricing](https://datalust.co/pricing) of Datalust, read on 2026-12-22; the image `datalust/seq:2026.2.17959`, inspected but not started; `docker compose config` on `deploy/compose.logs.yaml`
- Observation:
  - The container serves HTTPS on 443 (UI and API) and 45341 (ingestion only) with certificates in `/data/Certificates`. The image exposes both ports.
  - Events in compact JSON go to `POST /ingest/clef` with the header `X-Seq-ApiKey`. Without the first-run setting that requires authentication, ingestion takes events without a key.
  - The Individual license costs nothing and permits one person to access the web interface. The license terms themselves (PDF) were not read.
  - The pages read name no first-run setting for retention, so the 14 days are a step by hand in the UI.
  - No Seq was started: the permission mode of the session refused it. Not shown: that Seq loads the PEM certificate and key, that the login and the refusal without a key work, that the address check passes inside the image, and the steps of the guide in the UI.
- Consequence: the lookups of #146 hold on paper, so it is built as described. The first start by the owner on `server` is its first real test, before #147 sends to it.
- Issues: #146, #147

## 2026-12-22 A log position does not say what a reader has already seen

- Hypothesis: baseline
- Source: probe on a throwaway Postgres 18, 2026-12-22: a transaction appended and stayed open for 3 s while a second one appended and committed; `internal/store` at commit d1f7829
- Observation: the event with position 2 was visible while the one with position 1 was not, because an identity value is given out before the commit. A reader that goes on from the highest position it saw loses the first. A second table filled by a deferred constraint trigger under one advisory lock gave the positions 1 and 2 in the order of the commits. The reaction loop goes on by `events.position` as well (`NextEventTx`); whether it can skip an event that way, for example a `job.result` and a GitHub event of one item appended at the same time, was not reproduced.
- Consequence: the read side of ADR 0004 (amendment "Read side") resumes from a stream position in commit order. The reaction loop is unchanged.
- Issues: #80, #81

## 2026-12-22 A conditional read of a base needs REST, and the reader judges other data than the merge

- Hypothesis: baseline
- Source: #139; `internal/github` against the fake API
- Observation:
  - The merge reads the checks of the base with GraphQL, a POST that has no ETag, so every read costs points. The check runs and statuses of a commit exist in REST with ETags, and the last green commit and the pull requests of the commits after it come with one GraphQL query over the history.
  - The reader counts the REST answers by state and judges them with the function of the merge. After a re-run `checkRunCountsByState` matches the REST list with `filter=latest`, not `filter=all` ([entry below](#2026-12-22-after-a-re-run-the-counts-of-the-merge-match-filterlatest)). Not shown: that the REST reads answer 304 as long as the base is unchanged; tested against the fake only.
- Consequence: three conditional REST reads per repository and interval, one query per change to red ([github-app.md](github-app.md#the-base)). The first red bases in operation are the check of the 304.
- Issues: #139, #140

## 2026-12-22 After a re-run the counts of the merge match filter=latest

- Hypothesis: baseline
- Source: #139, review of #180; live read of GravionLabs/skills commit da25476c7dd3a036e6361d34353addda76a9f20c (CI, attempt 2)
- Observation: the REST list of check runs gave 3 failure, 15 skipped and 40 success with `filter=all`, and 11 skipped and 28 success with `filter=latest`. GraphQL `checkRunCountsByState` gave FAILURE 0, SKIPPED 11, SUCCESS 28. With `filter=all` a base whose flaky check passed on the re-run stayed red for the reader while the merge saw it green.
- Consequence: the reader lists the check runs with `filter=latest`.
- Issues: #139

## 2026-12-22 A stalled TLS reader holds its connection for 5 s after the write deadline

- Hypothesis: baseline
- Source: `TestAStalledReaderDoesNotDelayTheStop` on a throwaway Postgres 18, 2026-12-22 (Go 1.26, HTTP/1.1)
- Observation: with a reader that takes nothing, a write deadline in the past ended the blocked write of the event stream, but `Serve` returned only 5.1 to 5.3 s later: the close of a TLS connection sends `close_notify` under a deadline of its own of 5 s.
- Consequence: when the dispatcher stops and a write of a stream is in progress, it closes the TCP connection of an HTTP/1 stream; the stop takes under 2 s.
- Issues: #81

## 2026-12-22 A write deadline does not bound a stalled HTTP/2 stream

- Hypothesis: baseline
- Source: review of pull request #179: a raw h2 client against `Serve` that advertises large flow-control windows and reads nothing after its request, about 32 MB of events, Go 1.26
- Observation: with a stream write timeout of 3 s the stream was still open 15 s later, and with a request timeout of 3 s the stop took 8.0 s and `Serve` returned `context deadline exceeded`. In HTTP/2 `SetWriteDeadline` applies to the stream, not to the blocked write of the shared TCP connection.
- Consequence: the dispatcher serves HTTP/1.1 only, so each stream has a connection of its own that the write deadline and the stop can end. Workers negotiate HTTP/1.1.
- Issues: #81

## 2026-12-22 A name constraint limits only its own type of name

- Hypothesis: baseline
- Source: #183; `partition cert ca` probed with Go, OpenSSL 3.5.5 `verify` and NSS `certutil -V` on Linux
- Observation:
  - A CA with a permitted DNS name alone can sign for every IP address, and the other way round. The CA of a name therefore excludes `0.0.0.0/0` and `::/0`, and the CA of an address permits only the DNS tree `partition.invalid`.
  - A DNS constraint also permits the names below it: the CA of `server.lan` can sign for `x.server.lan`.
  - OpenSSL reads a common name that looks like a host name as a DNS name when the certificate has none, so a certificate for `192.168.1.10` with that common name failed under the CA of the address, while Go accepted it. The server certificates have the common name `partition server`.
  - All three verifiers accepted the certificate for the permitted name and refused one signed with the key of the CA for another name or address.
- Consequence: the constraints close both types. Not shown: that Safari, Chrome and Firefox enforce them for a CA installed by hand, and the install and removal steps of the guide on a real device, macOS in particular.
- Issues: #183

## 2026-12-22 An unused quota has no window, and the figures of #40 are recorded

- Hypothesis: H2
- Source: #182; two calls of `gh api rate_limit` 4 s apart; `TestAReportOverThousandsOfEventsAnswersInSeconds` against Postgres 18 on Linux, 16 cores
- Observation:
  - `core` and `graphql`, with use in their windows, named the same `reset` both times. A resource with `used` 0, such as `search`, named a `reset` 4 s later the second time: it is counted from the question.
  - A report over one day with 200 items and 50,000 further events took about 65 ms.
- Consequence: the report takes no window from a reading with `used` 0, which would add one window per reading. The quota per hour (H2) can be measured once dispatcher and workers run this version.
- Issues: #182, #40

## 2026-12-22 A release tags the pushed commit, and `next-version` needs an optional tag prefix

- Hypothesis: baseline
- Source: #176; `versioning/gh-release` and `versioning/create-version-tag` of GravionLabs/ci at v1.31.0; GitVersion 6.8.2 and git-cliff on a local clone with `main` at `8389cfa`
- Observation:
  - `gh-release` checks out the head of the branch, not the commit of the run. A push during the gate would move the tag to a commit that run did not check.
  - Its notes come from `git-cliff --unreleased`, which is empty once the tag exists, as in a run that is run again after its tag.
  - With `tag-prefix: "[vV]"` GitVersion fails on `next-version: 0.1.0`; with `"[vV]?"` it gives 0.1.0, also after the merge of `release/next`, then patch for `fix` and `docs` and minor for `feat`.
- Consequence: `release.yml` tags the pushed commit itself before `gh-release`, writes the notes with `git-cliff --latest` and hands them over as the changelog file.
- Issues: #176
