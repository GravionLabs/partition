# Worker protocol

The contract between the dispatcher and a worker, version 1. The [headless worker](worker.md) implements it. The schemas in [`schema/protocol/`](../schema/protocol/) are normative; the Go types are in [`internal/protocol`](../internal/protocol/). Design: [ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md). Terms: [job](../GLOSSARY.md#job), [session](../GLOSSARY.md#session), [lease](../GLOSSARY.md#lease), [fencing token](../GLOSSARY.md#fencing-token).

A job is a flow-agnostic session. The protocol knows no roles of a flow: `role` is a free string.

## Transport

Every route of the dispatcher, with who may call it and its schemas, is in the [reference of endpoints](endpoints.md); the events of the log are in the [reference of events](events.md).

- HTTPS, `POST`, JSON bodies in UTF-8.
- `Authorization: Bearer <token>` on every request of an exchange. The token names the user and the worker, so no message carries an identity of its own that could claim another one.
- A protocol answer, also a refused registration and `lease_lost`, has status 200, except a refused `result`, which has status 409 with the body `lease_lost`. An invalid message has status 400. A missing token has status 401; outside `register`, an unknown or revoked token has status 401 too.
- An answer that is no protocol message is `{"error":"<message>"}`, with status 400 for an invalid message, also a body over 8 MiB, 401 for the token, 500 for a failure of the dispatcher and 503 past `request_timeout`.
- A worker takes a 401 on `heartbeat`, `events` or `result` as a lost lease, since an unknown or revoked token holds none.
- Job and lease ids are strings, `job-<n>` and `lease-<n>`. A lease id the dispatcher never issued is `lease_lost`.

| Exchange | Path | Schema |
| :-- | :-- | :-- |
| `register` | `/v1/register` | [`register.schema.json`](../schema/protocol/register.schema.json) |
| `pull` | `/v1/pull` | [`pull.schema.json`](../schema/protocol/pull.schema.json) |
| `heartbeat` | `/v1/heartbeat` | [`heartbeat.schema.json`](../schema/protocol/heartbeat.schema.json) |
| `events` | `/v1/events` | [`events.schema.json`](../schema/protocol/events.schema.json) |
| `result` | `/v1/result` | [`result.schema.json`](../schema/protocol/result.schema.json) |
| `token` | `/v1/token` | [`token.schema.json`](../schema/protocol/token.schema.json) |

The listener also answers [`GET /healthz`](read.md#health), which is no exchange: it takes no token and no body.

## Rules for every message

- Every request and response carries `protocol_version`. A message of another version is refused; `register` answers with the reason `protocol_version`, and a worker reads that refusal whatever version it carries.
- An unknown field is ignored. A missing required field is refused.
- Field names are case-sensitive.
- Times are RFC 3339. A commit is 40 or 64 lowercase hex digits.

A new optional field and a new result shape are additive and keep the version. A changed meaning or a new required field raises it.

## register

The worker announces its name, its tags, its harnesses with their accounts, its number of slots and its version. A `harness` is the name of a [kind the worker has registered](worker.md#what-a-harness-has-to-provide).

```json register.request
{
  "protocol_version": 1,
  "name": "worker-2",
  "tags": ["macos"],
  "harnesses": [{ "harness": "claude", "accounts": ["personal"] }],
  "slots": 2,
  "version": "0.3.0"
}
```

`version` is optional: the version of the worker's binary, 1 to 64 characters without control characters; another one is an invalid message. A worker that sends none is shown as unknown. A dispatcher that does not know the field ignores it ([order of an update](updating.md#update)).

The answer names the user and the worker the token belongs to:

```json register.response
{ "protocol_version": 1, "accepted": true, "user": "alice", "worker": "worker-2", "settings": { "revision": 0 } }
```

or gives the reason of the refusal: `unknown_token`, `revoked_token` or `protocol_version`.

```json register.response
{ "protocol_version": 1, "accepted": false, "reason": "revoked_token" }
```

A worker that follows the [settings of the store](#settings-of-a-worker) also sends `revision` and `refused`, both optional:

```json register.request
{
  "protocol_version": 1,
  "name": "worker-2",
  "tags": ["macos"],
  "harnesses": [{ "harness": "claude", "accounts": ["personal"] }],
  "slots": 2,
  "revision": 41,
  "refused": [{ "key": "shares", "reason": "not valid shares, or their sum is above the slots" }]
}
```

| Field | Meaning |
| :-- | :-- |
| `revision` | that of the settings the worker applies, 0 before it got any. A worker that sends none does not follow settings, and `refused` of it is not kept |
| `refused` | the keys it did not apply, at most 32, each with `key` (1 to 64 characters) and `reason` (at most 200), both without control characters |

A harness also names its tiers and efforts, for the settings of its [model and effort](worker.md#model-and-effort). Both are optional:

```json register.request
{
  "protocol_version": 1,
  "name": "worker-2",
  "tags": ["macos"],
  "harnesses": [{ "harness": "claude", "accounts": ["personal"], "tiers": ["fast", "standard", "strong"], "efforts": ["low", "medium", "high"] }],
  "slots": 2
}
```

`tiers` are the tiers the worker has and `efforts` those the harness knows. A job on the tier `fast` that a worker without it takes [runs on `standard`](worker.md#the-tier-fast).

A worker also says what it keeps of stopped sessions ([worker.md](worker.md#kept-branches)), in three optional fields:

```json register.request
{
  "protocol_version": 1,
  "name": "worker-2",
  "tags": ["macos"],
  "harnesses": [{ "harness": "claude", "accounts": ["personal"] }],
  "slots": 2,
  "kept_worktrees": 2,
  "kept_bytes": 1400000000,
  "kept": [{ "job": "job-41", "lease": "lease-57" }, { "job": "job-44", "lease": "lease-61" }]
}
```

| Field | Meaning |
| :-- | :-- |
| `kept_worktrees` | the number of its kept worktrees, 0 when it has none |
| `kept_bytes` | the size of their files in bytes |
| `kept` | the `job` and `lease` of each kept worktree, at most 1000; left out without one |

A worker sends both figures or neither: neither before it has counted them after its start and after a count that failed. The dispatcher takes one without the other as neither, and then takes no `kept` either.

The answers of `register`, `pull` and `heartbeat` may name kept worktrees back, each list as `kept` above: `remove_kept`, those a person asked to remove, and `safe_kept`, those that are safe to remove, which the worker removes once they are [old enough](worker.md#remove-kept-worktrees-from-the-web-app). It answers what it did with `POST /v1/kept-removed` ([`kept-removed.schema.json`](../schema/protocol/kept-removed.schema.json)), with `results` of `job`, `lease`, `outcome` (`removed` or `refused`) and an optional `reason`, a fixed sentence without a path; the response has `status` `ok`. A removal stays in `remove_kept` until it is answered. A worker of an older version ignores both lists.

A worker also says in `preconditions` which [preconditions of fenced sessions](worker.md#preconditions-of-fenced-sessions) hold on its machine: at most 16 entries, each with `check`, `result` (`yes`, `no` or `unknown`) and `reason` (at most 300 characters, without control characters). It is left out until the worker made the checks.

A worker may register again while it runs, for example to say that it applies a new revision or that it keeps another worktree. Its leases stay. What a registration leaves out is none. A dispatcher that does not know the fields ignores them.

A worker whose user is [switched off](running.md#take-a-right-away) is refused with the reason of a revoked token. Its token still serves `heartbeat`, `events` and `result` of a live lease, and `pull` is answered without a job, not with 401, which would end the worker.

## Settings of a worker

The answers of an accepted `register`, of `pull` and of `heartbeat` (also with `lease_lost`) have an optional `settings`: the [settings of workers](configuration.md#settings-of-the-workers) of the store that hold for this worker, its own before the defaults, key by key.

```json pull.response
{
  "protocol_version": 1,
  "job": null,
  "settings": {
    "revision": 41,
    "slots": 2,
    "shares": [{ "repo": "acme/shop", "slots": 1 }],
    "lend": false,
    "lean_sessions": false,
    "time_limit": "2h",
    "grace": "5m",
    "tiers": { "claude": { "standard": { "model": "opus", "effort": "high" } } }
  }
}
```

A key that is left out is not set. `revision` changes with every change of the defaults or of the settings of this worker, also a removal, and is 0 before the first one. An answer without `settings` says nothing: the dispatcher could not read them, or is of an older version of partition, and the worker goes on with what it has. `tiers` is by harness and tier; a model is one plain name, an effort one the [harness knows](worker.md#model-and-effort). The number of slots the dispatcher counts with is still the `slots` of the registration.

### Next to the release before

A worker and a dispatcher of this release and of the one before work together in both directions, as an update needs it:

- **A worker of the release before** also sends `max_slots` and, per harness, `models`, the bounds its file sets. The dispatcher takes the registration and does not read them. Such a worker refuses a value beyond its bounds, keeps that of its file and says so in `refused`. It names `efforts` only for a harness with `models`.
- **A worker of the release before** does not read `lean_sessions` of the settings and starts its sessions as before.
- **A dispatcher of the release before** may send `repositories` and `worktree_dir`. The worker does not read them: its paths are those of its file.

## The version of a worker

The same answers, those of an accepted `register`, of `pull` and of `heartbeat`, have an optional `wanted_version`: the version of partition the worker is to go on as.

```json pull.response
{ "protocol_version": 1, "job": null, "wanted_version": "0.18.0" }
```

It is the number of a release, `1.2.3` or `1.2.3-rc.1`, at most 64 characters; an answer with anything else, such as an address or a command, is an invalid message. Without the field the dispatcher asks for nothing. A worker follows only when [its file allows it](worker.md#follow-the-version-of-the-dispatcher), and says so with its registration:

```json register.request
{
  "protocol_version": 1,
  "name": "worker-2",
  "tags": ["macos"],
  "harnesses": [{ "harness": "claude", "accounts": ["personal"] }],
  "slots": 2,
  "version": "0.17.0",
  "follows_version": true,
  "refused_version": { "version": "0.18.0", "reason": "partition 0.18.0 did not come up; partition 0.17.0 was put back and started again" }
}
```

| Field | Meaning |
| :-- | :-- |
| `follows_version` | whether the worker follows; one that sends none does not know `wanted_version` |
| `refused_version` | the `version` it was asked for last and is not, and the `reason` (at most 500 characters, without control characters); left out while nothing was refused. That it took a version shows in `version` |

A worker that does not know `wanted_version` ignores it, and a dispatcher that does not know the two fields ignores them. The dispatcher keeps the two fields of the last registration.

It sends `wanted_version` to one worker at a time, the one whose turn it is in an [update of every machine](updating.md#update-every-machine-with-one-command), and only while it has that version itself. The turn ends when a registration names the version in `version`. A `refused_version` with it, sent since the turn began, stops the update, and so does no such registration within 15 minutes; then no answer carries the field. A worker that is asked again after answers without the field tries at once, also a version it refused before, and sends a refusal again even when it is the same.

## pull

The worker says how many slots are free and, per harness account, whether it is at its limit. `resets_at` is required when `at_limit` is true. The dispatcher gives out no job while the worker runs as many sessions as it may: its registered slots, or a lower [limit of them](queue.md#limit-the-slots-of-a-worker), set by hand or by the [schedule](configuration.md#schedule-of-the-slots). `free_slots` does not know that limit, and no message changed for it.

```json pull.request
{
  "protocol_version": 1,
  "free_slots": 1,
  "accounts": [
    { "harness": "claude", "account": "personal", "at_limit": false },
    { "harness": "claude", "account": "work", "at_limit": true, "resets_at": "2026-12-19T15:00:00Z" }
  ]
}
```

`repos` is optional and lists repositories (`owner/name`, compared without case): the dispatcher then hands out a job of one of them only, and everything else that limits a claim holds as without it. Without `repos` every repository is meant; an empty list is refused. A worker with [shares](worker.md#shares) sends it:

```json pull.request
{
  "protocol_version": 1,
  "free_slots": 2,
  "accounts": [{ "harness": "claude", "account": "personal", "at_limit": false }],
  "repos": ["acme/shop", "acme/website"]
}
```

A dispatcher that does not know `repos` ignores it ([order of an update](updating.md#update)).

The answer holds no job:

```json pull.response
{ "protocol_version": 1, "job": null }
```

or one job with its lease:

```json pull.response
{
  "protocol_version": 1,
  "job": {
    "job_id": "job-17",
    "lease_id": "lease-31",
    "fencing_token": 31,
    "lease_expires_at": "2026-12-19T10:02:00Z",
    "user": "alice",
    "session": {
      "repo": "acme/shop",
      "item": "42",
      "role": "writer",
      "prompt": "Write the change for item 42.",
      "ref": "feat/42-worker-protocol",
      "base": "release/next",
      "tier": "standard",
      "harness": "claude",
      "model": "claude-sonnet-5-5",
      "result_schema": "pull_request"
    },
    "github_token": { "token": "<token>", "expires_at": "2026-12-19T11:00:00Z" }
  }
}
```

| Field of `session` | Meaning |
| :-- | :-- |
| `repo`, `item` | the repository (`owner/name`) and the item in it |
| `role` | a free string from the flow |
| `prompt` | what the session is asked to do |
| `ref` | a branch to work on, or a commit to start detached at; 40 or 64 lowercase hex digits mean a commit |
| `base` | the branch the work is meant for |
| `tier`, `harness`, `model` | which agent runs the session; `model` is optional |
| `result_schema` | the name of the expected result shape |

`job.github_token` is there when the dispatcher has a [session app](github-app.md#the-session-app): a GitHub token of that app for `session.repo` alone, with what `session.role` needs, and `expires_at`, when it ends. A worker that does not know the field ignores it. When GitHub gives no token, the job is not handed out and stays in the queue.

`job.user` is the user the job runs for. It is always the user of the worker's token: a worker gets only jobs of its own user, in repositories granted to that user.

## heartbeat

Sent for every running job. `note` is a short progress note of at most 200 characters; it may be empty.

```json heartbeat.request
{ "protocol_version": 1, "lease_id": "lease-31", "fencing_token": 31, "note": "tests run" }
```

```json heartbeat.response
{ "protocol_version": 1, "status": "ok", "lease_expires_at": "2026-12-19T10:02:30Z" }
```

After `lease_lost` the worker stops the session. The same holds for `lease_lost` as the answer to `events` and `result`.

```json heartbeat.response
{ "protocol_version": 1, "status": "lease_lost" }
```

### Leases and outages

A lease holds for 2 minutes after its claim and after each heartbeat. Then the dispatcher releases it and discards its job, and the flow of the item decides what comes next. An outage of the dispatcher does not end a session ([ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md)):

- A worker keeps a session for 15 minutes while its heartbeats get no answer. `lease_lost` stops it at once, and it then pushes and sends nothing.
- The dispatcher stores when its expiry last ran. After a start, before it answers, it spares the leases that were live then: each holds for at least 5 minutes from the start. Nobody handed out jobs while it was down, so no other worker has one of them. After a [restore of the database](restore.md) it spares none: a lease from before it gets `lease_lost`. A worker that sends a heartbeat or its result within that time goes on under the lease; the lease of one that does not expires, and its job goes on as above.
- A worker that alone cannot reach a running dispatcher loses its lease after 2 minutes, but goes on for up to 15: the fencing token refuses its result.

## token

The worker that holds the lease of a job asks for a new token of the [session app](github-app.md#the-session-app) before the one it has ends. It names the lease and the job. The lease is not extended by it.

```json token.request
{ "protocol_version": 1, "lease_id": "lease-31", "fencing_token": 31, "job_id": "job-17" }
```

```json token.response
{ "protocol_version": 1, "status": "ok", "github_token": { "token": "<token>", "expires_at": "2026-12-19T11:50:00Z" } }
```

Without the lease, with a lost one or for another job than that of the lease the answer is `lease_lost` and holds no token:

```json token.response
{ "protocol_version": 1, "status": "lease_lost" }
```

A dispatcher without a session app answers a holder of the lease with status 404, and one that got no token from GitHub with status 503; both are `{"error":"<message>"}`. A dispatcher of an earlier version does not have the route.

## events

A batch of session events in the [agent-events](https://github.com/GravionLabs/agent-events) format, a specification of JSON lines for the progress of an agent run. Each entry has an `id`, unique within the lease, and the `event`. The id is beside the event, not in it: agent-events uses `id` inside an event for its own purpose. A resent batch is stored once; an id twice in one batch is refused. The dispatcher stores each event in the log with the source `worker:<user>/<worker>` of the token and the key `<lease>/<id>`, `<lease>` being the number of the lease id.

```json events.request
{
  "protocol_version": 1,
  "lease_id": "lease-31",
  "fencing_token": 31,
  "events": [
    {
      "id": "1",
      "event": {
        "v": 1, "seq": 1, "ts": "2026-12-19T10:00:05Z", "run": "01JFG0000000000000000000A1",
        "type": "run.started", "tone": "neutral", "profiles": ["partition@1"], "host": {}
      }
    },
    {
      "id": "2",
      "event": {
        "v": 1, "seq": 2, "ts": "2026-12-19T10:00:06Z", "run": "01JFG0000000000000000000A1",
        "type": "partition.job", "tone": "neutral",
        "partition": { "job": "job-17", "lease": "lease-31", "item": "42" }
      }
    },
    {
      "id": "3",
      "event": {
        "v": 1, "seq": 3, "ts": "2026-12-19T10:00:40Z", "run": "01JFG0000000000000000000A1",
        "type": "step.started", "tone": "info", "step": { "name": "test" }
      }
    }
  ]
}
```

`accepted` lists the ids of the batch that are stored, also those stored before.

```json events.response
{ "protocol_version": 1, "status": "ok", "accepted": ["1", "2", "3"] }
```

### Validation of an event

- The core fields are checked against the pinned core schema in [`schema/agent-events/`](../schema/agent-events/), whose version is in its `VERSION` file.
- A line is at most 16384 bytes, as agent-events requires.
- The rules across lines (gapless `seq`, `run.started` first) are not checked per batch.

### The `partition.` profile

Schema: [`partition-profile.schema.json`](../schema/protocol/partition-profile.schema.json). `run.started` declares it as `partition@1`. Core events are never extended with partition fields; only types of the profile carry the `partition` object.

| `type` | Fields under `partition` | Tone | When |
| :-- | :-- | :-- | :-- |
| `partition.job` | `job` (the job id), `lease` (the lease id), `item` | `neutral` | once per run, after `run.started`: the run belongs to this job |
| `partition.quota` | `core` and `graphql`, each with `used`, `limit` and `reset` (seconds since 1970) as `gh api rate_limit` names them; at least one of the two | `neutral` | when a session starts, every five minutes while it runs, and when it ends ([worker.md](worker.md#quota-of-the-login)) |

A `partition.quota` only measures: the dispatcher stores it like every event of a session, but it wakes no reaction loop and no flow decides on it. It has no login and no token.

## result

Ends a session. `outcome` is `succeeded`, `failed` or `cancelled`. `result` has the shape named by `result_schema` of the job; it is required when the outcome is `succeeded` and may be left out otherwise. `summary` has at most three sentences; a sentence ends at `.`, `!` or `?` followed by white space or the end of the text. A worker sends the first three sentences of a longer one, and a fixed sentence instead of one that is still refused.

`usage` is optional and says what the session used. `lean_sessions` is `true` there for a session started with the [setting](worker.md#lean-sessions) of that name. A worker that does not send it is accepted, and a value it does not know is left out, never estimated. It holds no content of the session.

| Field of `usage` | Meaning |
| :-- | :-- |
| `duration_ms` | how long the harness ran, measured by the worker |
| `turns` | turns of the session |
| `cost_usd` | cost of the session in US dollars, as the harness names it |
| `effort` | the effort the worker passed to the harness, when [the tier names one](worker.md#configuration); otherwise left out |
| `commands` | calls of the shell tool the worker saw in the session, also those of subagents |
| `command_ms` | how long those calls ran, as the worker read the call and its result; time that calls share counts once, so it is never above `duration_ms`. A command started in the background counts with the time until its answer, a call without a result until the session ended |
| `start_tokens` | the input, cache read and cache write tokens of the first answer of the session added up; left out when that answer lacks one of the three or no answer was seen |
| `models` | one entry per model, also those of subagents: `model`, `input_tokens` (without the cache), `output_tokens`, `cache_read_tokens`, `cache_write_tokens`, `cost_usd` |

`commands` and `command_ms` are optional, also for a dispatcher: one that does not know them ignores them, and a result without them is accepted. A worker reports both only when the output of the harness gave usage; a session without shell calls then has 0 in both.

`start_tokens` is optional in both directions. A dispatcher of the release before ignores it and does not keep it, so its report has no start tokens of these sessions. A result of a worker of the release before has none and is taken.

A session that was stopped has no final figures. It then reports the duration, the effort it was started with, the two figures of its commands, its start tokens once an answer was seen and, per model, the input and cache tokens of the answers seen so far; output tokens, turns and cost stay out.

```json result.request pull_request
{
  "protocol_version": 1,
  "lease_id": "lease-31",
  "fencing_token": 31,
  "outcome": "succeeded",
  "result": { "number": 57, "head_commit": "bcaf42d19b8a11dc86e3bee085f1db4e51448d2d" },
  "summary": "Added the protocol. The tests pass.",
  "usage": {
    "duration_ms": 184200,
    "turns": 41,
    "cost_usd": 1.84,
    "effort": "medium",
    "commands": 23,
    "command_ms": 121400,
    "start_tokens": 24200,
    "models": [
      {
        "model": "claude-opus-5-6",
        "input_tokens": 120,
        "output_tokens": 18400,
        "cache_read_tokens": 2100000,
        "cache_write_tokens": 96000,
        "cost_usd": 1.84
      }
    ]
  }
}
```

```json result.request verdict
{
  "protocol_version": 1,
  "lease_id": "lease-32",
  "fencing_token": 32,
  "outcome": "succeeded",
  "result": {
    "verdict": "changes",
    "commit": "bcaf42d19b8a11dc86e3bee085f1db4e51448d2d",
    "findings": [{ "text": "The token is logged.", "path": "internal/worker/run.go", "line": 40, "kind": "security" }],
    "notes": [{ "text": "The helper could have a shorter name.", "path": "internal/worker/run.go" }]
  },
  "summary": "One finding."
}
```

```json result.request verdict
{
  "protocol_version": 1,
  "lease_id": "lease-34",
  "fencing_token": 34,
  "outcome": "succeeded",
  "result": {
    "verdict": "approve",
    "commit": "bcaf42d19b8a11dc86e3bee085f1db4e51448d2d",
    "findings": [],
    "evidence": [
      {
        "criterion": "1 the token is not logged",
        "met": true,
        "test": "TestTheTokenIsNotLogged",
        "path": "internal/worker/run.go",
        "symbol": "runJob",
        "note": "Fails without the change."
      },
      { "criterion": "2 the docs name it", "met": true, "path": "docs/worker.md", "symbol": "Start" }
    ]
  },
  "summary": "Both criteria are met."
}
```

```json result.request commits
{
  "protocol_version": 1,
  "lease_id": "lease-33",
  "fencing_token": 33,
  "outcome": "succeeded",
  "result": { "branch": "feat/42-worker-protocol", "head_commit": "bcaf42d19b8a11dc86e3bee085f1db4e51448d2d" },
  "summary": "Fixed the finding."
}
```

```json result.request report
{
  "protocol_version": 1,
  "lease_id": "lease-35",
  "fencing_token": 35,
  "outcome": "succeeded",
  "result": {
    "entries": [
      {
        "kind": "improvement",
        "subject": "handover of review: budget used",
        "events": [412, 530],
        "figure": "handovers per merged item",
        "direction": "down",
        "size": "0.2",
        "text": "Two items used their budget on the same finding."
      }
    ]
  },
  "summary": "One entry."
}
```

```json result.request candidate_report
{
  "protocol_version": 1,
  "lease_id": "lease-36",
  "fencing_token": 36,
  "outcome": "succeeded",
  "result": {
    "commit": "bcaf42d19b8a11dc86e3bee085f1db4e51448d2d",
    "items": [
      { "item": 7, "criteria": [{ "criterion": 1, "result": "fails", "done": "Pressed the button." }] }
    ],
    "faults": [
      {
        "title": "The button prints nothing",
        "steps": "Start the program and press the button.",
        "expected": "It prints done.",
        "observed": "Nothing happens.",
        "item": 7,
        "criterion": 1
      }
    ]
  },
  "summary": "Item 7 does not work."
}
```

```json result.response
{ "protocol_version": 1, "status": "ok" }
```

A result on a lease that no longer holds (an old fencing token, a released or expired lease, a lease of another worker) has status 409 and the body `{ "protocol_version": 1, "status": "lease_lost" }`. The dispatcher appends it to the log as `job.result_refused`; a resent refusal is stored once. A taken result completes the job and appends `job.result` with the result and the usage in one transaction. A result whose shape is not the job's `result_schema` has status 400.

| Shape | Fields |
| :-- | :-- |
| `pull_request` | `number`, `head_commit`, optional [`conflict_files`](#files-that-conflicted); or [`blocked`](#a-session-that-cannot-deliver) without `number` and `head_commit` |
| `verdict` | `verdict` (`approve` or `changes`), `commit` (the reviewed commit), `findings` (each `text`, optional `path`, `line` and [`kind`](#kind-of-a-finding)), optional [`evidence`](#evidence), [`notes`](#notes-of-a-review), [`items` and `main_path`](#what-an-acceptance-tried), [`faults`](#faults-of-a-repair-session), [`repair_issue` and `red_cause`](#the-repair-of-a-red-base) |
| `commits` | `branch`, `head_commit`, optional [`conflict_files`](#files-that-conflicted) |
| `report` | `entries`, at most 3 and possibly none; each `kind` (`fault` or `improvement`), `subject` (200 characters), `events` (1 to 50 positions of the log, each once), `figure` (100), `direction` (`up` or `down`), `size` (100), `text` (1000) |
| `proposals` | `proposals`, at most 20 and possibly none; each `cause` (100 characters), `findings` (1 to 50 IDs, each once), `measure` (`gate`, `lesson` or `issue-text`), `wording` (2000), `helped` (500) |
| `refinement` | `verdict` (`fine`, `changed`, `questions` or `closed`), `text_sha256`, `title` (256 characters, one line), `body` (60,000), `blockers` (at most 20, each `#<n>` or `<owner>/<repo>#<n>`), `size` (`S`, `M` or `L`), `same_files` (at most 50 issues), optional `parts` (2 to 6; each `title`, `body`, `blockers`, also `part <n>` for an earlier one) and `questions` (at most 10; each `question` (500), `options` (2 to 6, 500 each), `recommendation` (the number of an option) and `reason` (500)) |
| `refine_answers` | `questions` (each `number`, `state` `answered` or `open`, and `text`, one line of at most 500 characters: the decision, or what is unclear), `issues` (each `issue` and the complete `title`, `body`, `blockers`, `size`, `same_files` and optional `parts`, with the limits of `refinement`) and `new_questions` (each `issue` and a question as in `refinement`) |
| `investigation` | `report` with `summary` (2000 characters), `sections` (at most 6; `title` 100, `text` 1500), `findings` (at most 20; `severity` `critical`, `high`, `medium` or `low`, `security`, `title` 100, `place` 200, `evidence` 600, `proposal` 500), `sources` (at most 20, 300) and `untried` (at most 10, 200) |
| `project_review` | `report` with `summary` (2000 characters), `findings` (at most 20; `part` `state`, `gap`, `improvement`, `comparison` or `structure`, at most 5 of them `structure`, `severity`, `security`, `title` 100, `evidence` 600, `proposal` 500, `size` `S`, `M` or `L`; a `comparison` has a `url` (300), every other part a `path` (200) and a full `commit`), `projects` (at most 10; `name` 100, `url` 300), `sources` (at most 20, 300) and `untried` (at most 10, 200) |
| `breakdown` | `issues` (at most 10), each with `title`, `body` and `blockers` |
| `report_check` | `checks`, at most 20; each `finding` (its number, from 1), `confirmed` and, optional, `security` and `note` (200) |
| `release_points` | `points`, each `point`, `holds` and `saw` |
| `candidate_report` | `commit` (the tried commit); `items`, each `item` and `criteria` (each `criterion`, counted from 1 in the list the session was given, `result` `works`, `fails` or `untried`, and `done`, 2000 characters); `faults`, possibly none, each `title` (200 characters), `steps` (4000), `expected` and `observed` (2000) and, when known, `item`, `criterion` and `issue` |

`release_points` is the result of the [check after a release](flow.md#the-check-after-a-release): `points`, 1 to 100, each `point` (500 characters), `holds` (`true` or `false`) and `saw` (2000). It refuses any field it does not name ([`result-release_points.schema.json`](../schema/protocol/result-release_points.schema.json)), and a worker of an earlier version ends such a session as `failed`.

`candidate_report` is the result of the [test of a release candidate](flow.md#the-test-of-a-candidate). It refuses any field it does not name ([`result-candidate_report.schema.json`](../schema/protocol/result-candidate_report.schema.json)). Whether an item or a criterion was given to the session is checked by the release, not here. The protocol version stays 1: a worker of an earlier version starts no harness and ends such a session as `failed` with the summary `The worker does not know the result schema of the job.`, which the release names when it asks a person.

`proposals` is the result of the [learn task](flow.md#learning-from-findings). Like `report` it refuses any field it does not name ([`result-proposals.schema.json`](../schema/protocol/result-proposals.schema.json)), and a worker of an earlier version ends such a session as `failed`.

`report` is the result of the [watching session](flow.md#observing-a-period). Like the nine other strict shapes of the thirteen, `breakdown`, `release_points`, `investigation`, `report_check`, `project_review`, `proposals`, `refinement`, `refine_answers` and `candidate_report`, it refuses any field it does not name ([`result-report.schema.json`](../schema/protocol/result-report.schema.json)); a `summary` beside `entries` is that of the result file, which a worker takes out. The protocol version stays 1: **a worker of an earlier version** is given such a session, starts no harness and ends it as `failed` with the summary `The worker does not know the result schema of the job.`, so the task fails with that reason.

`investigation` and `report_check` are the results of the sessions of the [report flow](flow.md#the-report-flow). Both refuse any field they do not name ([`result-investigation.schema.json`](../schema/protocol/result-investigation.schema.json), [`result-report_check.schema.json`](../schema/protocol/result-report_check.schema.json)); a result over a limit is refused with the path of the field. A `summary` beside `report` or `checks` is that of the result file, which a worker takes out. The protocol version stays 1: a worker of an earlier version ends such a session as `failed`, so the workers are updated first.

`project_review` is the result of the first session of a [project review](flow.md#reviewing-a-project); its check has the shape `report_check`. It refuses any field it does not name ([`result-project_review.schema.json`](../schema/protocol/result-project_review.schema.json)), and a result over a limit is refused with the path of the field. A `summary` beside `report` is that of the result file. The protocol version stays 1: a worker of an earlier version ends such a session as `failed`. So does a worker from before the part `structure`, when the report has a finding of it: update the workers first.

`breakdown` is the result of the first session of a [breakdown](flow.md#breaking-a-feature-down); its check has the shape `verdict`. It refuses any field it does not name ([`result-breakdown.schema.json`](../schema/protocol/result-breakdown.schema.json)): `issues` holds 0 to 10 entries, each with `title` (one line), `body` and `blockers`. Beyond the schema, each body has a heading `Acceptance criteria` with a list, the lines `Touches:`, `Tests:` and `Level:`, and no `Size:` line other than `S` or `M` (the line is voluntary); a blocker is `#<n>`, `<owner>/<repo>#<n>` or `part <n>` of an earlier issue; and no title or body holds a ready mark, a mark of partition or a line that begins with `/release`. An error names what is missing; a worker that refuses such a result says it in the summary of the failed session, so it is the reason of the failed task.

`refinement` is the result of a [refine task](flow.md#refining-an-issue). It refuses any field it does not name ([`result-refinement.schema.json`](../schema/protocol/result-refinement.schema.json)), and beyond the schema, each time with the name of the field:

- `fine` or `closed` whose `title` and `body` are not the text of `text_sha256`, or with `parts`,
- `questions` without a question, and a question with another verdict,
- except with `closed`, the verdict for an issue that is not open, a `body`, also of a part, without acceptance criteria (a heading with a list), a `Tests:` line, a `Touches:` line, the risk or what is out of scope,
- a ready mark, a mark of partition or a line that begins with `/release` in a title, body, question, option or reason,
- a `recommendation` of no option, and a part that waits for itself or a later part.

`text_sha256` is the SHA-256 of the title, a line feed and the body, with LF line endings. The protocol version stays 1: a worker of an earlier version ends such a session as `failed`.

`refine_answers` is the result of the task that works [the answers](flow.md#answers-in-the-collecting-issue) of a person into the texts of a refine run. It refuses any field it does not name ([`result-refine_answers.schema.json`](../schema/protocol/result-refine_answers.schema.json)). Beyond the schema, the texts are held to the rules of a `refinement`, each time with the name of the field, and no question or issue is named twice. The dispatcher also holds it to what the task was given: an entry for every open question, the text of every issue with an answered one, and no other issue than those of the run that have an answered question or are named in an answer.

### A session that cannot deliver

`blocked`, in the shape `pull_request`, says why the session cannot deliver: a text of 1 to 2000 characters that is not only white space. It stands instead of `number` and `head_commit`; a result with both, or with neither, is refused. The `outcome` is `succeeded`, since a `failed` session is run again. An implement session of `default` is told [when to give it](flow.md#a-session-that-cannot-deliver); the other flows take it as a result without a pull request.

The answer is additive, and the protocol version stays 1. A worker of an earlier version refuses it and reports the session as `failed`. A dispatcher of an earlier version refuses it with status 400, and the item goes on once the lease has run out, as after any lost lease; so the dispatcher is [updated first](updating.md#update).

```json result.request pull_request
{
  "protocol_version": 1,
  "lease_id": "lease-32",
  "fencing_token": 32,
  "outcome": "succeeded",
  "result": { "blocked": "The issue needs version 2 of the package acme-flow, and npm has only version 1. Publish it, then give the item back." },
  "summary": "Nothing was changed."
}
```

### A cause that ends by itself

A session whose [prompt asks for it](flow.md#a-cause-that-ends-by-itself) names the time, in RFC 3339, at which a cause ends: a review as `until` on each finding that rests on it, a fix session as `"wait": {"until": "<time>", "cause": "<text>"}` in its result of the shape `commits`. Neither is enforced: a result is never refused for it, and another value counts as absent.

### Files that conflicted

`conflict_files`, in the shapes `commits` and `pull_request`, names the files that conflicted in the merges a session made. The worker fills it from git and drops what the session wrote there: it does each merge commit on the first parents between the commit the session started at and the head of its result (the latest 20) again with `git merge-tree`, which needs Git 2.38 or newer, and takes the files git names. It names at most 50 files, each once, sorted, and none without a conflict, after a rebase or with an older Git. The dispatcher cuts the list to 50 names of at most 1024 bytes before the log keeps it in `job.result`, and drops it from a result of another shape. The field is additive, and the protocol version stays 1: a result of a worker of the version before names no file and is taken. The shape is **not enforced**, since a refused result would be lost.

### Evidence

`evidence` is a list with one entry per acceptance criterion. A session gives it when its prompt asks for it, as the reviews of `default` do ([flow.md](flow.md#evidence-of-a-review)).

| Field of an entry | Meaning |
| :-- | :-- |
| `criterion` | the criterion, by number and short name; required |
| `met` | whether it is met; required |
| `test` | the name of the test that shows it; `test` or `path` is required |
| `path`, `symbol` | the file and the function, type or section in it that meets it |
| `note` | what was run, whether a new test failed without the change, what could not be run |

The field is additive: a result without it stays valid, and the protocol version stays 1. The shape is in `$defs/evidence` of [`result-verdict.schema.json`](../schema/protocol/result-verdict.schema.json) and is **not enforced**: a dispatcher takes a result whose evidence has another shape and stores it as it is, and a worker sends it unchanged. A worker drops a refused result, so a check here would lose the verdict; what the evidence is worth is for the flow to say.

### Notes of a review

`notes` is a list of what a review saw that does not block. Each entry has a `text` and, when it is about a file, its `path`. Notes never change the verdict, count as no findings and are no input of a fix session.

The field is additive: a result without it stays valid, and the protocol version stays 1. A worker of an earlier version passes it on unchanged. The shape is in `$defs/notes` of [`result-verdict.schema.json`](../schema/protocol/result-verdict.schema.json) and, like that of the evidence, is **not enforced**; whoever reads the notes leaves out an entry without a text.

### What an acceptance tried

An [`acceptance`](tasks.md#try-out-the-merged-result) task reports each point it tried beside its verdict. `items` has the shape it has in `candidate_report`: per item its `criteria`, each with `criterion` (counted from 1 in the issue), `result` (`works`, `fails` for does not work or `untried` for could not be tried) and `done`. `main_path` has `result` and `done` for the main path of the product. Both fields are additive and **not enforced**, as the notes are.

### The repair of a red base

A `red-base` task and a repair session for a red base may name the issue of the fault in `repair_issue` of their verdict: `"#12"`, `"owner/repo#12"` or `12`. The field is additive and **not enforced**: a result is never refused for it. The dispatcher records only an issue of the repository of the session, for the red phase the base is in, as `base.repair` ([queue.md](queue.md#the-repair-of-a-red-base)). Its waiting sessions have `repairs_red_base` in the [state](read.md).

Where the [dispatcher releases the repair](flow.md#the-dispatcher-releases-the-repair), the input of a `red-base` task asks for `red_cause`: `merge`, `flaky` or `runner`. It is additive and not enforced; with `flaky` or `runner` no repair is released.

### Faults of a repair session

`faults` is a list of the faults a [repair session](flow.md#repair-sessions) saw that are not of its change. The dispatcher writes the issues and comments about them; the session writes none.

| Field of an entry | Meaning |
| :-- | :-- |
| `title` | the fault in a few words; required |
| `check` | the name of the failing test or check |
| `run` | the run that shows it, as a link or an id |
| `error` | what failed, from the log |
| `issue` | the number of an open issue the session found for the same fault |

The field is additive, and the protocol version stays 1: a result of a worker of the version before, or of a prompt that does not ask for it, has none and is taken. The shape is in `$defs/faults` of [`result-verdict.schema.json`](../schema/protocol/result-verdict.schema.json) and is **not enforced**: an entry the flow cannot read is left out, and one without a title is named by its check or error. Of an `issue` only one of the repository of the session counts.

### Kind of a finding

`kind` says what a finding is about, so findings can be counted. It is optional. A session gives it when its prompt asks for it, as the reviews of `default` do ([flow.md](flow.md#kind-of-a-finding)), and takes the first that fits:

| `kind` | A finding of it | Example |
| :-- | :-- | :-- |
| `criterion-missed` | an acceptance criterion of the issue is not met | "Criterion 2 asks for a `--json` flag, and there is none." |
| `wrong-behavior` | the code does something wrong | "The total ignores the discount." |
| `test-missing` | a change of behavior has no test | "Nothing tests the refusal of an empty name." |
| `test-weak` | a test passes although what it is meant to test is broken | "The test passes with the fix taken back." |
| `docs-outdated` | a document or comment does not say what the code does | "`docs/read.md` does not name the new field." |
| `rule-broken` | a rule of the repository is not followed | "A key file is written with mode 0644." |
| `design` | one of two cases only: a limit or boundary the repository states is broken, or a file, type or function got a second responsibility | "`store.go` now also writes the report, which belongs in `report.go`." |
| `security` | a secret, data or access is not protected | "The token is logged." |
| `other` | none of the above | "The commit holds a file of an editor." |

The list is in `$defs/kind` of [`result-verdict.schema.json`](../schema/protocol/result-verdict.schema.json) and, like the shape of the evidence, is **not enforced**: a result with another value, also one that is no string, is taken and stored as it is, since a refused result would lose the review. Whoever reads such a finding, or one without a kind, gets no `kind` and counts it as `unknown`, not as `other`. The field is additive, and the protocol version stays 1. No decision of a flow depends on it.

## deploy

A worker with a [`deploy` entry](worker.md#deployment) names those repositories in `deploys` of [register](#register), and beside its pulls asks with `POST /v1/deploy`, whatever its slots are. The request has `repos`, each with `repo` and `time_limit_seconds`; no command leaves the worker. The response has `deployment`: `null`, or `id`, `repo` and `version`. A deployment is handed out once.

`POST /v1/deploy-result` ends it: `id`, `outcome` (`succeeded`, `failed` or `timed_out`) and, when it did not succeed, `reason` (at most 500 characters) and `output`, the end of the output (at most 4096 bytes). The response has `status`: `ok`, also for a result sent again, or `lease_lost` when the deployment is not the worker's or ran again meanwhile. It is no session: there is no job, lease, heartbeat or event of the worker. A dispatcher of an older version answers 404, and the worker tries again.

## Read side

What a display reads, decided in the amendment [Read side of ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md#amendment-read-side) (Accepted), which names the visibility of a read token and the resume rule. [read.md](read.md) describes how it behaves, also the [fields of `data` per event type](read.md#data-of-an-event). The shapes are in [`read-state.schema.json`](../schema/protocol/read-state.schema.json), [`read-event.schema.json`](../schema/protocol/read-event.schema.json), [`read-item-events.schema.json`](../schema/protocol/read-item-events.schema.json), [`read-findings.schema.json`](../schema/protocol/read-findings.schema.json), [`read-totals.schema.json`](../schema/protocol/read-totals.schema.json), [`read-trends.schema.json`](../schema/protocol/read-trends.schema.json), [`read-activity.schema.json`](../schema/protocol/read-activity.schema.json), [`read-report.schema.json`](../schema/protocol/read-report.schema.json), [`read-flows.schema.json`](../schema/protocol/read-flows.schema.json), [`read-intake.schema.json`](../schema/protocol/read-intake.schema.json), [`read-open-issues.schema.json`](../schema/protocol/read-open-issues.schema.json), [`read-open-issue.schema.json`](../schema/protocol/read-open-issue.schema.json), [`read-repositories.schema.json`](../schema/protocol/read-repositories.schema.json), [`read-repository-check.schema.json`](../schema/protocol/read-repository-check.schema.json) and [`read-limits.schema.json`](../schema/protocol/read-limits.schema.json). It is not part of the worker protocol: the messages carry `version`, not `protocol_version`.

The [take-over](read.md#take-an-item-over) of a signed-in person, `POST /v1/take-over` on the web listener only, has [`take-over.schema.json`](../schema/protocol/take-over.schema.json) and [`take-over-response.schema.json`](../schema/protocol/take-over-response.schema.json).

The writes of a signed-in person on [pauses, the slots of a worker and handed-over items](read.md#pause-slots-and-giving-back), `POST /v1/pause`, `/v1/unpause`, `/v1/slots` and `/v1/give-back`, are on the web listener only. The shapes are [`pause.schema.json`](../schema/protocol/pause.schema.json), [`unpause.schema.json`](../schema/protocol/unpause.schema.json), [`pause-response.schema.json`](../schema/protocol/pause-response.schema.json), [`slots.schema.json`](../schema/protocol/slots.schema.json), [`slots-response.schema.json`](../schema/protocol/slots-response.schema.json), [`give-back.schema.json`](../schema/protocol/give-back.schema.json) and [`give-back-response.schema.json`](../schema/protocol/give-back-response.schema.json). To [dismiss a failed task](read.md#dismiss-a-failed-task), `POST /v1/dismiss-task`, has [`dismiss-task.schema.json`](../schema/protocol/dismiss-task.schema.json) and [`dismiss-task-response.schema.json`](../schema/protocol/dismiss-task-response.schema.json). To [check for updates](read.md#check-for-updates), `POST /v1/check-update`, has [`check-update.schema.json`](../schema/protocol/check-update.schema.json) and [`check-update-response.schema.json`](../schema/protocol/check-update-response.schema.json). To [start the update of the workers](read.md#start-the-update-of-the-workers), `POST /v1/update-workers`, has [`update-workers.schema.json`](../schema/protocol/update-workers.schema.json) and [`update-workers-response.schema.json`](../schema/protocol/update-workers-response.schema.json). To [start the update of partition](read.md#start-the-update-of-partition), `POST /v1/update-partition`, has [`update-partition.schema.json`](../schema/protocol/update-partition.schema.json) and [`update-partition-response.schema.json`](../schema/protocol/update-partition-response.schema.json). That of the [priority of an issue](read.md#priority-of-an-issue), `POST /v1/priority`, has [`priority.schema.json`](../schema/protocol/priority.schema.json) and [`priority-response.schema.json`](../schema/protocol/priority-response.schema.json).

The writes on an issue that is no item, to [hand it over](read.md#hand-an-issue-over), are on the web listener only: `POST /v1/ready` has [`ready.schema.json`](../schema/protocol/ready.schema.json) and [`ready-response.schema.json`](../schema/protocol/ready-response.schema.json), `POST /v1/refine` [`refine.schema.json`](../schema/protocol/refine.schema.json) and [`refine-response.schema.json`](../schema/protocol/refine-response.schema.json). A refusal is `{"error":"<code>"}` with the [code](read.md#hand-an-issue-over).

A signed-in person [reads and changes settings](read.md#read-and-change-settings) with `GET /v1/settings` and `POST /v1/settings` on the web listener only: the cost limit, the schedules, the settings of the workers, the labels of the instance and the repositories. The shapes are [`settings.schema.json`](../schema/protocol/settings.schema.json), [`setting.schema.json`](../schema/protocol/setting.schema.json), [`setting-change.schema.json`](../schema/protocol/setting-change.schema.json), [`setting-change-response.schema.json`](../schema/protocol/setting-change-response.schema.json) and, for a change from an older state, [`setting-conflict.schema.json`](../schema/protocol/setting-conflict.schema.json).

Same listener, certificate and pinning as above, with `Authorization: Bearer <read token>`. A missing, unknown or revoked token and a worker token have status 401.

| Exchange | Request | Answer |
| :-- | :-- | :-- |
| state | `GET /v1/state`, no body | 200, the snapshot |
| events | `GET /v1/events?after=<position>`, or the header `Last-Event-ID` | 200, `text/event-stream`; 400 without a position; 409 for one beyond the last |
| findings | `GET /v1/findings?repo=<owner/repo>&number=<n>` | 200, the reviews of the item; 400 without both; 404 for no such item |
| item events | `GET /v1/item-events?repo=<owner/repo>&number=<n>`, optionally `&after=<position>` and `&limit=<1 to 200>` | 200, a part of the events of the item; 400 without both or for a bad value; 404 for no such item; 409 for a position beyond the last |
| totals | `GET /v1/totals?since=<time>&until=<time>&repo=<owner/repo>` | 200, the [figures of the period](read.md#figures-of-a-period); 400 without `since` and a later `until` in RFC 3339, or for more than 90 days and an hour; `repo` is optional |
| trends | `GET /v1/trends?since=<time>&until=<time>&time_zone=<name>&repo=<owner/repo>` | 200, the [trends of the period](read.md#trends-of-a-period); 400 without `since`, a later `until` in RFC 3339 and a time zone, or for more than 90 days and an hour; `repo` is optional |
| activity | `GET /v1/activity?since=<time>&until=<time>&repo=<owner/repo>` | 200, the [activity of the period](read.md#activity-of-a-period); 400 without `since` and a later `until` in RFC 3339, or for more than 8 days and an hour; `repo` is optional |
| report | `GET /v1/report?since=<time>&until=<time>&repo=<owner/repo>` | 200, the [report of the period](read.md#report-of-a-period); 400 without `since` and a later `until` in RFC 3339, or for more than 90 days and an hour; `repo` is optional |
| item figures | `GET /v1/item-figures`, no body | 200, the [figures of the items](read.md#figures-of-the-items) the reader may see |
| flows | `GET /v1/flows` | 200, the [flows and the routes to them](read.md#flows-and-routes), the routes by repository only of those the reader may see |
| intake | `GET /v1/intake` | 200, the [open proposals and the issues that are not accepted](read.md#intake), each with its code, only of repositories the reader may see |
| open issues | `GET /v1/open-issues?repo=<owner/repo>`, optionally `&refresh=true` | 200, the [open issues partition does not have yet](read.md#open-issues); 400 without `repo` or for a bad value; 404 for no such repository and without a GitHub App; 502 when GitHub could not be read |
| open issue | `GET /v1/open-issue?repo=<owner/repo>&number=<n>` | 200, the [text of an open issue](read.md#open-issues), also of a proposal and of one of the intake; 400 without both; 404 for no such repository or issue and without a GitHub App; 502 when GitHub could not be read |

The state snapshot. `version` of a worker, `version_differs`, `title`, `pull`, `handover_reason`, `handover_code`, `last_seen` and `resets_at` are left out when there is none.

Additions to version 1, which a reader of the first version ignores; a dispatcher of an older version of partition does not send them:

- `backup`: the last good backup of the store with `at` and `too_old`, see [read.md](read.md#backups). `at` is absent without one.
- `dispatcher_version`, the `version` of a worker and `version_differs`, see [read.md](read.md#versions). A worker without `version` is unknown.
- `title` of an item: that of its last acceptance. Items accepted before have none.
- `needs` of a waiting job: the tags a worker must have.
- `reason` of a waiting job: why no worker takes it, one of the codes of [read.md](read.md#why-a-job-waits).
- `place` and `overlaps` of a waiting job, see [read.md](read.md#places-of-the-waiting-jobs): its turn from 1 among the jobs of its user that wait only for a slot, and the item whose overlap put a later job before it. Both are optional and left out when there is none.
- The exchanges `findings`, `item events`, `totals`, `trends`, `activity`, `report`, `flows` and `intake`.
- `can_take_over`, `can_give_back` and `inactive` of an item, see [read.md](read.md#what-an-item-is).
- `handover_code` of an item and `code` in the `data` of the `tracker.write` of a handover: the [kind of its reason](handover.md#reasons-by-code). Both are optional, and absent for a handover recorded without one.
- `handover_since` of an item: when it was handed over, only in the step `handover`, see [read.md](read.md#what-an-item-is).
- `budget` of an item: the sessions its policy allows. Left out before the item has a policy.
- In `data`, the `role` of a `job.leased`, and the `job` and `lease` of a session event.
- `tasks`: the [tasks](read.md#tasks) with their `kind`, apart from the items, waiting jobs and leases.
- `requested_at`, `ended_at` and `wrote` of a task, see [read.md](read.md#tasks); all three are optional.
- `blocked_issues`: the issues that wait only for open blockers, and `unread_repos`: the repositories not read yet, see [read.md](read.md#issues-that-wait-for-a-blocker). Both are empty lists when there is nothing to name.
- `unreadable_repos`: the repositories whose last read failed, see [read.md](read.md#repositories-that-cannot-be-read). Left out when there is none.
- `priority` and `raised_by` of an item and of a blocked issue, see [read.md](read.md#priorities), absent for a normal one.
- `red_bases`: the repositories whose base is red, and `waits_for_red_base` of an item whose merge waits for it, see [read.md](read.md#red-bases).
- `untold_releases`: the release pull requests that need a person and on which no comment can say so, see [read.md](read.md#release-pull-requests-nobody-was-told-about). Left out when there is none.
- `pauses`: the pauses that hold, see [read.md](read.md#pauses), an empty list without one; and the `reason` `paused` of a waiting job.
- `limit` and `limit_until` of a worker and the `reason` `slot_limit` of a waiting job, see [read.md](read.md#slot-limits). Both fields are left out without a limit.
- `slots_by` and `slots_until` of a worker: why its number of slots holds and until when, see [read.md](read.md#slot-limits).
- `follows_settings`, `settings_revision`, `settings_current` and `refused_settings` of a worker, see [read.md](read.md#settings-of-the-workers).
- `kept_worktrees` and `kept_bytes` of a worker: what it keeps of stopped sessions, see [read.md](read.md#kept-worktrees). Both are left out for a worker that did not report.
- `preconditions` of a worker: the checks of its machine for fenced sessions, see [read.md](read.md#preconditions-of-fenced-sessions). Left out for a worker that did not report.
- `kept` of a worker: its kept worktrees, each with `job`, `lease`, the item (`repo`, `number`, `kind`, `title`) and `ended`, see [read.md](read.md#kept-worktrees).
- `cost_limit`: the cost of the day against its limit, see [read.md](read.md#cost-of-the-day), only with a limit; and the `reason` `daily_cost_limit` of a waiting job.
- The `reason` `open_items_limit` of a waiting job, and `open_items_bound`, which says which bound holds it back, see [read.md](read.md#why-a-job-waits).
- The event `setting.changed` with `repo`, `user`, `worker`, `name`, `old`, `new` and `by` in `data`, see [read.md](read.md#settings).
- `releases`: of each repository its open release and the last ended one, see [read.md](read.md#releases), an empty list without one. An open one names in `commands` what applies now (`approve`, `continue`, `stop`), an ended one has `ended_at`, a released one `released_version` where it is known; all three are optional. In the stream, an event of a release has `item` `null` and names it in `release`.


```js
{
  "version": 1,
  "position": 128,
  "read_at": "2026-12-19T10:01:00Z",
  "dispatcher_version": "0.3.0",
  "backup": { "at": "2026-12-19T03:00:04Z", "too_old": false },
  "workers": [{
    "user": "alice", "name": "worker-2", "version": "0.2.0", "version_differs": true, "tags": ["macos"],
    "slots": 2, "used": 1, "free": 1, "last_seen": "2026-12-19T10:00:50Z",
    "kept_worktrees": 2, "kept_bytes": 1400000000,
    "kept": [
      { "job": "job-41", "lease": "lease-57", "repo": "acme/shop", "number": 38, "title": "[PBI] feat: show the total", "ended": "merged" },
      { "job": "job-44", "lease": "lease-61", "repo": "acme/shop", "number": 42, "title": "[PBI] feat: add a basket" }
    ],
    "accounts_at_limit": [{ "harness": "claude", "account": "work", "resets_at": "2026-12-19T15:00:00Z" }]
  }],
  "items": [{
    "repo": "acme/shop", "number": 42, "title": "[PBI] feat: add a basket", "user": "alice",
    "step": "review", "handover_reason": "the checks of the head failed", "sessions_used": 2, "budget": 5, "pull": 57,
    "flow": { "name": "default", "version": 6 }
  }],
  "waiting_jobs": [{
    "job": "job-18", "repo": "acme/shop", "number": 43, "user": "alice",
    "role": "implement", "since": "2026-12-19T10:00:00Z", "needs": ["macos"], "reason": "no_worker_with_tags"
  }, {
    "job": "job-20", "repo": "acme/shop", "number": 45, "user": "alice",
    "role": "implement", "since": "2026-12-19T10:00:00Z", "needs": [], "reason": "no_free_slot",
    "place": 1, "overlaps": "acme/shop#42"
  }],
  "leases": [{
    "job": "job-17", "lease": "lease-31", "repo": "acme/shop", "number": 42, "user": "alice",
    "worker": "worker-2", "role": "review", "since": "2026-12-19T10:00:00Z", "expires_at": "2026-12-19T10:02:50Z"
  }],
  "blocked_issues": [{
    "repo": "acme/shop", "number": 44, "title": "[PBI] feat: pay for the basket", "user": "alice",
    "blockers": ["acme/shop#42"], "read_at": "2026-12-19T10:00:30Z"
  }],
  "unread_repos": ["acme/site"],
  "pauses": [{ "repo": "acme/site", "reason": "update of the machines", "by": "alice", "since": "2026-12-19T09:58:00Z" }],
  "tasks": [{
    "repo": "acme/shop", "number": 7, "kind": "plan", "user": "alice", "step": "running",
    "sessions_used": 1, "budget": 3, "flow": { "name": "plan", "version": 1 },
    "requested_at": "2026-12-19T10:00:00Z",
    "waiting": { "job": "job-19", "repo": "acme/shop", "number": 7, "user": "alice", "role": "plan", "since": "2026-12-19T10:00:00Z", "needs": [], "reason": "queued" }
  }],
  "releases": [{
    "repo": "acme/shop", "number": 3, "user": "alice", "step": "approval", "open": true,
    "commit": "0123456789abcdef0123456789abcdef01234567", "items": [40, 41],
    "candidate": { "commit": "0123456789abcdef0123456789abcdef01234567", "version": "1.4.0-rc.1", "url": "https://github.com/acme/shop/releases/tag/candidate%2F1.4.0-rc.1" },
    "run_url": "https://github.com/acme/shop/actions/runs/77",
    "waiting": "a person: approve with partition release approve alice acme/shop 1.4.0-rc.1, or merge https://github.com/acme/shop/pull/44. Items: #40, #41.", "needs_person": true, "commands": ["approve", "stop"]
  }]
}
```

The findings of an item: the reviews, the oldest first. `path`, `line` and [`kind`](#kind-of-a-finding) are left out when a finding names none; `line` is that of the reviewed `commit`. `evidence` holds the entries of the review's [evidence](#evidence) that name a `criterion` and say whether it is `met`; it is left out when there is none:

```js
{
  "version": 1,
  "repo": "acme/shop",
  "number": 42,
  "reviews": [{
    "job": "job-16", "time": "2026-12-19T09:55:00Z", "verdict": "changes",
    "commit": "0123456789abcdef0123456789abcdef01234567",
    "findings": [{ "text": "The total ignores the discount.", "path": "basket.go", "line": 27, "kind": "wrong-behavior" }],
    "evidence": [{ "criterion": "1 the total counts the discount", "met": false, "test": "TestDiscount", "path": "basket.go", "symbol": "Total", "note": "Fails." }],
    "notes": [{ "text": "The name of the helper could be shorter.", "path": "basket.go" }]
  }]
}
```

A part of the events of an item. Each entry is a message of the stream, the oldest first; `position` is where the next part (while `more` is true) and then the stream go on:

```js
{
  "version": 1,
  "repo": "acme/shop",
  "number": 42,
  "events": [{
    "version": 1, "position": 120, "time": "2026-12-19T09:50:00Z", "type": "job.leased",
    "item": { "repo": "acme/shop", "number": 42 },
    "data": { "job": 16, "lease": 30, "worker": "worker-2", "role": "review", "expires_at": "2026-12-19T09:52:00Z" }
  }],
  "position": 128,
  "more": false
}
```

The figures of a period. `since` belongs to the period, `until` does not; `repo` is left out without the parameter. `read_at` is when the figures were worked out. `median_lead_seconds`, `median_waited_for_start_seconds`, `median_start_to_merged_seconds` ([what they count](read.md#figures-of-a-period)) and `cost.usd` are `null` when there is nothing to work them out of:

```js
{
  "version": 1,
  "since": "2026-12-19T00:00:00Z",
  "until": "2026-12-20T00:00:00Z",
  "repo": "acme/shop",
  "read_at": "2026-12-19T10:01:00Z",
  "merged": 12, "merged_by_hand": 1, "handovers": 1,
  "median_lead_seconds": 1200,
  "median_waited_for_start_seconds": 240, "median_start_to_merged_seconds": 900,
  "cost": { "usd": 9.1, "sessions": 34, "sessions_with_cost": 30 }
}
```

The event stream. Each event is one message whose `id` is its position; a line that starts with `:` is a comment that keeps the connection open. `item` is `null` for an event of no item, and `worker` is present for a session event only:

```text
id: 129
data: {"version":1,"position":129,"time":"2026-12-19T10:01:05Z","type":"item.step_changed","item":{"repo":"acme/shop","number":42},"data":{"from":"review","to":"merge"}}

id: 131
data: {"version":1,"position":131,"time":"2026-12-19T10:01:06Z","type":"step.started","item":{"repo":"acme/shop","number":42},"worker":{"user":"alice","name":"worker-2"},"data":{"v":1,"seq":3,"ts":"2026-12-19T10:01:06Z","run":"01JFG0000000000000000000A1","tone":"info","step":{"name":"test"}}}

: keep-alive
```

## The dispatcher

`partition dispatch` serves the protocol in the private network, package [`internal/dispatcher`](../internal/dispatcher/). You start it by hand on the dispatcher host, or it [runs there as a service](services.md#run-as-services) of your account.

```sh
partition cert init --host server.lan          # writes dispatcher.crt and dispatcher.key (mode 0600), prints the fingerprint
cp deploy/partition.example.yaml partition.yaml
export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
partition dispatch --listen 192.168.1.10:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

- **TLS.** `cert init` makes a self-signed ECDSA P-256 certificate for one host name or IP address, valid for five years, and never overwrites a file. It prints the fingerprint as `sha256:<64 hex digits>` of the certificate; workers pin it. TLS 1.3 only, and HTTP/1.1 only, so a stalled reader of the event stream holds a connection of its own, which the dispatcher can close.
- **Listener.** `--listen` is required and names a host: an address without a host or with `0.0.0.0` or `::` is refused.
- **Configuration.** `--config` is `partition.yaml` ([configuration.md](configuration.md)): the flows, routes and policies, `request_timeout` (default 30 s) and the optional `github` section. The repositories and their users are not in it but [in the store](configuration.md#settings-in-the-store). An unknown key, or an unknown name of a flow, role, gate or prompt file, is refused. `partition config check <file>` runs the same checks. The database URL stays in `PARTITION_DATABASE_URL`.
- **GitHub.** With a `github` section it is also the event source of GitHub ([github-app.md](github-app.md)): the reader, and with a webhook secret the endpoint `POST /webhooks/github` or with `github.ingress: deliveries` the [delivery log](github-app.md#the-delivery-log) of the app. `--reconcile <interval>` overrides `github.reconcile`.
- **Identity.** User and worker come from the token, never from a body; the `name` of `register` is informational.
- **Timeouts.** Every request, also of a mounted handler, is bounded by `request_timeout` and answered 503 past it, but for the [event stream](read.md#the-stream-stays-open), which stays open.
- **Expiry.** A background loop runs `ExpireLeases` every 10 s; an error is logged and the loop keeps running.
- **Stop.** `SIGINT` or `SIGTERM` stops it: `pull` hands out no job, the listener closes, open requests finish. Leases stay as they are; [after a start](#leases-and-outages) the dispatcher spares them.
- **Log.** One line per request on stderr with user, worker, exchange, job, outcome, status and duration. A token is never logged.
- **Mounted handlers.** Other endpoints, such as the GitHub webhook under `/webhooks/github`, are mounted with `Server.Mount` and bring their own authentication; they get the timeout and the log line, but no token check.
