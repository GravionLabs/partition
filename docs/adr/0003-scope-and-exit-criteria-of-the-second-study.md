# ADR 0003: Scope and exit criteria of the second study

- Status: Accepted
- Date: 2026-12-19
- Issues: #32, #33, #34, #54
- Follows: [ADR 0002](0002-stop-the-research-the-schema-criterion-is-met.md) (the first study stopped)
- Design: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md)
- Builds on: [ADR 0029 of GravionLabs/skills](https://github.com/GravionLabs/skills/blob/release/next/docs/adr/0029-a-small-deliver-loop-three-states-one-budget-github-as-the-only-state.md)

## Context

The first study of this repository asked whether delivery can be declared in a `WORKFLOW.md` and run by a neutral runner. ADR 0002 stopped it. Its code is removed; its documents are kept in `docs/study-1/` and its last state is the tag `study-1`.

poimen is built for one person who runs several agents on one or more machines. Today every person, and every machine, runs its own deliver loop (ADR 0029 of GravionLabs/skills). Each loop polls GitHub, holds its state alone and knows nothing of the others, so two loops can take the same issue. Work is split between machines by hand, and an agent acts only when a loop asks it.

Polling also costs. On 2026-12-16 and on 2026-12-19 the owner's core quota of 5,000 requests an hour ran out while two machines worked. The measurement of 2026-12-19 shows the loop itself as the main caller (about 1,000 calls an hour in one run, about 30 % answered 304), so a caching proxy would save little. The quota is a constraint of the design, not the goal of the study.

The language is Go (owner decision 2026-12-19): one binary, many streams in one process, and the language of comparable servers.

## Decision

The second study is research into an event-driven multi-user, multi-agent system. It builds the core of it and ends with a go or stop ADR.

**Question.** Can one event log with exchangeable flows let the agents of several users on several machines deliver as autonomously as poimen with the deliver loop does for one person, without double takes?

A double take is one issue with two sessions at the same time.

**Hypotheses.**

| | Hypothesis | Shown by |
| :-- | :-- | :-- |
| H1 | With one dispatcher that owns the state of every item and leases with fencing tokens, workers on `mac` and `server` deliver for a working day without a double take, and a job of a worker that stops answering goes to another worker while the old result is refused. | tests, measurement day |
| H2 | Every step of an item can follow from an event in the log, so that no worker polls GitHub for work and the owner's core quota stays below 2,500 used requests in every hour. | measurement day |
| H3 | A flow that is a pure function behind one interface can be replaced per repository or label from configuration, without changing the protocol or the workers. | contract tests, a second flow |
| H4 | Users, their workers, tokens and rights fit into the model and the protocol from the start: a worker gets only jobs its user may take, and a second user needs no protocol change. | tests with a second user |

**Time box.** Three weeks, 2026-12-19 to 2027-01-09. The go or stop ADR is written by 2027-01-09 at the latest, whatever state the work is in.

| Week | What |
| :-- | :-- |
| 1 | Protocol, dispatcher, the exchangeable flow with the default flow, headless worker, measurement day (#33) |
| 2 | poimen-server is a worker of the same protocol (GravionLabs/poimen) |
| 3 | Findings and the go or stop ADR (#50) |

**Measures.** Taken from the event log and the `X-RateLimit-*` headers.

| Measure | Target |
| :-- | :-- |
| Double takes | 0 |
| Duplicate events dropped | counted, no target |
| Lease losses, and what became of each job | counted; no result of a lost lease is accepted |
| Time from a GitHub change to the job it causes | measured, no target |
| Polling calls of workers for work to GitHub | 0 |
| Owner's core quota used per hour (constraint) | below 2,500 |

**Exit criteria.**

| Criterion | Threshold | Checked |
| :-- | :-- | :-- |
| Go | For one working day the dispatcher on `server` delivers issues of GravionLabs/delivery-sandbox or GravionLabs/cartouche with workers on `mac` and `server`, with no double take and the owner's core quota below 2,500 used requests in every hour, and H1 to H4 hold, including the items below | 2027-01-09 at the latest |
| | An issue labeled `needs:<tag>` goes only to a worker with that tag; a worker without a free slot or at its account limit gets no job | |
| | A worker that stops answering loses its lease within the lease time, the job goes to another worker, and a result of the old worker is refused | |
| | A review job starts on "pull request opened" and a fix job on "changes requested" or "check red", without a loop polling for it | |
| | A worker gets only the jobs its user may take (second user in tests) | |
| | A second flow is chosen from configuration without changing the protocol or the workers | |
| Stop | the time box ends and the Go criterion is not met | 2027-01-09 |

In both cases the owner accepts the go or stop ADR.

**Rules.**

- GravionLabs/skills is read-only from here. This study changes no policy of its ADR 0029.
- Only GravionLabs/delivery-sandbox and, since 2026-12-22, GravionLabs/cartouche are delivered during the study. cartouche is a new repository without code or users, so a wrong delivery harms nobody, and its issues are real work instead of exercises. No deliver loop works on cartouche while partition delivers it. Every other real repository only after a go.
- Amendment of 2026-12-22 (owner decision): GravionLabs/partition itself is delivered too. A merge reaches only `release/next`; what `server` and `mac` run is built and installed by hand, so a wrong delivery does not change the dispatcher that made it. Its issues carry `needs:linux`, so `server` takes them. (Note of 2026-12-22, owner decision: they carry `needs:linux` only when an issue needs Linux, so that any worker takes them.) No deliver loop works on this repository while partition delivers it. An issue that changes what is merged without a person is built outside partition. The Go criterion stays with the two repositories it names.
- The dispatcher runs on `server`, listens only in the home LAN and is started by hand: no service, no autostart, no timer, no restart policy. `mac` takes part only while it is at home.

**Note of 2026-12-27, proposed** (#941, [ADR 0017](0017-what-partition-starts-and-merges-without-a-person.md#what-changes-in-other-adrs)): the sentence above, that an issue which changes what is merged without a person is built outside partition, no longer holds for #240, #252, #942, #943 and #944: partition builds them.

**Out of scope.** Operation with more than one user, a web interface, access to the dispatcher from outside the home LAN (only the webhook ingress is treated in ADR 0004), a declarative workflow language (ADR 0002), changes to GravionLabs/skills. The caching proxy is parked (#51) and comes back only if the measurement asks for it.

**Note of 2026-12-27, proposed** (#548, [ADR 0024](0024-a-person-reaches-the-web-app-from-outside-over-a-mesh-network.md#what-changes-in-other-adrs)): the dispatcher goes on listening in the home LAN only, but a signed-in person may reach its web listener, and the identity provider, from outside over a mesh network.

## Consequences

- The dispatcher is built first; no proxy stands in front of GitHub.
- Weeks 1 and 3 need nothing from GravionLabs/skills. Week 2 needs a change in GravionLabs/poimen.
- The store becomes the authority on the state of an item, and GitHub only mirrors it. ADR 0029 says GitHub is the only state; a go therefore needs an ADR in GravionLabs/skills before further real repositories are delivered this way.
- Findings go into `docs/research-log.md`; the go or stop ADR cites them.
