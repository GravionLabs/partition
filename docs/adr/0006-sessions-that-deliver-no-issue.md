# ADR 0006: Sessions that deliver no issue

- Status: Accepted
- Date: 2026-12-22
- Issues: #135, #137
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md)

## Context

Every session belongs to an item: a repository and the number of an accepted issue. Some work has no accepted issue to deliver: looking at a red base (#140), trying out the merged result (#141), turning repeated findings into proposals (#152), preparing an issue (#154). This ADR calls such work a **task** and decides how it is stored, started, leased and ended. #138 builds it; what each kind of task does is decided in its own issue.

The number 0005 is taken by an ADR in an open pull request, so this one is 0006.

## Decision

A task is stored and run like an item, apart from it by a **kind** in every key. A flow with one session decides it. The reaction loop, jobs, leases, fencing tokens and budgets stay one mechanism.

### Identity

| Option | For | Against |
| :-- | :-- | :-- |
| **A column `kind` (`issue`, `task`) in the keys of items, leases and events; tasks have numbers of their own** | one mechanism; the guard against double takes covers tasks as it is | every query by item has to carry the kind |
| Tables of their own for tasks | items stay untouched | event log, reactor, leases and expiry exist twice or take a union everywhere |
| Task numbers from a reserved range of the issue number | no migration | a magic range; a forgotten check writes to a real issue |
| The task of an issue uses the row of that issue | no new identity | the task takes the flow, step, budget and lease that the later delivery needs; a task of no issue has no row |

**Decision:** the column. The primary key of `items` becomes `(repo, number, kind)`. Task numbers come from one sequence `task_numbers` for all repositories. A task is written `owner/repo#task-7`, an issue stays `owner/repo#7`.

That name keeps what is derived from it apart without a further rule: the keys of the dispatcher (`flow/…`, `write/…`, `timer/…`, `claim/…`), the advisory lock `item:<ref>`, and the prefix `<repo>#<n>/` that `LatestPerSubject` reads. In Go, `store.ItemRef` gets a kind whose zero value means `issue`, so a reference built from a GitHub number stays what it is today.

A task about an issue, as in #154, names that issue in its input. It never shares the reference of that issue.

### Decisions

| Option | For | Against |
| :-- | :-- | :-- |
| **A flow per kind of task, with one session, chosen by its name** | one shared implementation; contract tests apply; a task finishes on the version it started with | each kind is a registered name |
| One flow `task` that reads the kind from the policy | one name | every kind shares one version, and its differences become configuration |
| The dispatcher starts and ends the session itself | least code at first | reruns, budget and lost leases are written a second time |

**Decision:** a flow per kind, all from one implementation. The kind of a task is the name of its flow. Steps: `new`, `running`, then `done`, `failed` or `dropped`, which are final.

- The flow enqueues one session at a time, with the role named after the kind.
- A lost lease runs the session again; it counts against the budget, 3 sessions by default.
- A cancelled session runs again without counting, at most `MaxCancelled` (3) in a row.
- A session that failed ends the task as `failed`. It is not run again: it may have written to GitHub already, and a second run could write it twice. A new cause starts a new task.
- When the limit is reached the task ends as `failed`. The reason is in the log. There is no handover and no label.

A task flow is marked as such. `partition.yaml` refuses it in `flows`, so no route gives it to an issue.

The policy of a task comes from the configuration: user and base from the entry of `repos`, harness, tier, prompt and budget from the settings of its kind, with built-in defaults. It is stored with the task at its first decision, as an item stores the policy of its acceptance. A repository that is not configured ends the task as `failed`.

### Start

One call of the store starts a task, in one transaction: take a number, append `task.requested` with the source `dispatcher`, and write the row with the flow, its latest version and the step `new`. The payload holds the kind, the cause, the input of the prompt and the tags the worker needs. Unlike an item, a task has its row before the first decision, so `Reactor.step` needs no `item.accepted` for it.

Two callers exist:

- **The dispatcher, on an event** such as `base.red` or a label. Which event starts which kind is code of the dispatcher, not of the task's flow.
- **A command**, `partition task start <kind> <owner/repo>`. It writes to the database as `partition item resume` does; the running dispatcher goes on with it.

**The same cause starts one task.** The key of `task.requested` is `task/<repo>/<kind>/<cause>`, and `(source, key)` is unique already. A second start finds the key, rolls back and returns the first task. A caller on an event builds the cause from the change itself, for example the red commit, or the issue and the hash of its body. The command has no change to name: without `--cause` it returns the task of that kind and repository that has not ended, else it starts one with its number as the cause, under a lock on repository and kind. The options were a unique column in a table of tasks, which is a second guard beside the log, and no dedupe for the command, which starts two sessions when a command is repeated.

Of `refine` (#601) the task meant without `--cause` is the one of the same issue that has not ended: two issues are two tasks.

A caller may drop a task that no worker has taken yet: it appends `task.dropped`, the flow asks for `drop_job`, and the task ends as `dropped`.

### Session and result

The protocol and the workers stay as they are.

- `item` of the session is `task-<n>`; the protocol takes any string there.
- `ref` is `agent/task-<n>`, a branch origin does not have, so the worktree starts at the head of the base. Naming the base itself would reset the local base branch and fail when a person has it checked out.
- The result has the shape `verdict`: `approve` with no finding, `changes` with findings; `commit` is the commit the session looked at.

| Option | For | Against |
| :-- | :-- | :-- |
| **The existing `verdict`** | no new schema, no change of workers | "approve" reads oddly for a task that only reports |
| A new shape `report` | says what it is; room for links to what was written | a new schema, a new worker on every machine before the first task |
| Only the summary | nothing to check | a flow cannot tell "found nothing" from "found faults" |

**Decision:** `verdict`. Both values end the task as `done`.

**Note of 2026-12-23** (#237, [ADR 0009](0009-what-partition-may-change-about-itself.md)): the kind `observe` returns the new shape `report` instead, at most 3 entries with fixed fields, since the dispatcher later writes issues from them and a verdict cannot carry them. The other kinds keep `verdict`. A worker of an earlier version does not know the shape and ends such a session as `failed` with that reason.

### Rights

A task pushes nothing and merges nothing.

- The dispatcher enforces its own side: the decision of a task flow may hold no `merge`, `read_pull`, `handover`, `resume`, `mirror` or `close`, and no `Tracker` or `CodeHost` call is made with the reference of a task. A write about an issue names that issue in the action.
- **The session is not fenced.** It runs with the login of the worker, so "pushes nothing" and the limits below are rules of its prompt. Fencing would need a token per session with fewer rights; that is not part of this decision.

**Note of 2026-12-28** (#1149): the action `mirror` is gone ([ADR 0004](0004-events-dispatcher-workers-and-jobs.md#adapters)), so no decision holds one.

Each kind of task names what it may write, in its flow and its prompt:

| Kind | May write |
| :-- | :-- |
| the first task of #138, which only answers | nothing |
| red base (#140) | one bug issue, or a comment on the open issue of the same fault |
| acceptance (#141) | bug issues, or comments on open ones |
| learn (#152) | at most 5 issues with proposals |
| plan (#154) | one comment on the planned issue, replaced on a further run; the dispatcher, not the session, removes the label that asked for it |
| refine (#601) | nothing; it returns a version of one issue: title, body, blockers and questions |
| observe (#237) | nothing; it returns a report |
| candidate (#294) | nothing; it returns a report of what works |
| project review (#518) | nothing; it returns a report that a second session checks, in a flow of its own with two sessions and the steps `investigate` and `check` in place of `running` |

**Note of 2026-12-27, proposed** (#529, [ADR 0020](0020-held-back-scenarios-and-acceptance-by-itself.md#what-changes-in-other-adrs)): an acceptance that is given held-back scenarios writes nothing and returns a report, from which the dispatcher writes the issues. The dispatcher also starts an acceptance by itself when a Feature is done, where the repository switches that on.

**Note of 2026-12-27** (#1140): a session reports and the dispatcher writes. The `repair` session of an item, which is no task, wrote issues and comments about faults that are not of its change by itself; now it reports them in `faults` of its result, and the dispatcher writes them with the code it has for `candidate`. `acceptance`, `red-base` and `learn` are to follow if they stay; until then the table holds for them.

A new kind adds its row in the pull request that adds it. No task ever sets `ready` or the accept label, or changes the body of an issue.

**Note of 2026-12-28** (#1141): what the code does where the text above says otherwise. `sync` and `onboard` push, so "a task pushes nothing and merges nothing" does not hold for them: `sync` pushes its own branch, and the dispatcher merges its pull request once another session approved it; `onboard` pushes its own branch and merges nothing. `learn` writes nothing: it returns proposals, and the dispatcher writes the issues. The table lacks these kinds:

| Kind | May write |
| :-- | :-- |
| sync (#447) | the merge of the default branch and its fixes on its branch `partition/sync-…`, and one pull request into the release branch; the dispatcher merges it |
| onboard | the branch of the session and one pull request, which no flow reviews or merges |
| refine-answers | nothing; it returns the new texts of a refine run |
| breakdown | nothing; it returns proposed issues that a second session checks, and the dispatcher may write them as sub-issues |
| release-check | nothing; it returns a report per point, from which the dispatcher writes proposals |

**Note of 2026-12-27, proposed** (#535, [ADR 0021](0021-triage-of-outside-issues-signals-and-dependency-updates.md#what-changes-in-other-adrs)): a kind `triage` writes nothing and returns fixed fields; the dispatcher writes one comment on the new issue of an author without write access. Its session has no tools.

**Note of 2026-12-24, proposed** (#507, [ADR 0013](0013-issues-are-refined-together.md#what-changes-in-other-adrs)): this stays true of every task and session. The dispatcher, however, may write the version of an issue that a session made and a person released, with the ready mark and the accept label.

**Note of 2027-01-01, proposed** (#1387, [ADR 0025](0025-a-clear-refinement-is-written-without-a-person.md#what-changes-in-other-adrs)): this stays true of every task and session. The dispatcher also writes a version without open questions that no person released, but then sets neither the ready mark nor the accept label.

### Order

A task has the priority 4, the last one River has; fix and repair have 1, review 2, implement 3.

`ClaimJob` orders by priority first, and the hour after which a job goes by age counts only within one priority. So priority 4 alone waits for ever while there is other work.

| Option | For | Against |
| :-- | :-- | :-- |
| Priority 4 with no further rule | simplest | a task can wait for ever |
| **A task that has waited for an hour is ordered as priority 3, by age** | stays behind fixes and reviews; cannot be passed by newer implement sessions | while fixes and reviews never pause it waits, as an implement session does today |
| A task that has waited for an hour goes first | a hard bound | it goes before the fixes and reviews of work that has begun |
| A slot reserved for tasks | predictable | a slot idles when there is no task |

**Decision:** the second.

### Report

`partition report` shows tasks in a section of its own: per kind the sessions, their cost, lost leases and stopped sessions, and the tasks by outcome. The items and their totals count only the kind `issue`, so their figures stay as they were. The figures per worker count every session, as a task takes a slot like any other.

One option was to mix tasks into the totals with a role of their own; it changes what "cost of the items" means from one period to the next.

## What assumes an issue number

The migration and #138 have to carry the kind through all of these.

**Tables**

| Table | Today | With kind |
| :-- | :-- | :-- |
| `items` | `repo`, `number` | `kind` |
| `leases` | `item_repo`, `item_number` | `item_kind` |
| `events` | `item_repo`, `item_number`, checked to be both set or both empty | `item_kind`; it means nothing for an event of no item |
| `river_job` | `args` with `repo` and `number` | `args.item_kind` (`Kind()` of `SessionArgs` is River's) |

**Indexes**

| Index | With kind |
| :-- | :-- |
| primary key of `items` `(repo, number)` | `(repo, number, kind)` |
| `leases_live_item` `(item_repo, item_number)`, unique | `(item_repo, item_kind, item_number)` |
| `events_item` `(item_repo, item_number, position)` | `(item_repo, item_kind, item_number, position)` |

The other indexes and the trigger `events_append_only` name no item.

**Functions and types**

| Where | What |
| :-- | :-- |
| `internal/store/events.go` | `ItemRef`, `String`, `ParseItemRef`, `appendEvent`, `scanEvent`, `scanRef`, `eventsAfter`, `NextEventTx`, `LastNamedTx`, `LatestPerSubject`, `OpenRequests`, `OpenWrites` |
| `internal/store/items.go` | `getItem`, `PutItem`, `MarkProcessed`, `ItemsBehind`, `LockItem`, `HoldItem` |
| `internal/store/jobs.go` | `SessionArgs`, `EnqueueJob` (sets `item` of the session), `HasOpenJobTx`, `DropJobTx`, `claim`, `lockLive`, `refuseResult`, `complete`, `AppendSessionEvents`, `ExpireLeases`, `Lease` |
| `internal/store/report.go` | `Records`: sessions and active items |
| `internal/dispatcher` | `Reactor.step`, `decide`, `act`, `write`, `claim`, `waiting`, `fireTimers`, `Resume` (issues only), the `Tracker` interface, and the helpers that pass an `ItemRef` on (`ProcessItem`, `pending`, `merge`, `readPull`, `withdrawnSince`, `closeForPerson`, `closeWaits`, `closeTried`, `appendTx`) |
| `internal/flow` | `Item.Number`, the placeholder `{item}`, `ownBranch` (issues only) |
| `internal/report` | the maps by `ItemRef`, the totals, the sort and `owner/repo#n` in Markdown |
| `internal/github`, `internal/events`, `internal/fake`, `cmd/partition item resume` | they make or take references of issues only and stay so |
| `internal/worker` | takes `item` as a string; `run.started` still calls its subject an `issue`, with the id `task-<n>` |

**Migration.** One new file with the next free number, run with the dispatcher stopped. The three columns are added as `NOT NULL DEFAULT 'issue'` with a check for `issue` and `task`, so every existing item, lease and event is of the kind `issue`. A constant default rewrites no row and does not fire the append-only trigger. The primary key and the two indexes are built anew, and `task_numbers` is created. Jobs in the queue are not rewritten: a job without `item_kind` is an issue's, in SQL and in Go. An item in work goes on where it was.

## What this extends in ADR 0004

- **Events:** an event of an item has a kind; `task.requested` and `task.dropped` are new events of the dispatcher.
- **Reactions:** the events of a task are handed to its flow as those of an item are.
- **Jobs:** sessions are no longer only implement, review, fix and merge of an item; a lease is one per item or task; priority 4 and its aging rule are added.
- **An exchangeable flow:** there are task flows, which routes do not choose.
- **Adapters:** the tracker and the code host are never called with a task.

## Consequences

- #140, #141, #152 and #154 share one way to run a session and need no migration of their own.
- A query that forgets the kind mixes a task with the issue of the same number. #138 tests both with the same number in one repository.
- Displays of the read side (#80, #81, #89) have to name the kind of what they list.
- Every task leaves a local branch `agent/task-<n>` in the clone of its worker.
- What a task writes to GitHub rests on its prompt, not on its rights.

## Alternatives

The options of each point are in its section. A scheduler outside the dispatcher that runs the harness itself was not considered further: it would have no lease, no budget, no account limit and no place in the log.
