# How partition is designed

partition takes ready GitHub issues and delivers them as reviewed, merged code, with the coding agents of several machines at once. A dispatcher holds the state of every issue. [Workers](../GLOSSARY.md#worker) run the [sessions](../GLOSSARY.md#session): implement, review, fix.

It is an **event-driven multi-user, multi-agent system**: everything that happens is an event in one log. The dispatcher merges only the commit its own review approved.

## Roles and what each needs

There are two roles. One machine can have both.

| | Dispatcher host | Worker machine |
| :-- | :-- | :-- |
| How many | one | at least one, any number |
| Runs | the dispatcher and the store | `partition worker` and its sessions |
| Operating system | Linux is what the guides use | Linux or macOS |
| Reachability | serves HTTPS that every worker can reach; reaches GitHub | reaches the dispatcher over HTTPS and GitHub |
| Tools | Docker for Postgres; a GitHub App or token | `git`, `gh`, Claude Code, what the builds need |

partition is young. The tried setup is one local network, one user, Claude Code and GitHub. Access from outside that network, such as to the web app, is [not built yet](running.md#not-built-yet).

## The parts

| Part | Where | What it does | Needed |
| :-- | :-- | :-- | :-- |
| Dispatcher, `partition dispatch` | dispatcher host | Reads GitHub or takes webhooks, runs the flows, hands out jobs with leases, merges approved commits | yes |
| Store, Postgres + River | dispatcher host | Event log, items, jobs, leases, users, workers | yes |
| Worker, `partition worker` | worker machine | Pulls jobs for its user, runs each session (`claude -p`) in a git worktree, reports events and the result | yes, at least one |
| [Web app](web-app.md#web-app) | a browser, served by the dispatcher | Shows what runs, waits and needs a person; settings, slot limits, hand-over | optional |
| [Sign-in](web-setup.md#sign-in-keycloak) | an identity provider such as Keycloak | Signs people in for the web app | needed for the web app |
| [Log viewer](logs.md#logs-seq) | Seq | Takes the log lines and events | optional |
| [MCP server](watching.md#ask-from-a-coding-agent), `partition mcp` | a machine of a person | Lets a coding agent ask for the state; changes nothing | optional |
| [Notifier](watching.md#notifications) | in the dispatcher | Sends a message when an item needs a person or a worker is silent | optional |

## Why

Without partition, every person runs an own loop of agents:

- Two loops can take the same issue.
- Work is split between machines by hand. Nothing sends an item to the machine that can do it (macOS signing, Linux) or has a free slot.
- Agents only act when a loop asks them. A review or a fix has to be polled into them.
- Polling shares one GitHub quota (5,000 REST requests an hour) per login.

The answer is one event log. GitHub, workers and sessions write events. The flow of an item reacts and creates jobs. Workers of any user pull the jobs they can take.

## Principles

| Principle | What it means |
| :-- | :-- |
| Events, not polling | Every change is an event in the log of the store. |
| Agents react to events | A flow subscribes to event types (`item.accepted`, `job.result`, `checks.completed`) and creates jobs. No agent polls. |
| Multi-user in the model | Users, workers, harness accounts and rights are in the data model and the protocol. A further user needs no protocol change. |
| One authority | The store holds the state of every item. Trackers and code hosts are adapters; GitHub is the first. |
| Started by you | By hand or as services of your account. partition installs no service and no timer. |

## Architecture

A part with the stereotype «optional» is not needed, «later» does not take part yet, every other one is needed. Workers push branches and open pull requests with the login of their user.

![Component diagram from top to bottom: GitHub, then the dispatcher host with dispatcher and store, then the worker machines with their workers.](https://gravionlabs.github.io/partition/pictures/diagram-parts-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-parts-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-parts-dark.png). Source: [parts.uml.yaml](diagrams/parts.uml.yaml).

The optional parts around the dispatcher:

![Component diagram of the optional parts: web app and MCP server of a person, sign-in, log viewer and notifier beside the dispatcher, and a receiver of messages.](https://gravionlabs.github.io/partition/pictures/diagram-parts-optional-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-parts-optional-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-parts-optional-dark.png). Source: [parts-optional.uml.yaml](diagrams/parts-optional.uml.yaml).

## Events and reactions

![Sequence diagram: GitHub, the event log, the flow, the job queue and a worker, from the accepted item over implement, review and fix to the merge.](https://gravionlabs.github.io/partition/pictures/diagram-events-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-events-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-events-dark.png). Source: [events.uml.yaml](diagrams/events.uml.yaml).

The messages in their order:

1. GitHub → Log: item.accepted
2. Log → Flow: event
3. Flow → Queue: job implement
4. Worker → Queue: pull
5. Queue → Worker: job + lease
6. Worker → Log: session events
7. Worker → Log: job.result
8. Log → Flow: event
9. Flow → Queue: job review
10. Worker → Queue: pull
11. Queue → Worker: job + lease
12. Worker → Log: verdict: changes
13. Log → Flow: event
14. Flow → Queue: job fix, review
15. Worker → Log: verdict: approve
16. Log → Flow: event
17. Flow → Log: merge requested
18. Log → GitHub: merge approved commit

**How events arrive.** A reader with the token of a GitHub App turns GitHub changes into events. Workers and sessions report in the [agent-events](https://github.com/GravionLabs/agent-events) format, which [poimen](https://github.com/GravionLabs/poimen) and other displays can read too.

| Way | Needs |
| :-- | :-- |
| Reader (default) | nothing reachable from outside |
| `github.ingress: deliveries`, webhooks read from the [delivery log](github-app.md#the-delivery-log) of the app | nothing reachable from outside |
| Webhooks posted to the dispatcher | an endpoint GitHub can reach; partition sets up none |

Every event is stored once with its source and a key, so a repeated webhook is one event. A flow reads the events of its item in order and decides; it never calls GitHub. A verdict counts only as the result of a review session the flow started, never as a review on GitHub.

**The loop and the routines.** One reaction loop fires timers, hands events to flows, carries out decisions and drives the merge trains. Recurring work runs as [routines](routines.md) beside it. A routine writes events and never changes the step of an item ([ADR 0026](adr/0026-recurring-work-runs-beside-the-reaction-loop.md)).

## A job and its lease

A job is one agent session. The protocol carries a role, a prompt, a code reference, a tier, a harness and the expected result shape. It knows nothing about flows. A job belongs to a user; a worker only gets jobs its user may take.

![Sequence diagram of a worker, the dispatcher and the store: registration, a loop that pulls, runs and reports a session with heartbeats, and a lost lease.](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-dark.png). Source: [job-and-lease.uml.yaml](diagrams/job-and-lease.uml.yaml).

Messages 2 to 10 repeat while slots are free. While the session runs (6), the worker sends a heartbeat every 30 s (7, 8).

1. Worker → Dispatcher: register(token, tags, slots)
2. Worker → Dispatcher: pull(free slots, limits)
3. Dispatcher → Store: ClaimJob
4. Store → Dispatcher: job, lease, token
5. Dispatcher → Worker: session to run
6. Worker → Worker: claude -p
7. Worker → Dispatcher: heartbeat(token)
8. Dispatcher → Worker: lease extended
9. Worker → Dispatcher: result(token, outcome)
10. Dispatcher → Store: Complete: job.result
11. Dispatcher → Store: ExpireLeases
12. Worker → Dispatcher: heartbeat(old token)
13. Dispatcher → Worker: lease_lost: stop

- After message 10 the flow decides on `job.result`.
- Messages 11 to 13 happen when a lease is lost, such as a machine asleep for more than 2 minutes. After 11 the flow enqueues the session again as a new job.
- An expired job is never leased again. The new job counts against the budget of the item if the old one did; a review and a repair do not count.

A worker gets a job only when all of these hold:

- Its tags cover those of the item's `needs:<tag>` labels, such as `needs:macos`.
- It has a free slot and its harness account is not at its limit.
- No other job of the same item is leased.

## The default flow

The dispatcher hands every event of an item to its flow. The default flow (`default`; [its versions](flow.md#the-default-flow)) does this:

1. Implement the issue. The session checks its work before it ends.
2. Review the exact commit in a session of its own. An approval needs evidence for every acceptance criterion; each finding names its kind.
3. Fix what the review finds.
4. Merge the approved commit. No label or comment on GitHub authorizes a merge.

| Limit or exit | What happens |
| :-- | :-- |
| Budget | at most 5 worker sessions per item (`budget` of a policy), reviews not counted; conflicts have their own |
| Technical disturbance | a repair session looks at it before a person |
| Cannot go on | handed over to a person: [what to do](handover.md) |
| A person wants it | [take the item over](items.md#take-an-item-over) |

[docs/flow.md](flow.md) has every rule. A step an item only waits in, such as a merge while the base is red, is no arrow.

### The way of an item

![State diagram from implement over review, fix and merge to merged, and back to implement when accepted again.](https://gravionlabs.github.io/partition/pictures/diagram-item-way-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-item-way-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-item-way-dark.png). Source: [item-way.uml.yaml](diagrams/item-way.uml.yaml).

### Repair

Every step can go to repair: after two failed sessions, a used conflict budget, a red base, checks that do not finish or a merge that keeps failing. Repair goes back when it can go on; to review also on a new head.

![State diagram: implement, review, fix and merge lead into repair, and repair leads back to each of them.](https://gravionlabs.github.io/partition/pictures/diagram-item-repair-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-item-repair-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-item-repair-dark.png). Source: [item-repair.uml.yaml](diagrams/item-repair.uml.yaml).

### Waiting

![State diagram: review and fix lead to wait when a cause ends at a known time, and wait leads back.](https://gravionlabs.github.io/partition/pictures/diagram-item-wait-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-item-wait-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-item-wait-dark.png). Source: [item-wait.uml.yaml](diagrams/item-wait.uml.yaml).

### A person merged it

![State diagram: from implement, review, fix, repair and wait to merged when a person merged the pull request.](https://gravionlabs.github.io/partition/pictures/diagram-person-merged-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-person-merged-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-person-merged-dark.png). Source: [person-merged.uml.yaml](diagrams/person-merged.uml.yaml).

### Into a handover

Every step hands over when it cannot go on; all but repair also when a person takes the item over.

![State diagram: the start and every step lead into handover.](https://gravionlabs.github.io/partition/pictures/diagram-handover-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-handover-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-handover-dark.png). Source: [handover.uml.yaml](diagrams/handover.uml.yaml).

### Out of a handover

![State diagram: from handover to implement, review, merge, repair, closed or merged.](https://gravionlabs.github.io/partition/pictures/diagram-handback-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-handback-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-handback-dark.png). Source: [handback.uml.yaml](diagrams/handback.uml.yaml).

### A closed item

`closed` is where a handed-over item ends whose issue a person closed.

![State diagram: from closed to implement, review, handover, merged or the end.](https://gravionlabs.github.io/partition/pictures/diagram-closed-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-closed-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-closed-dark.png). Source: [closed.uml.yaml](diagrams/closed.uml.yaml).

## Built to change

Three things are expected to change, so the design keeps them behind seams.

### The flow

The flow is code, but exchangeable:

- A flow is a pure function: item state, event and policy in, a decision out. It does no I/O.
- Its types are JSON-serializable and its contract tests run from JSON fixtures.
- Configuration chooses the flow per repository or label and sets prompt, tier, harness and budget.
- An item finishes on the flow version it started with, as long as partition [has that version](flow.md#registry-and-versions).
- Flows in a subprocess and gates that are scripts are [not built yet](running.md#not-built-yet).

Reactions of the dispatcher that start something by themselves follow the same split: read the facts into a value, decide without I/O. Examples are [refine runs](refinement.md), [task](tasks.md) rhythms, [patterns](flow.md#patterns), [proposals](flow.md#proposals-from-a-report) and merges. Other reactions still mix the two.

Each declares a small interface, such as `patternStore`, that `*store.Store` fulfills. `internal/dispatcher/schedules.go` and `merges.go` put them together. A fake, `memoryStore`, serves the tests; the `TestStores…` tests hold it and the store together.

### The merge train

A [merge train](../GLOSSARY.md#merge-train) tests several approved pull requests together before it merges them ([rules](flow.md#merge-train)). The rules are a package of their own, `internal/train`, used by policies with `merge: train`.

| Case | What the train does |
| :-- | :-- |
| Leaving | when full or the first one waited long enough; heads are merged onto the base on `partition/train/<base>/<number>`, a conflicting one is left out |
| Green | merges one after the other, each with the expected head and base |
| Red | runs the checks again; green names them flaky, red splits the train in halves, the first the larger |
| Red twice alone | that pull request is left out |
| Changed head, withdrawal, moved base | drops the train and builds it anew; while a merge runs, waits for its answer |

It is a pure function over JSON data: state and event in, new state and decisions out. It does no I/O, reads no clock and knows no items or jobs. Fixtures in `testdata/train/` and random runs hold it to this.

Whoever drives it:

- hands over events in order, each later than the one before (a redelivery keeps its time);
- merges only the head and base a decision names;
- reports a changed head or moved base before the failed merge they cause;
- retries a build, a check run or a passing failure by itself.

### The tracker

GitHub is the first adapter, not the model. The seams of items:

![Class diagram: Tracker, IssueTracker, PlanTracker, ProposalTracker and DependencyTracker, implemented by the GitHub client and a fake.](https://gravionlabs.github.io/partition/pictures/diagram-seams-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-seams-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-seams-dark.png). Source: [seams.uml.yaml](diagrams/seams.uml.yaml).

Code and releases:

![Class diagram: CodeHost, SyncHost and ReleaseHost, implemented by the GitHub client and a fake.](https://gravionlabs.github.io/partition/pictures/diagram-seams-code-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-seams-code-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-seams-code-dark.png). Source: [seams-code.uml.yaml](diagrams/seams-code.uml.yaml).

The event log:

![Class diagram: Log, implemented by the store and written by the GitHub source, which reads with the client.](https://gravionlabs.github.io/partition/pictures/diagram-seams-log-light.png)

Full size: [light](https://gravionlabs.github.io/partition/pictures/diagram-seams-log-light.png), [dark](https://gravionlabs.github.io/partition/pictures/diagram-seams-log-dark.png). Source: [seams-log.uml.yaml](diagrams/seams-log.uml.yaml).

- The store is the authority. The step of an item is not written to the tracker; `item.step_changed` in the log shows it.
- A fake tracker and code host run dispatcher and flow without GitHub.
- Other trackers (Linear, Azure DevOps, a local file) are not planned.
