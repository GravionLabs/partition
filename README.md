# partition

Research by GravionLabs. The second study ([Objective #32](https://github.com/GravionLabs/partition/issues/32)) asks: can one dispatcher hand out the work of several machines by their capabilities and availability, without taking an issue twice and without using up the owner's GitHub quota?

This README is the overview of what the study builds. The decisions behind it are in the Objective (`## Decisions`, refined with the owner on 2026-12-19); the design is recorded in ADR 0004 (written by #34). The first study (delivery as a declared `WORKFLOW.md`) ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents are in [docs/study-1/](docs/study-1/), its code at the tag `study-1`.

## Why

- On 2026-12-16 and 2026-12-19 the owner's core quota (5,000 REST requests an hour) ran out while two machines delivered issues. The quota belongs to the account, so every machine and every process with the owner's login shares it.
- The measurement of 2026-12-19 shows that the deliver loop itself is the main caller (about 1,000 calls an hour in one run). It already revalidates with ETags, so a caching proxy would save little. What costs is that **every loop polls GitHub on its own**.
- Work is split between machines by hand today. Nothing sends an issue to the machine that can do it (macOS signing, Linux) or that has a free slot.

The answer this study tries: **one dispatcher is the only reader of GitHub for work**, holds the state of every issue, and hands out each agent session as a job to a worker that can take it.

## The parts

| Part | Where | What it does |
| :-- | :-- | :-- |
| `partition dispatch` | ergon | Reads accepted work, holds the state, hands out session jobs with leases, merges approved commits |
| Postgres + River | ergon (Docker) | State of items, jobs, leases, workers, history |
| `partition worker` | M01, ergon | Pulls jobs, runs each session (`claude -p`) in a git worktree, heartbeats, reports the result |
| poimen-server | M01, ergon (week 2) | A second worker of the same protocol: sessions run as worktree agents in poimen |

Everything is started by hand: no service, no autostart, no restart policy. Workers reach the dispatcher over HTTPS in the home LAN with one token each; M01 takes part while it is at home. During the study only [GravionLabs/delivery-sandbox](https://github.com/GravionLabs/delivery-sandbox) is delivered.

## Architecture

```mermaid
flowchart LR
  subgraph Hosts["Tracker and code host (first adapter: GitHub)"]
    T[(Issues<br/>ready mark, labels,<br/>blockers)]
    C[(Pull requests<br/>checks, merge)]
  end

  subgraph ergon
    D[partition dispatch]
    DB[(Postgres + River)]
    WE[partition worker]
  end

  subgraph M01
    WM[partition worker]
    P[poimen-server<br/>week 2]
  end

  T -- "app token, ETags<br/>(only reader)" --> D
  D -- "status mirror,<br/>handover note" --> T
  D -- "PR state, merge<br/>of approved commit" --> C
  D <--> DB
  WE -- "HTTPS + token<br/>register / pull / heartbeat / result" --> D
  WM -- "HTTPS + token" --> D
  P -. "same protocol" .-> D
  WE -- "push branch,<br/>open PR (own login)" --> C
  WM -- "push branch,<br/>open PR (own login)" --> C
```

Only the dispatcher reads GitHub for work. Sessions on the workers still push their branch and open the pull request with the machine's own login; they never poll.

## A job and its lease

A job is one agent session. It is flow-agnostic: the protocol carries a role, a prompt, a code reference, a tier, a harness and the expected result shape, and knows nothing about implement, review or fix.

```mermaid
sequenceDiagram
  autonumber
  participant W as Worker
  participant D as Dispatcher
  participant S as Store

  W->>D: register(tags, harnesses, slots)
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

  Note over W,D: Lease lost (M01 asleep for > 2 min)
  D->>S: ExpireLeases → job back in the queue
  W->>D: heartbeat(old fencing token)
  D-->>W: lease_lost → stop the session, send nothing
```

A job requires the tags of the item's `needs:<tag>` labels (e.g. `needs:macos`). A worker gets a job only when its tags cover them, it has a free slot, and its harness account is not at its limit. Two jobs of the same item are never leased at the same time.

## The default flow

The dispatcher asks the item's flow what to do on every event. The default flow mirrors the rules of the deliver loop ([ADR 0029 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/main/docs/adr/0029-a-small-deliver-loop-three-states-one-budget-github-as-the-only-state.md)): at most 5 worker sessions per item, reviews not counted, the strong tier from the 4th session on, and one end without a merge.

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
  merging --> handover: check red on the base too
  handover --> [*]: agent:handover + one comment
```

The dispatcher merges only the commit its own review approved; no label or comment on GitHub authorizes a merge.

## Built to change

Two things are expected to change after the study, so the design keeps them behind seams.

**The flow.** The first study showed that a declarative workflow language needs code escape hatches for the control flow ([ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md)). So the flow is code, but exchangeable:

- A flow is a pure function: item state, event and policy in, a decision out (next step, jobs, actions such as merge or handover). It does no I/O.
- Its types are JSON-serializable and its contract tests run from JSON fixtures, so every flow passes the same tests.
- Configuration chooses the flow per repository or label and sets its policy: steps on or off, prompt, tier and harness per role, budget, named gates.
- An item finishes on the flow version it started with.
- Flows are Go in this repository first. The planned extension point is a flow as a subprocess speaking JSON over stdio (for example TypeScript, to reuse code of GravionLabs/skills), and an `exec:<script>` gate for the gate scripts there.

**The tracker** (proposed, to be settled in ADR 0004). GitHub is the first adapter, not the model:

```mermaid
classDiagram
  class Tracker {
    <<interface>>
    AcceptedItems()
    Accepted(item) bool
    Blockers(item)
    RequiredTags(item)
    MirrorStatus(item, step)
    Handover(item, reason)
  }
  class CodeHost {
    <<interface>>
    PullState(ref)
    Merge(ref, sha)
  }
  class StateStore {
    <<interface>>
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

- `StateStore` (Postgres) is the authority for the state of every item. The tracker only mirrors it, and the mirror is optional.
- A fake tracker and code host prove the seam in tests: the dispatcher and the flow run without GitHub.
- Other trackers (Linear, Azure DevOps, a local file) are out of the study; whether to build one is a question for the go or stop ADR.

## Plan

| Week | Feature | What |
| :-- | :-- | :-- |
| 1 | [#33](https://github.com/GravionLabs/partition/issues/33) (M004) | Protocol, store, dispatcher, GitHub reader, flow, config, merge, headless worker, start by hand, measurement day |
| 2 | [GravionLabs/poimen#2360](https://github.com/GravionLabs/poimen/issues/2360) | poimen-server speaks the same protocol |
| 3 | [#50](https://github.com/GravionLabs/partition/issues/50) | Findings and the go or stop ADR |
| — | [#51](https://github.com/GravionLabs/partition/issues/51) | Caching proxy, parked: only if the measurement asks for it |

Time box: 2026-12-19 to 2027-01-09. Every finding goes into the [research log](docs/research-log.md).

## Out of scope

A multi-user product, a web interface, access from outside the home LAN, services or autostart, a declarative workflow language, changes to GravionLabs/skills.

## Build

```sh
go build -o partition ./cmd/partition
./partition version
```

Rules for contributors and agents: [AGENTS.md](AGENTS.md).
