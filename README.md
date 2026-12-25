# partition

partition takes ready GitHub issues and delivers them as reviewed, merged code, with the coding agents of several machines at the same time. A dispatcher holds the state of every issue, [workers](GLOSSARY.md#worker) run the [sessions](GLOSSARY.md#session) (implement, review, fix), and the dispatcher merges only the commit its own review approved.

It is an **event-driven multi-user, multi-agent system**: everything that happens is an event in one log, and the agents of several people on several machines work from it without doing anything twice.

Documentation: [gravionlabs.github.io/partition](https://gravionlabs.github.io/partition/)

## A software factory

partition is the production line of a software factory: [what that is, and where partition stands](https://gravionlabs.github.io/partition/software-factory). A dashed box or line is [planned and not built](docs/running.md#not-built-yet), six corners mean that a person decides.

```mermaid
flowchart TB
  P{{"A person<br/>goals, rules, limits"}}
  subgraph before["Before the line"]
    I["Intake"]
    S["Shaping<br/>planned: #510"]
    R{{"Ready mark"}}
  end
  subgraph line["The production line"]
    B["Build"]
    V["Verify"]
    M["Merge"]
  end
  subgraph after["After the line"]
    C["Candidate and test"]
    A{{"Release of software"}}
    D["Deployment<br/>planned: #541"]
    O["Operation<br/>planned: #535"]
    L["Learning"]
  end

  P ~~~ I
  I -.-> S
  S -.-> R
  R --> B --> V --> M --> C --> A
  A -.-> D
  D -.-> O
  V -- "changes" --> B
  C -- "faults" --> I
  O -. "faults and feedback" .-> I
  M -- "learn" --> L
  L -- "proposals" --> I
  L -. "accepted lessons" .-> B

  classDef planned stroke-dasharray: 5 5
  class S,D,O planned
```

## Try it

One command shows the web app with invented data, on your own machine and without an account anywhere:

```sh
scripts/demo.sh
```

It builds the image from your clone (it needs Docker with Compose, Go and Node.js with npm), starts Postgres, Keycloak and the dispatcher, and prints the address and the login. `scripts/demo.sh down --volumes` removes it again. The demo is [not for operation](docs/running.md#a-demo).

## Why

- Without partition, every person runs their own loop of agents. Each loop polls GitHub on its own, holds its state in its own head and knows nothing of the other loops. Two people (or two machines of one person) can take the same issue.
- Work is split between machines by hand. Nothing sends an item to the machine that can do it (macOS signing, Linux) or that has a free slot.
- Agents only act when a loop asks them. An agent that should react to something (a review on "pull request opened", a fix on "check red") has to be polled into it.
- Polling also costs: every process with the same login shares one GitHub quota (5,000 REST requests an hour), and several agents that poll can use it up. The quota is a constraint of the design, not its goal.

The answer: **everything that happens is an event in one log**. GitHub, workers and agent sessions write events; the flow of an item reacts to them and creates jobs; workers of any user pull the jobs they can take.

## Principles

- **Events, not polling.** Every change is an event in the event log of the store. GitHub changes arrive through a reader or as webhooks; workers and sessions report in the [agent-events](https://github.com/GravionLabs/agent-events) format, a specification of JSON lines for the progress of an agent run (core plus a `partition.` profile), so [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents, and other displays read the same stream.
- **Agents react to events.** A flow subscribes to event types (`item.accepted`, `job.result`, `checks.completed`). What it decides becomes a job (implement, review, fix, repair); no agent polls.
- **Multi-user in the model.** Users, their workers, their harness accounts and their rights are part of the data model and the protocol from the start. A further user needs no change to the protocol.
- **One authority.** The store holds the state of every item. Trackers and code hosts are adapters; GitHub is the first one.
- **Started by you.** By hand in terminals, or as services of your own account from example files; partition installs no service and no timer.

## The parts

Two machines take part here: `server`, a Linux machine that runs the dispatcher, the store and a worker, and `laptop`, a Mac that runs a worker (and takes the jobs that need macOS).

| Part | Where | What it does | Needed |
| :-- | :-- | :-- | :-- |
| Dispatcher, `partition dispatch` | server | Reads GitHub or takes in webhooks, runs the flow of each item, hands out jobs with leases, merges approved commits | yes |
| Store, Postgres + River | server (Docker) | Event log, state of items, jobs, leases, users, workers | yes |
| Worker, `partition worker` | laptop, server | Pulls jobs for its user, runs each session (`claude -p`) in a git worktree, heartbeats, reports events and the result | yes, at least one |
| [Web app](docs/web-app.md#web-app) | a browser, served by the dispatcher on a listener of its own | Shows what runs, waits and needs a person; settings, slot limits and hand-over | optional |
| [Sign-in](docs/web-app.md#sign-in-keycloak-on-server) | server, an identity provider such as Keycloak | Signs people in for the web app and `partition mcp --write` | optional, needed for those two |
| [Log viewer](docs/running.md#logs-seq-on-server) | server, Seq | Takes the log lines of dispatcher and workers and the events | optional |
| [MCP server](docs/running.md#ask-from-a-coding-agent), `partition mcp` | a machine of a person | Lets a coding agent ask for the state and, signed in with `--write`, make a few changes such as a pause | optional |
| [Notifier](docs/running.md#notifications) | part of the dispatcher | Sends a short message when an item needs a person or a worker is silent | optional |

Workers reach the dispatcher over HTTPS in the home LAN with one token each; a token belongs to a user. The laptop takes part while it is at home.

One reader with the token of a GitHub App and ETags turns GitHub changes into events. The dispatcher also takes webhooks, which give the same events with the same keys, but they need an endpoint GitHub can reach, which the home LAN is not. No such ingress is set up ([not built yet](docs/running.md#not-built-yet)).

## Architecture

Solid parts are needed, dashed ones are optional.

```mermaid
flowchart LR
  subgraph Hosts["Tracker and code host (first adapter: GitHub)"]
    T[(Issues<br/>ready mark, labels,<br/>blockers)]
    C[(Pull requests<br/>checks, merge)]
  end

  subgraph server["server (Linux)"]
    D["partition dispatch<br/>reader or webhooks, flows"]
    DB[("store: Postgres + River<br/>event log, items, jobs,<br/>users, workers")]
    WE["partition worker<br/>user A"]
    NT["notifier<br/>(in the dispatcher)"]
    K["sign-in<br/>Keycloak"]
    S["log viewer<br/>Seq"]
  end

  subgraph laptop["laptop (macOS)"]
    WM["partition worker<br/>user A"]
  end

  subgraph person["a person"]
    B["web app<br/>in a browser"]
    MCP["MCP server<br/>partition mcp"]
  end

  X["worker of user B<br/>later"]

  T -- "events" --> D
  C -- "events" --> D
  D <--> DB
  D -- "status mirror,<br/>handover note" --> T
  D -- "merge of<br/>approved commit" --> C
  WE -- "HTTPS + token<br/>pull / heartbeat / events / result" --> D
  WM -- "HTTPS + token" --> D
  X -. "same protocol,<br/>own token" .-> D
  WE -- "push branch, open PR<br/>(user's login)" --> C
  WM -- "push branch, open PR<br/>(user's login)" --> C
  D -.- NT
  NT -. "short message" .-> P["receiver over HTTPS"]
  B -. "HTTPS, web listener" .-> D
  B -. "sign in" .-> K
  D -. "keys of the tokens" .-> K
  MCP -. "read token;<br/>writes signed in" .-> D
  MCP -. "sign in" .-> K
  D -. "log lines, events" .-> S
  WE -. "log lines" .-> S
  WM -. "log lines" .-> S

  classDef optional stroke-dasharray: 5 5
  class NT,K,S,B,MCP,P optional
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

  G->>L: item.accepted (ready mark)
  L->>F: event
  F->>Q: job implement (role, tags, tier)
  W->>Q: pull
  Q-->>W: job + lease
  W->>L: session events (agent-events)
  W->>L: job.result (pull request)
  L->>F: event
  F->>Q: job review
  W->>Q: pull
  Q-->>W: job + lease
  W->>L: job.result (verdict: changes)
  L->>F: event
  F->>Q: job fix, then a review of the new commit
  W->>L: job.result (verdict: approve, commit)
  L->>F: event
  F->>L: merge requested
  L->>G: the dispatcher merges the approved commit
```

Every event is stored once with its source and a key, so a webhook that arrives twice is one event. A flow reads the events of its item in order and decides; it never calls GitHub itself. A verdict counts only as the result of a review session the flow started, never as a review on GitHub.

## A job and its lease

A job is one agent session. It is flow-agnostic: the protocol carries a role, a prompt, a code reference, a tier, a harness and the expected result shape, and knows nothing about implement, review, fix or repair. A job belongs to a user; a worker only gets jobs its user may take.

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
    D->>S: Complete, stores job.result
    Note over D,S: the flow decides on job.result
  end

  Note over W,D: Lease lost (laptop asleep for > 2 min)
  D->>S: ExpireLeases → job discarded, job.lease_lost
  Note over D,S: the flow enqueues the session again as a new job
  W->>D: heartbeat(old fencing token)
  D-->>W: lease_lost → stop the session, send nothing
```

An expired job is never leased again. The new job counts against the budget of the item if the old one did; a review and a repair do not count.

A job requires the tags of the item's `needs:<tag>` labels (e.g. `needs:macos`). A worker gets a job only when its tags cover them, it has a free slot, and its harness account is not at its limit. Two jobs of the same item are never leased at the same time.

## The default flow

The dispatcher hands every event of an item to its flow. The default flow (`default`; [docs/flow.md](docs/flow.md#the-default-flow) has its versions) implements an issue, reviews the exact commit in a session of its own, fixes what the review finds and merges the approved commit. An approval counts only with evidence for every acceptance criterion, and each finding names its kind. The session that implements checks its work before it ends, and a policy can ask it to [reproduce a bug](docs/flow.md#reproduction-of-a-bug) before the fix. A person can [take an item over](docs/running.md#take-an-item-over). By default an item gets at most 5 worker sessions (`budget` of a policy), reviews not counted; conflicts with the base have a budget of their own. Before a technical disturbance reaches a person, a repair session looks at it. What still cannot go on is handed over to a person; [when an item is handed to you](docs/handover.md) says what to do then.

The way of an item. A step an item only waits in, such as a merge while the base is red too, is no arrow:

```mermaid
stateDiagram-v2
  [*] --> implement: accepted, no open blocker
  implement --> implement: no reproduction named
  implement --> review: pull request opened
  implement --> checks: pull request opened, review is off
  review --> merge: approved this exact commit
  review --> fix: changes requested, or conflict with the base
  fix --> review: new commits
  merge --> review: new commit after the approval
  merge --> fix: red check or conflict with the base
  merge --> merged: checks green, merge of the approved commit
  merge --> implement: accepted again, pull request closed
  merge --> checks: accepted again, review is off
  checks --> handover: checks ended or timed out

  implement --> repair: two failed sessions
  review --> repair: two failed sessions, conflict budget used
  fix --> repair: two failed sessions, conflict budget used
  merge --> repair: red base, checks not done, merge keeps failing
  repair --> implement: go on
  repair --> review: go on, or new head
  repair --> fix: go on
  repair --> merge: go on

  implement --> merged: a person merged it
  review --> merged: a person merged it
  fix --> merged: a person merged it
  checks --> merged: a person merged it
  repair --> merged: a person merged it
  merged --> [*]
```

Into a handover and out of it. `closed` is where a handed-over item ends whose issue a person closed:

```mermaid
stateDiagram-v2
  [*] --> handover: cannot be started
  implement --> handover: cannot go on, or taken over
  review --> handover: cannot go on, or taken over
  fix --> handover: cannot go on, or taken over
  merge --> handover: cannot go on, or taken over
  repair --> handover: needs a person, or taken over

  handover --> implement: given back, no pull request
  handover --> review: given back with a pull request
  handover --> checks: given back, review is off
  handover --> merged: a person merged it
  handover --> closed: the issue was closed

  closed --> implement: accepted again, no pull request
  closed --> review: accepted again with a pull request
  closed --> checks: accepted again, review is off
  closed --> handover: accepted again, cannot go on
  closed --> merged: a person merged it
  closed --> [*]
  merged --> [*]
```

With the step `review` switched off, `implement` is followed by `checks`, which hands the pull request over to a person once its checks end. [docs/flow.md](docs/flow.md) has every rule. The dispatcher merges only the commit its own review approved; no label or comment on GitHub authorizes a merge.

## Built to change

Two things are expected to change, so the design keeps them behind seams.

**The flow.** A declarative workflow language would need code escape hatches for the control flow. So the flow is code, but exchangeable:

- A flow is a pure function: item state, event and policy in, a decision out (next step, jobs, actions such as merge or handover). It does no I/O.
- Its types are JSON-serializable and its contract tests run from JSON fixtures, so every flow passes the same tests.
- Configuration chooses the flow per repository or label and sets its policy: steps on or off, prompt, tier and harness per role, budget, named gates.
- An item finishes on the flow version it started with.
- Flows are Go in this repository first. A flow as a subprocess and gates that are scripts are [not built yet](docs/running.md#not-built-yet).

**The tracker.** GitHub is the first adapter, not the model:

```mermaid
classDiagram
  class Tracker {
    <<interface>>
    Handover(item, reason)
    Resume(item)
    Mirror(item, step)
    Close(item, pull)
    PublishReport(item, report)
  }
  class IssueTracker {
    <<interface>>
    ReportFlaky(repo, check, cases, create)
  }
  class CodeHost {
    <<interface>>
    PullFacts(repo, number)
    NeedsPerson(repo, number, facts)
    PullFiles(repo, number, facts)
    SyncNeedsPerson(repo, number, facts, sync)
    MissingPictures(repo, number, facts, paths)
    Merge(repo, number, head, method)
  }
  class Log {
    <<interface>>
    AppendEvent(event)
    LatestPerSubject(source, repo, types)
    EventByKey(source, key)
    RepoEventsSince(source, type, since)
  }
  class PlanTracker {
    <<interface>>
    RemovePlanLabel(item, label, textHash)
  }
  class ProposalTracker {
    <<interface>>
    Proposals(repo, known)
    CreateProposal(repo, proposal)
  }
  class DependencyTracker {
    <<interface>>
    ReportDependency(repo, report)
    DependencyAlerts(repo)
    ReportAlerts(repo, report)
  }
  class CodeScanningTracker {
    <<interface>>
    CodeScanningAlerts(repo)
    CodeScanningIssues(repo, since)
    ReportCodeScanning(repo, report)
  }
  class ReleaseHost {
    <<interface>>
    ReleaseCommits(repo, base, since)
    FindRun(repo, workflow, request, since)
    StartRun(repo, workflow, ref, inputs)
    ReadRun(repo, id)
    ReadReleaseRun(repo, workflow, commit)
    FindCandidate(repo, commit, run)
    IssueText(repo, number)
    FaultIssues(repo, release, since, known)
    CreateFault(repo, issue)
    CommentFault(repo, number, mark, body)
    OpenRelease(repo, branch, commit, title, body)
    ReadRelease(repo, pull, commit)
    CloseRelease(repo, branch, reason)
    Milestones(repo)
    Milestone(repo, number)
    Lacking(repo, ref, commits)
  }
  class SyncHost {
    <<interface>>
    CommentRelease(repo, pull, mark, body)
    Contains(repo, commit, head)
    PullOpen(repo, pull)
  }
  class Store {
    Postgres
  }
  class Source {
    GitHub reader and webhook
  }
  class Client {
    GitHub API
  }
  class Fake
  Tracker <|.. Client
  IssueTracker <|.. Client
  CodeHost <|.. Client
  Tracker <|.. Fake
  IssueTracker <|.. Fake
  CodeHost <|.. Fake
  PlanTracker <|.. Client
  ProposalTracker <|.. Client
  DependencyTracker <|.. Client
  CodeScanningTracker <|.. Client
  ReleaseHost <|.. Client
  SyncHost <|.. Client
  PlanTracker <|.. Fake
  ProposalTracker <|.. Fake
  DependencyTracker <|.. Fake
  CodeScanningTracker <|.. Fake
  ReleaseHost <|.. Fake
  SyncHost <|.. Fake
  Log <|.. Store
  Source --> Log : writes
  Source --> Client : reads with
```

- The store (Postgres) is the authority: the event log and the state of every item. The tracker only mirrors the state, and the mirror is optional.
- Events come from a source that writes into the log: the GitHub source reads or takes in webhooks and turns changes into events.
- A fake tracker and code host prove the seam in tests: the dispatcher and the flow run without GitHub.
- Other trackers (Linear, Azure DevOps, a local file) are not planned.

## Build and run

Each [release](https://github.com/GravionLabs/partition/releases) has archives for Linux and macOS; see [install from a release](docs/running.md#install-from-a-release). From the source:

```sh
go build -o partition ./cmd/partition
./partition help
```

[docs/running.md](docs/running.md) starts database, dispatcher and workers, first by hand, shows how to [run them as services](docs/running.md#run-as-services), and says what is [not built yet](docs/running.md#not-built-yet). More: [web app and sign-in](docs/web-app.md), [tasks](docs/tasks.md), [report](docs/report.md), [commands](docs/commands.md), [configuration](docs/configuration.md), [worker](docs/worker.md), [flows](docs/flow.md), [protocol](docs/protocol.md), [store](docs/store.md), [GitHub App](docs/github-app.md), [security](docs/security.md). What the words mean: the [glossary](GLOSSARY.md).

Rules for contributors and agents: [AGENTS.md](AGENTS.md).

## How partition develops itself

partition delivers its own repository, and the aim is a loop: what goes wrong or costs too much becomes an issue again. Solid is what works today, dashed is [planned and not built](docs/running.md#not-built-yet), and a hexagon is where a person decides.

```mermaid
flowchart TD
  O["Observe<br/>a session, started by a person with partition task start observe"]
  I{{"Issue<br/>proposed by partition or written by a person, marked as ready by a person"}}
  A["Ready mark within limits<br/>planned (#226, #297)"]
  D["Delivery<br/>implement, review, fix, merge"]
  F["Learn from findings<br/>a session, started by a person with partition task start learn"]
  L["Accepted lessons reach later sessions<br/>planned (#153)"]
  C["Candidate and test<br/>workflows build, a session tries"]
  R{{"Release<br/>a person approves, partition merges"}}
  N{{"Installation<br/>a person, on each machine"}}
  M["Compare the figures<br/>a person runs the report"]

  O -- "proposals" --> I
  I --> D
  I -.-> A
  A -.-> D
  D -- "review findings" --> F
  F -- "proposals" --> I
  F -.-> L
  L -.-> D
  D --> C
  D -- "no candidate" --> R
  C --> R
  C -- "faults" --> I
  R --> N
  N --> M
  M --> O

  classDef planned stroke-dasharray: 5 5
  class A,L planned
```

- **Observe.** A person starts a session with [`partition task start observe`](docs/tasks.md#observe-a-period), or a [rhythm](docs/configuration.md#rhythms-of-observe-and-learn) does. It reads the figures of a period and reports what went wrong or cost too much.
- **Issue.** In a repository with `--proposals` on partition writes each entry of that report, and each confirmed finding of a [report that answers an issue](docs/flow.md#the-report-flow), as a [proposal](docs/flow.md#proposals-from-a-report): an issue that is not [marked as ready](GLOSSARY.md#ready-mark). A person marks it as ready or closes it.
- **Candidate and test.** A [release](docs/flow.md#releases) has a candidate built and a session tries it. Its faults become [issues](docs/flow.md#faults-and-the-loop), which a person marks as ready too.
- **Learn.** A person starts a session with [`partition task start learn`](docs/tasks.md#learn-from-findings), or a [rhythm](docs/configuration.md#rhythms-of-observe-and-learn) does. It turns review findings that come back into [proposals](docs/flow.md#learning-from-findings), issues that are not [marked as ready](GLOSSARY.md#ready-mark). Only what a person accepted reaches a prompt or a rule. That accepted lessons reach later sessions by themselves is planned ([#153](https://github.com/GravionLabs/partition/issues/153)).

partition gets more freedom in steps. **Today the first step holds:** partition proposes, and a person marks every issue as ready. Later partition marks issues of some kinds as ready within limits, proven faults first and improvements after ([#226](https://github.com/GravionLabs/partition/issues/226), [#297](https://github.com/GravionLabs/partition/issues/297)). A person switches each step on, after the one before has been shown to work. In every step the goals, the rules of the merge, rights and limits, the choice of the step, the approval of a release and the installation stay with a person. [The overview](https://gravionlabs.github.io/partition/overview#how-partition-develops-itself) says who does what.

## License

[Apache-2.0](LICENSE)

## About this project

This section is about the project itself: nothing in it is needed to use partition.

partition began as research; the study ended on 2026-12-22 with a go ([ADR 0005](docs/adr/0005-go-the-dispatcher-moves-from-study-to-operation.md)). It comes from the delivery of GravionLabs, whose deliver loop ([GravionLabs/skills](https://github.com/GravionLabs/skills)) it replaces there; on 2026-12-16 and 2026-12-19 two machines with such loops used up the GitHub quota of their login.

partition is young: started by a person, by hand or as services of their account, in one home LAN, with Claude Code and GitHub. So far it runs with one user; a second one is shown in tests. Every run used the reader, none webhooks.

### State

| | |
| :-- | :-- |
| Works | Dispatcher, event log and leases, headless worker for Claude Code, the default flow with review, fix, repair and merge, a second flow that only opens a pull request and the `report` flow, tasks, releases, the web app, sign-in, the MCP server, notifications, update and restart, services, the image of the dispatcher, pause, priority, slot limits, schedules, the cost limit, flows and policies from `partition.yaml`, `partition status`, `partition report`, `partition issue ready`, shares of the slots of a worker, new issues ordered by the files their `Touches:` line names, log lines to Seq, release binaries for Linux and macOS |
| Shown so far | On 2026-12-22 two machines merged 79 items in one day without a double take ([research log](docs/research-log.md)) |
| Still open | [What is not built yet](docs/running.md#not-built-yet), also the measurements and the use by a second person |
| Delivered with it | [GravionLabs/cartouche](https://github.com/GravionLabs/cartouche), a new UML editor, [GravionLabs/delivery-sandbox](https://github.com/GravionLabs/delivery-sandbox) and this repository itself |

The design is in [ADR 0004](docs/adr/0004-events-dispatcher-workers-and-jobs.md). An earlier study (delivery as a declared `WORKFLOW.md`) ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents are in [docs/study-1/](docs/study-1/), its code at the tag `study-1`.

Before the labels of a repository of GravionLabs are [changed over](docs/running.md#the-old-names-of-the-labels) to `partition:<action>`, a person corrects the documents outside partition that name `agent:auto`, such as ADR 0032 of GravionLabs/skills.

### Plan

What users miss, and what the project itself has still open, is listed in one place, [not built yet](docs/running.md#not-built-yet).

partition keeps its own workers: poimen-server does not become one.

### Out of scope

Access to the dispatcher from outside the home LAN (only the webhook ingress, ADR 0004), units of the system (services of a person are fine), updates without a person, a declarative workflow language, changes to GravionLabs/skills.
