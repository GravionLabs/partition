<img src="site/src/assets/logo.svg" width="96" alt="The icon of partition: a white and teal letter P, split by a gap, on a berry-colored square">

# partition

partition is a [software factory](https://gravionlabs.github.io/partition/software-factory): ready GitHub issues become reviewed, merged code, with the coding agents of several machines.

[How it works](https://gravionlabs.github.io/partition/overview) · [Run it](https://gravionlabs.github.io/partition/quick-start)

![A laptop and a server work from one event log; an issue goes in, merged code comes out.](site/src/assets/hero.svg)

A dispatcher holds the state of every issue. [Workers](GLOSSARY.md#worker) on your machines run the [sessions](GLOSSARY.md#session): implement, review, fix. The dispatcher merges only the commit its own review approved.

- **No issue is taken twice.** Every session has a lease with a fencing token; a late result is refused.
- **Events, not polling.** Everything that happens is an event in one log, and the flow of an issue reacts to it.
- **The right machine.** An issue that needs macOS goes to a Mac, and only to a worker with a free slot.
- **A person when it matters.** An issue partition cannot finish is handed over with the reason, and can be given back.

[The diagram of the software factory](https://gravionlabs.github.io/partition/software-factory#the-stations) shows its stations, what works today and where a person decides.

## Try it

One command shows the web app with invented data, on your own machine and without an account anywhere:

```sh
scripts/demo.sh
```

It builds the image from your clone (it needs Docker with Compose, Go and Node.js with npm), starts Postgres, Keycloak and the dispatcher, and prints the address and the login. `scripts/demo.sh down --volumes` removes it again. The demo is [not for operation](docs/running.md#a-demo).

## Build and run

Each [release](https://github.com/GravionLabs/partition/releases) has archives for Linux and macOS; see [install from a release](docs/running.md#install-from-a-release). From the source:

```sh
go build -o partition ./cmd/partition
./partition help
```

To run partition, follow the [quick start](docs/quick-start.md), a checklist up to the first merged issue. [docs/running.md](docs/running.md) starts database, dispatcher and workers, first by hand, shows how to [run them as services](docs/services.md#run-as-services), and says what is [not built yet](docs/running.md#not-built-yet). The documentation is at [gravionlabs.github.io/partition](https://gravionlabs.github.io/partition/). [How partition is designed](docs/architecture.md): why, the parts, events and reactions, a job and its lease, the default flow and its seams. More: [updating](docs/updating.md), [items](docs/items.md), [the queue](docs/queue.md), [watching](docs/watching.md), [services](docs/services.md), [container](docs/container.md), [log viewer](docs/logs.md), [releases](docs/releases.md), [the gate](docs/gate.md), [web app](docs/web-app.md), [its setup and sign-in](docs/web-setup.md), [tasks](docs/tasks.md), [refinement and project reviews](docs/refinement.md), [report](docs/report.md), [commands](docs/commands.md), [configuration](docs/configuration.md), [worker](docs/worker.md), [flows](docs/flow.md), [routines](docs/routines.md), [protocol](docs/protocol.md), [store](docs/store.md), [GitHub App](docs/github-app.md), [security](docs/security.md). What the words mean: the [glossary](GLOSSARY.md).

Report a vulnerability in private, as [SECURITY.md](SECURITY.md) says.

Rules for contributors and agents: [AGENTS.md](AGENTS.md).

## How partition develops itself

partition delivers its own repository, and the aim is a loop: what goes wrong or costs too much becomes an issue again. Solid is what works today, dashed is [planned and not built](docs/running.md#not-built-yet), and a hexagon is where a person decides.

```mermaid
flowchart TD
  O["Observe<br/>a session, started by a person or on a rhythm"]
  I{{"Issue<br/>proposed by partition or written by a person, marked as ready by a person;<br/>partition releases the repair of a red base, where switched on"}}
  D["Delivery<br/>implement, review, fix, merge"]
  F["Learn from findings<br/>a session, started by a person or on a rhythm"]
  L["Accepted lessons reach later sessions<br/>planned (#153)"]
  C["Candidate and test<br/>workflows build, a session tries"]
  R{{"Release<br/>a person approves, partition merges"}}
  N{{"Installation<br/>a person starts the update"}}
  M["Compare the figures<br/>a person runs the report"]

  O -- "proposals" --> I
  I --> D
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
  class L planned
```

Today partition proposes, and a person marks every issue as ready, but for the repair of a red base where a repository has partition release it. [The overview](https://gravionlabs.github.io/partition/overview#how-partition-develops-itself) says who does what, and [partition builds itself](https://gravionlabs.github.io/partition/#partition-builds-itself) says how to read the figures of an instance with `partition report`.

## License

[Apache-2.0](LICENSE)

## About this project

This section is about the project itself: nothing in it is needed to use partition.

partition began as research; the study ended on 2026-12-22 with a go ([ADR 0005](docs/adr/0005-go-the-dispatcher-moves-from-study-to-operation.md)). It comes from the delivery of GravionLabs, whose deliver loop ([GravionLabs/skills](https://github.com/GravionLabs/skills)) it replaces there; on 2026-12-16 and 2026-12-19 two machines with such loops used up the GitHub quota of their login.

partition is young: started by a person, by hand or as services of their account, in one home LAN, with Claude Code and GitHub. So far it runs with one user; a second one is shown in tests. Every run used the reader, none webhooks.

### State

| | |
| :-- | :-- |
| Works | Dispatcher, event log and leases, headless worker for Claude Code, the default flow with review, fix, repair and merge, the merge train, a second flow that only opens a pull request and the `report` flow, tasks, releases, the web app, sign-in, the MCP server, notifications, update and restart, services, the image of the dispatcher, pause, priority, slot limits, schedules, the cost limit, flows and policies from `partition.yaml`, `partition status`, `partition report`, `partition issue ready`, shares of the slots of a worker, new issues ordered by the files their `Touches:` line names, log lines to Seq, release binaries for Linux and macOS |
| Shown so far | On 2026-12-22 two machines merged 79 items in one day without a double take ([research log](docs/research-log.md)) |
| Still open | [What is not built yet](docs/running.md#not-built-yet) |
| Delivered with it | [GravionLabs/cartouche](https://github.com/GravionLabs/cartouche), a new UML editor, [GravionLabs/delivery-sandbox](https://github.com/GravionLabs/delivery-sandbox) and this repository itself |

The design is in [ADR 0004](docs/adr/0004-events-dispatcher-workers-and-jobs.md). An earlier study (delivery as a declared `WORKFLOW.md`) ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents and code are at the tag [`study-1`](https://github.com/GravionLabs/partition/tree/study-1).

Before the labels of a repository of GravionLabs are [changed over](docs/updating.md#the-old-names-of-the-labels) to `partition:<action>`, a person corrects the documents outside partition that name `agent:auto`, such as ADR 0032 of GravionLabs/skills.

### Plan

What users miss, and what the project itself has still open, is listed in one place, [not built yet](docs/running.md#not-built-yet).

partition keeps its own workers: poimen-server does not become one.

### Out of scope

Access to the dispatcher from outside the home LAN (only the webhook ingress, ADR 0004), units of the system (services of a person are fine), updates without a person, a declarative workflow language, changes to GravionLabs/skills.
