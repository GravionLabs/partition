# How partition is designed

partition takes ready GitHub issues and delivers them as reviewed, merged code, with the coding agents of several machines at the same time. A dispatcher holds the state of every issue, [workers](../GLOSSARY.md#worker) run the [sessions](../GLOSSARY.md#session) (implement, review, fix), and the dispatcher merges only the commit its own review approved.

It is an **event-driven multi-user, multi-agent system**: everything that happens is an event in one log, and the agents of several people on several machines work from it without doing anything twice.

## Why

- Without partition, every person runs their own loop of agents. Each loop polls GitHub on its own, holds its state in its own head and knows nothing of the other loops. Two people (or two machines of one person) can take the same issue.
- Work is split between machines by hand. Nothing sends an item to the machine that can do it (macOS signing, Linux) or that has a free slot.
- Agents only act when a loop asks them. An agent that should react to something (a review on "pull request opened", a fix on "check red") has to be polled into it.
- Polling also costs: every process with the same login shares one GitHub quota (5,000 REST requests an hour), and several agents that poll can use it up. The quota is a constraint of the design, not its goal.

The answer: **everything that happens is an event in one log**. GitHub, workers and agent sessions write events; the flow of an item reacts to them and creates jobs; workers of any user pull the jobs they can take.

## Principles

- **Events, not polling.** Every change is an event in the event log of the store. GitHub changes arrive through a reader or as webhooks, posted or read from the delivery log of the app; workers and sessions report in the [agent-events](https://github.com/GravionLabs/agent-events) format, a specification of JSON lines for the progress of an agent run (core plus a `partition.` profile), so [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents, and other displays read the same stream.
- **Agents react to events.** A flow subscribes to event types (`item.accepted`, `job.result`, `checks.completed`). What it decides becomes a job (implement, review, fix, repair); no agent polls.
- **Multi-user in the model.** Users, their workers, their harness accounts and their rights are part of the data model and the protocol from the start. A further user needs no change to the protocol.
- **One authority.** The store holds the state of every item. Trackers and code hosts are adapters; GitHub is the first one.
- **Started by you.** By hand in terminals, or as services of your own account from example files; partition installs no service and no timer.

## The parts

Two machines take part here: `server`, a Linux machine that runs the dispatcher, the store and a worker, and `laptop`, a Mac that runs a worker (and takes the jobs that need macOS).

| Part | Where | What it does | Needed |
| :-- | :-- | :-- | :-- |
| Dispatcher, `partition dispatch` | server | Reads GitHub or takes in webhooks, runs the flow of each item in its reaction loop, does the recurring work as [routines](routines.md), hands out jobs with leases, merges approved commits | yes |
| Store, Postgres + River | server (Docker) | Event log, state of items, jobs, leases, users, workers | yes |
| Worker, `partition worker` | laptop, server | Pulls jobs for its user, runs each session (`claude -p`) in a git worktree, heartbeats, reports events and the result | yes, at least one |
| [Web app](web-app.md#web-app) | a browser, served by the dispatcher on a listener of its own | Shows what runs, waits and needs a person; settings, slot limits and hand-over | optional |
| [Sign-in](web-setup.md#sign-in-keycloak-on-server) | server, an identity provider such as Keycloak | Signs people in for the web app | optional, needed for the web app |
| [Log viewer](logs.md#logs-seq-on-server) | server, Seq | Takes the log lines of dispatcher and workers and the events | optional |
| [MCP server](watching.md#ask-from-a-coding-agent), `partition mcp` | a machine of a person | Lets a coding agent ask for the state; it changes nothing | optional |
| [Notifier](watching.md#notifications) | part of the dispatcher | Sends a short message when an item needs a person or a worker is silent | optional |

Workers reach the dispatcher over HTTPS in the home LAN with one token each; a token belongs to a user. The laptop takes part while it is at home.

One reader with the token of a GitHub App and ETags turns GitHub changes into events. The dispatcher also takes webhooks, which give the same events with the same keys, but they need an endpoint GitHub can reach, which the home LAN is not. With `github.ingress: deliveries` the dispatcher reads the same webhooks from the [delivery log](github-app.md#the-delivery-log) of the app, where GitHub keeps them, and nothing has to be reachable. partition sets up no ingress for posted webhooks.

## Architecture

A part with the stereotype «optional» is not needed, the one with «later» does not take part yet, and every other one is needed.

![Component diagram of the parts: GitHub with issues and pull requests; on server the dispatcher, the store, a worker, the notifier, sign-in and the log viewer; on laptop a second worker; the web app and the MCP server of a person; arrows name what goes between them.](https://gravionlabs.github.io/partition/pictures/diagram-parts-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-parts-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-parts-dark.png); its source is [parts.uml.yaml](diagrams/parts.uml.yaml).

## Events and reactions

![Sequence diagram: GitHub, the event log, the flow of the item, the job queue and a worker, from the accepted item over implement, review and fix to the merge of the approved commit.](https://gravionlabs.github.io/partition/pictures/diagram-events-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-events-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-events-dark.png); its source is [events.uml.yaml](diagrams/events.uml.yaml).

The messages in their order:

1. GitHub → Event log: item.accepted (ready mark)
2. Event log → Flow of the item: event
3. Flow of the item → Job queue: job implement (role, tags, tier)
4. Worker → Job queue: pull
5. Job queue → Worker: job + lease
6. Worker → Event log: session events (agent-events)
7. Worker → Event log: job.result (pull request)
8. Event log → Flow of the item: event
9. Flow of the item → Job queue: job review
10. Worker → Job queue: pull
11. Job queue → Worker: job + lease
12. Worker → Event log: job.result (verdict: changes)
13. Event log → Flow of the item: event
14. Flow of the item → Job queue: job fix, then a review of the new commit
15. Worker → Event log: job.result (verdict: approve, commit)
16. Event log → Flow of the item: event
17. Flow of the item → Event log: merge requested
18. Event log → GitHub: the dispatcher merges the approved commit

Every event is stored once with its source and a key, so a webhook that arrives twice is one event. A flow reads the events of its item in order and decides; it never calls GitHub itself. A verdict counts only as the result of a review session the flow started, never as a review on GitHub.

**The loop and the routines.** The dispatcher has one reaction loop. It fires the timers, hands the events of each item to its flow, carries out what the decisions ask for, such as a merge or a write, and drives the merge trains. Everything that recurs, such as reading milestones, writing proposals or starting refine runs, runs as [routines](routines.md) beside the loop, each with an interval of its own. A routine writes events, which wake the loop, and never changes the step of an item; one that is slow or failing holds up no item ([ADR 0026](adr/0026-recurring-work-runs-beside-the-reaction-loop.md)).

**The API and its parts.** A part of the HTTP API that keeps something, such as an answer it gives again, is a struct of its own beside `Server`, in the file of its routes: the health, the idle time, the figures of a period, the open issues, the reachable repositories and the check of a repository. The settings with the prompts, and the writes of a person, are such parts too, though they keep nothing; the writes are cut by what they change: work that runs, issues, and workers. A part declares an interface with the methods of the store it uses, holds what it keeps under a lock of its own, and gets everything else, such as the clock, when it is made; it never holds the `Server`. What needs a transaction, such as a take-over, it gets as a function. Who asks is checked by `callers`, which every part gets and which knows none of them; every write of a person goes through its `write`. `internal/dispatcher/parts.go` makes the parts, `Server` mounts their routes, and starts and stops the two listeners. So how long an answer holds is tested without Postgres.

**Where decisions live.** What a flow does for an item, a reaction of the dispatcher that starts something by itself does too: reading and deciding are apart. One function reads the facts from the store into a value, and functions without I/O decide from this value and the time. [Refine runs](refinement.md), the rhythms of [tasks](tasks.md), the [patterns](flow.md#patterns), the [proposals](flow.md#proposals-from-a-report) and the merges work this way: the single merge, the merge train, the order of merges after a conflict, the note of a moved base and the issues of flaky checks; other reactions of the dispatcher still mix the two. The rules have table tests without Postgres.

None of these knows the database. Each declares an interface with only the methods it uses, such as `patternStore`, the proposals one for each source, and `*store.Store` fulfills it without knowing of it. What another part does or what needs a transaction, such as the start of a task, the count of the open proposals or the merge of an item under its hold, is passed in as a function; `internal/dispatcher/routines.go` puts them together for the [routines](routines.md#add-a-routine) and `internal/dispatcher/merges.go` for the merges. A routine is a struct that names what it needs: its store, its tracker, its settings, the clock and the log. It does not hold the `Reactor`, which is the loop, and state that two parts share is a type with a lock of its own, such as `IssueReleases`. A few routines are still built from the `Reactor`; `TestTheRoutinesNameWhatTheyNeed` lists them, and the list only shrinks. What has to be in the log together is one method of the store, such as `SaveTrain` for a train with its events. So what a reaction reads, decides and writes is tested with a fake in memory, `memoryStore`. The tests `TestStores…` hold fake and store together: they run against the fake always, and against the store when there is a Postgres. What a test newly rests on in the fake is first asked of both there. A few tests with Postgres per reaction show that the parts work together: what is due starts once and is in the log, and a restart does not start it again or write a second issue. For the merges they also show that two passes at the same moment merge once, and that a train goes on after a restart in each of its states.

## A job and its lease

A job is one agent session. It is flow-agnostic: the protocol carries a role, a prompt, a code reference, a tier, a harness and the expected result shape, and knows nothing about implement, review, fix or repair. A job belongs to a user; a worker only gets jobs its user may take.

![Sequence diagram of a worker, the dispatcher and the store: registration, a loop that pulls, runs and reports a session with heartbeats beside it, and what happens when a lease is lost.](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-job-and-lease-dark.png); its source is [job-and-lease.uml.yaml](diagrams/job-and-lease.uml.yaml).

The messages in their order. Messages 2 to 10 repeat while slots are free; while the session runs (6), the worker sends a heartbeat every 30 s (7 and 8).

1. Worker → Dispatcher: register(user token, tags, harnesses, slots)
2. Worker → Dispatcher: pull(free slots, account limits)
3. Dispatcher → Store: ClaimJob(tags, slots, limits)
4. Store → Dispatcher: job + lease + fencing token
5. Dispatcher → Worker: session (role, prompt, ref, tier, result shape)
6. Worker → Worker: worktree + claude -p
7. Worker → Dispatcher: heartbeat(lease, fencing token)
8. Dispatcher → Worker: lease extended
9. Worker → Dispatcher: result(lease, fencing token, outcome, result)
10. Dispatcher → Store: Complete, stores job.result
11. Dispatcher → Store: ExpireLeases → job discarded, job.lease_lost
12. Worker → Dispatcher: heartbeat(old fencing token)
13. Dispatcher → Worker: lease_lost → stop the session, send nothing

After message 10 the flow decides on `job.result`. Messages 11 to 13 are what happens when the lease is lost (laptop asleep for more than 2 minutes); after message 11 the flow enqueues the session again as a new job.

An expired job is never leased again. The new job counts against the budget of the item if the old one did; a review and a repair do not count.

A job requires the tags of the item's `needs:<tag>` labels (e.g. `needs:macos`). A worker gets a job only when its tags cover them, it has a free slot, and its harness account is not at its limit. Two jobs of the same item are never leased at the same time.

## The default flow

The dispatcher hands every event of an item to its flow. The default flow (`default`; [docs/flow.md](flow.md#the-default-flow) has its versions) implements an issue, reviews the exact commit in a session of its own, fixes what the review finds and merges the approved commit. An approval counts only with evidence for every acceptance criterion, and each finding names its kind. The session that implements checks its work before it ends. A person can [take an item over](items.md#take-an-item-over). By default an item gets at most 5 worker sessions (`budget` of a policy), reviews not counted; conflicts with the base have a budget of their own. Before a technical disturbance reaches a person, a repair session looks at it. What still cannot go on is handed over to a person; [when an item is handed to you](handover.md) says what to do then.

The way of an item. A step an item only waits in, such as a merge while the base is red too, is no arrow:

![State diagram of the way of an item: from implement over review, fix and merge to merged, with repair after disturbances; every arrow is named.](https://gravionlabs.github.io/partition/pictures/diagram-item-way-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-item-way-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-item-way-dark.png); its source is [item-way.uml.yaml](diagrams/item-way.uml.yaml).

Into a handover and out of it. `closed` is where a handed-over item ends whose issue a person closed:

![State diagram into and out of a handover: every step can hand an item over; from handover it goes back to a step, to merged or to closed, and from closed it can be accepted again.](https://gravionlabs.github.io/partition/pictures/diagram-handover-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-handover-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-handover-dark.png); its source is [handover.uml.yaml](diagrams/handover.uml.yaml).

[docs/flow.md](flow.md) has every rule. The dispatcher merges only the commit its own review approved; no label or comment on GitHub authorizes a merge.

## Built to change

Three things are expected to change, so the design keeps them behind seams.

**The flow.** A declarative workflow language would need code escape hatches for the control flow. So the flow is code, but exchangeable:

- A flow is a pure function: item state, event and policy in, a decision out (next step, jobs, actions such as merge or handover). It does no I/O.
- Its types are JSON-serializable and its contract tests run from JSON fixtures, so every flow passes the same tests.
- Configuration chooses the flow per repository or label and sets its policy: prompt, tier and harness per role, budget.
- An item finishes on the flow version it started with, as long as partition [has that version](flow.md#registry-and-versions).
- Flows are Go in this repository first. A flow as a subprocess and gates that are scripts are [not built yet](running.md#not-built-yet).

**The merge train.** A [merge train](../GLOSSARY.md#merge-train) tests several approved pull requests together before it merges them. Its rules are a package of their own, `internal/train`; the dispatcher drives it for the policies with `merge: train` and only carries its decisions out ([merge train](flow.md#merge-train)), and a GitHub Action could do so later.

- It is a pure function, as a flow is: the state of the train of one base and an event in, a new state and decisions out. It does no I/O, reads no clock and imports no other package of this repository.
- State, events and decisions are plain data that JSON holds without a loss. They name pull requests, commits and branches, never items, jobs or leases.
- A train leaves when it is full or the first one has waited long enough. Its heads are merged onto the head of the base on the branch `partition/train/<base>/<number>`; one that conflicts is left out.
- Green, the pull requests are merged one after the other, each with the head it has to have and the commit the base has to be at. Red, the checks run once more on the same commit; green then names them as flaky, red again splits the train in halves, the first the larger one. One that is red twice by itself is left out. A half with a tree that was red twice since the train left counts as red twice without a run.
- A changed head, a withdrawal and a base moved by another hand drop the train, and those still on it are built anew. While a merge is under way they wait for its answer. A merge the host refuses for no such reason leaves that pull request out.
- Whoever drives it hands over events in the order in which they happened, gives every new one a time later than the one before (also when the host gives both the same; a redelivery keeps its own, and a new event with the time of another may be ignored), makes a merge only for the head and the base the decision names, reports a changed head or a moved base before the failed merge they cause, and tries a build, a run of the checks or a failure that may pass again by itself.
- Fixtures in `testdata/train/` and random runs with a simulated host hold it to these rules.

**The tracker.** GitHub is the first adapter, not the model:

![Class diagram of the seams: the interfaces Tracker, IssueTracker, CodeHost, PlanTracker, ProposalTracker, DependencyTracker, ReleaseHost and SyncHost, implemented by the GitHub client and a fake, and Log, implemented by the store and written by the GitHub source.](https://gravionlabs.github.io/partition/pictures/diagram-seams-light.png)

The picture [at full size](https://gravionlabs.github.io/partition/pictures/diagram-seams-light.png) and [in the dark theme](https://gravionlabs.github.io/partition/pictures/diagram-seams-dark.png); its source is [seams.uml.yaml](diagrams/seams.uml.yaml).

- The store (Postgres) is the authority: the event log and the state of every item. The step of an item is not written to the tracker: `item.step_changed` in the log shows it.
- Events come from a source that writes into the log: the GitHub source reads or takes in webhooks and turns changes into events.
- `Client` in `internal/github` is the transport: the tokens, the kept answers, the counts and the wait of a rate limit, and the reads and writes several parts need. What is done with it is in types on top of it, cut along the interfaces of `internal/dispatcher`: `Issues`, `Requirements`, `Pulls`, `Checks`, `RepoCheck`, `Releases`, `Replays` and `Trains`. Each has a pointer to the client and the state only it uses. There is one client for an app in a process, so no part spends quota the others do not see. `cmd/partition` builds the parts once; where an interface needs methods of several parts, or of a part and the client, the type for it is put together there. `Checks` is given the commits of the merge trains that count as untested when it is built, so the dispatcher builds the parts after it opened the store. `Requirements` says whether an issue may start and remembers what was not there, so the reader and the writes on an issue go by the same one.
- A fake tracker and code host prove the seam in tests: the dispatcher and the flow run without GitHub.
- Other trackers (Linear, Azure DevOps, a local file) are not planned.
