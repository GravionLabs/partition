# ADR 0004: Events, dispatcher, workers and jobs

- Status: Accepted
- Date: 2026-12-19
- Issues: #32, #33, #54
- Scope: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md)
- Extended by: [ADR 0006](0006-sessions-that-deliver-no-issue.md), sessions that deliver no issue (Proposed)

## Context

The second study (ADR 0003) asks whether one event log with exchangeable flows lets the agents of several users on several machines deliver without double takes. This ADR records the design decisions of Objective #32 (`## Decisions`, refined with the owner on 2026-12-19). Machines are named by role: `server` (Linux) and `mac`.

## Decision

One binary `partition`, written in Go. A dispatcher on `server` owns the state of every item; workers pull jobs from it. The store is Postgres: the event log, the state of items, users, workers and leases, with River as the job queue.

### Events

- There is one append-only event log in Postgres.
- Every event has a source and a key, and `(source, key)` is unique, so a duplicate is dropped.
- The sources are:
  - **GitHub**: webhooks, and a reconciling reader with the app token and ETags that emits the same events with the same keys. A key is therefore built from the change itself (for example pull request and head commit), never from a webhook delivery ID.
  - **Workers and sessions**: the [agent-events](https://github.com/GravionLabs/agent-events) format, core plus a `partition.` profile.
  - **The dispatcher itself**: step changes.

### Webhook ingress

GitHub must reach an endpoint to deliver a webhook, and the dispatcher listens only in the home LAN.

| Option | How | For | Against |
| :-- | :-- | :-- | :-- |
| Relay that `server` pulls from (smee.io or an own relay) | GitHub posts to the relay; `server` connects outbound only | nothing is reachable from outside | smee.io is meant for development, a third party sees every payload and nothing is guaranteed; an own relay is one more program and host to build and run |
| Tunnel (Tailscale Funnel or Cloudflare Tunnel) | A public HTTPS URL forwards to one local port on `server` | no router port is opened, no relay to write, GitHub posts to it directly | one route is public; Cloudflare Tunnel terminates TLS at Cloudflare and needs a domain |
| Reader only | No ingress; the reader turns changes into events | nothing to expose or to run | every change waits for the next read, and the reads cost the app's quota |

**Proposal:** Tailscale Funnel. It forwards to a listener of its own on loopback that serves only the webhook route and drops every request without a valid webhook signature; the worker API stays on the LAN listener. TLS ends on `server`. Funnel runs in the foreground and is started by hand like the dispatcher. The reader stays as reconciliation, so a webhook missed while nothing was running still becomes an event.

**The owner decides by accepting this ADR. Until then the reader is the source**, and no ingress is opened.

### Reactions

A flow subscribes to event types. The dispatcher hands the events of each item, in order, to the item's flow, and the flow's decisions become jobs. No agent polls.

### Users

Users, their workers, tokens and rights are part of the model and the protocol. A token belongs to a user and a worker. A worker gets only jobs its user may take. The study operates with the owner only.

### Jobs

- Sessions are jobs: the dispatcher holds the state of every item (implement, review, fix, merge) and hands out each agent session as one job.
- Workers pull jobs over HTTPS in the LAN, with one token each.
- A leased job has a heartbeat every 30 s and a lease of 2 min. Each lease has a fencing token; a heartbeat or result with an old token is refused.
- Capabilities are tags of a worker, matched against the `needs:<tag>` labels of the item.
- The dispatcher merges.

### Worker path

Three paths were considered. The order is C:

1. **A headless worker in Go first** (`claude -p`, week 1). The protocol is designed and tested on its own, with no dependency on another repository.
2. **poimen-server second** (week 2) speaks the same protocol. A second implementation shows that the protocol does not depend on the first worker.
3. **A poimen MCP adapter only as fallback**, if the poimen side does not fit the time box. The MCP server has no identity outside a poimen terminal and sees slots only indirectly.

### An exchangeable flow

- Jobs are flow-agnostic sessions: the protocol knows nothing about implement, review or fix.
- A flow is a pure function: item state, event and policy in, a decision out. It does no I/O.
- Contract tests from JSON fixtures apply to every flow.
- Policy (steps on or off, prompts, tier and harness per role, budget) is configuration, and configuration picks the flow per repository or label.
- Gates are named; the policy refers to them by name.
- Amendment (#66): optional steps are declared by the flow; switching off `review` hands the merge to a person.
- The state of an item is stored generically, with the flow version. An item finishes on the version it started with.

A flow is code, not a graph in a file. There is no workflow language: ADR 0002 stopped the first study because declaring delivery needed more escape hatches than allowed, as the control flow stayed in code.

### Flows in other languages

- Flows are Go in this repository first.
- The planned extension point is a flow as a subprocess that speaks JSON over stdio, for example TypeScript with Node.
- WebAssembly (for example Extism) is only for add-ons from others.
- The Go `plugin` package is not used.
- An `exec:<script>` gate reuses gate scripts of GravionLabs/skills.

### Adapters

The dispatcher reaches the outside through three interfaces:

| Interface | Covers | First adapter |
| :-- | :-- | :-- |
| Tracker | items, acceptance, blockers, required tags, status mirror, handover | GitHub |
| Code host | pull request state, merge | GitHub |
| State store | event log, item state, jobs, leases, users, workers | Postgres |

A fake tracker and a fake code host prove the seam in tests: the dispatcher and the flow run without GitHub.

## Consequences

- The store, not GitHub, is the authority on the state of an item; the tracker mirrors it.
- The dispatcher is a single point of failure for the work of the study. It is started by hand, and the log lets it resume where it stopped.
- With the proposed ingress, one route of `server` is reachable from the internet while the study runs.
- River and a Postgres driver are dependencies; the pull request that adds each one names and justifies it.
