# Read side

A display, for example [poimen](https://github.com/GravionLabs/poimen) (a desktop app that runs terminals and coding agents), reads the state of the dispatcher and follows the events that change it, without access to Postgres. It only reads: the read side changes no table and appends no event. The [web listener](#a-signed-in-person) has, beside it, writes for a signed-in person: to [take an item over](#take-an-item-over), to [change a setting](#read-and-change-settings), to [pause and unpause](#pause-and-unpause), to [set the priority of an issue](#priority-of-an-issue), to [limit the slots of a worker](#limit-the-slots-of-a-worker), to [give an item back](#give-an-item-back), to [dismiss a failed task](#dismiss-a-failed-task), to [start the update of the workers](#start-the-update-of-the-workers), to [start the update of partition](#start-the-update-of-partition) to [hand an issue over](#hand-an-issue-over) and to [answer the questions of refine runs](#questions-of-refine-runs). The decision is the amendment [Read side of ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md#amendment-read-side); the shapes of the messages are in [protocol.md](protocol.md#read-side). Terms: [read side](../GLOSSARY.md#read-side), [item](../GLOSSARY.md#item).

## Read token

On the dispatcher host, with `PARTITION_DATABASE_URL` set:

```sh
(umask 077; partition token create-read alice > alice.read-token)        # what belongs to alice
(umask 077; partition token create-read alice --all > alice.read-token)  # what belongs to every user
partition token revoke-read alice
```

A read token starts with `ptr_`, is shown once and only its SHA-256 hash is stored. A user has at most one; a new one replaces the older one. It is not a worker token: each is refused where the other belongs.

A user sees their own workers and items. The user of an item is its stored owner and, before it has one, the `user` of its repository in the [settings of the store](configuration.md#repositories-and-labels). Without `--all` a token sees:

- the workers of its user;
- the items of its user, and their waiting jobs and leases;
- the events of those items, except one that names a worker of another user;
- no event without an item, except the [changes of settings](#settings) of its repositories and workers.

The [releases](#releases) and their events are those of the repositories of its user, by the rule of the items.

## Exchanges

The routes of both listeners are in the [reference of endpoints](endpoints.md), the event types in the [reference of events](events.md), the tools of `partition mcp` in the [reference of MCP tools](mcp-tools.md).

All are served on the listener of the worker protocol, with its certificate, so a reader pins the same fingerprint. It presents `Authorization: Bearer <read token>`; without a token, or with an unknown, revoked or worker token, the status is 401.

```sh
curl --cacert dispatcher.crt -H "Authorization: Bearer $(cat alice.read-token)" https://<dispatcher host>:8443/v1/state
curl --cacert dispatcher.crt -H "Authorization: Bearer $(cat alice.read-token)" -N 'https://<dispatcher host>:8443/v1/events?after=128'
```

- **`GET /v1/state`** answers with the workers, items, waiting jobs and leases, and the `position` of the stream they were read at, all from one read-only transaction. It also names the [issues that wait for a blocker](#issues-that-wait-for-a-blocker), which come from the memory of the dispatcher.
- **`GET /v1/events?after=<position>`** answers with a `text/event-stream` of the events after the position. The header `Last-Event-ID` wins over `after`. `after=0` is the whole log. A request without a position is 400; a position beyond the last one, as after a restored database, is 409: read the state again.

- **`GET /v1/findings?repo=<owner/repo>&number=<n>`** answers with the findings of the reviews of one item: every succeeded `review` session with its verdict and reviewed commit, the oldest first, each finding with its text and, when it names them, path, line and [`kind`](protocol.md#kind-of-a-finding), one of a fixed list. A finding without a `kind` counts as `unknown`. The verdicts of other roles are no reviews. A reader sees the findings of the items it sees in the state; for any other item the answer is 404, the same as for one that does not exist. Findings can quote code, so only this exchange carries them: the stream leaves them out. A review also has its [`evidence`](protocol.md#evidence) for the acceptance criteria, when it gave one: each entry with `criterion`, `met` and, when it names them, `test`, `path`, `symbol` and `note`. A stored result can have evidence of any shape; an entry that cannot be read is left out and the verdict and the findings are still returned. Its [`notes`](protocol.md#notes-of-a-review), what it saw that does not block, stand beside the findings, each with its text and, when it names one, the path; a note that cannot be read is left out, and `notes` with it when none is left. Evidence and notes can quote code too, so they go the same way as the findings.

- **`GET /v1/item-events?repo=<owner/repo>&number=<n>`** answers with the [events of one item](#the-past-of-an-item), in parts, as the messages of the stream.
- **`GET /v1/totals?since=<time>&until=<time>`**, with an optional `repo=<owner/repo>`, answers with the [figures of the period](#figures-of-a-period).
- **`GET /v1/trends?since=<time>&until=<time>&time_zone=<name>`**, with an optional `repo=<owner/repo>`, answers with the [trends of the period](#trends-of-a-period): its figures per day, per repository and per worker.
- **`GET /v1/activity?since=<time>&until=<time>`**, with an optional `repo=<owner/repo>`, answers with the [activity of the period](#activity-of-a-period): its merges with their time, and its times of trouble as spans.
- **`GET /v1/report?since=<time>&until=<time>`**, with an optional `repo=<owner/repo>`, answers with the [report of the period](#report-of-a-period): its quality and disturbance figures, their rates, its items and the releases that ended in it.
- **`GET /v1/item-figures`** answers with the [figures of the items](#figures-of-the-items).
- **`GET /v1/flows`** answers with the [flows and the routes to them](#flows-and-routes).
- **`GET /v1/intake`** answers with the [intake](#intake): the open proposals and the issues with the accept label that are not accepted, each with the reason.
- **`GET /v1/open-issues?repo=<owner/repo>`** answers with the [open issues partition does not have yet](#open-issues), and **`GET /v1/open-issue?repo=<owner/repo>&number=<n>`** with the text of an open issue.

[`partition mcp`](watching.md#ask-from-a-coding-agent) is a reader for a coding agent: it asks the state, the findings, the events of an item and the totals with a read token, not the stream, the trends, the activity, the report of a period, the figures of the items or the flows, and answers the tool calls of the Model Context Protocol.

## Backups

`backup` of the state says how old the last good [backup](updating.md#back-up-the-database) is: `at` is when the last run of `backup.command` that succeeded ended, and `too_old` is true when that is longer ago than [`warn_after`](configuration.md#backup) of the setting `backup`. A failed run and one without an end change nothing. Without a good backup `at` is absent; `too_old` is false then, and without `warn_after`. Every reader gets it. A dispatcher of an older release sends no `backup`.

The events `backup.started` and `backup.finished` belong to no item, so the stream sends them to a reader with `--all` only; others see the new time with their next read of the state.

## Health

`GET /healthz`, on the listener of the workers and on the web listener, says whether the dispatcher works. It takes **no token**, so its answer holds nothing but the names of the parts and `ok` or `failing`: no address, no version, no count.

```json
[{"name":"store","state":"ok"},{"name":"reactor","state":"ok"},{"name":"routines","state":"ok"},{"name":"reader","state":"failing"}]
```

The status is 200 when every part is `ok`, else 503.

| Part | Is `failing` when |
| :-- | :-- |
| `store` | the database does not answer a read within 2 s, or within half of `request_timeout` when that is less |
| `reactor` | the reaction loop ended no pass without an error within three sweeps (90 s); an item that fails in every pass makes it so |
| `routines` | a [routine](routines.md) beside the reaction loop ended no run without an error within three of its intervals, at least 90 s; the [log](logs.md#slow-passes) names it |
| `reader` | the reader of GitHub ended no read of all repositories without an error within three of its intervals (`github.reconcile`), also when only one repository cannot be read or a rate limit lasts that long; a read at once after a webhook does not count. Without GitHub in the configuration there is no such part |

After a start the `reactor`, the `routines` and the `reader` are `ok` until their time is over. An answer is given again for 5 s, so many requests cost one read of the store; a request never starts a pass of a loop or a run of a routine, or waits for one. A failed read of the store is logged. [`partition health`](watching.md#health) asks this route.

## Versions

The state names the version of the dispatcher (`dispatcher_version`) and of each worker (`version`), as each worker sent it at its last registration. A worker that sent none, one of an older version of partition, has no `version`: it is unknown. `version_differs` is true for a worker whose version is known and is not that of the dispatcher; an unknown one is not marked. Nothing is refused because of a version. `partition status` shows the same ([watching.md](watching.md#read-the-state)).

The event log has them too, so figures can be read against versions: `dispatcher.started` with the `version` at a start of a dispatcher, and again when the repositories a release can start for change ([store.md](store.md#guarantees)), and `worker.version` with `user`, `worker` and `version` whenever a worker registers with another version than before, empty when it no longer names one. Both are events without an item, so the stream sends them to a reader with `--all` only.

### The wanted version

`update` of the state is the [update of every machine](updating.md#update-every-machine-with-one-command) a person started last: the `version`, `by` and `since`, `stopped`, which is true when no further worker is asked until it is started again, and `lacking`, the reader's workers without the version, each with `user`, `name` and the `reason` as a sentence. It is left out before the first one, and by a dispatcher of an older release. Beside these:

- **`state`** is `goes_on` while a worker that follows lacks the version, `stopped`, `done` when each of them has it, or `held` when the dispatcher has another version and so asks nobody.
- **`turn`** is the worker (`user`, `name`) that is asked now, or the one the update stopped at, and **`reason`** why it stopped. A reader gets both only for a worker they may see.
- **`before`** is the update before this one when that one stopped, with its `version`, `by`, `since`, `turn` and `reason`.

`workers_update` is about the version of the dispatcher itself. `lacking` lists the reader's workers without it, each with `user`, `name`, the `reason` in the same words and `asked`, whether an update asks that worker. `offered` is true when one can be started: a worker that is asked lacks the version, and no update to it goes on. `refused` says why none can be started, for a dispatcher that is a build of its own. The field is left out when the dispatcher names no version.

### The update of partition

`partition_update` is about an [update of partition itself](updating.md#update-partition-in-the-web-app) that the web app or the dispatcher [itself](updating.md#update-partition-by-itself) started. A dispatcher without the web app sends none.

- **`offered`** is true when one to the [newest release](#the-newest-release) can be started: it is newer, the dispatcher can do it and none goes on.
- **`refused`** says why the web app starts none although there is a newer release, and **`command`** what to run on the dispatcher host instead. Only a reader of everything gets both.
- **`auto_refused`** says why the dispatcher does not [update itself](updating.md#update-partition-by-itself) although `update.auto` asks for it, for a reader of everything.
- **`last`** is the one that was started last, absent before the first: `version`, `from`, `by`, `since` and the `state`, `goes_on`, `done` or `failed`. One that ended has `ended`; one that failed has the `reason`, for a reader of everything.

### The newest release

`newest_release` has the `version` of the newest release of partition, `newer`, whether it is newer than the dispatcher, and `read_at`. The dispatcher asks GitHub for it without a token, at most once an hour, and when a person [checks for updates](#check-for-updates), and keeps the version number only. `unread` is true when the last read failed; `version` is then that of the read before, or absent. A withdrawn release is not named. The field is absent until the first read, and for a dispatcher without the web app or without a release version, which asks for none.

## Settings of the workers

Each worker of the state has `follows_settings`: whether it named, at its last registration, the revision of the [settings](configuration.md#settings-of-the-workers) it applies. A worker of an older version of partition does not follow settings: it is `false`, and the worker has none of the fields below. A follower has `settings_revision`, the applied one, `settings_current`, whether that is the one that holds now, and, when it refused some, `refused_settings`, a list of `key` and `reason`. `harnesses` has the harnesses whose [model and effort](worker.md#model-and-effort) the settings choose, each with `harness`, `tiers` and `efforts` as the last registration named them; a worker of the release before is listed there only with a harness for which its file has `models`. `slots`, `used` and `free` are those of its registration, whatever the store says. A dispatcher of an older version of partition sends none of these fields.

## Kept worktrees

`kept_worktrees` of a worker of the state is the number of the worktrees it keeps on its machine because a stopped session left commits there that no remote has ([worker.md](worker.md#kept-branches)), and `kept_bytes` the size of their files. Both are those of its last registration; a worker that keeps none has 0. A worker that did not report has neither field: one of an older version of partition, one that has not counted them yet or whose count failed. A dispatcher of an older version of partition sends neither.

`kept` of a worker lists those worktrees, so that a person sees which may be removed. Each entry has the `job` and `lease` of the session that left it and, of the item of that lease, `repo`, `number`, `title` (an issue with a title) and `kind` (`task` or `release`; an issue has none). `ended` says that the kept commits are of no use any more:

| `ended` | The item |
| :-- | :-- |
| `merged` | is merged |
| `closed` | ended with its issue closed: it is in the step `closed` or, a [report](flow.md#the-report-flow), in `done`, or it is handed over or taken back and its issue was closed after its last acceptance and after its merge was last [taken back](flow.md#a-merge-that-is-taken-back), which opens the issue again |

It is absent for every other item, also for a task and a release. An entry has `job` and `lease` alone when the dispatcher does not know the lease, when the lease was not held by a worker of the same user, or when the reader may not see the item. A registration names at most 1000, so `kept_worktrees` can be larger than the list. A worker of an older version names none, and the list is absent. `waiting` is `true` while a removal a person asked for waits for the worker.

### Remove kept worktrees

`POST /v1/kept-remove` on the [web listener](web-setup.md#web-listener) asks a worker to [remove kept worktrees](worker.md#remove-kept-worktrees-from-the-web-app), for `partition-admin` only: `{"user":"alice","worker":"worker-2","job":"job-41","lease":"lease-57"}` for one, or `{"user":"alice","worker":"worker-2","all_safe":true}` for every one with `ended`. The answer has `version`, `user`, `worker` and `asked`, the number of removals that are new. It is refused with `no_right` (403), and with `no_kept` (404) when the worker is none or its last registration names nothing of what was asked for.

## Preconditions of fenced sessions

`preconditions` of a worker of the state lists what its machine says about the [preconditions of fenced sessions](worker.md#preconditions-of-fenced-sessions), as of its last registration. Each entry has `check` (`login_not_admin`, `ready_mark_not_counted` or `dispatcher_out_of_reach`), `result` (`yes`, `no` or `unknown`) and `reason`, a short text for a person. `yes` means the precondition holds. The list is absent for a worker that did not report: one of an older version of partition, or one that has not made the checks yet. A dispatcher of an older version of partition sends none.

## The past of an item

The stream holds the whole log, so a display of one item does not read its past from it. It asks `GET /v1/item-events?repo=<owner/repo>&number=<n>` instead, which answers with the events of that item, the oldest first, at most 200 at a time (`limit=<n>` asks for fewer). Each is a message of the stream: the same visibility rule, the same named fields. A reader sees the events of the items it sees in the state, a merged item too; for any other item the answer is 404, the same as for one that does not exist.

The answer names a `position`. While `more` is true, ask again with `after=<position>`. After the last part, `position` is where the stream goes on: every event of the item up to it was in a part, and every later one comes from the stream after it, so none is missed and none comes twice. A display that already follows the stream keeps the events of the item by their position and drops what it has. A position beyond the last one, as after a restored database, is 409: start again from 0.

## Figures of a period

The figures are those of [`partition report`](report.md#report), worked out by the same code, of the items the reader sees in the state only. As there, the items of [replay runs](replay.md#compare-two-runs) are left out:

- `merged` are the items partition merged in the period, `merged_by_hand` those a person merged.
- `closed` of the report are the items in `closed`: handed over, and their issue closed. They count neither as handed over nor as open.
- `handovers` counts every handover in the period, also of an item that went on since.
- `median_lead_seconds` is the median time from accepted to merged of the `merged` items.
- `median_waited_for_start_seconds` and `median_start_to_merged_seconds` split that time at the start of the first session after the acceptance it counts from: how long an item waited for a session, and how long it took from there to the merge. For each item the two add up to its time from accepted to merged; the medians do not add up. A merged item without such a session has neither and is left out of both. An item accepted anew, after its merge was taken back, counts from its new acceptance, as its lead time does. Time behind a blocker is before the acceptance and in none of the three.
- `p85_lead_seconds`, `p85_waited_for_start_seconds` and `p85_start_to_merged_seconds` are the 85th percentiles of the same three times: 85 of 100 such items took at most that long. A percentile lies between the two times around its place in proportion, as the median is the 50th. Each is `null` when its median is. A dispatcher of an older version of partition sends none of the three.
- `cost` is of the sessions that started in the period and ended in it. `usd` is the sum of the known costs of `sessions_with_cost` of the `sessions`, so a lower bound.

A figure without data is `null`, never 0. The period is at most 90 days, and one hour more, which days of a time zone are longer when the clocks are set back within them. `read_at` says from when an answer is.

**How old an answer can be.** A report reads the whole period, so an answer is kept in memory for the same reader, period and repository:

- Up to 30 s after its read it is given again, without a new read.
- After that and up to 10 minutes after its read it is given at once, and one new read starts beside the request; requests that come meanwhile start no second one. A read that fails is logged and leaves the kept answer, and the next request tries again.
- Without a kept answer, or with one older than 10 minutes, which is removed, the request waits for the read. So does the first request of a period that moved on, such as after midnight.

Totals, trends, report and activity of the same reader, period and repository that are worked out at the same time share one read of the log. Nothing after the time of the read is counted. No reader gets what was worked out for another, and a kept answer is not given once the repositories changed. So an answer is at most 10 minutes old.

## Trends of a period

The trends are the [figures of a period](#figures-of-a-period) cut into days, for a page that shows how they develop. `time_zone` is a name of the time zone database, such as `Europe/Berlin` or `UTC`; `Local` is refused. The period is at most that of the totals: 90 days and an hour. The token, the rights and [how old an answer can be](#figures-of-a-period) are those of the totals; one is kept for the same reader, period, time zone and repository, and the read of the log is that of the totals of the same period.

```js
{
  "version": 1, "since": "2030-03-30T23:00:00Z", "until": "2030-04-01T22:00:00Z",
  "time_zone": "Europe/Berlin", "read_at": "2030-03-31T10:00:00Z",
  "days": [{
    "day": "2030-03-31", "merged": 2, "merged_by_hand": 0, "handovers": 1, "median_lead_seconds": 5400,
    "median_waited_for_start_seconds": 600, "median_start_to_merged_seconds": 4800,
    "p85_lead_seconds": 7200, "p85_waited_for_start_seconds": 900, "p85_start_to_merged_seconds": 6300,
    "cost": {"usd": 1.5, "sessions": 4, "sessions_with_cost": 3},
    "working_seconds": 3600, "waiting_seconds": 900
  }],
  "repos": [{
    "repo": "owner/name", "merged": 2, "merged_by_hand": 0, "handovers": 1, "median_lead_seconds": 5400,
    "median_waited_for_start_seconds": 600, "median_start_to_merged_seconds": 4800,
    "p85_lead_seconds": 7200, "p85_waited_for_start_seconds": 900, "p85_start_to_merged_seconds": 6300,
    "cost": {"usd": 1.5, "sessions": 4, "sessions_with_cost": 3},
    "working_seconds": 3600, "waiting_seconds": 900
  }],
  "workers": [{
    "user": "owner", "name": "worker-2", "slots_last_registered": 2,
    "days": [{"day": "2030-03-31", "busy_seconds": 3600}]
  }]
}
```

- **Days** are those of `time_zone` that the period touches and that have begun, the oldest first: a day in the future is not in `days`, and today counts up to `read_at`. A day lasts from one midnight to the next, also when that is 23 or 25 hours; the first and the last one are cut to the period.
- **The figures** of a day and of a repository are those of the totals. A merge counts on the day it happened, with its lead time; an item whose merge was taken back within the period counts on no day. A handover counts on its day. A session and its cost count on the day it started. So the days, and the repositories, add up to what `GET /v1/totals` says for the same period: `merged`, `merged_by_hand`, `handovers` and the three figures of `cost`. A median does not add up.
- `working_seconds` is the time of the items with a session, `waiting_seconds` the time without one, added over the items, as in [`partition report`](report.md#report): neither counts the time an item was merged or with a person.
- **`repos`** are the repositories with anything of this in the period.
- **`workers`** are the workers the reader sees in the state: their own, or all for a token made with `--all` and for `partition-admin`. A revoked one is named only when it had a session in the period. `busy_seconds` is the time its slots were in use on the day, the time of all its sessions together, of tasks too. With `repo` it has only the sessions of that repository.
- **`slots_last_registered`** are the slots of the last registration, not those of the day, so a share of use (`busy_seconds` by slots times the length of the day) is an estimate for older days.
- A figure without data is `null`, never 0: `median_lead_seconds` when partition merged nothing, `median_waited_for_start_seconds` and `median_start_to_merged_seconds` also when none of the merged items had a session, each `p85_…` when its median is, `usd` when no cost is known, `working_seconds` and `waiting_seconds` when no item was open, `busy_seconds` when the worker had no session. Counts are counted from the log, so they are 0 when nothing happened.

## Activity of a period

The activity says when within a period something happened, for a page that draws the course of its days. The period is given by `since` and a later `until` in RFC 3339, at most 8 days and an hour, so that 8 days of a time zone fit also when the clocks are set back within them; a longer, missing or unreadable time is 400. The token, `repo` and [how old an answer can be](#figures-of-a-period) are those of the totals, and the read of the log for the merges is that of the totals of the same period.

```js
{
  "version": 1, "since": "2030-03-01T00:00:00Z", "until": "2030-03-08T00:00:00Z", "read_at": "2030-03-08T09:00:00Z",
  "merges": [{"time": "2030-03-02T10:15:00Z", "repo": "owner/name", "number": 7, "title": "Show the delivery date"}],
  "spans": [
    {"kind": "base_red", "repo": "owner/name", "from": "2030-02-28T22:00:00Z", "to": "2030-03-01T08:00:00Z"},
    {"kind": "handover", "repo": "owner/name", "number": 8, "title": "Send mails from a queue", "from": "2030-03-03T09:00:00Z", "to": null},
    {"kind": "release_waiting", "repo": "owner/name", "number": 3, "from": "2030-03-04T12:00:00Z", "to": "2030-03-04T13:00:00Z"},
    {"kind": "idle", "from": "2030-03-05T01:00:00Z", "to": "2030-03-05T07:00:00Z"}
  ]
}
```

- **`merges`** has one entry per merge in the period, by partition or by hand, the oldest first: those `merged` and `merged_by_hand` of the [totals](#figures-of-a-period) count for the same period and `repo`. `title` is that of the last acceptance, empty when it carried none.
- **`spans`** are the times of trouble that reach into the period, the oldest first. Each has the true `from`, also before `since`, and `to`, which is `null` while it lasts and may be after `until`. A span that ended before the period is not there.
- **`base_red`** is a red phase of the base of a `repo`, from its first `base.red` to the next `base.green`.
- **`handover`** is the time an item was in the step `handover`, with its `number` and `title`. It ends when the item leaves the step, also when its issue is closed or the acceptance is withdrawn; an item accepted again while still in the step begins a new one.
- **`release_waiting`** is the time a [release](releases.md#releases) waited for a person, as `needs_person` of the [releases](#releases) says it. `number` is that of the release, not of an issue.
- **`idle`** is an [idle time](watching.md#idle-instance) of the instance. It begins with the `since` of `instance.idle_started`, so with the quiet time, not when the event was written.
- A reader gets the merges, handovers and releases of the items it sees in the state, and the red bases of the repositories of its user; with `--all` every one. `idle` belongs to the instance, so every reader gets it, also with `repo`, which limits all else to one repository. What still lasts of a repository that was removed is left out.

## Report of a period

The report has the quality and disturbance figures of [`partition report`](report.md#report), worked out by the same code, so who sees all gets the same numbers from `partition report --format json` for the same period and repository. The period, `repo`, the token and [how old an answer can be](#figures-of-a-period) are those of the totals: at most 90 days and an hour, and at most 10 minutes old; the read of the log is that of the totals of the same period. A base that is still red counts up to the time of the read when the period ends later, not up to its end.

```js
{
  "version": 1, "since": "2030-03-01T00:00:00Z", "until": "2030-03-08T00:00:00Z", "read_at": "2030-03-08T09:00:00Z",
  "merged": 2, "merged_by_hand": 0, "reverted": 0, "handovers": 1, "conflicts": 0,
  "repair_sessions": 0, "repairs_gave_back": 0, "stopped_sessions": 0, "lease_losses": 0,
  "faults_after_merge": 1, "items_with_fault": 1, "median_merge_to_report_seconds": 3600,
  "faults": [{"repo": "owner/name", "issue": 12, "item": 7, "merge_to_report_seconds": 3600}],
  "unknown_causes": [], "without_cause": [{"repo": "owner/name", "issue": 13}],
  "bases": [{"repo": "owner/name", "red_times": 1, "red_seconds": 900, "red_at_end": false}],
  "flaky_checks": [{"repo": "owner/name", "check": "verify", "commits": ["0123abc"], "fix_sessions": 1}],
  "rates": {
    "first_round_reviews": 2, "first_round_approvals": 1, "first_round_approval_share": 0.5,
    "review_rounds_per_item": 1.5,
    "new_findings_per_merged_item": [{"kind": "test-missing", "findings_per_merged_item": 0.5}],
    "handover_rate": 0.5, "handover_codes": [{"code": "unknown", "count": 1}],
    "faults_per_merged_item": 0.5, "cost_usd_per_merged_item": 0.75,
    "cost_per_merged_item_coverage": {"known_sessions": 3, "sessions": 4},
    "conflicts_per_merged_item": 0
  },
  "median_waited_for_first_session_seconds": 600,
  "wait_reasons": [{"part": "waited_for_first_session", "reason": "no_free_slot", "mean_seconds": 420, "median_seconds": 300, "share": 0.7}],
  "items": [{
    "repo": "owner/name", "number": 7, "outcome": "merged", "lead_seconds": 5400,
    "sessions": {"implement": 1, "review": 1}, "cost_usd": 0.5, "sessions_without_cost": 1, "review_rounds": 1,
    "merged_at": "2030-03-05T10:30:00Z", "handed_over_at": [], "reverted": false, "conflicts": 0, "lease_losses": 0
  }],
  "release_figures": {
    "released": 1, "failed": 0, "stopped": 0, "empty": 0, "success_rate": 1, "median_lead_seconds": 7200
  },
  "releases": [{
    "repo": "owner/name", "number": 4, "step": "released", "version": "v1.4.0",
    "requested_at": "2030-03-05T11:00:00Z", "ended_at": "2030-03-05T13:00:00Z", "duration_seconds": 7200,
    "url": "https://github.com/owner/name/releases/tag/v1.4.0"
  }]
}
```

- **What a reader sees.** The figures, items and rates are of the items the reader sees in the state, each rate worked out from these only. Red bases, flaky checks and bug issues without a stored cause belong to a repository and to no item: the user of the repository sees them, and who sees all. A bug issue with a stored cause goes with that item.
- **Counts** are those of the [report](report.md#report): `handovers` counts every handover, `faults_after_merge` the faults of the items merged in the period, `bases` the repositories whose base was red. `merge_to_report_seconds` and `median_merge_to_report_seconds` count from the last merge of the cause, so they are negative when it was merged again after the bug issue was created.
- **Rates** are those of [`rates`](report.md#rates) of the report. A rate without data is `null`, never 0; `new_findings_per_merged_item` is `null` when no item was merged. `rates` also has `conflicts_per_merged_item`, the [conflicts per merged item](report.md#report) of the report, `null` without a merged item; a dispatcher of an older version of partition does not send it.
- **`items`** are those of the period, with the outcome, the time from accepted to merged (`null` without a merge), the sessions by role, the known cost, the sessions without a known cost and the review rounds. So that a page can list the items behind a count, each also has `merged_at`, when it was merged by partition or by hand, for a merge the period counts (else `null`, also after the merge was taken back); `handed_over_at`, the times of its handovers in the period; `reverted`, whether a merge of it was taken back in the period; and its `conflicts` and `lease_losses` of the period. So `merged` is the number of items with the outcome `merged` and a `merged_at`, `handovers` the number of all `handed_over_at`, `reverted` that of the `reverted` items, and `conflicts` and `lease_losses` the sums.
- **Why jobs waited.** `wait_reasons` splits, for the merged items the reader sees that have [parts](report.md#report), the wait for the first session (`part` `waited_for_first_session`) and the later waits for a worker (`waited_for_worker`) by the [reason](#why-a-job-waits) recorded then, per part the reason with the most time first: `mean_seconds` and `median_seconds` over these items and `share` of the reason in the waiting time of its part. Time without a record has the reason `unknown`. `median_waited_for_first_session_seconds` is the median wait for the first session, `null` without such an item and when nothing was recorded of why they waited. A dispatcher of an older version of partition sends neither field.
- The answer has no text of a finding and no reason of a handover: handovers are counted by their [code](handover.md#reasons-by-code), and one from before there were codes counts as `unknown`.
- **Targets.** `targets` are those of the [report](report.md#targets): per figure with a target `figure`, `target`, `value` (not rounded, `null` without data), `result` (`met`, `missed`, `no_data` or `too_few_items`) and for the success rate `releases`. Without a target, and from a dispatcher of an older version of partition, the field is absent. A kept answer is not given once the targets changed.
- **Releases.** `release_figures` are those of the [report](report.md#report) for the releases that ended in the period, and `releases` lists these, the newest first: `repo`, `number`, `step` (`released`, `failed`, `stopped` or `empty`), `version` where the release run published one, `requested_at`, `ended_at`, `duration_seconds` and, for a release with a version, `url`, its release on GitHub. A reader gets those of the repositories whose [releases](#releases) they see in the state, and `repo` narrows them. A dispatcher of an older version of partition sends neither field.

## Figures by a setting

`GET /v1/setting-figures?setting=<key>&since=<time>&until=<time>`, with an optional `repo=<owner/repo>`, is on the [web listener](web-setup.md#web-listener) only. It answers, to a [signed-in person](#a-signed-in-person), with the groups of [`partition report --by <key>`](report.md#by-the-value-of-a-setting) for the same period: `items`, the figures of the items by the value of the setting, and `sessions`, the means of their ended sessions by value and role. `<key>` is a setting that `--by` takes. The groups are of the items the person sees in the state only. The period, `repo` and [how old an answer can be](#figures-of-a-period) are those of the totals. Another `setting`, and a period the report refuses, are answered with 400. The shape is [`read-setting-figures.schema.json`](../schema/protocol/read-setting-figures.schema.json).

```js
{
  "version": 1, "setting": "lean_sessions",
  "since": "2030-03-01T00:00:00Z", "until": "2030-03-08T00:00:00Z", "read_at": "2030-03-08T09:00:00Z",
  "items": [{
    "value": "on", "items": 3, "merged_items": 2, "review_rounds_per_item": 1.5, "handover_rate": 0,
    "cost_usd_per_merged_item": 0.75, "cost_per_merged_item_coverage": {"known_sessions": 3, "sessions": 4},
    "says_little": true
  }],
  "sessions": [{
    "value": "on", "role": "implement", "sessions": 3, "mean_cost_usd": 0.5, "mean_input_tokens": 1200,
    "mean_output_tokens": 300, "mean_cache_read_tokens": 5000, "mean_cache_write_tokens": null,
    "mean_start_tokens": 14000, "sessions_without_cost": 0, "sessions_without_input_tokens": 0,
    "sessions_without_output_tokens": 0, "sessions_without_cache_read_tokens": 0,
    "sessions_without_cache_write_tokens": 3, "sessions_without_start_tokens": 1
  }]
}
```

A figure that is not known is `null`, never 0. `says_little` marks a value with fewer than 10 merged items. The means are of the sessions the figure is known for; `sessions_without_<figure>` counts the others.

## Figures of the items

`GET /v1/item-figures` answers with one entry for every item the reader may see that partition ever had, by repository and number ([`read-item-figures`](../schema/protocol/read-item-figures.schema.json)). It takes no period: the figures of an item are of its whole time. A task and an issue that was never accepted have no entry.

| Field | What it says |
| :-- | :-- |
| `started_at` | the start of the first session, `null` without one |
| `finished_at` | when the item was last merged, handed over or closed, `null` while partition has it |
| `wait_seconds` | from an acceptance to the first session after it |
| `worked_seconds` | the time a session ran while partition had the item |
| `later_waits_seconds` | the rest of the time partition had the item |
| `review_rounds` | the reviews that ended with a verdict |
| `cost_usd`, `sessions_without_cost` | the sum of the known costs, `null` when none is known, and the sessions that ended without one |

The answer is kept as the [report of a period](#report-of-a-period) is. The web app shows these figures in the [list of all items](web-app-items.md#columns).

## Flows and routes

`GET /v1/flows` says what the flows look like and which repository and label lead to them, so a display can draw the way of an item. The state names the `flow` and `version` of every item and task; the answer describes them. Its shape is [`read-flows.schema.json`](../schema/protocol/read-flows.schema.json).

```js
{
  "version": 1,
  "flows": [{
    "name": "draft", "latest": 1,
    "versions": [{
      "version": 1,
      "steps": [{"name": "new", "kind": "start"}, {"name": "implement", "kind": "session", "role": "implement"}],
      "transitions": [{"from": "new", "to": "implement", "cause": "the item is accepted", "main": true}]
    }]
  }],
  "routes": [
    {"repo": "owner/name", "label": "docs", "policy": "docs", "flow": "draft", "version": 1},
    {"policy": "standard", "flow": "default", "version": 9}
  ]
}
```

- **`flows`** are all registered flows, those of tasks and releases too, by name. `versions` are ascending, `latest` is the highest. Each has its `steps` and `transitions`; a step has a `kind` (`start`, `session`, `wait`, `merge`, `person` or `end`), a `role` when a session runs in it, and `other_roles` when that session may have another role instead. A transition from `*` leads there from every step but that one and those that end an item. `disturbance` marks what is not the normal way. `main` marks the ways of the main way, one chain from the `start` of the flow to an end, or to `handover` where the flow leads to no other end; no disturbance is one, and a dispatcher of an older version sends none.
- **`routes`** are those of `partition.yaml`, in the order they are tried: the first that matches applies. Each names its `repo` or `label` (both absent for the default route), the `policy`, the `flow` and the `version` new items start on. An item keeps the version it started on, so it can differ from that of its route.
- A route by repository is in the answer only for a reader who may see that repository: the user of the repository, or a reader of every user. One of a repository that is not configured is shown to the latter only. A route without a repository, so also the default route, is shown to every reader.
- Prompts, paths of files and secrets are not part of the answer.

## A signed-in person

The [web listener](web-setup.md#web-listener) serves the same `GET /v1/state`, `GET /v1/events`, `GET /v1/findings`, `GET /v1/item-events`, `GET /v1/totals`, `GET /v1/trends`, `GET /v1/activity`, `GET /v1/report`, `GET /v1/item-figures`, `GET /v1/flows`, `GET /v1/intake`, `GET /v1/open-issues` and `GET /v1/open-issue` to a person, with `Authorization: Bearer <access token>` of the [sign-in](configuration.md#web-app). The answers and messages are those above. A read token and a worker token are refused there with 401, and an access token is refused on the listener of the worker protocol.

The `roles` of `GET /v1/me` are `admin`, `operator` and `prompt_editor`, whatever the provider calls them.

Two requests are on the web listener only. `GET /config.json` needs no token and answers what a sign-in needs: `issuer`, `client_id` and `docs_url`, the address of the documentation the app links into ([`web.docs_url`](configuration.md#web-app)); it is not there when the links are off. `GET /v1/me` answers who is signed in, with `user` and the `roles` of the token, for an admin or operator with grants `repos`, the repositories granted to the user that accept new items, and, when [`web.log_viewer_url`](configuration.md#web-app) is set, `log_viewer_url`, the address of the log viewer without a slash at its end. Only a signed-in person gets it: `GET /config.json` does not have it. A dispatcher without the key, or of an older version, does not send the field. With it the app [links into the viewer](web-app.md#open-the-logs-of-an-item), which asks for its own login.

On this page `partition-admin`, `partition-operator` and `partition-prompt-editor` stand for the roles that [`web.admin_role`, `web.operator_role` and `web.prompt_editor_role`](configuration.md#web-app) name; those are the names of the example, and the last one is also the name without the key. `partition-prompt-editor` is given to a person, not for a repository, and only [changes prompts](#read-and-change-prompts).

A person reads as the user their account is linked to, by the same rule as a read token. With the role `partition-admin` they see what belongs to every user, as a token made with `--all`; `partition-operator` shows nothing more. An account without a link gets 403 `account_not_linked`.

A user who is [switched off](running.md#take-a-right-away) reads and changes nothing: their read token is refused with 401 `revoked token`, their linked accounts get 403 `user_disabled`, and an open stream of either ends. Their sessions that run go on. In the state, a worker of such a user has `user_disabled` set to `true`; a reader of an older version ignores the field, and a dispatcher of an older version does not send it.

A stream of a person ends, at the latest with the next comment,

- when its token expires, that is, when the dispatcher no longer accepts it (30 s of leeway for the clocks);
- when the link of the account ends;
- when its user is switched off;
- when a newer token of the account has other roles. A token made before that opens no stream any more (401).

The reader then opens a new stream with a new token after the last `id` it handled, and loses no event. A change of roles or of the link can change what a person sees: read the state again after it, since events before the position are not sent again.

A person may have 8 streams open at once, over all their accounts; another one is refused with 429.

## Repositories the GitHub App can reach

`GET /v1/github/repositories` on the [web listener](web-setup.md#web-listener) lists, for an admin, the repositories of all installations of the [GitHub App](github-app.md#list-the-repositories-of-the-app) of the instance. It only reads. The names of private repositories are in it, so it takes the role `partition-admin`: everyone else gets 403 `no_right`, an account without a link 403 `account_not_linked`, and no valid access token, also a read token or a worker token, 401. The listener of the workers does not have it.

```sh
curl --cacert ca.crt -H "Authorization: Bearer <access token>" https://<dispatcher host>:<port>/v1/github/repositories
```

```json
{"version":1,
 "repositories":[{"repo":"acme/api","default_branch":"main","archived":false,"stored":true}],
 "unread":[{"account":"other","url":"https://github.com/settings/installations/2","error":"github: token of the installation: …"}],
 "missing":{
  "note":"A repository is missing when the app is not installed for it: not on its account, or on selected repositories only.",
  "install_url":"https://github.com/apps/my-partition/installations/new",
  "selected":[{"account":"acme","url":"https://github.com/organizations/acme/settings/installations/1"}]},
 "read_at":"2026-12-24T10:00:00Z"}
```

- **`repositories`** are sorted by name. `stored` says that the store holds the [repository](configuration.md#repositories-and-labels) already, switched on or off; names are compared without case.
- **`unread`** are the installations that could not be read, with the reason; their repositories are not in the list, those of the others are.
- **`missing`** says when a repository can be missing. `install_url` is where the app is installed, for another account or more repositories; `selected` are the installations on selected repositories only, each with the address where they are chosen.
- **`read_at`** is when GitHub was read. GitHub is asked only when the list is asked for, and an answer is kept for 5 minutes; `stored` is asked of the store each time. `?refresh=true` reads anew. Requests at the same time read GitHub once, so one that asks anew while a read runs gets that one. An answer in which every installation that was tried failed is not kept, and neither is a failed read.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 400 | `invalid` | `refresh` is neither `true` nor `false` |
| 404 | `no_github` | the instance has no GitHub App |
| 502 | `github_read_failed` | the app or its installations could not be read, or not within `request_timeout`; the log says why |

The read of the whole list takes at most `request_timeout`. A request that waits for it longer than that gets 503 `request timeout`, and the listener goes on serving. Schema: [`read-repositories.schema.json`](../schema/protocol/read-repositories.schema.json).

## Check a repository

`GET /v1/github/repository-check?repo=<owner/repo>` on the [web listener](web-setup.md#web-listener) lists, for an admin, what a repository lacks to be delivered: the lines of [`partition repo check`](running.md#check-a-repository). It only reads. It takes the role `partition-admin` as the [list of repositories](#repositories-the-github-app-can-reach) does, with the same refusals, and the listener of the workers does not have it.

```sh
curl --cacert ca.crt -H "Authorization: Bearer <access token>" "https://<dispatcher host>:<port>/v1/github/repository-check?repo=acme/api"
```

```json
{"version":1,
 "repo":"acme/api",
 "base":"main",
 "lines":[
  {"requirement":"the app is installed for the repository","required":true,"state":"yes"},
  {"requirement":"the user of the repository exists and has the grant","required":true,"state":"no",
   "reason":"the store holds no user for the repository",
   "do":"add it with partition settings repo add, then partition user grant",
   "doc":"https://github.com/GravionLabs/partition/blob/main/docs/running.md#3-the-user-the-repository-and-the-tokens"}],
 "read_at":"2026-12-26T10:00:00Z"}
```

- **`lines`** are those of the command, the required ones first. `required` says whether delivery needs the line, else it is advice; `state` is `yes`, `no` or `unknown`. A line that is not `yes` has `reason`, `do` (what to do) and `doc` (the link to the documentation).
- **`base`** is the branch that was checked: the one the store holds for the repository, else its default branch. It is empty when that could not be read; the lines that need it are `unknown`.
- **`read_at`** is when GitHub was read. GitHub is asked only when a check is asked for, and what it answered is kept for an hour. What the store holds is asked for each answer, so the line of the user and the grant is always current; a change of another [setting of the repository](configuration.md#repositories-and-labels) reads GitHub anew. `?refresh=true` reads anew. Requests at the same time for one repository read GitHub once, so one that asks anew while a read runs gets that one.
- A read of GitHub ends after `request_timeout`, not with the request that started it. One that was cut off, or of which GitHub answered nothing, is not kept and leaves the kept answer as it was. That something is not there, such as an app that is not installed, is an answer.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 400 | `invalid` | `repo` is not `owner/repo`, or `refresh` is neither `true` nor `false` |
| 404 | `no_github` | the instance has no GitHub App |

A request that waits longer than `request_timeout` gets 503 `request timeout`. A read of GitHub that fails is no error of the request: its lines are `unknown`. Schema: [`read-repository-check.schema.json`](../schema/protocol/read-repository-check.schema.json).

## Take an item over

`POST /v1/take-over` on the [web listener](web-setup.md#web-listener) takes an item in work over for the signed-in person, as [`partition item take`](items.md#take-an-item-over) does for a person on the dispatcher host. The listener of the workers has no write of a person.

```sh
curl --cacert ca.crt -H "Authorization: Bearer <access token>" -H 'Content-Type: application/json' \
  -d '{"repo":"owner/name","number":7}' https://<dispatcher host>:<port>/v1/take-over
```

The access token is read from the header `Authorization` only: a token in a cookie, the address or the body signs nobody in. It needs a role:

| Roles of the person | May take over |
| :-- | :-- |
| `partition-operator` | their own items, of repositories granted to their user |
| `partition-operator` and `partition-admin` | every item |
| `partition-admin` alone, or none | nothing |

The body is a JSON object with `repo` and `number` and nothing else, at most 4 KiB, sent as `application/json`. The answer is `{"version":1,"repo":"owner/name","number":7,"step":"handover"}`: the step the item goes to, which the state shows as soon as the dispatcher has followed the take-over.

A refusal changes nothing and is `{"error":"<code>"}`:

| Status | `error` | Means |
| :-- | :-- | :-- |
| 403 | `no_right` | the role is missing, the repository is not granted to the user, or the item is another user's; a [switched-off](running.md#take-a-right-away) user gets 403 `user_disabled` before that |
| 403 | `account_not_linked` | the account is linked to no user |
| 409 | `merge_asked` | a merge of the item was asked for, and it is not stopped |
| 409 | `taken_over_already` | the item is taken over already |
| 409 | `handed_over_or_ended` | the item is handed over, merged, closed or a report that is done |
| 409 | `not_in_work` | no session of the item was started yet |
| 409 | `not_decided_yet` | the item was given back or accepted again, and the dispatcher has not taken that yet: ask again |
| 409 | `flow_without_take_over` | the flow version of the item does not know the take-over |

An item the person may not see is answered like one that does not exist, with 404. No valid access token is 401, and a request of another shape is 400, 413 (too large) or 415 (another content type), each with a message instead of a code.

The event `item.taken_over` names the user in `by`, has `"via":"web"` and, for the item of another user, names that one in `owner`. No token is logged or stored.

## Pause, slots and giving back

These writes are `POST` requests on the [web listener](web-setup.md#web-listener) only, with the access token in the header `Authorization`, as for the [take-over](#take-an-item-over). The body is a JSON object with the keys named below and no other, at most 4 KiB, sent as `application/json`. Each does what its command does on the dispatcher host, and its event names the signed-in user in `by` and has `"via":"web"`.

A refusal changes nothing and is `{"error":"<code>"}`. All have 400 `invalid` (not JSON, unknown keys or another shape), 403 `no_right` (the role is missing, or it is not the person's), 403 `account_not_linked`, 413 `too_large` and 415 `invalid` (another content type). No valid access token is 401, also with a read token or a worker token. A `repo` is `owner/name` as in the [settings](#read-and-change-settings), at most 200 characters; `user` and `worker` are 1 to 200 characters without control characters; a `reason` has no NUL character. Anything else is another shape.

### Pause and unpause

`POST /v1/pause` with `{"repo":"owner/name","kind":"new_items","reason":"text"}` and `POST /v1/unpause` with `{"repo":"owner/name"}` are [`partition pause` and `unpause`](queue.md#pause). Without `repo` they are those of the instance; `kind` is `all`, also when it is absent, or [`new_items`](queue.md#pause-new-items-only); `reason` is optional, at most 1000 characters.

| Roles of the person | May pause and unpause |
| :-- | :-- |
| `partition-admin` | the instance and every repository |
| `partition-operator` | their own repositories |
| none | nothing |

The answer is `{"version":1,"repo":"owner/name","changed":true,"pauses":[...]}`: whether anything changed, and the pauses that hold what was named, those of the instance and of the repository, each with `repo`, `kind`, `reason`, `by` and `since` as in the [state](#pauses). A pause of `all` replaces one of `new_items`, and the answer then also has `replaced` `true`. Any other pause of what is paused already and an unpause of what is not have `changed` `false` and write no event. An unpause of a repository leaves a pause of the instance. Pausing a repository that is granted to no user is 404 `no_repo` for an admin; an operator gets 403 `no_right` first, unless the repository is their own.

### Priority of an issue

`POST /v1/priority` with `{"repo":"owner/name","number":12,"priority":"high"}` is [`partition priority`](queue.md#priority-of-an-issue); `priority` is `high`, `normal` or `low`. The rights are those of the pause of a repository:

| Roles of the person | May set the priority of an issue |
| :-- | :-- |
| `partition-admin` | in every repository |
| `partition-operator` | in their own repositories |
| none | nothing |

The answer is `{"version":1,"repo":"owner/name","number":12,"old":"normal","priority":"high","changed":true,"state":"blocked","unreleased_blockers":["owner/name#3"]}`. `state` is `accepted`, `blocked` (it waits for a blocker) or `not_accepted`; `unreleased_blockers` are those nobody marked as ready; `raised_by` names the high issue that makes this one count as high, and is absent else. A value the issue has already has `changed` `false` and writes no event. A repository that is granted to no user is 404 `no_repo` for an admin; an operator gets 403 `no_right` first, unless the repository is their own.

### Limit the slots of a worker

`POST /v1/slots` with `{"user":"alice","worker":"worker-2","slots":1,"until":"2026-12-24T06:00:00Z"}` is [`partition slots`](queue.md#limit-the-slots-of-a-worker). `until` is optional, in RFC 3339. `"slots":null`, without `until`, removes the limit.

| Roles of the person | May limit |
| :-- | :-- |
| `partition-operator` | their own workers |
| `partition-operator` and `partition-admin` | every worker |
| `partition-admin` alone, or none | nothing |

The answer is `{"version":1,"user":"alice","worker":"worker-2","max":2,"used":0,"limit":{"slots":1,"until":"...","by":"alice"}}`; `limit` is that set by hand, `null` without one. Removing a limit that does not hold writes no event. More slots than the worker has and an end that is not in the future are 400 `invalid_value` with a `message`; an unknown worker is 404 `no_worker`.

### Dismiss a failed task

`POST /v1/dismiss-task` with `{"repo":"owner/name","number":5}` is [`partition task dismiss`](commands.md); `number` is that of the [task](#tasks). It has the rights of [giving an item back](#give-an-item-back): `partition-operator` dismisses their own tasks of repositories granted to their user, with `partition-admin` too every task. The answer is `{"version":1,"repo":"owner/name","number":5,"changed":true}`; a task that was dismissed already has `changed` `false` and gets no event. The event `task.dismissed` names the user in `by`.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 404 | `no_task` | there is no such task, or the person may not see it |
| 409 | `not_failed` | the task did not fail |

### Check for updates

`POST /v1/check-update` with `{}` has the dispatcher read [the newest release](#the-newest-release) at once. Anything in the body is 400 `invalid`. Only `partition-admin` may ask. It starts no update and does not need `update.web`.

The answer is `{"version":1,"newest_release":{...}}`, with the fields of [the newest release](#the-newest-release). A read that failed is answered so too, with `unread` true. When the last read is less than a minute old, whoever asked for it and also one that failed, the dispatcher does not ask GitHub again and answers with that read.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 403 | `no_right` | the person is no `partition-admin` |
| 409 | `no_release` | the dispatcher is a build of its own; `message` says so |

### Start the update of the workers

`POST /v1/update-workers` with `{}` has the dispatcher ask the workers for the version it runs itself, one after the other, as [`partition update --workers`](updating.md#update-every-machine-with-one-command) does once the dispatcher has the version. The body holds no version, address or command: anything in it is 400 `invalid`. Only `partition-admin` may start it.

The answer is `{"version":1,"wanted_version":"0.19.0","changed":true}`. When that update goes on already, also because someone else started it at the same moment, `changed` is `false` and no event is written. The event `update.requested` names the user in `by`. Before it stores anything, the dispatcher asks GitHub whether its own release is withdrawn.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 409 | `no_release` | the dispatcher is a build of its own; `message` says so |
| 409 | `release_withdrawn` | the release of the dispatcher is withdrawn; `message` is the reason |
| 409 | `update_runs` | an update of partition goes on, which asks the workers itself |
| 502 | `github_read_failed` | GitHub does not say whether it is withdrawn; nothing was started |

### Start the update of partition

`POST /v1/update-partition` with `{"version":"0.20.0"}` has the dispatcher [update partition](updating.md#update-partition-in-the-web-app), itself first. `version` is the release the display showed; the dispatcher takes it only when it is the newest one at that moment. Another key, or anything that is no version, is 400 `invalid`: no address, path, flag or command comes from a display. Only `partition-admin` may start it.

The answer is `{"version":1,"wanted_version":"0.20.0"}`, once the process of the update has begun; `version` is that of the message. Of two starts at the same moment one is taken. The event `update.started` names the user in `by` (`partition`, with `via` `dispatcher`, for one the dispatcher [started itself](updating.md#update-partition-by-itself)), and `update.ended` says what became of it. Every refusal below has a `message`; `update_off` and `update_unsafe` also have the `command` to run instead.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 409 | `update_off` | `update.web` of `partition.yaml` does not allow it |
| 409 | `update_unsafe` | the dispatcher cannot be exchanged and taken back without a person |
| 409 | `no_release` | the dispatcher is a build of its own |
| 409 | `not_newest` | another release is the newest one, or it is not newer than the dispatcher |
| 409 | `release_withdrawn` | the release is withdrawn |
| 409 | `not_signed` | the release has no signature |
| 409 | `update_runs` | an update of this installation goes on, also one by hand |
| 409 | `backup_runs` | a backup of the database runs |
| 409 | `restart_runs` | the dispatcher is asked to exchange itself |
| 409 | `update_not_started` | the process of the update did not begin; nothing was changed |
| 502 | `github_read_failed` | GitHub does not name the newest release; nothing was started |

### Give an item back

`POST /v1/give-back` with `{"repo":"owner/name","number":7}` is [`partition item resume`](items.md#give-a-handed-over-item-back). It has the rights of the [take-over](#take-an-item-over): `partition-operator` gives back their own items of repositories granted to their user, with `partition-admin` too every item. The answer is `{"version":1,"repo":"owner/name","number":7}`; the item goes on when the dispatcher has followed. The event `item.resumed` names, for the item of another user, that one in `owner`.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 404 | `no_item` | there is no such item, or the person may not see it |
| 409 | `not_handed_over` | the item is not handed over |
| 409 | `handover_final` | a handover is final on the flow version of the item |
| 409 | `withdrawn` | the issue is closed or no longer ready |
| 409 | `session_running` | a session of the item still runs |
| 409 | `given_back_already` | it was given back, and the dispatcher has not taken that yet |

### Try to solve

`POST /v1/solve` with `{"repo":"owner/name","number":7,"note":"optional"}` is [Try to solve](handover.md#try-to-solve). It has the rights and the refusals of the give-back, and `note` has at most 1000 characters. `can_solve` of an item in `GET /v1/state` says that its flow takes it.

## Hand an issue over

`POST /v1/ready` and `POST /v1/refine` of the web listener hand an issue that is no item to partition ([ADR 0014](adr/0014-what-a-person-may-do-in-the-web-app.md)): as ready, or to the refinement. `partition-admin` may in every repository, `partition-operator` in their own and in one they have a grant for, nobody else. The released item [belongs to the person](items.md#whom-an-item-belongs-to) who asked. An operator gets 403 `no_right` also for a repository that is not known; an admin gets 404 `no_repo` for it. Whoever has the role can release an issue, also without write access to the repository on GitHub. Each request names one issue, and `partition mcp` has no tool for either.

**Ready.** `{"repo":"owner/name","number":12,"title":"...","body_sha256":"..."}` releases the text the person saw: the title exactly, and the SHA-256 of the body with LF line endings, in lower case hex, as the `body_sha256` of an [open issue](#open-issues) gives it. When GitHub has another title or text, the answer is 409 `issue_changed` and nothing is recorded or written. Else the dispatcher records the release with the person, then the app writes the accept label and the [ready mark](github-app.md#a-mark-of-the-app); an issue with the label `interactive` gets no accept label. The answer is

`{"version":1,"repo":"owner/name","number":12,"mark":"written","skip_labels":[],"blockers":["owner/name#3"],"requires":["owner/name@M001"]}`

- `mark` is `written`, or `pending`: the release is recorded, the write failed, and the dispatcher [writes it later](github-app.md#a-mark-of-the-app).
- `skip_labels`, `blockers` and `requires` are what still holds the issue back: its skip labels and `interactive`, the open issues that block it, and what [`Requires:`](issues.md#lines) lines of it and its Feature name and is not met. The handover removes no skip label. They do not name a [kind of work](issues.md#labels-that-choose-a-kind-of-work) that refuses the issue, nor a [pause](#pauses), during which the issue is accepted and its sessions wait.
- A repeated call writes nothing twice: a release that waits is finished, and a mark that stands with its accept label is left as it is. A person who removed the accept label and asks again gets it again, with a new record.

**Refine.** `{"repo":"owner/name","number":12}` adds the refine label of the repository with the app and releases nothing; a [refine run](flow.md#refine-runs) collects the issue. The answer is `{"version":1,"repo":"owner/name","number":12,"label":"partition:refine","added":true}`; `added` is `false` when the issue had the label.

A refusal writes nothing, but for `release_ended`:

| Status | Code | Why |
| :-- | :-- | :-- |
| 404 | `no_repo` | the repository is not in the store |
| 404 | `no_github` | the instance has no GitHub App |
| 404 | `no_issue` | GitHub has no such issue, or it moved |
| 409 | `already_item` | the issue is an [item](#what-an-item-is) already, also one that was taken back |
| 409 | `pull_request` | the number is that of a pull request |
| 409 | `issue_closed` | the issue is closed |
| 409 | `collecting_issue` | it is the collecting issue of a refine run |
| 409 | `issue_changed` | ready: the title or the text is not the one that was shown |
| 409 | `repository_off` | ready: the repository is switched off |
| 409 | `refinement_off` | refine: the repository does not refine issues or is switched off |
| 409 | `release_ended` | ready: the issue was closed, moved or edited between the check and the write; the release is recorded and nothing is written |
| 502 | `github_read_failed`, `github_write_failed` | GitHub did not answer the read, or refused the label of the refinement |

## Questions of refine runs

`GET /v1/refine-questions` and `POST /v1/refine-answers` of the web listener let a signed-in person answer the questions of a [refine run](flow.md#refine-runs) without a comment on GitHub. A comment in the collecting issue keeps working.

**List.** The answer holds each open run that has a collecting issue and an open question, of the repositories whose [open issues](#open-issues) the person may read. It is read from the store alone, without a request to GitHub, and no cache may keep it:

```json
{"version":1,"runs":[{"repo":"owner/name","run":1,"collecting":20,"no_more_answers":false,"comment_pending":false,
  "issues":[{"issue":12,"title":"...","body":"..."}],
  "questions":[{"number":1,"issue":12,"question":"...","options":["...","..."],"recommendation":1,"reason":"...","pending":false}]}]}
```

- `issues` are those with an open question, each with its latest proposed `title`, `body` and, with a split, `parts`.
- A question has `unclear`, what an answer left unclear, and `pending`: an answer of the web app is not worked in yet.
- `comment_pending`: a comment of the collecting issue is not worked in yet. A comment names no question for the dispatcher, so it is said of the run and not of a question.
- `no_more_answers`: the run has had its 10 sessions on answers.

**Answer.** `{"repo":"owner/name","run":1,"answers":[{"question":1,"option":2},{"question":2,"text":"..."}]}` answers 1 to 50 questions, each once, with the number of an option or a text of 1 to 2000 characters, in a body of at most 640 KiB. Who may: as [to hand an issue over](#hand-an-issue-over). All answers are recorded as one [event](events.md) with the user and the time, and the answer is `{"version":1,"repo":"owner/name","run":1,"questions":[1,2]}`. They are [worked in like a comment](flow.md#answers-in-the-collecting-issue). A refusal records nothing, also when only one answer is wrong:

| Status | Code | Why |
| :-- | :-- | :-- |
| 400 | `invalid` | the body does not fit its schema, a question is there twice or has no such option |
| 403 | `no_right` | the role or the grant is missing |
| 404 | `no_run` | the repository has no run of this number |
| 404 | `no_github` | the instance has no GitHub App |
| 409 | `run_over` | the run is closed or discarded |
| 409 | `question_not_open` | a question does not exist or is answered, or the run has no collecting issue |
| 409 | `no_more_answers` | the run has had its 10 sessions on answers |

## Read and change settings

`GET /v1/settings` and `POST /v1/settings` on the [web listener](web-setup.md#web-listener) read and change, for the signed-in person, the [cost limit of the day](configuration.md#daily-cost-limit), the [schedules of the slots](configuration.md#schedule-of-the-slots), the [settings of the workers](configuration.md#settings-of-the-workers), the [repositories and labels of the instance](configuration.md#settings-in-the-store), the [limits of the policies of flows](configuration.md#limits-of-a-flow), the [limits of the kinds of task](configuration.md#tasks) and the [times of the backup](configuration.md#backup), as [`partition settings`](commands.md) does on the dispatcher host. The access token is read from the header `Authorization` only; a read token and a worker token are refused with 401, and the listener of the workers has neither exchange.

| Roles of the person | Reads | Changes |
| :-- | :-- | :-- |
| `partition-admin` | every setting | every setting; only they add or remove a repository and change its `user` and `base`, the labels of the instance, the limits of a flow and of a kind of task and the times of the backup |
| `partition-operator` | the schedules and settings of their own workers, their own repositories, the limits of the flows and of the kinds of task and the times of the backup | the schedules and settings of their own workers, not the defaults; of their own repositories the labels, the switches, the release section and `on` |
| none | the schedules and settings of their own workers and their own repositories | nothing |

A repository is a person's own when its `user` is the user of their account. An account without a link to a user reads and changes nothing (403 `account_not_linked`).

The answer of `GET` is `{"version":1,"settings":[...]}` with the settings the person may see that the store holds. Each has `name` (`daily_cost_limit`, `schedule`, `repository`, `accept_label`, `skip_labels`, `worker_defaults`, `worker`, `flow:<policy>`, `task:<kind>` or `backup`), for a schedule and for `worker` `user` and `worker`, for a repository `repo`, then `value`, `revision`, `by` and `at` of its last change. `worker` and `worker_defaults` also have `lean_sessions_set`, with `by` and `at` of the change that set the value `lean_sessions` has, not of a later change of another key; it is absent when the key is not set. `value` is `null` for a limit or schedule that was removed, else `{"usd":10,"time_zone":"UTC"}` or `{"time_zone":"Europe/Berlin","schedule":[{"days":["mon"],"from":"22:00","to":"06:00","slots":1}]}`. The value of `worker_defaults` and of `worker` is an object with any of the [keys of the settings of workers](configuration.md#settings-of-the-workers), `shares` in `worker` only, such as `{"slots":2,"time_limit":"2h"}`, and `null` after a removal. The value of `flow:<policy>` is an object with any of the [limits of a flow](configuration.md#limits-of-a-flow), the tiers below `roles`, such as `{"budget":8,"repeat_review":"changes","roles":{"review":{"tier":"strong"}}}`; a key that is left out has its default. A change replaces the whole object, `null` sets every key back, and it applies to the items accepted after it. The dispatcher checks it against its `partition.yaml`, so what the flow of a policy it names does not know is refused. The value of `task:<kind>` is an object with any of `tier`, `budget`, `run_cost_usd` and `week_cost_usd` ([tasks](configuration.md#tasks)), that of `backup` one with any of `at`, `time_zone` and `warn_after` ([backup](configuration.md#backup)); both are replaced whole by a change. A setting that was never set is not listed; its revision is 0. The workers are in the [state](#exchanges).

`accept_label` and `skip_labels` are the labels of the instance: a string and a list, `null` for the default, and an empty list skips nothing. The `value` of a `repository` is everything the store holds of it, and a change sends all of these keys:

```json
{"on":false,"base":"main","user":"alice","accept_label":null,"skip_labels":null,
 "close_issues":false,"flaky_issues":false,"red_base_issues":false,"red_base_repairs":false,"dependency_issues":false,"proposals":false,
 "plan_issues":false,"plan_label":null,
 "rhythms":{"project-review":{"every_weeks":4,"at":"02:00","time_zone":"Europe/Berlin"}},
 "release":{"candidate_workflow":"","release_workflow":"release.yml","test":null,"test_needs":null}}
```

`item_user` (`releaser` or `repository`, [whom an item belongs to](configuration.md#settings-in-the-store)) may be absent or empty, and is then `releaser`; `dependency_issues`, `refine_issues`, `refine_proposals`, `refine_on_label`, `old_labels_ended` and `sandbox` may be absent, in a stored value and in a change, and are `false` then; `rhythms` may be absent too, and is then no [rhythm](configuration.md#rhythm-of-project-reviews), as `null` is. Its keys are `project-review`, [`observe` and `learn`](configuration.md#rhythms-of-observe-and-learn), each with `at`, `time_zone` and one of `every_weeks` or, not for `project-review`, `every_days`; `accept_by_label`, whether [the accepted label](github-app.md#the-accepted-label) accepts an issue, may be absent or `null`, and is then `true`; `refine_clears` may be absent too, and is then empty; `refine_write` and `refine_split` may be absent or `null`, and are then `true`: a clear refinement is [written without a person](flow.md#writing-clear-versions), and a split too; `accepted_label`, `refine_label`, `refine_limit`, `review_proposals_limit` and `refine_at` (`HH:MM` and a time zone) may be absent too, and are then the default, as `null` is; `old_labels_ended` ends the changeover to the [new label names](configuration.md#the-old-names-of-the-labels). `sandbox` `true` marks a [sandbox of replays](replay.md); only an admin changes it, and a change of another person that differs in it is refused with `no_right`. Every other key is required.

A label that is `null` is that of the instance or the default, `release` `null` makes no releases. A new repository, of `revision` 0, has `on` `false`; it is switched on by a later change, once its user has the grant (`partition user grant` on the dispatcher host). An admin removes a repository with the `value` `null` and the `revision` it has, as [`partition settings repo remove`](configuration.md#repositories-and-labels) does; it is refused with 400 `invalid_value` and a `message` that names what is open while the repository is switched on or has an issue, task or release in work. The answer, as that of a removal of a repository the store does not hold from `revision` 0, has `value` `null` and `revision` 0. `GET` does not list a removed repository, and it is added again from `revision` 0. Every key that [stays in the file](configuration.md#settings-in-the-store) are unknown here.

```sh
curl --cacert ca.crt -H "Authorization: Bearer <access token>" -H 'Content-Type: application/json' \
  -d '{"name":"daily_cost_limit","revision":0,"value":{"usd":10,"time_zone":"Europe/Berlin"}}' \
  https://<dispatcher host>:<port>/v1/settings
```

The body of `POST` has `name`, for a schedule and for `worker` also `user` and `worker`, for a repository `repo`, then `revision` and `value` and nothing else, at most 16 KiB, sent as `application/json`. `revision` names the state the change was made from: that of the setting as it was read, 0 for one that was not listed. `value` `null` removes the limit, the schedule or the settings of workers and sets a label back to its default. The value is checked as the command checks it, and the change is the event [`setting.changed`](#settings) with the signed-in user in `by`. A limit or schedule applies from the next claim on, a repository or label at once, and settings of workers are sent from the next exchange on. The answer is `{"version":1,"setting":{...}}` with the setting as it is now. A change to the value the setting has, and removing what was never set, write no event.

A refusal changes nothing:

| Status | `error` | Means |
| :-- | :-- | :-- |
| 400 | `invalid` | the body is not JSON, has unknown fields or another shape |
| 400 | `invalid_value` | the check of the command refuses the value; `message` says why |
| 403 | `no_right` | the role is missing, or the setting is not the person's |
| 403 | `account_not_linked` | the account is linked to no user |
| 404 | `no_worker` | the user has no worker of that name; a [removed](#add-and-remove-workers) one gets no schedule |
| 409 | `changed_since` | the setting changed since `revision`; `version` and `setting` are the current state |
| 413 | `too_large` | the body is larger than 16 KiB |
| 415 | `invalid` | the content type is not `application/json` |

### Limits

`GET /v1/limits` on the web listener says what the pages [Flows and Tasks and backup](web-app-settings.md#flows-tasks-and-backup) show, to a person with the role `partition-operator` or `partition-admin`; without one it answers 403 `no_right`. Its shape is [`read-limits.schema.json`](../schema/protocol/read-limits.schema.json). `policies` are those of `flows` in `partition.yaml`, `tasks` the kinds of task and `backup` the times of the backup. Each has the `name` of its setting, the `revision` and `value` that `POST /v1/settings` takes, and `keys`: every key that can be set, with its `default`, empty when nothing holds without it, and, when it is set, `by` and `at` of the change that set it, not of a change of another key. A key that is `unused` is set in the store and not known by the flow of the policy. `may_change` says that the person is an admin. `backup_command` says whether the dispatcher has a `backup.command`, and is absent before one said so.

## Read and change prompts

`GET /v1/prompts` and `POST /v1/prompts` on the [web listener](web-setup.md#web-listener) read and change the prompts of the roles of the sessions, and the texts a [flow adds](flow.md#the-texts-the-flow-adds) to them. Every signed-in person with a linked account reads them. A change needs the role `partition-prompt-editor`; `partition-admin` alone, `partition-operator` alone or both do not change a prompt. A worker token and a read token are refused with 401, the listener of the workers has neither exchange, and no [tool of the MCP server](mcp-tools.md) calls them. A change is also refused, with 403 `no_right`, with a token that names another client than [`web.client_id`](configuration.md#web-app) in `azp`, `client_id` or `appid`: a token that a program keeps on a machine could otherwise be read by a session there and change what later sessions are told. A token that names no client is not refused for that.

`GET` answers `may_change`, `required_role` (the name of the role in the configuration) and `prompts`, one for each role that has a prompt and one for each text a flow adds. Each has `role` (the name of the role or of the text), `placeholders` (those a stored text must hold), `source` (`default`, `file` or `stored`), `texts` (what is in force: the stored text alone, else the files of the configuration with the entries that name them in `where`, and the default when an entry names no file), `otherwise` (what a removal brings back, only while a text is stored), `revision`, `by` and `at`. A text a flow adds also has `part`: the `roles` whose sessions get it, `when`, and, for one used in place of the prompt of a role, that role in `replaces` and `yields` while a text of its own of that role is used instead; and `fields`, those of the result a stored text must ask for. With a stored text `default_changed` says whether the built-in text is another than when the text was stored; it is absent for a text stored by a version that did not record that. With `?role=<name>` the answer has that prompt only, with `default`, the built-in text, and `versions`, the newest first: `version`, `text` (`null` for a removal), `by` and `at`. A name without a prompt is 404.

The body of `POST` is `{"role":"review","revision":0,"text":"..."}` and nothing else, at most 200 KiB, sent as `application/json`. `revision` is that of the prompt as it was read, 0 for one nobody changed. `text` `null` removes the stored prompt. The answer is `{"version":1,"prompt":{...}}`. The text in force again is no new version, and a removal of nothing is none either.

| Status | `error` | Means |
| :-- | :-- | :-- |
| 400 | `invalid` | the body is not JSON, has unknown fields or another shape |
| 400 | `invalid_value` | the text is empty, larger than 32 KiB, has a NUL character, lacks a placeholder of the prompt or does not name a field of the result the flow reads, or there is no such prompt; `message` says which |
| 403 | `no_right` | the role `partition-prompt-editor` is missing, or the token is of another client |
| 403 | `account_not_linked` | the account is linked to no user |
| 409 | `changed_since` | the prompt changed since `revision`; `version` and `prompt` are the current state |
| 413 | `too_large` | the body is larger than 200 KiB |
| 415 | `invalid` | the content type is not `application/json` |

- **Placeholders.** A role needs those its default prompt holds, except the ones the flow appends by itself when a text leaves them out: `{input}` and `{findings}` of `project-review`, `project-review-check`, `breakdown` and `breakdown-check`, and `{findings}` of `check-report`.
- **What a flow adds.** The [check before the end](flow.md#check-before-the-end), the request for the evidence and the texts of the special cases are prompts with [names of their own](flow.md#the-texts-the-flow-adds), read and changed like that of a role. They are added to a stored text of a role as to any other. `conflict` is used in place of the prompt of `fix`: the stored `conflict`, else a text of its own for `fix`, else the built-in `conflict`.
- **Fields.** `evidence` and `kind` ask for fields of the result that the flow reads, so a stored text has to name each of them in quotes or backticks. The other fields the worker names to every session itself.
- **The built-in text.** The event of a change has in `built_in` the SHA-256 of the built-in text of that time. A later version with another one says so in `default_changed`, until the stored text is changed or removed.
- **Where it holds.** A stored prompt holds for the whole instance, takes precedence over the files of the configuration and the default, and applies to every job made after the change, also of items accepted before. A session that runs again gets the prompt it had. The dispatcher does not write it into the policy of an item, so removing it brings back the file or default.
- **Versions.** Each change is the event [`setting.changed`](#settings) with the name `prompt:<role>`, the text in `old` and `new` and the user in `by`. The version of a prompt is the position of that event. A job made from a stored prompt records it as `prompt_version`, and those of the stored texts the flow added as `part_versions`, an object by name, in its arguments and in its event `job.leased`; a default or a file is not recorded. A former version is brought back by sending its text again.

## Add and remove workers

`POST /v1/workers` on the [web listener](web-setup.md#web-listener) adds a worker, gives it a new token or removes it, for the signed-in person. Every action needs `partition-admin`, for the workers of every user; `partition-operator` alone, or no role, is 403 `no_right`, also for their own workers. The access token is read from the header `Authorization` only, and the listener of the workers has no such exchange. The body is `{"action":"add","user":"alice","worker":"worker-2"}` with `action` `add`, `new_token` or `remove` and nothing else, at most 4 KiB, sent as `application/json`.

| `action` | Does |
| :-- | :-- |
| `add` | makes the worker with a new token. The name is up to 64 letters, digits, `.`, `_` and `-` and starts with a letter or digit. The name of a worker that is removed, or whose token was revoked, is used again, without what that worker announced; that of any other is refused |
| `new_token` | gives a worker that is not removed a new token. The old one stops working, so the running worker ends at its next request |
| `remove` | revokes the token and removes its schedule, its other settings and a limit set by hand, so it leaves the state and the settings. Its events, leases and [figures](#trends-of-a-period) stay. A worker with a running session is refused. Removing what is removed already changes nothing |

The answer of `add` and `new_token` is `{"version":1,"user":"alice","worker":"worker-2","token":"ptn_…","command":"partition worker …","config":"…"}`: the token, the command that starts the worker with the token in the file `<worker>.token`, and a [`worker.yaml`](worker.md#configuration) to begin with, with the fingerprint of the dispatcher. The dispatcher names itself as its certificate does, at the port of `--listen`. **The token is in this answer only.** The store keeps its hash, no log and no event has it, and the answer is `Cache-Control: no-store`. When the answer is lost, ask for a `new_token`. The answer of `remove` has `version`, `user` and `worker`. partition starts no process on any machine: the worker is started there by a person.

A refusal changes nothing and is `{"error":"<code>"}`, beside those of [all writes](#pause-slots-and-giving-back):

| Status | `error` | Means |
| :-- | :-- | :-- |
| 400 | `invalid_value` | the name cannot be a new worker's; `message` says why |
| 404 | `no_user` | `add`: there is no such user |
| 404 | `no_worker` | there is no such worker, or for `new_token` it is removed |
| 404 | `no_listener` | the dispatcher does not know how a worker reaches it |
| 409 | `worker_exists` | `add`: a worker of the name is not removed |
| 409 | `running_sessions` | `remove`: `sessions` has `repo`, `number`, `kind` and `role` of each running session |

Each change is an event of no item, written with it in one transaction: `worker.added`, `worker.token_replaced` or `worker.removed`, with `user`, `worker`, `by` and `"via":"web"`; a removal also writes [`setting.changed`](#settings) for each removed setting and `worker.slots_unlimited` for a removed limit. The stream sends them to a reader with `--all` only.

## What an item is

`can_take_over` says that the flow version of the item knows the take-over, `can_give_back` that it goes on when a handed-over item is [given back](items.md#give-a-handed-over-item-back). A display needs to know no flow version for them. They say nothing about the step of the item or the rights of the reader, so a take-over of an item with `can_take_over` can still be refused. An item of a dispatcher of an older version of partition has neither: take both as false.

`handover_reason` is why an item was handed over, a sentence of the dispatcher. `handover_code` names the kind of that reason, [one of a closed list](handover.md#reasons-by-code), and is that of the same handover; the event `tracker.write` of a handover has it as `code`. Both are left out for a handover recorded before there were codes and by a dispatcher of an older version of partition, and a later version may send a code a display does not know: show the reason then. `handover_since` is when: the time of the event that handed over an item in the step `handover`, the later one after a give-back and a second handover. An item in another step has no `handover_since`, nor has an item of a dispatcher of an older version of partition.

`title` is that of the issue at its last acceptance (`item.accepted`). An edited title alone accepts nothing again, so it shows at the next acceptance. Items accepted before the event carried titles have none; a display then shows the number.

`budget` is the number of sessions the policy of the item allows, beside the `sessions_used`. An item without a stored policy has none.

`inactive` marks an item that is not merged and that nobody has to act on; a display leaves it out of what needs a person. Every other item, and every item of a dispatcher of an older version of partition, has none.

| `inactive` | Means |
| :-- | :-- |
| `withdrawn` | the item is in `closed`; or it is in `handover` and its issue is closed ([github-app.md](github-app.md)), with a session or merge still in flight; or it is in `new` and the last word of GitHub on the issue is `item.withdrawn`. A new acceptance ends it. A handed-over item whose issue is open has none, also when its text was changed: it needs a person |
| `repo_not_configured` | its repository is not configured any more: it was removed from the [settings](configuration.md#repositories-and-labels), so the dispatcher reads nothing of it |
| `replay_run` | it is handed over in a [replay run](replay.md#clean-up), which no person has to finish |

A handed-over item whose issue is closed moves to the step `closed` ([flow.md](flow.md#a-closed-issue)).

## Priorities

An item and an entry of `blocked_issues` whose [priority](queue.md#priority-of-an-issue) is not normal have `priority`, `high` or `low`; one that counts as high because it blocks a high issue also has `raised_by`, that issue as `owner/repo#n`. Both fields are absent else, also from a dispatcher of an older version of partition, and a client that does not know them goes on. A reader is named only priorities and raising issues of the repositories of its user. A change is the event `priority.changed` of no item, whose `data` has `repo`, `number`, `old`, `new`, `by` and, for an end without a person, `reason`; as with [pauses](#pauses) only a token with `--all` gets it on the stream; the others read the state again.

## Red bases

`red_bases` of the state lists the reader's repositories whose base branch is red: the newest of `base.red` and `base.green` of the repository ([github-app.md](github-app.md)) says it. A reader sees those of the repositories of its user, with `--all` every one. It is an empty list when none is red, and a dispatcher of an older version of partition sends none. Each has `repo`, `branch`, `commit` (the head of the base when it was seen red), `since` (when) and `url`, the link of the first failed check, absent when that has none.

An item that waits for a [cause that ends by itself](flow.md#a-cause-that-ends-by-itself) is in the step `wait` and has `wait` with `until`, the time it goes on, and `cause`, as the session named it. Every other item has no such field.

An item whose merge waits for the red base of its repository has `waits_for_red_base` `true`: it is in the step `merge`, its flow holds the wait, and the base is in `red_bases`. Every other item has no such field, also one in the same step that waits for something else.

The two events belong to no item, so only a token with `--all` gets them on the stream; the others see the change with the next read of the state.

## Release pull requests nobody was told about

`untold_releases` of the state lists the open release pull requests of the reader's repositories that [need a person](flow.md#a-conflicting-release-pull-request) and on which GitHub [refuses the comment](github-app.md#the-comment-on-a-release-pull-request) that says so. A reader sees those of the repositories of its user, with `--all` every one. Each has `repo`, `pull`, `text` (what the comment would have said), `code` (`forbidden` or `not_found`), `reason` (the sentence of the code) and `since`, when partition stopped to try. A pull request is listed once, with its newest comment, and leaves the list when it is merged, closed or clean again. The field is left out when there is none, and by a dispatcher of an older version of partition.

`partition status` lists them too, the tool `state` of [`partition mcp`](watching.md#ask-from-a-coding-agent) has them under `needs_person`, and the web app under [Needs you](web-app-control-room.md#what-needs-you).

## Merge trains

`trains` of the state lists the [merge trains](flow.md#merge-train) of the reader's repositories that run or wait. A reader sees those of the repositories of its user, with `--all` every one. Each has `repo`, `base`, `state`, `pulls` (the numbers of its pull requests) and, for a train that runs, `number` and, once a run of CI is there, `ci_url`. The `state` is `building`, `testing` or `merging` of the train that runs, whose `pulls` include the halves of a split that follow, and `waiting` of the pull requests that got on and wait for the next train. The field is left out when no train runs or waits, and by a dispatcher of an older version of partition.

An item with a pull request that merges through a train has `train` when it is in the step `merge`, on a train, or a train has said something about it. An item of `merge: direct` never has it. Its fields are all optional:

| Field | Meaning |
| :-- | :-- |
| `base` | the base of the train; absent when no train has said anything |
| `number` | the train it is on or left |
| `state` | as above, of the train it is on or waits for; absent when it is on none |
| `reason` | why it waits, or why it is on none, in the words of the train: left out (a conflict, failed checks, a changed head, a withdrawal), a base that changed, a refused merge, no CI for trains, or merged |
| `ci_url` | the run of CI of that train, a failed one if it has one; of a train that was not tested because its [tree had failed](flow.md#merge-train), that of the earlier train |

A train keeps the reasons of the newest 200 pull requests of its base. The events `train.*` belong to no item, so only a token with `--all` gets them on the stream; the others see a change with the next read of the state.

## Issues that wait for a blocker

An issue with an open blocker is not accepted, so it gets no item and has no job. `blocked_issues` lists those that only open blockers hold back: open, with the accept label, no skip label, a ready mark that holds and every `Requires:` line met. Each has its `repo`, `number`, `title`, the `user` of the repository, the open `blockers` as `owner/repo#n` and `read_at`, the time of the read that found it. A reader sees those of the repositories of its user, with `--all` every one. Both readers, `rest` and `pinax`, give the same list.

An issue that was taken back and released again can have an item already, in `handover`. It is listed in `blocked_issues` like any other, and its item has `waits_for_blockers`, the open blockers as `owner/repo#n`: nobody has to do anything, so a client does not count it as handed over. Such an entry is also sent to a reader who sees the item and not its repository. The field is absent for every other item, for one on a flow that does not start anew after an acceptance, from a dispatcher of an older version of partition, and after a restart until the repository was read.

The list is what the last read found, by the reader or a webhook of the issue. An issue leaves it when a read finds it accepted, closed, without the label or held back by something else. A blocker that closes shows at the next read. A read that fails leaves the list as it is. Whether a `Requires:` line that names a completed Feature is met is checked again only when that Feature, its sub-issues or the tags changed, or after a restart. What a `Requires:` line names and GitHub does not find (an issue, a milestone list or a repository the app cannot read) is not met, and is asked again only when the body of the issue or Feature with that line changes, or after a restart: one that is created or made readable later shows then. Acceptance always checks.

`unread_repos` names the repositories whose issues the dispatcher has not read completely since it started: what waits there is unknown, not nothing. A dispatcher without a `github` section reads none.

No event says that the list changed: read the state again.

## Idle instance

While the [instance is idle](watching.md#idle-instance) the state has `idle`: `since`, when the quiet time began, and `holders`, the items that hold up released issues, those that hold up the most first. Each has `repo`, `number`, `title` when the dispatcher knows it, `reason` and `holds`, the number of released issues it holds up over any number of steps of blockers.

| `reason` | What holds up |
| :-- | :-- |
| `handed_over` | an item that is handed over; `holds` is 0 when nothing else waits for it |
| `not_released` | an open blocker that was not released |
| `merged_open` | a blocker whose item is merged, while its issue is still open |

A reader gets the holders of the repositories of its user and, without their title, the direct blockers of the blocked issues it sees; with `--all` every one. `idle` is left out while the instance is not idle, also by a dispatcher of an older version of partition. The events `instance.idle_started` and `instance.idle_ended` say that it changed.

## Breakdown labels that start nothing

`refused_breakdowns` of the state names each open issue that has the [breakdown label](github-app.md#the-breakdown-label) and is no Feature: `repo`, `number` and `reason`. It is left out when there is none, also by a dispatcher of an older version of partition. A reader sees those of the repositories of its user, with `--all` every one.

## Repositories that cannot be read

`unreadable_repos` of the state names each repository whose last read by the reader failed, also a read of a single item. It is left out when there is none, also by a dispatcher of an older version of partition. A reader sees those of the repositories of its user, with `--all` every one. Each has `repo`, `code`, `reason`, a fixed sentence without the text of an error, `since`, the first failure in a row, and, for a missing base, `branch`.

| `code` | Why |
| :-- | :-- |
| `base_branch_missing` | the base branch does not exist, for example after the merge of its release pull request deleted it |
| `not_reachable` | the repository is gone or the GitHub App is not installed for it |
| `no_permission` | GitHub refused the app a read of it |
| `read_failed` | anything else; the log of the dispatcher has the error |

When the reads of one pass fail for several reasons, the code is the first that applies of `not_reachable`, `no_permission`, `base_branch_missing` and `read_failed`.

An entry appears with the first failed read and goes with the next read of the repository without an error; `since` does not move while it keeps failing. A rate limit and a canceled read neither add nor remove one. A repository that is switched off or removed has none. The entries are kept in memory: after a start a repository is named again with its next failed read. No event says that the list changed: read the state again. [`GET /healthz`](#health) names no repository.

## Intake

`GET /v1/intake` lists what waits before it can be an item: per repository the open [proposals](flow.md#proposals-from-a-report) and the open issues with the accept label that are not accepted. Its shape is [`read-intake.schema.json`](../schema/protocol/read-intake.schema.json). The state does not hold this list.

Each entry of `issues` has `repo`, `number`, the `user` of the repository, `title`, `created_at`, `read_at`, the time of the read that found it, and a `code`. The entries are ordered by repository and number, and an issue is listed once. For an issue with the accept label the checks end at the first reason, in this order, and that one is its `code`:

| `code` | The issue |
| :-- | :-- |
| `skip_label` | has a skip label |
| `no_mark` | has no ready mark that counts |
| `mark_outdated` | has a ready mark for another text |
| `kind_refused` | is [refused by its kind of work](issues.md#labels-that-choose-a-kind-of-work); a comment on the issue says why |
| `blocked` | has an open blocker |
| `requires` | has a `Requires:` line that is not met, of its own or of its Feature |
| `proposal` | is an open proposal without the accept label, which waits for a person |

A proposal with the accept label has the code of the check that holds it back. An issue that a refine run collects, with the label `partition:refinement`, is left out: partition holds it itself.

An issue with the accept label leaves the list when a read, by the reader or a webhook, finds it accepted, closed or without the label; a read that fails leaves its entry as it was. These entries are kept in memory: after a start, `unread_repos` names each repository whose issues were not read completely yet, and its issues may be missing. Without GitHub every repository is unread. Both readers, `rest` and `pinax`, give the same list.

The open proposals come from the event log. A proposal leaves the list at once when it is accepted, and otherwise, as when a person closes it, when the dispatcher next reads the states of the proposals, at most every 5 minutes. The log has no text of an issue: one not read since the start has no `title` and `created_at`, and its `read_at` is when the log last saw it open.

A reader sees the repositories of its user, with `--all` every one, in `issues` as in `unread_repos`. A repository that accepts no new items is in neither. A request reads nothing from GitHub.

```js
{
  "version": 1,
  "read_at": "2026-12-19T10:00:00Z",
  "issues": [{
    "repo": "acme/shop", "number": 57, "user": "alice", "title": "[PBI] feat: export the basket",
    "created_at": "2026-12-18T15:30:00Z", "read_at": "2026-12-19T09:58:00Z", "code": "no_mark"
  }, {
    "repo": "acme/shop", "number": 58, "user": "alice", "read_at": "2026-12-19T08:00:00Z", "code": "proposal"
  }],
  "unread_repos": ["acme/new"]
}
```

## Open issues

`GET /v1/open-issues?repo=<owner/repo>` lists the open issues of one repository that partition does not have yet, so that a person can read one before handing it over. `GET /v1/open-issue?repo=<owner/repo>&number=<n>` gives the text of one of them. The shapes are [`read-open-issues.schema.json`](../schema/protocol/read-open-issues.schema.json) and [`read-open-issue.schema.json`](../schema/protocol/read-open-issue.schema.json).

A person reads the lists of the repositories of their own user, and an operator also of those granted to them.

Left out of the list are the pull requests and every issue partition has:

- an item, ended or not
- an open [proposal](flow.md#proposals-from-a-report) that is not refined, by the event log or by its label
- a collecting issue of a refine run
- an issue of the [intake](#intake)
- an issue with the accept label: it is an item or in the intake, at the latest after the next read of the reader

The text is given of more: also of a proposal and of an issue of the intake, so that a person can read them before [handing them over](#hand-an-issue-over). That of an item, of a collecting issue and of a pull request is not.

The list has `repo`, `read_at`, `refinement`, which says whether the refinement is switched on for the repository, and `issues` by number, each with `number`, `title`, `labels`, `created_at`, `refine`, which says that it has the refine label, and `refined`, which says that its title and text are those its last refinement wrote or found `fine` ([Refinement](refinement.md#3-clear-refinements-are-written)), and for a split those of a part it created; an older dispatcher does not send it. The text has `repo`, `number`, `title`, `body`, `body_sha256`, the hash of the [ready mark](github-app.md#the-ready-mark), `read_at` and `refinement`. When the text of this answer is refined it also has `refined`, with `at`, the time of the refinement, and `title_changes` and `body_changes`, the differences to the text before it, line by line with `-`, `+` or a space before each line and `@@` where unchanged lines are left out; each is left out when nothing of it changed. A part of a split has `split_from`, the issue it was split from, and no changes. Who may read the text may read them.

The list is read from GitHub when it is asked for, once for requests at the same time, and kept for 5 minutes, with `read_at` the time of that read; `refresh=true` reads anew. What partition has is not kept: it is that of the time of each answer. A text is read from GitHub at each request. Both readers, `rest` and `pinax`, give the same list: it is read from GitHub with either.

A reader sees the repositories of its user, with `--all` every one. A repository the reader may not see and one that accepts no new items get the same answer as one that does not exist: 404 with `no_repo`. An issue that is not in the list is 404 with `no_issue`, without a GitHub App the answer is 404 with `no_github`, and a failed read of GitHub is 502 with `github_read_failed`, which leaves a kept list as it is.

```js
{
  "version": 1,
  "repo": "acme/shop",
  "read_at": "2026-12-19T10:00:00Z",
  "refinement": true,
  "issues": [{
    "number": 61, "title": "[PBI] feat: remember the basket", "labels": ["enhancement"],
    "created_at": "2026-12-18T15:30:00Z", "refine": false, "refined": true
  }]
}
```

```js
{
  "version": 1,
  "repo": "acme/shop",
  "number": 61,
  "title": "[PBI] feat: remember the basket",
  "body": "## Acceptance criteria\n\n1. The basket is there after a reload.",
  "body_sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
  "read_at": "2026-12-19T10:00:05Z",
  "refinement": true,
  "refined": {"at": "2026-12-19T09:00:00Z", "body_changes": "-Keep the basket.\n+1. The basket is there after a reload."}
}
```

## Tasks

`tasks` of the state lists the [tasks](flow.md#tasks), apart from the items; a dispatcher of an older version of partition does not send it. Each has its `repo`, `number`, `kind`, `user`, `step` (`new`, `running`, `done`, `failed` or `dropped`), `sessions_used`, `budget` and `flow`, the `reason` of a failed one, and its session as `waiting` or `lease` when there is one. It has `requested_at` and, once it ended, `ended_at`, and `wrote`, the issues and pull requests of its repository that the log names as written by it, each with `type` (`issue` or `pull`) and `number`; all three are optional. `wrote` is read from: for `observe`, `learn`, `project-review` and `release-check` the `proposal.written` of its entries; for a `plan` that is `done` the issue of its request; for a `refine` that is `done` the issue of its `refine.ended`; for `sync` the pull request of its session; for a `candidate` that is `done` the issues of `release.fault_recorded` of its candidate. The issues a `red-base` or `acceptance` session writes are named by no event, and `refine-answers` writes none. A task number is not an issue number, so these sessions are **not** in `waiting_jobs` and `leases`, and a reader of the first version, which ignores `tasks`, shows them nowhere; the `used` slots of a worker count them. A reader sees tasks by the rule of the items. The stream and the past of an item hold no event of a task, so read the state again for them.

A `failed` task that [asks nothing of a person anymore](flow.md#failed-tasks) says why, with one or more of these; a task without them still waits for a person, and a dispatcher of an older version of partition sends none:

| Field | Value |
| :-- | :-- |
| `overtaken_by` | the number of the newest newer task for the same work |
| `dismissed_by` | the user who [dismissed](#dismiss-a-failed-task) it |
| `settled` | of a `sync` task: `pull_merged`, `pull_closed` or `pull_clean`, what became of its release pull request |

## Releases

`releases` of the state lists, of each repository, its open [release](adr/0008-releases-through-tested-candidates.md) and the last ended one, the newer first; a repository that never had one is not in it. A dispatcher of an older version of partition does not send it. Each has its `repo`, `number`, `user`, `step`, `open` (false once it has ended), the `commit` it took and its `items` (issue numbers, an empty list before it took a commit). One a [done milestone](flow.md#the-start-by-a-done-milestone) started has its `milestone` (`number`, `title`) and, once its pull request is opened, in `left` the issues of it that are not in the candidate. Where there is one it also has the `candidate` (`commit`, `version` and the `url` of the pre-release or of the run) and a `run_url`: the run that builds or built the candidate, and after the merge the release run of the merge commit once one is seen. An open one with a pull request into the default branch that is not merged has its number in `pull`. An open release says what it is `waiting` for, and `needs_person` is true when only a person brings it on. An ended one has the `reason` it ended and `ended_at`, the time of its last change of step. A released one has in `released_version` the version its release run published, absent where it is not known, as without a release workflow; the `version` of the `candidate` can be another one. An open one has in `commands` the names of the [commands of `partition release`](commands.md) that apply now, absent when none does: `approve` in the step `approval`, and in `asking` when the faults are what it asks about; `continue` in `asking`, but not when it asks about its release run; `stop` in every step in which the dispatcher takes it, so not while it merges and not while the release run of a merged one is followed. In `fixing` it waits for its fault issues, and no command approves it. A dispatcher of an older version of partition sends none of `ended_at`, `released_version` and `commands`. A released release that a worker [deploys](releases.md#deployment) has its `deployment`: `state` (`waiting`, `running`, `succeeded`, `failed` or `superseded`), `version`, `worker` and, when it failed, `reason`; a failed one asks a person.

A release has numbers of its own, so `number` is not that of an issue. A reader sees the releases of the repositories it may see, by the rule of the items; no token and no secret is part of them.

A change of a release is followed as one of an item: its events are in the stream. Such an event has `item` `null` and names the release in `release` (`repo` and `number`); read the state again after it. `GET /v1/item-events` answers for issues only. A reader of an older version of partition ignores `release` and takes the event for one without an item.

`partition status` lists the open releases and says when one waits for a person; `partition release status` shows an ended one too.

## Why a job waits

A waiting job names the tags it `needs` and a `reason`, the first of these that applies:

| `reason` | Means |
| :-- | :-- |
| `paused` | the instance or its repository is [paused](#pauses), for an issue without a session also by a pause of `new_items` |
| `daily_cost_limit` | the known [cost of the day](#cost-of-the-day) has reached its limit |
| `user_disabled` | its user is [switched off](running.md#take-a-right-away) |
| `not_granted` | its repository is not granted to its user |
| `open_items_limit` | its repository is at a bound of [its items in work](queue.md#limit-the-items-in-work), named in `open_items_bound`, and no session of the item was started yet |
| `no_worker` | no worker of its user, not revoked, may work in its repository |
| `no_worker_seen` | none of them was seen in the last two minutes |
| `no_worker_with_tags` | none of those has every tag the job needs |
| `no_free_slot` | none of those has a free slot |
| `accounts_at_limit` | none of those has an account of the job's harness that is not at its limit, also when none runs that harness |
| `slot_limit` | only a [limit of the slots](#slot-limits) keeps the job from one of them |
| `queued` | none of the above: the job was just queued, waits for another job of its item, or is held by its [replay run](replay.md#one-session-at-a-time-up-to-the-limit) |

With `open_items_limit`, `open_items_bound` is `places` when as many items as the limit take a place, and `all` when all items in work, those that only wait for their merge included, are twice the limit. When both hold it is `places`. It is left out with another reason, and by a dispatcher of an older version of partition.

The reason is judged by the rules of the claim on what each worker last reported. A worker that restricts its pulls to some repositories says so only when it pulls, so that is not part of it. Overlapping `Touches:` only change the order of the jobs and are no reason.

A job that its replay run holds has no reason of its own: it shows the one the workers give, so `queued` when a worker could take it at once, and it has no [place](#places-of-the-waiting-jobs). A run holds all its jobs while a session of it runs, once it has ended, and when the next claim would stop it; else all but the first of them.

## Places of the waiting jobs

A waiting job has a `place`, from 1, when all it waits for is a free slot: its turn among such jobs of its user. It is the order in which successive claims of a worker that can take every one of them would take them, by the rules of [the order of the jobs](queue.md#priority-of-an-issue), in which the session that tries a release candidate comes first, and of overlapping `Touches:`, as long as nothing else starts, ends or arrives. So it is no promise: a worker without the tags of place 1 takes a later one, and so does one whose pulls are restricted to some repositories.

A job has no `place` when it waits for more than a slot: with the `reason` `paused`, `daily_cost_limit`, `user_disabled`, `not_granted`, `open_items_limit`, `no_worker`, `no_worker_seen`, `no_worker_with_tags` or `accounts_at_limit`, also with `no_free_slot` when no worker with the tags could run it with a free one, while a session of its own item runs, and while its [replay run](#why-a-job-waits) holds it. Places are counted over all jobs of a user, those of [tasks](#tasks) included, so the places of `waiting_jobs` alone can have gaps.

`overlaps` names, as `owner/repo#n`, the item whose overlap put a later job before this one: an item in work or one at an earlier place, the one it shares most with. It is absent when the overlap moves nothing, and when the reader may not see that item. A dispatcher of an older version of partition sends neither field.

`repairs_red_base` says that the item of the job [repairs a red base](queue.md#the-repair-of-a-red-base), which puts it ahead of the other work; it is left out otherwise.

## Cost of the day

With [`daily_cost_limit`](configuration.md#daily-cost-limit) the state has `cost_limit`; without the setting, and from a dispatcher of an older version of partition, it has none. It names the `day` and its `time_zone`, `limit_usd`, `spent_usd` and the `state`: `below`, `near` from 80 % of the limit on, or `reached`. The figure is of every session that ended in the day, of all users and repositories, so every reader sees the same one; with a subscription it is not a bill. `spent_usd` is the sum of the known costs, so a lower bound. `sessions_without_cost` counts the ended sessions whose cost is not known, and `without_cost` names their items, `owner/repo#n` or `owner/repo#task-n`, once per session and only of the repositories of the reader's user, with `--all` every one. No event says that the state changed: read it again.

## Pauses

`rhythms` of the state lists the rhythms of [project reviews](configuration.md#rhythm-of-project-reviews) and of [`observe` and `learn`](configuration.md#rhythms-of-observe-and-learn) of the reader's repositories that are switched on; a token made with `--all` sees every one. It is left out when there is none, and by a dispatcher of an older version of partition. Each has `repo`, `kind` (`project-review`, `observe` or `learn`), `every_days` or `every_weeks`, `at`, `time_zone` and `next_due`, which is in the past while a due start is held back. Where none starts it has a `code` (`paused`, `task_open`, `daily_cost_limit`, `cost_limit`, `waiting`, `github_unread`, `refused` or `open_proposals`) and a `reason` in words; `skipped` says why the last due start was left out.

`pauses` in the state lists the [pauses](queue.md#pause) that hold: `repo` (absent for the instance), `kind`, `reason`, `by` and `since`. `kind` is `new_items` for a pause that only starts no new item, and absent for one of everything; a display that does not know it takes every pause for one of everything. Every reader sees the pause of the instance; that of a repository only its user, and a token made with `--all`. A change is the event `dispatch.paused` or `dispatch.unpaused` of no item, so only a token with `--all` gets it on the stream; the others read the state again. A dispatcher of an older version of partition sends no `pauses`.

## Slot limits

A worker of the state has `slots`, its maximum, `used`, its live leases, and `free`, what it may still take. `slots_by` says why that number holds: `maximum`, `schedule` for an entry of the [schedule](configuration.md#schedule-of-the-slots) of the worker, or `by_hand` for a [number set by hand](queue.md#limit-the-slots-of-a-worker). `slots_until` is when that changes by itself, left out when it does not; with `maximum` it is the start of the next entry. While a number by hand or of the schedule holds, the worker also has `limit`, and `limit_until` equal to `slots_until`; `free` then counts against the limit. A change is the event `worker.slots_limited` or `worker.slots_unlimited` of no item, so only a token with `--all` gets it on the stream. Its [data](#data-of-an-event) has `user`, `worker` and `by`, and `worker.slots_limited` also `limit`, a number with the slots the limit allows, and `until` when it ends by itself. A limit that ends by itself appends no event; a change of the schedule is the event `setting.changed`. A dispatcher of an older version of partition sends no `slots_by` and `slots_until`, and may send neither `limit` nor `limit_until`.

## Settings

A change of a [setting kept in the store](store.md#settings), a [stored prompt](#read-and-change-prompts) among them, is the event `setting.changed`, of no item. A reader sees it when it may see the scope: the change of a repository's setting its user, as the store names it, that of a worker's setting the user of the worker (of a removed repository, the user its value named), and that of an instance's setting only a token made with `--all` (or a person with `partition-admin`). `data` has `repo`, or `user` and `worker`, then `name`, `old`, `new` and `by`, and for the removal of a repository `removed` `true` with `new` `null`. As for every event, `old` or `new` that holds an object, or a list with one, is left out. The state does not list the settings; a signed-in person [reads them](#read-and-change-settings).

## How to follow

1. Read the state.
2. Open the stream after its `position`. It holds every event the state does not contain, and none it does.
3. Remember the `id` of the last message handled. After a disconnect, ask for the events after it: every event comes once.

Positions have gaps, also because of events the reader may not see; a gap is no loss. A heartbeat, a registration, an account limit, a new waiting job and a change of the blocked issues append no event, so read the state again for them.

An account at its limit is what the last `pull` of the worker reported; a worker that has not pulled since it reached a limit does not show it yet.

## Data of an event

Payloads are not carried whole, since those of a session can name paths and commands. `data` holds only the fields the tables below name per type, those present in the event, and is empty for any other type. A field that is named but holds an object where a value is expected is left out. Two things are added that the payload does not say: a `job.leased` has the `role` of its session, and a session event has the `job` and `lease` it was sent under. The ids `job` and `lease` in `data` are those of the event, numbers for the events of the dispatcher, while the state writes them as `job-17` and `lease-31`.

A dot names a field of an object, or of each object of a list. Events of the source `dispatcher`:

| Type | Fields of `data` |
| :-- | :-- |
| `job.leased`, `job.lease_lost`, `job.dropped` | `job`, `lease`, `worker`, `expires_at`, `tier`; the last only of a lease |
| `job.result`, `job.result_refused` | `job`, `lease`, `outcome`, `summary`, `result.number`, `result.head_commit`, `result.branch`, `result.commit`, `result.verdict`, `usage.duration_ms`, `usage.turns`, `usage.cost_usd`, `usage.models.model`, `usage.models.input_tokens`, `usage.models.output_tokens`, `usage.models.cache_read_tokens`, `usage.models.cache_write_tokens`, `usage.models.cost_usd` |
| `item.step_changed` | `from`, `to` |
| `item.solve_requested` | `by`, `note` |
| `item.solve_ended` | `by`, `outcome`, `step` |
| `item.merge_requested`, `item.merge_refused`, `item.merge_failed`, `item.merge_held` | `pull`, `head`, `commit`, `reason` |
| `item.merge_done` | `pull`, `head`, `commit`, `reason`, `allowed_paths`, `allowed_by` |
| `item.paths_allowed`, `item.paths_disallowed` | `by` |
| `item.merge_waits` | `pull`, `head`, `behind` |
| `breakdown.issues_due` | `feature` |
| `breakdown.issues_written` | `feature`, `issues`, `notes` |
| `breakdown.issues_skipped` | `feature`, `issues`, `reason` |
| `item.pull_read_requested`, `item.pull_read` | `pull`, `head`, `conflict` |
| `item.conflict_session`, `item.repair_session` | `pull`, `head`, `conflicts`, `repairs`, `budget`, `cause`, `reason` |
| `item.claimed`, `item.claim_refused`, `item.claim_released` | `name`, `until` |
| `timer.set`, `timer.fired` | `name`, `at` |
| `tracker.write` | `kind`, `step`, `reason`, `code`, `pull`; those of its action, `code` only of a handover |
| `tracker.write_done`, `tracker.write_failed` | `kind`, `step`, `reason`, `pull` |
| `dispatch.paused` | `repo`, `kind`, `reason`, `by` |
| `dispatch.unpaused` | `repo`, `by` |
| `worker.slots_limited` | `user`, `worker`, `limit`, `until`, `by` |
| `worker.slots_unlimited`, `worker.added`, `worker.token_replaced`, `worker.removed` | `user`, `worker`, `by` |
| `update.requested` | `version`, `by` |
| `update.asked` | `version`, `user`, `worker` |
| `update.stopped` | `version`, `user`, `worker`, `reason` |
| `update.started` | `version`, `from`, `by` |
| `update.ended` | `version`, `from`, `by`, which only one the dispatcher started has, `reason`, which only one that failed has |
| `setting.changed` | `repo`, `user`, `worker`, `name`, `old`, `new`, `removed`, `by` |
| `priority.changed` | `repo`, `number`, `old`, `new`, `by`, `reason` |

`job.leased` has `role` besides. Events of the source `github`:

| Type | Fields of `data` |
| :-- | :-- |
| `item.accepted`, `item.withdrawn` | `number`, `required_tags`, `waiting`, `tier`; the last only of an acceptance |
| `pull_request.opened`, `pull_request.head_changed`, `pull_request.merged`, `pull_request.closed` | `pull`, `head`, `head_ref`, `base_ref` |
| `checks.completed` | `pull`, `head`, `conclusion` |

A session event, of the source `worker:<user>/<worker>`, has `v`, `seq`, `ts`, `run`, `tone`, `needsYou`, `outcome`, `done`, `total`, `agent.harness`, `agent.model`, `step.name`, `step.n`, `step.total`, `partition.job`, `partition.lease`, `partition.item`, and `job` and `lease`.

## The stream stays open

- The request timeout does not apply. While there is nothing to send, the dispatcher writes a comment every 15 s.
- The dispatcher speaks HTTP/1.1 only, so each stream has its own connection.
- A reader that does not take a write within 10 s is disconnected and resumes later. No database transaction is open while the dispatcher writes or waits.
- A stream ends when its token stops holding, at the latest with the next comment, and when the dispatcher stops.
