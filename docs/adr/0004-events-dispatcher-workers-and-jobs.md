# ADR 0004: Events, dispatcher, workers and jobs

- Status: Accepted
- Date: 2026-12-19
- Issues: #32, #33, #54
- Scope: [ADR 0003](0003-scope-and-exit-criteria-of-the-second-study.md)
- Extended by: [ADR 0006](0006-sessions-that-deliver-no-issue.md), sessions that deliver no issue (Accepted)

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

The [amendment on how GitHub changes arrive](#amendment-how-github-changes-arrive) proposes another way in its place.

**The owner decides by accepting this ADR. Until then the reader is the source**, and no ingress is opened.

### Reactions

A flow subscribes to event types. The dispatcher hands the events of each item, in order, to the item's flow, and the flow's decisions become jobs. No agent polls.

### Users

Users, their workers, tokens and rights are part of the model and the protocol. A token belongs to a user and a worker. A worker gets only jobs its user may take. The study operates with the owner only.

**Note of 2026-12-26** (#504, [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md#on-github)): a job also carries a short-lived GitHub token for its session. It is in no event and no log.

### Jobs

- Sessions are jobs: the dispatcher holds the state of every item (implement, review, fix, merge) and hands out each agent session as one job.
- Workers pull jobs over HTTPS in the LAN, with one token each.
- A leased job has a heartbeat every 30 s and a lease of 2 min. Each lease has a fencing token; a heartbeat or result with an old token is refused.
- Amendment (#471, 2026-12-26), decided by the owner: a session survives an outage of the dispatcher.
  - A worker keeps a session for 15 minutes while its heartbeats get no answer. An answer that the lease is lost still stops it at once.
  - After a start the dispatcher spares the leases that were live when its expiry last ran, for 5 minutes. Nobody handed out jobs while it was down, so no other worker can have one of them.
  - The price: when only the network of a worker is gone, the dispatcher goes on and gives the job to another worker after the lease time. Two sessions can then work on one item for up to 15 minutes. The fencing token refuses the result of the older one.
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

**Note of 2026-12-28** (#1149): there is no status mirror any more, and the tracker mirrors no state. An issue on GitHub has no status, so the action `mirror` wrote nothing and only filled the log. `item.step_changed` shows the step.

A fake tracker and a fake code host prove the seam in tests: the dispatcher and the flow run without GitHub.

## Consequences

- The store, not GitHub, is the authority on the state of an item; the tracker mirrors it.
- The dispatcher is a single point of failure for the work of the study. It is started by hand, and the log lets it resume where it stopped.
- With the proposed ingress, one route of `server` is reachable from the internet while the study runs.
- River and a Postgres driver are dependencies; the pull request that adds each one names and justifies it.

## Amendment: Read side

- Status: Accepted
- Date: 2026-12-22
- Issues: #79, #80; implementation #81
- Request and response shapes: [protocol.md](../protocol.md#read-side)

A display, for example poimen, needs the state of the instance and the events that change it, without access to Postgres. The owner decided on 2026-12-21: a user sees only their own items and workers, the owner may read all; the stream is SSE from a position; a read token per user is separate from the worker tokens.

### Listener and exchanges

The dispatcher serves two exchanges on the LAN listener of the worker protocol, with the same certificate and therefore the same pinning. A reader presents `Authorization: Bearer <read token>`.

| Exchange | Answers |
| :-- | :-- |
| `GET /v1/state` | the state snapshot and the stream position it was read at |
| `GET /v1/events` | the events after a position, as `text/event-stream` |

A reader never writes. The read side has `GET` only, changes no table and appends no event; it does not even record that a reader was there.

### State snapshot

The snapshot is read in one read-only `REPEATABLE READ` transaction, so its parts and its position fit together.

| Part | Holds |
| :-- | :-- |
| `position` | the last stream position the snapshot contains |
| `workers` | per worker that is not revoked: user, name, tags, slots, slots used (live leases) and free, the last time it was seen (register, pull or heartbeat) and its accounts at their limit |
| `items` | per item the dispatcher has a state for, also a merged one: repository, number, user, step, reason of the last handover, sessions used, pull request, flow name and version |
| `waiting_jobs` | per job no worker has taken: job, item, user, role, since when it waits |
| `leases` | per running lease: job, lease, item, user, worker, role, since when, expiry |

- **Accounts at their limit** are what the last `pull` of the worker reported. The dispatcher stores that report, which needs a migration; an entry whose `resets_at` has passed is left out. A worker that has not pulled since it reached a limit does not show it yet.
- **The reason of the last handover** is that of the last handover write of the item; an item that was given back keeps it.
- **The pull request** is the `pull` of the flow's state, left out when the flow has none.

Not every change of the state is an event: a heartbeat, a registration, an account limit and a new waiting job append none. A display reads the snapshot again for them; the stream alone does not maintain the state.

### Stream and resume rule

`events.position` cannot be what a reader resumes from. It is given out before the commit, so a later position can become visible before an earlier one, and a reader that goes on from the highest position it saw loses the earlier event.

The read side therefore has a **stream position** of its own, given out in the order of the commits:

- A new table `event_stream` holds, for each event, its stream position (an identity column) and its log position.
- A deferred constraint trigger on `events` fills it. It runs at the commit of the appending transaction, takes one advisory lock of the stream and inserts the row. The lock is held until that commit ends, so a stream position becomes visible only after every smaller one.
- The migration gives the events already in the log their stream positions in the order of their log positions.

No writer changes, and no writer can leave it out. The lock is taken after all other work of a transaction and whoever holds it waits for no other lock, so it causes no deadlock; only the commits that append events are serialized. A rolled back transaction may leave a gap, which no later event fills.

Every `position` of the read side is a stream position. The log position stays inside the dispatcher.

**Resume rule.** A reader asks for the events after a position: `GET /v1/events?after=<position>`, or the header `Last-Event-ID`, which wins over the query and which an SSE client sends by itself when it reconnects. The stream holds every event the reader may see with a greater position, in the order of the positions, each with its position as the SSE `id`. A reader that goes on from the last `id` it handled gets every event once. `after=0` is the whole log; a request without a position has status 400, and a position beyond the last one, as after a restored database, has status 409, after which the reader reads the state again.

A state and the stream fit together: a stream after the `position` of a snapshot holds every event the snapshot does not contain, and none it does.

The order of the stream is the order of the commits, which can differ from the order of the log positions for events of transactions that overlapped. The positions a reader sees have gaps, also because of events it may not see; a gap is no loss, though it tells a reader that something happened.

### Event types and payloads

The stream carries every type of the log, as one SSE message each, without an `event:` field, so a type a reader does not know reaches it too. A message has the position, the time, the type, the item or none, the worker for a session event, and `data`.

Payloads are **not** carried whole: those of agent-events can name paths and commands of a session. `data` holds only the fields named here, those present in the event; a type that is not named has an empty `data`.

| Source and type | Fields of `data` |
| :-- | :-- |
| GitHub `item.accepted`, `item.withdrawn` | `number`, `required_tags`, `waiting` |
| GitHub `pull_request.*` | `pull`, `head`, `head_ref`, `base_ref` |
| GitHub `checks.completed` | `pull`, `head`, `conclusion` |
| `job.leased`, `job.lease_lost`, `job.dropped` | `job`, `lease`, `worker`, `expires_at` |
| `job.result`, `job.result_refused` | `job`, `lease`, `outcome`, `summary`, `result` (`number`, `head_commit`, `branch`, `commit`, `verdict`), `usage` |
| `item.step_changed` | `from`, `to` |
| `item.merge_requested`, `item.merge_done`, `item.merge_refused`, `item.merge_failed` | `pull`, `head`, `commit`, `reason` |
| `item.pull_read_requested`, `item.pull_read` | `pull`, `head`, `conflict` |
| `item.conflict_session`, `item.repair_session` | `pull`, `head`, `conflicts`, `repairs`, `budget`, `cause`, `reason` |
| `item.claimed`, `item.claim_refused`, `item.claim_released` | `name`, `until` |
| `tracker.write`, `tracker.write_done`, `tracker.write_failed` | `kind`, `step`, `reason`, `pull`; those of `tracker.write` from its action |
| `timer.set`, `timer.fired` | `name`, `at` |
| session events (agent-events) | `v`, `seq`, `ts`, `run`, `tone`, `needsYou`, `outcome`, `agent` (`harness`, `model`), `step` (`name`, `n`, `total`), `done`, `total`, `partition` (`job`, `lease`, `item`) |

The free text that stays is written for a person: the summary of a result and the reason of a handover or of a repair. Left out are, among others, the `text`, `reason`, `label`, `links`, `subject`, `host` and `origin` of session events, the findings of a review, the errors of merges, reads and tracker writes, and the item that holds a refused claim.

### A stream that stays open

- `GET /v1/events` is exempt from `http.TimeoutHandler`, which bounds every other request and cannot flush. It clears the server's read and write deadlines for its connection and sets its own write deadline before each write.
- While there is nothing to send, the dispatcher writes an SSE comment every 15 s.
- The stream reads the log in bounded batches, each a short query whose rows are read before anything is written, and holds no transaction or connection while it writes or waits. New events wake it without blocking the writer; a reader that does not take a write within its deadline is disconnected and resumes later.
- When the dispatcher stops, it ends the open streams first, then finishes the open requests. A reader reconnects with its last position.

### Read token and visibility

- A read token is a kind of its own, with the prefix `ptr_`, in a table `read_tokens` (user, SHA-256 hash, read all, revocation), which needs a migration; the tokens of the workers stay as they are.
- A user has at most one. `partition token create-read <user> [--all]` on `server` makes it, prints it once and replaces an older one; `partition token revoke-read <user>` revokes it.
- A worker token does not read, and a read token is refused by every worker exchange. A request of the read side without a token, or with an unknown, a revoked or a worker token, has status 401. An open stream ends when its token stops holding, at the latest with the next comment.
- The store has no role "owner": the right to read all belongs to the token and is given when it is made, with `--all`.

The user of an item is the owner the dispatcher stored for it and, before it has one, the `user` of its repository in `partition.yaml`, the one it will get. Without `--all` a token sees:

- the workers of its user;
- the items of its user, and their waiting jobs and leases;
- the events of those items, except one that names a worker of another user, as a refused result can;
- no event without an item.

### What stays out

- **Writes from a display**, such as cancelling a job or handing an item over or back.
- **Webhook ingress.** The read side is served in the LAN only; nothing of it is reachable from outside, and this amendment decides nothing about the ingress above.

**Note of 2026-12-27, proposed** (#548, [ADR 0024](0024-a-person-reaches-the-web-app-from-outside-over-a-mesh-network.md#what-changes-in-other-adrs)): the read side for tokens stays in the LAN. The same reads for a signed-in person on the web listener may be reached from outside over a mesh network.

## Amendment: How GitHub changes arrive

- Status: Proposed
- Date: 2026-12-28
- Issues: #470, #933, #934, #935, #936
- Replaces: the proposal under [Webhook ingress](#webhook-ingress), a tunnel

How changes on GitHub reach the dispatcher is a setting, `github.ingress`, with two modes. Neither opens anything to the outside.

| Mode | Way | Delay | Cost |
| :-- | :-- | :-- | :-- |
| `reader` (default) | the reader alone | a round and its pause: about 3 minutes for 20 repositories; from the end of the checks until the dispatcher saw it 107 s in the median of 22 pull requests, 242 s at most | the reads of every round; an unchanged one is a 304 and costs no quota |
| `deliveries` | the dispatcher reads the delivery log of its GitHub App, `GET /app/hook/deliveries`, and handles each new delivery as a posted webhook | about 4 s until GitHub lists a change, plus the interval | one read per interval, a 304 when nothing is new, and one read for each delivery that is used |

The [trial](../research-log/2026-12-28-github-keeps-the-deliveries-of-a-webhook-nobody-answers.md) speaks for `deliveries`: in 24.5 hours GitHub recorded all 269 deliveries with their payload although the webhook URL never answered, all 147 changes made for it were among them, and following the cursor left no gap. The interval is 10 s by default.

**What it exposes.** Nothing listens. The app needs an active webhook, and GitHub posts every payload to its URL. The URL is therefore one that leads to nobody, such as `https://192.0.2.1/webhooks`, an address reserved for documentation, never a host of somebody else. The log is read with the key of the app, which the dispatcher has already.

**The reader runs in every mode**, as reconciliation. GitHub does not repeat a failed delivery by itself and keeps the log for a limited time, and a delivery names no pull request of a fork for a check. A change that is in no delivery still becomes an event, later. The keys are those of the change, never of a delivery, so a change that both see is one event.

**Not known.** GitHub names no rate limit for these reads; 720 an hour were not refused. Whether a slow URL delays a delivery was not tried.

**Webhooks posted to the dispatcher are not used** (#936). They need a route that is reachable from outside and a tunnel to run, and the log gives the same changes without them. The route `POST /webhooks/github` and `github.webhook_secret_file` stay as they are, off without the key: a dispatcher that GitHub can reach may use them. An issue of its own removes them if nobody does.

`github.reader: pinax` is no third mode: it says where the reader takes its candidate issues from, and changes nothing for pull requests and checks.
