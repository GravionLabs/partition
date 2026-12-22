# partition

partition takes ready GitHub issues and delivers them as reviewed, merged code, with the coding agents of several machines at the same time. A dispatcher holds the state of every issue, workers run the sessions (implement, review, fix), and the dispatcher merges only the commit its own review approved.

It is research by GravionLabs into an **event-driven multi-user, multi-agent system**: can the agents of several people on several machines deliver as autonomously as one person does with [poimen](https://github.com/GravionLabs/poimen) and the deliver loop, without doing anything twice? The second study ([Objective #32](https://github.com/GravionLabs/partition/issues/32)) builds the core of it and ends with a go or stop ADR by 2027-01-09. Until then partition is an experiment, started by hand in one home LAN, and not a product.

## State

| | |
| :-- | :-- |
| Works | Dispatcher, event log and leases, headless worker for Claude Code, the default flow with review, fix and merge, a second flow that only opens a pull request, flows and policies from `partition.yaml`, a run on `server` and `mac` together |
| Shown so far | Two machines deliver at the same time without a double take, and few GitHub calls are needed ([research log](docs/research-log.md), entries of 2026-12-22) |
| Still open | A full working day with the quota per hour, a lease loss with `mac` asleep ([#40](https://github.com/GravionLabs/partition/issues/40)), two real users in operation |
| Delivered with it | [GravionLabs/delivery-sandbox](https://github.com/GravionLabs/delivery-sandbox) and, since 2026-12-22, [GravionLabs/cartouche](https://github.com/GravionLabs/cartouche), a new UML editor; and this repository itself |

Scope and exit criteria are in [ADR 0003](docs/adr/0003-scope-and-exit-criteria-of-the-second-study.md), the design in [ADR 0004](docs/adr/0004-events-dispatcher-workers-and-jobs.md). It ended with the go of [ADR 0005](docs/adr/0005-go-the-dispatcher-moves-from-study-to-operation.md): partition is developed for operation. The first study (delivery as a declared `WORKFLOW.md`) ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents are in [docs/study-1/](docs/study-1/), its code at the tag `study-1`.

## Why

- Today every person runs their own deliver loop. Each loop polls GitHub on its own, holds its state in its own head and knows nothing of the other loops. Two people (or two machines of one person) can take the same issue.
- Work is split between machines by hand. Nothing sends an item to the machine that can do it (macOS signing, Linux) or that has a free slot.
- Agents only act when a loop asks them. An agent that should react to something (a review on "pull request opened", a fix on "check red") has to be polled into it.
- Polling also costs: on 2026-12-16 and 2026-12-19 the owner's GitHub quota (5,000 REST requests an hour, shared by every process with that login) ran out while two machines delivered. The quota is a constraint of the design, not its goal.

The answer this study tries: **everything that happens is an event in one log**. GitHub, workers and agent sessions write events; the flow of an item reacts to them and creates jobs; workers of any user pull the jobs they can take.

## Principles

- **Events, not polling.** Every change is an event in the event log of the store. GitHub changes arrive through a reader or as webhooks; workers and sessions report in the [agent-events](https://github.com/GravionLabs/agent-events) format (core plus a `partition.` profile), so poimen and other displays read the same stream.
- **Agents react to events.** A flow subscribes roles to event types (`pull_request.opened` → review, `check.failed` → fix). A reaction becomes a job; no agent polls.
- **Multi-user in the model.** Users, their workers, their harness accounts and their rights are part of the data model and the protocol from the start. The study runs with one user (the owner); a second user should need no change to the protocol.
- **One authority.** The store holds the state of every item. Trackers and code hosts are adapters; GitHub is the first one.
- **Started by hand.** No service, no autostart, no restart policy during the study.

## The parts

Two machines take part: `server`, a Linux machine that runs the dispatcher, the store and a worker, and `mac`, a Mac that runs a worker (and takes the jobs that need macOS).

| Part | Where | What it does |
| :-- | :-- | :-- |
| `partition dispatch` | server | Reads GitHub or takes in webhooks, runs the flow of each item, hands out jobs with leases, merges approved commits |
| Postgres + River | server (Docker) | Event log, state of items, jobs, leases, users, workers |
| `partition worker` | mac, server | Pulls jobs for its user, runs each session (`claude -p`) in a git worktree, heartbeats, reports events and the result |

Workers reach the dispatcher over HTTPS in the home LAN with one token each; a token belongs to a user. The mac takes part while it is at home.

One reader with the token of a GitHub App and ETags turns GitHub changes into events; every run so far used it alone. Webhooks give the same events with the same keys, but need an endpoint GitHub can reach, which the home LAN is not; [ADR 0004](docs/adr/0004-events-dispatcher-workers-and-jobs.md) proposes a tunnel.

## Architecture

```mermaid
flowchart LR
  subgraph Hosts["Tracker and code host (first adapter: GitHub)"]
    T[(Issues<br/>ready mark, labels,<br/>blockers)]
    C[(Pull requests<br/>checks, merge)]
  end

  subgraph server["server (Linux)"]
    I[event ingress<br/>reader or webhooks]
    D[partition dispatch<br/>flows]
    DB[(Postgres + River<br/>event log, items, jobs,<br/>users, workers)]
    WE[partition worker<br/>user A]
  end

  subgraph mac["mac (macOS)"]
    WM[partition worker<br/>user A]
  end

  X[worker of user B<br/>later]

  T -- "events" --> I
  C -- "events" --> I
  I --> DB
  DB -- "new events" --> D
  D -- "decisions, jobs" --> DB
  D -- "status mirror,<br/>handover note" --> T
  D -- "merge of<br/>approved commit" --> C
  WE -- "HTTPS + token<br/>pull / heartbeat / events / result" --> D
  WM -- "HTTPS + token" --> D
  X -. "same protocol,<br/>own token" .-> D
  WE -- "push branch, open PR<br/>(user's login)" --> C
  WM -- "push branch, open PR<br/>(user's login)" --> C
```

## Events and reactions

```mermaid
sequenceDiagram
  autonumber
  participant G as GitHub
  participant L as Event log
  participant F as Flow of the item
  participant Q as Job queue
  participant W as Worker

  G->>L: issue.accepted (ready mark)
  L->>F: event
  F->>Q: job implement (role, tags, tier)
  W->>Q: pull
  Q-->>W: job + lease
  W->>L: session events (agent-events)
  G->>L: pull_request.opened
  L->>F: event
  F->>Q: job review
  G->>L: review.changes_requested
  L->>F: event
  F->>Q: job fix
  G->>L: review.approved (commit sha)
  L->>F: event
  F->>G: merge the approved commit
```

Every event is stored once with its source and a key, so a webhook that arrives twice is one event. A flow reads the events of its item in order and decides; it never calls GitHub itself.

## A job and its lease

A job is one agent session. It is flow-agnostic: the protocol carries a role, a prompt, a code reference, a tier, a harness and the expected result shape, and knows nothing about implement, review or fix. A job belongs to a user; a worker only gets jobs its user may take.

```mermaid
sequenceDiagram
  autonumber
  participant W as Worker
  participant D as Dispatcher
  participant S as Store

  W->>D: register(user token, tags, harnesses, slots)
  loop while slots are free
    W->>D: pull(free slots, account limits)
    D->>S: ClaimJob(tags, slots, limits)
    S-->>D: job + lease + fencing token
    D-->>W: session (role, prompt, ref, tier, result shape)
    par session runs
      W->>W: worktree + claude -p
    and every 30 s
      W->>D: heartbeat(lease, fencing token)
      D-->>W: lease extended
    end
    W->>D: result(lease, fencing token, outcome, result)
    D->>S: Complete + Flow.OnResult
  end

  Note over W,D: Lease lost (mac asleep for > 2 min)
  D->>S: ExpireLeases → job back in the queue
  W->>D: heartbeat(old fencing token)
  D-->>W: lease_lost → stop the session, send nothing
```

A job requires the tags of the item's `needs:<tag>` labels (e.g. `needs:macos`). A worker gets a job only when its tags cover them, it has a free slot, and its harness account is not at its limit. Two jobs of the same item are never leased at the same time.

## The default flow

The dispatcher hands every event of an item to its flow. The default flow mirrors the rules of the deliver loop ([ADR 0029 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/main/docs/adr/0029-a-small-deliver-loop-three-states-one-budget-github-as-the-only-state.md)): at most 5 worker sessions per item, reviews not counted, the strong tier from the 4th session on, and one end without a merge.

```mermaid
stateDiagram-v2
  [*] --> ready: accepted by the owner
  ready --> implement: no open blocker
  implement --> review: pull request opened
  review --> fix: changes requested
  fix --> review: new commits
  review --> merging: approved this exact commit
  merging --> review: new commit after the approval
  merging --> fix: red check or conflict with the base
  merging --> merged: checks green, merge of the approved commit
  merged --> [*]

  implement --> handover: budget used / no result
  fix --> handover: budget used
  merging --> handover: check red on the base too / checks not done in time / merge keeps failing
  handover --> review: a person gives it back
  handover --> merged: a person merged it
```

The dispatcher merges only the commit its own review approved; no label or comment on GitHub authorizes a merge.

## Built to change

Two things are expected to change, so the design keeps them behind seams.

**The flow.** The first study showed that a declarative workflow language needs code escape hatches for the control flow ([ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md)). So the flow is code, but exchangeable:

- A flow is a pure function: item state, event and policy in, a decision out (next step, jobs, actions such as merge or handover). It does no I/O.
- Its types are JSON-serializable and its contract tests run from JSON fixtures, so every flow passes the same tests.
- Configuration chooses the flow per repository or label and sets its policy: steps on or off, prompt, tier and harness per role, budget, named gates.
- An item finishes on the flow version it started with.
- Flows are Go in this repository first. The planned extension point is a flow as a subprocess speaking JSON over stdio (for example TypeScript, to reuse code of GravionLabs/skills), and an `exec:<script>` gate for the gate scripts there.

**The tracker.** GitHub is the first adapter, not the model:

```mermaid
classDiagram
  class Tracker {
    <<interface>>
    Events(since)
    AcceptedItems()
    Accepted(item) bool
    Blockers(item)
    RequiredTags(item)
    MirrorStatus(item, step)
    Handover(item, reason)
    Resume(item)
  }
  class CodeHost {
    <<interface>>
    PullState(ref)
    Merge(ref, sha)
  }
  class StateStore {
    <<interface>>
    AppendEvent(source, key)
    EventsAfter(item, position)
    ClaimJob()
    Heartbeat()
    Complete()
    ExpireLeases()
  }
  class GitHub
  class Fake
  class Postgres
  Tracker <|.. GitHub
  CodeHost <|.. GitHub
  Tracker <|.. Fake
  CodeHost <|.. Fake
  StateStore <|.. Postgres
```

- `StateStore` (Postgres) is the authority: the event log and the state of every item. The tracker only mirrors the state, and the mirror is optional.
- `Tracker.Events` is how a tracker without webhooks still delivers events: the adapter reads and turns changes into events.
- A fake tracker and code host prove the seam in tests: the dispatcher and the flow run without GitHub.
- Other trackers (Linear, Azure DevOps, a local file) are out of the study; whether to build one is a question for the go or stop ADR.

## Plan

| Issue | What |
| :-- | :-- |
| [#33](https://github.com/GravionLabs/partition/issues/33) | The core: built, except for the open points above |
| [#40](https://github.com/GravionLabs/partition/issues/40) | The measurement of one working day |
| [#50](https://github.com/GravionLabs/partition/issues/50) | Findings and the go or stop ADR, 2027-01-09 at the latest |
| [#94](https://github.com/GravionLabs/partition/issues/94) | After a go: disturbances, figures, release and learning |
| [#79](https://github.com/GravionLabs/partition/issues/79) | A read side for displays |
| [#51](https://github.com/GravionLabs/partition/issues/51) | Caching proxy, parked: only if the measurement asks for it |

partition keeps its own workers: poimen-server does not become one. Handing an item over to a person in poimen is part of [#90](https://github.com/GravionLabs/partition/issues/90).

## Out of scope

Running with more than one user (the model and the protocol support it, the study runs with the owner), a web interface, access to the dispatcher from outside the home LAN (only the webhook ingress, ADR 0004), services or autostart, a declarative workflow language, changes to GravionLabs/skills.

## Build and run

```sh
go build -o partition ./cmd/partition
./partition help
```

[docs/running.md](docs/running.md) starts database, dispatcher and workers by hand. More: [configuration](docs/configuration.md), [worker](docs/worker.md), [flows](docs/flow.md), [protocol](docs/protocol.md), [store](docs/store.md), [GitHub App](docs/github-app.md).

Rules for contributors and agents: [AGENTS.md](AGENTS.md).
