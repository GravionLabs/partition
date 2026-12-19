# Flows and the reaction loop

A flow decides what follows an event of an item ([ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md)); the reaction loop of the dispatcher hands it the events and stores its decisions. Packages [`internal/flow`](../internal/flow/) and [`internal/dispatcher`](../internal/dispatcher/reactor.go).

## The flow

```go
type Flow interface {
	Name() string
	Version() int
	Subscribes() []string
	Decide(Item, Event, Policy) Decision
}
```

- `Subscribes` lists the event types the flow reacts to. The other events of an item are skipped: its position advances, nothing else changes.
- `Decide` is pure. It calls neither GitHub nor the store, reads no clock and draws no random number; the time comes with the event.
- A `Decision` holds the next step (the same step for no change), the new state of the flow (absent leaves it), the jobs to enqueue, the actions and the events to append.
- A job is a session: role, prompt, ref, base, tier, harness, model, result schema, required tags, user, and whether it counts against the budget.
- Actions: `merge` (pull request, head, gates), `handover` (reason), `mirror` (step).
- Every item starts in step `new`.

`Item`, `Event`, `Policy` and `Decision` are JSON, described by the schemas in [`schema/flow/`](../schema/flow/).

## Registry and versions

A registry maps a name and a version to a flow; `flow.Builtin()` holds `default` v1. A new item starts on the latest version of the configured flow. The store keeps flow name and version per item, and the loop always calls that version: an item finishes on the version it started with. An item on a version that is not registered is not advanced; the loop logs it.

## Gates

Gates are named functions over facts (head, conclusion of its checks, approved commit); flows and the policy refer to them by name.

| Gate | Holds when |
| :-- | :-- |
| `checks-green` | the checks of the head ended `success` |
| `approved-commit` | a review approved the head |

## The default flow

`default` v1 reacts to `item.accepted`, `job.result`, `job.lease_lost`, `pull_request.head_changed`, `checks.completed` and `pull_request.closed`. It mirrors the rules of ADR 0029 of GravionLabs/skills without importing its code.

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `item.accepted` | `implement`: a session on the new branch `agent/<n>-delivery` from the base, result `pull_request` |
| `implement` | result with a pull request | `review`: a session detached at the head, strong tier, result `verdict` |
| `review` | verdict `changes` | `fix`: a session on the branch of the pull request with the findings, result `commits` |
| `fix` | result with a head commit | `review` of that commit |
| `review` | verdict `approve` of the head | `merge`, with the action `merge` and the gates `checks-green`, `approved-commit`; the merge itself is #48 |
| `review` | verdict `approve` of an older commit | `review` of the head |
| `review` | verdict `approve` after the checks of the head failed | `fix` |
| `merge` | `pull_request.head_changed` | `review` of the new head |
| `merge` | `checks.completed` with a failure | `fix` |
| any but `handover` | a session that ended `failed` or `cancelled`, an unreadable result, `pull_request.closed` of its pull request | `handover` |

- **Budget.** At most 5 worker sessions per item; reviews are not counted. From the 4th session on, a session runs on the strong tier. The 6th is never started: the item is handed over instead.
- **A lost lease** enqueues the same session again, as a new job that counts. Lease expiry discards the job, so only the flow decides whether a session runs again.
- **A handover is final**: no event moves the item again.
- Every change of the step appends `item.step_changed` and mirrors the step.
- The prompts are policy. The defaults are [`internal/flow/prompts/`](../internal/flow/prompts/); `{repo}`, `{item}`, `{base}`, `{branch}`, `{pull}`, `{head}` and `{findings}` are replaced.

## The reaction loop

The loop waits on `LISTEN partition_events` and sweeps every 30 s in case a notification was lost. For each item with an event after its processed position it calls `Decide` for each event in order.

- **One transaction per event**: the step change, the enqueued jobs, the appended events and the new processed position. A failure enqueues nothing, and the event is handled again.
- **One goroutine per item**: the transaction holds the advisory lock of the item, so events of an item are never decided twice or out of order.
- **Every decision is checked** (`flow.Check`): a step, at most one job, the budget, known actions and gates. A decision that breaks a rule is not stored.
- **Actions become events** in the same transaction: `merge` gives `item.merge_requested`; `handover` and `mirror` give `tracker.write`.
- **Tracker writes happen after the commit.** Once the item has caught up, the loop does every `tracker.write` without a `tracker.write_done`, under the item's lock, and appends `tracker.write_done` or `tracker.write_failed` with the error. No transaction is open during a tracker call: the lock is held on a connection of its own (`HoldItem`), so a slow tracker is not cut off by the query timeout, and each outcome is recorded in its own transaction right after its call, so a later failure never rolls back the record of a write GitHub accepted. A failed write is tried again after the next event of the item that is not itself the outcome of a write, never in a loop and never lost silently.

Events the loop writes, all with the source `dispatcher`:

| Type | Key |
| :-- | :-- |
| events of a decision, e.g. `item.step_changed` | `flow/<repo>#<n>/<position>/<key of the flow>` |
| `item.merge_requested` | `merge/<repo>#<n>/<position>` |
| `tracker.write` | `write/<repo>#<n>/<position>/<index of the action>` |
| `tracker.write_done` | `done/<key of the write>` |
| `tracker.write_failed` | `failed/<key of the write>/<position of the last handled event>` |

The tracker adapter of GitHub adds the label `agent:handover` and one comment with the reason ([github-app.md](github-app.md)); an issue has no status, so `mirror` writes nothing there.

## Configuration

Until the policy comes from configuration (#47), the `flow` section of the dispatcher's configuration starts the loop with the default policy:

```json
{ "flow": { "user": "owner", "base": "release/next" } }
```

| Field | Meaning |
| :-- | :-- |
| `name` | the flow new items start on, default `default` |
| `user` | the user whose workers take the jobs |
| `base` | the branch the work is meant for |

Without the section, events are stored and nothing reacts. Without a `github` section, every tracker write is recorded as failed.

## Fixtures

The contract tests and the table tests read JSON from [`testdata/flow/<name>-v<version>/`](../testdata/flow/), so a flow in another language can run the same fixtures:

| File | Holds |
| :-- | :-- |
| `policy.json` | the policy of every test |
| `contract.json` | items in every step, at and below the budget, and a sample of every subscribed event |
| `sequences.json` | an item and events, each with the decision it gives |

Every registered flow must pass: every subscribed event in every step gives a decision that keeps the rules; a handover is final; no decision enqueues two jobs of one item; the budget is never exceeded; replaying the same events gives the same decisions.

The fake tracker and code host of [`internal/fake`](../internal/fake/) let the loop run end to end against the store without GitHub.
