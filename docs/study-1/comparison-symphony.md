# Comparison with OpenAI Symphony `SPEC.md`

Baseline: [`SPEC.md`](https://github.com/openai/symphony/blob/be10a1b79df723d6d7612b5651c8522704dafb2e/SPEC.md) Draft v1 at `openai/symphony@be10a1b` ([research log](research-log.md)). Ours: [`schema/workflow.schema.json`](https://github.com/GravionLabs/partition/blob/study-1/schema/workflow.schema.json), the loader and the prompt rendering in `src/workflow/`. Section numbers (§) are those of `SPEC.md`.

## Policy: prose or structure (§2.2)

| Topic            | Symphony                                                                                                            | Ours                                                                                                                                                   |
| :--------------- | :------------------------------------------------------------------------------------------------------------------ | :----------------------------------------------------------------------------------------------------------------------------------------------------- |
| Delivery policy  | a non-goal: logic for tickets, pull requests and comments lives in the workflow prompt and the agent tooling (§2.2) | declared as `stages`, `gates`, `limits`, `humanGates`, `triage`; prose holds only the task of a role                                                   |
| Checks           | none declared                                                                                                       | gate scripts with five result words and exit codes (ADR 0012 of GravionLabs/skills; planned, not yet written)                                          |
| Merge            | the agent merges with `gh pr merge` after the `land` skill; no binding to a reviewed commit                         | planned: `merge-approved <pr> <sha>` merges only the reviewed head, after `verify-verdict` and `guard`; `deliver-loop` does this today in its own code |
| Human gate       | a change of the tracker state                                                                                       | `humanGates` and the gate word `owner`                                                                                                                 |
| How far it holds | the whole policy is checked by nobody                                                                               | the static policy is declared; 20 rules of the control flow still need code, 6 of them at 4 gates ([gaps](gaps.md))                                    |

## File format (§5)

| Section               | Symphony                                                                        | Ours                                                                                         | Verdict | Reason                                             |
| :-------------------- | :------------------------------------------------------------------------------ | :------------------------------------------------------------------------------------------- | :------ | :------------------------------------------------- |
| §5.1 discovery        | explicit path, else `WORKFLOW.md` in the working directory                      | `loadWorkflow(path)`; no default path                                                        | changed | no command line yet; the runner (#5) would decide  |
| §5.2 format           | optional frontmatter, rest is the trimmed body; non-map is an error             | the same; a byte order mark and CRLF are accepted; unterminated frontmatter is a parse error | adopted |                                                    |
| §5.2 body             | one prompt template                                                             | sections `## role: <name>`, one per role and one for the continuation                        | changed | several roles have several tasks                   |
| §5.3 unknown keys     | SHOULD be ignored                                                               | an error at every level; only `x-` keys are allowed                                          | changed | see below                                          |
| §5.4 strict rendering | Liquid-compatible; unknown variable and filter fail                             | the same, and a documented subset only (tags `if`, `for`; filter `join`)                     | changed | a port in another language renders the same files  |
| §5.4 variables        | `issue`, `attempt`                                                              | `issue`, `attempt`, `stage`, `role`, `round`, `findings`, `mergedMeanwhile`, `feature`       | added   | roles need what the loop builds into its task text |
| §5.4 empty body       | a default prompt MAY be used                                                    | every role needs its section; a missing one is an error at load                              | changed | no prompt that is not in the file                  |
| §5.5 error classes    | `missing_workflow_file`, `workflow_parse_error`, `…_not_a_map`, template errors | the same, plus `workflow_schema_error` with every violation and its JSON pointer             | added   | a schema finds more than one error                 |
| §5.5 template errors  | fail only the run attempt                                                       | the same                                                                                     | adopted |                                                    |
| §6.2 reload           | REQUIRED, last known good configuration stays                                   | not built                                                                                    | open    | belongs to the runner (#5)                         |

### Top-level keys of Symphony (§5.3)

| Symphony key | Ours                    | Verdict  | Reason                                                                                                                                                                                                                     |
| :----------- | :---------------------- | :------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tracker`    | `tracker`               | changed  | GitHub only; GitHub issues are open or closed, so the stage is a label (`stagePrefix`) instead of `active_states` and `terminal_states`; `required_labels` became `dispatch.labels` and `excludeLabels`; no `provider` map |
| `polling`    | none                    | rejected | how often an executor reads the tracker is no delivery policy; `deliver-loop` reads when an issue ends                                                                                                                     |
| `workspace`  | none                    | rejected | not declared yet; a gap (N14 of the [gap list](gaps.md))                                                                                                                                                                   |
| `hooks`      | `gates` (checks only)   | changed  | hooks are shell around the workspace; gates are commands with result words and failure rules. There is no setup or cleanup hook                                                                                            |
| `agent`      | `limits`, `concurrency` | changed  | `max_concurrent_agents` is `concurrency.maxSessions`; retries are bounded and declared; `max_turns` has no counterpart                                                                                                     |
| `codex`      | `roles`                 | changed  | per role harness (`claude`, `copilot`), tier or model, effort and tool rules; no sandbox or approval settings                                                                                                              |

### Our top-level keys

| Our key        | Symphony counterpart                                                                | Verdict |
| :------------- | :---------------------------------------------------------------------------------- | :------ |
| `version`      | none (the specification carries "Draft v1")                                         | added   |
| `tracker`      | `tracker` (§5.3.1)                                                                  | changed |
| `stages`       | none; the states belong to the tracker (§7)                                         | added   |
| `results`      | none; a turn ends, the tracker state says the rest (§7.1)                           | added   |
| `roles`        | `codex` (§5.3.6), for one role                                                      | changed |
| `gates`        | none; `hooks` (§5.3.4) are the nearest                                              | added   |
| `limits`       | `agent.max_turns`, `max_retry_backoff_ms`, `codex.turn_timeout_ms` (§5.3.5, §5.3.6) | changed |
| `humanGates`   | none                                                                                | added   |
| `triage`       | none                                                                                | added   |
| `concurrency`  | `agent.max_concurrent_agents`, `…_by_state` (§5.3.5, §8.3)                          | changed |
| `continuation` | none; the continuation guidance is not part of the file (§7.1)                      | added   |

## State machine and scheduling (§7, §8)

| Topic                                     | Our schema declares                                  | Stays behavior of the runner (#5)                   |
| :---------------------------------------- | :--------------------------------------------------- | :-------------------------------------------------- |
| claim states (§7.1)                       | nothing                                              | claimed, running, retry queued, released            |
| tracker states and workflow states (§7.1) | `stages` and their transitions, kept in labels       | calling the gate `stage`                            |
| run attempt phases (§7.2)                 | nothing                                              | all; `timed out` and `failed` have no `on` key (N6) |
| turns on one thread (§7.1, §7.3)          | `continuation` (section and maximum)                 | detecting a session without a result                |
| idempotency and recovery (§7.4)           | nothing                                              | recovery from labels and review marks (N2)          |
| poll loop (§8.1)                          | nothing                                              | all                                                 |
| candidate selection and order (§8.2)      | `dispatch` labels; the rest in the gate `next-issue` | calling the gate                                    |
| concurrency (§8.3)                        | per base branch, across repositories, sessions       | slots; the merge lock (N10)                         |
| retry and backoff (§8.4)                  | `limits.retry` for gates, `harnessWaitsMinutes`      | timers; what ends a run                             |
| reconciliation, stall detection (§8.5)    | `limits.sessionMinutes` only                         | stall detection, stop on a changed tracker state    |
| startup cleanup (§8.6)                    | nothing                                              | all                                                 |

## Unknown keys, retries, continuation

| Rule         | Symphony                                                                                    | Ours                                                                               | Why                                                                                    |
| :----------- | :------------------------------------------------------------------------------------------ | :--------------------------------------------------------------------------------- | :------------------------------------------------------------------------------------- |
| unknown keys | SHOULD be ignored, for forward compatibility (§5.3)                                         | error; `x-` keys are extensions                                                    | a misspelled limit or gate must not silently mean "default": two executors would drift |
| retries      | exponential backoff, capped delay, no maximum number of attempts (§8.4)                     | `limits.retry.max` and a list of waits; fix rounds and review attempts are numbers | an unbounded retry spends tokens and never reaches the owner                           |
| continuation | guidance to the running thread, not the task again (§7.1); the text is not in `WORKFLOW.md` | a declared section and maximum; the text comes only from the file                  | what an agent is told is policy                                                        |

## Reference algorithms and tests (§16, §17)

| Symphony                                                         | Here                                                                                                  |
| :--------------------------------------------------------------- | :---------------------------------------------------------------------------------------------------- |
| §17.1 missing file, invalid YAML, non-map                        | covered: [`test/workflow/load.test.ts`](https://github.com/GravionLabs/partition/blob/study-1/test/workflow/load.test.ts) with `test/fixtures/workflow/` |
| §17.1 defaults                                                   | covered: loader fixtures                                                                              |
| §17.1 `tracker.kind`                                             | covered by the schema (`github` only)                                                                 |
| §17.1 renders `issue` and `attempt`                              | covered: [`test/workflow/prompt.test.ts`](https://github.com/GravionLabs/partition/blob/study-1/test/workflow/prompt.test.ts)                            |
| §17.1 unknown variable fails                                     | covered: prompt fixtures                                                                              |
| §17.1 path precedence                                            | not applicable yet: the loader takes a path                                                           |
| §17.1 reload, last known good                                    | #5                                                                                                    |
| §17.1 `$VAR`, `~`, provider keys, `codex.command`, per-state map | no counterpart in our schema                                                                          |
| §16.1 to §16.4 (startup, tick, reconcile, dispatch)              | #5; #4 only reads stages and limits                                                                   |
| §16.5, §16.6 (attempt, exit, retry)                              | #5                                                                                                    |
| §17.2 to §17.8                                                   | #5 and #6, see [conformance profiles](conformance.md)                                                 |

#4, #5 and #6 are on hold since the [gap list](gaps.md) met the first exit criterion; the rows say where the work would belong.
