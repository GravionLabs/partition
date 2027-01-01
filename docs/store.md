# Store

The state store of the dispatcher ([ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md)) in Postgres 18, package [`internal/store`](../internal/store/). It holds the event log, users and their workers, the generic state of each item, and jobs as River jobs with leases. Its API knows no GitHub types. Terms: [item](../GLOSSARY.md#item), [job](../GLOSSARY.md#job), [lease](../GLOSSARY.md#lease), [task](../GLOSSARY.md#task).

## Running it on `server`

By hand; to have the database come back by itself, [run it as a service](services.md#run-as-services) of your account:

```sh
cp deploy/.env.example deploy/.env    # set POSTGRES_PASSWORD, chmod 600
docker compose --file deploy/compose.yaml up --detach
export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
partition db migrate
```

[`deploy/compose.yaml`](../deploy/compose.yaml) binds Postgres to `127.0.0.1`, keeps the data in the named volume `partition-data` and has `restart: "no"`. `deploy/.env` is not committed.

## Commands

| Command | Does |
| :-- | :-- |
| `partition db migrate` | applies River's migrations and the store's embedded ones (`internal/store/migrations/`), in one transaction |
| `partition db pending` | prints the migrations the database is missing or this version does not know |
| `partition user create <name>` | adds a user |
| `partition user grant <name> <owner/repo>` | lets the workers of the user take the user's jobs of the repository |
| `partition user link <user> <account>` | links an account of the identity provider, by its `sub`, to the user for the web app; an account linked to another user is refused |
| `partition user unlink <user> <account>` | ends that link |
| `partition user link-github <user> <login> --by <user>` | links a [GitHub login](running.md#github-logins-of-a-user) to the user; a login linked to another user is refused |
| `partition user unlink-github <user> <login> --by <user>` | ends that link |
| `partition user revoke <user> <owner/repo> --by <user>` | takes the grant away ([running.md](running.md#take-a-right-away)) |
| `partition user disable <user> --by <user>` | switches the user off ([running.md](running.md#take-a-right-away)) |
| `partition user enable <user> --by <user>` | switches the user on again |
| `partition user rename <old> <new> --by <user>` | gives the user another name ([running.md](running.md#rename-a-user)); one that is taken is refused |
| `partition token create <user> <worker>` | prints a new token of the worker once; only its SHA-256 hash is stored, an older token stops working |
| `partition token revoke <user> <worker>` | revokes the worker's token |
| `partition token create-read <user> [--all]` | prints a new read token of the user once ([read.md](read.md)); only its SHA-256 hash is stored, an older one stops working |
| `partition token revoke-read <user>` | revokes the user's read token |
| `partition item take <user> <owner/repo#n>` | takes over an item in work: ends its lease and job and hands it over ([flow.md](flow.md)) |
| `partition item resume <user> <owner/repo#n>` | gives a handed-over item back ([flow.md](flow.md)) |
| `partition pause [--repo <owner/repo>] [--new-items] [--reason <text>]` | stops new work and merges, or with `--new-items` only new items ([queue.md](queue.md#pause)) |
| `partition unpause [--repo <owner/repo>]` | ends that pause |
| `partition slots <user> <worker> [<n>]` | limits the slots a worker uses ([queue.md](queue.md#limit-the-slots-of-a-worker)) |
| `partition report --since <time>` | prints the figures of a period, reads only ([report.md](report.md#report)) |

An admin also adds a worker, replaces its token and removes it on the [web listener](read.md#add-and-remove-workers). There the change and its event (`worker.added`, `worker.token_replaced`, `worker.removed`) are one transaction, under the lock of the settings and of the row of the worker, which the claim locks too: no job is leased between the check for running sessions and the revocation. `user revoke`, `disable` and `enable` write one event each, in the transaction of the change; they take the lock of the settings and that of the pauses alone, which a claim shares, so no claim leases a job of the user after they returned. `user link-github` and `unlink-github` write their event and take their locks in the same way, so of two changes of one login at once, one sees what the other did. So does [`user rename`](#renames-of-a-user). The other commands above write no event.

All of them read the database URL from `PARTITION_DATABASE_URL`.

## Migrations and the dispatcher

`partition dispatch` compares the database with the migrations of its version, River's and the store's, before it serves. Missing ones, and ones it does not know because a newer version applied them, end the start with an error that names them, such as `store 12`, and `partition db migrate`. `partition db pending` prints them, one a line, as `missing store 12` or `unknown river 7`. An unknown one that is [marked compatible](#compatible-migrations) with its version is no reason to refuse: the dispatcher starts with one log line that names them, and `db pending` does not print them.

A running dispatcher [exchanges itself](updating.md#exchange-the-running-dispatcher) with `backup.command` and `db migrate` of the installed binary. `db migrate` applies everything in one transaction, so a migration that fails leaves the old schema. There is no migration down: the way back from a migration the old version cannot run on is the backup.

## Priorities

The priority of an issue ([queue.md](queue.md#priority-of-an-issue)) is in the event log, as `priority.changed` of the dispatcher and of no item, with `repo`, `number`, `old`, `new`, `by`, `via` and, for an end without a person, `reason` (`merged` or `closed`, `by` is then `partition`). The last event of an issue counts; changes hold one advisory lock. `PutItem` ends a priority in the transaction that moves an item to `merged` or `closed`; the reader ends it when it sees the issue closed.

`issue_blockers` (migration `0015`, compatible) holds the open blockers of an issue as last read, and `released`, whether its last read found it marked as ready. The reader writes it for the issues that wait for blockers and for those reached from an issue with a priority. A claim raises the blockers of high issues from it, following only links between repositories of one user, each issue once, so a circle ends. Priorities are applied when a job is claimed and are on no job: they change the order only.

## Renames of a user

Tables name a user by the id, so a rename changes one row of `users`. What holds the name as text is written anew in the same transaction: `settings` (the worker's user, and `user` in the setting `repository`), the jobs that have not ended, the policy and state of the items, and who started a replay or an update. The transaction also appends `user.renamed` with the id of the user and both names. It holds the locks of `user disable`; adding a job shares that of the pauses, so a job is added before the rename and renamed, or after it with the new name.

Past events are not changed. Who reads a user out of one takes the first rename of that name after the event: its user, by the name of now, is the one that was meant. So the settings are rebuilt under the new name, and a user who took a freed name later gets nothing of the history of the one before. The events of a session keep the source of its lease. Migration `0031` indexes the renames, compatible from release 0.20.0: a version before does not read them.

## Compatible migrations

A migration says in its first line whether the version before still runs on the schema with it, and if so from which release on:

```sql
-- compatible: yes, from 0.2.0
```

```sql
-- compatible: no, the version before writes the column that is removed
```

The rule is **compatible unless there is a reason, and what is removed goes one release later**. A test without a database fails when a migration after `0011` has no such line, and `partition_migrations` stores the release, or nothing for `no`. Migrations up to `0011` have none and count as not compatible, as do River's.

The release after `from` is the oldest one that runs on the schema, normally the last release at the time the migration is written. A version older than it is refused as for `no`, so an update that skipped a release does not count as the version before. A pre-release counts as older than its release, and a build of its own without a version runs on no migration it does not know.

Example: a column `workers.tags` becomes a table. In one step, renaming or dropping the column, the version before fails on its first registration, so that migration would be `no`. In two steps:

1. Release 1.1.0 adds the table and keeps the column, with `-- compatible: yes, from 1.0.0`. The new version writes both and reads the table. The version before goes on with the column.
2. Release 1.2.0, the one after, drops the column, with `-- compatible: yes, from 1.1.0`: 1.1.0, the version before, does not read it any more. 1.0.0 still does: after an update from 1.0.0 straight to 1.2.0, the way back needs the backup.

What the old version wrote to the column while it ran again after release 1.1.0 is not in the table. A migration is compatible only when the new version copes with that, for example because it fills the table from the column when the row is missing. A new column needs a default or allows `NULL`, so that the inserts of the version before still hold.

The mark is a promise of its author. Before a migration is marked `yes`, run [`scripts/check-previous.sh`](../scripts/check-previous.sh) and name the run in the pull request. It starts the last release against the schema of the working tree on a throwaway Postgres and does `register`, `pull`, `heartbeat` and `result`. It needs Docker and downloads the release; it covers these four exchanges and no more, so read the statements of the older version too.

A way back without the backup is taken only when the old version itself finds that it runs:

- A dispatcher that [exchanges itself](updating.md#exchange-the-running-dispatcher) checks after the migration. If it runs on the schema and the new binary does not start, it goes on as before, and `partition update --restart` puts it back.
- [`partition update --back`](updating.md#the-way-back) asks the kept binary with `db pending`.

A version from before this rule checks nothing of it: going back to one needs the backup.

## Numbering migrations

A file in `internal/store/migrations/` is named `<number>_<name>.sql`. The numbers are 1, 2, 3 and so on: a new migration takes the number after the highest one in `release/next`. Two files with one number, or a number that no file has, are an error that names the files; `partition db migrate` then writes nothing, and a test without a database fails, so CI turns red.

Two branches built side by side can take the same number, and git sees no conflict. The migration that is already in `release/next` keeps its number. The other one is renamed to the next free number, in its own branch before the merge, or by a follow-up pull request when both are merged. A migration in `release/next` is not renumbered: a database records the numbers it has applied, not the names. A database that ran a branch's migration under the old number skips the file that now has that number, so create such a database again.

## Tables

| Table | Holds |
| :-- | :-- |
| `partition_migrations` | the applied migrations of the store: version, time and the release it is [compatible](#compatible-migrations) from |
| `users` | name, creation time, and since when the user is switched off (`disabled_at`, migration `0018`, compatible from release 0.7.0: a version before does not know it) |
| `user_repos` | the repositories a user's workers may take jobs of |
| `workers` | user, name, token hash, revocation, tags, harnesses, slots, last seen, the accounts at their limit as of the last pull, the version of the last registration and the number of its changes (migration `0009`), and the settings it applies: `applied_settings` and `refused_settings` (migration `0016`; its column `max_slots` is no longer used and always `NULL`), and what it said at its last registration about its kept worktrees: `kept_worktrees` and `kept_bytes`, `NULL` without a report (migration `0019`, compatible from release 0.8.0: a version before reads neither), and the job and lease of each of those worktrees: `kept_leases`, `NULL` without a list (migration `0020`, compatible from release 0.8.0: a version before does not read it), and what it said about the [preconditions of fenced sessions](worker.md#preconditions-of-fenced-sessions): `preconditions`, `NULL` without a report (migration `0023`, compatible from release 0.13.0: a version before does not read it); what it said about the [wanted version](protocol.md#the-version-of-a-worker), `follows_version` and `refused_version`, and `asked_version`, the one it had its turn for last (migration `0028`) |
| `events` | the append-only log: position, source, key, type, item with its [kind](#issues-and-tasks) or none, payload, time; unique on `(source, key)` |
| `user_github_logins` | a GitHub login in lower case, its user, creation time; a user may have several, a login one user (migration `0025`, compatible from release 0.13.0: a version before does not read it) |
| `items` | repository, number and kind, owner, flow name and version, step, sessions used, last processed position, state as JSON, the policy of the acceptance (migration `0003`) |
| `river_job` | River's table of the jobs, kind `partition_session`, with the user, the item (`item_kind` only for a task), the `needs` tags, the session and, where set, `waiting`, `paths` and `cause` |
| `issue_blockers` | the open blockers of an issue as last read, and `released` (migration `0015`), see [priorities](#priorities) |
| `event_stream` | per event its stream position and its log position (migration `0004`) |
| `read_tokens` | user, token hash, read all, revocation (migration `0004`) |
| `user_accounts` | the `sub` of an account of the identity provider, its user, creation time; a user may have several, an account one user (migration `0005`) |
| `viewer_position` | one row: the stream position up to which the events were sent to the viewer (migration `0006`) |
| `leases` | job, worker, item with its kind, fencing token, expiry, release (`completed` or `expired`), and the database that gave it out: `database_id` (migration `0030`, compatible from release 0.19.0: a version before does not read it), see [guarantees](#guarantees) |
| `expiry_runs` | one row: when the expiry of leases last ran (migration `0021`, compatible from release 0.10.0: a version before does not know it) |
| `notify_cases` | per message case of the owner: key, reason, item, the silent worker and when it was last seen, creation and done time, the message that told it and whether that was a summary (migration `0007`) |
| `notify_position` | one row: the stream position up to which the log was read for handovers (migration `0007`) |
| `wait_judged` | one row: when the dispatcher last judged [why the jobs wait](#why-jobs-wait) (migration `0022`) |
| `wait_gaps` | the times in which it did not: `since`, `until` (migration `0022`) |
| `trains` | per repository and base the [merge train](flow.md#merge-train): its state, the decisions that are not carried out yet, the merge requests on it, the commits merged inside a train (the newest 200) and why pull requests are on none (the newest 200), as JSON (migration `0024`, compatible from release 0.13.0: a version before does not read it) |
| `instance_updates` | per [update of every machine](updating.md#update-every-machine-with-one-command) its version, who asked and when, the worker whose turn it is or at which it stopped, since when, and why it stopped; the newest row holds (migration `0028`, compatible from release 0.13.0: a version before does not read it) |
| `replay_runs` | per [replay run](#replays) its name, set, repository, hash of the configuration, cost limit, who started it, state (`running`, `done`, `stopped`) and reason; only one can be `running` (migration `0026`, compatible from release 0.13.0: a version before reads neither table); when its [clean-up](replay.md#clean-up) was done and why the last try failed (migration `0027`, compatible from release 0.13.0: a version before reads neither) |
| `replay_items` | per run and issue of its set the old issue, commit, title, text, flow, policy, whether the branch is written, the number of the new issue, the step its item was on when the run ended and whether it is cleaned up (migration `0027`) |
| `deployments` | per [release that a worker deploys](releases.md#deployment): repository, release, version, state, the worker that has or had it, when it was requested, started and ended, its deadline and why it failed; one of a repository is `running` at a time (migration `0032`, compatible from release 0.20.0: a version before does not read it). The workers' column `deploys` holds the repositories each one announces |
| `kept_removals` | per worker and kept worktree a [removal](worker.md#remove-kept-worktrees-from-the-web-app) a person asked for and the worker has not answered, with who asked and when (migration `0033`, compatible from release 0.20.0: a version before does not name it) |
| `settings` | the current [settings](#settings): repository or user and worker (none for the instance), name, JSON value (migration `0014`) |

How the tables relate. A solid line is a foreign key; a dashed line names a row by a repository and a number, which no constraint holds. `partition_migrations`, `settings`, `viewer_position`, `notify_position`, `expiry_runs`, `wait_judged`, `wait_gaps` and `trains` stand alone: a setting names its user and worker by name.

```mermaid
erDiagram
    users ||--o{ user_repos : "may take jobs of"
    replay_runs ||--o{ replay_items : has
    users ||--o{ workers : has
    users ||--o{ read_tokens : has
    users ||--o{ user_accounts : "is linked to"
    users ||--o{ user_github_logins : "is known on GitHub as"
    users |o--o{ items : owns
    workers ||--o{ leases : holds
    workers ||--o{ kept_removals : "is asked for"
    workers |o--o{ instance_updates : "has its turn in"
    river_job ||--o{ leases : "is leased as"
    workers |o--o{ notify_cases : "is silent in"
    events ||--o| event_stream : "has a position as"
    items |o..o{ events : "has"
    items ||..o{ river_job : "has"
    items ||..o{ leases : "has"
    items |o..o| issue_blockers : "of its issue"
    partition_migrations
    settings
    trains
    viewer_position
    notify_position
    wait_judged
    wait_gaps
    expiry_runs
    deployments
```

## Replays

`StartReplay` writes a [replay run](replay.md), its items and the event `replay.started` in one transaction, under an advisory lock, and refuses a used name, a second running run, a limit that is not above 0 and at most 10 USD and a repository without the mark. Every end of a run writes the state, the outcomes of its items and `replay.finished` or `replay.stopped` in one transaction. A stop by a person cancels the jobs of its items in that transaction too.

The claim holds the jobs of the runs: it locks the row of a run until it commits, so of two claims only one leases a session of it, then gives none while a session of the run has a lease, and stops the run whose mark is gone, whose known cost reached its limit or that had a session without a known cost. A lease counts its session whatever its end, as for the [cost of a day](queue.md).

## Why jobs wait

The dispatcher judges the waiting jobs at most once a minute, by the same code as `GET /v1/state`, and records the reason of a job in a `job.waiting` event of no item when it first judges it and when the reason changes ([events.md](events.md#why-jobs-wait)). The last record of a job is found by the partial index `events_job_waiting`. `wait_judged` keeps when the queue was judged last; a judgment more than two minutes after the one before adds that time to `wait_gaps`, and a report counts it, and the time since a judgment that is more than two minutes old, as `unknown`. Migration `0022` is compatible from release 0.10.0: a version before reads none of it, and while it runs nothing is judged, which shows as such a gap.

## Pauses

A pause is no table but two events of the dispatcher of no item, `dispatch.paused` and `dispatch.unpaused`, with `repo` (none for the instance), `kind` (`new_items` for a [pause of new items](queue.md#pause-new-items-only), none for one of everything), `reason` (of a pause, where given), `by`, the user who made the change, and `via`, `web` for a change on the [web listener](read.md) and left out for the command line. Of the events of one scope the last one counts. The key is `pause/<repo>/<position of the pause event before>`.

A change takes an advisory lock alone and a claim shares it: once `partition pause` returns, no job of its scope is leased, or with `--new-items` no first session of an issue of it. Migration `0010` indexes these events and the held merges.

## Slot limits

A limit of the slots of a worker is, like a pause, two events of the dispatcher of no item: `worker.slots_limited` with `user`, `worker`, `worker_id`, `limit`, `until` (when it ends by itself), `by` and `via` (`web` on the web listener, left out for the command line), and `worker.slots_unlimited`, without `limit` and `until`. Of the events of one worker the last one counts. The key is `slots/<worker id>/<position of its limit event before>`. A change locks the row of the worker, as a claim does: once `partition slots` returns, every claim of that worker sees it. Migration `0011` indexes these events. The [schedule](configuration.md#schedule-of-the-slots) of a worker is the setting `schedule` of that worker: the store reads it and works it out at each claim and read, where no limit by hand holds.

## Settings

A setting that changes in operation is kept in the store ([ADR 0010](adr/0010-which-settings-live-in-the-file-and-which-in-the-store.md)). It has a scope, the instance, a repository or a worker of a user, a name and a JSON value. The keys of `partition.yaml` of the repositories, the accept label, the skip labels, the daily cost limit, the workers and the limits of a flow have moved here; a file that still has one is refused ([configuration.md](configuration.md#settings-in-the-store)).

`SetSetting` writes the value and the event `setting.changed` in one transaction. The event is of the dispatcher and of no item, with `repo` (a repository), or `user` and `worker` (a worker), or neither (the instance), then `name`, `old` (left out when there was no value), `new` and `by`, the user who made the change. `by` is a user of the store; the one other value is `partition`, with which the dispatcher [switches off](flow.md#the-dispatcher-releases-the-repair) a repository's release of red-base repairs. The time is that of the event. The key is `setting/<position of the setting event before>`.

- **Who.** `by` is required and must be a user; else nothing is written.
- **Checks.** The caller may give a check, which runs before the write and under the lock; when it refuses, nothing is written. Which user may change what, and whether a value is valid, is for the caller to check.
- **No change, no event.** Values are compared as JSON, so another order of keys is the same value. Repository names are compared without case and keep the spelling of their first change.
- **Order.** A change and a rebuild take one advisory lock, so changes are in the log in the order in which they apply.
- **Removal.** `RemoveSetting` deletes the row and writes the same event with `new` `null` and `removed` `true`, so no `null` is stored, which a version before would take for a repository without a name. The revision of a removed setting is 0, and a repository that is added again keeps its spelling. Once a repository was removed and until it is added again, the store refuses the acceptance of an issue of it and a new task or release, under the same lock, so work that starts at the time of a removal is either seen by its check or not started.
- **The log is the authority.** `RebuildSettings` replaces the table with the last value of each setting in the log, without those that were removed.
- **No restart.** Nothing is cached: `Settings` reads the table, so a running dispatcher sees a change that another process made.

Migration `0014` adds the table and an index of these events. It is compatible from release 0.3.0: a version before reads neither. Who sees the events is in [read.md](read.md#settings).

The settings of workers are the setting `worker_defaults` of the instance and the setting `worker` of one worker. `WorkerSettings` reads both in one statement with their revision: the position of the last `setting.changed` event of either, also of a removal, 0 without one. A worker says at each registration which revision it applies; the columns `applied_settings` and `refused_settings` of `workers` (migration `0016`) keep that, NULL for a worker that does not follow settings. Migration `0016` is compatible from release 0.4.0: a version before reads none of them.

A [stored prompt](read.md#read-and-change-prompts) is the setting `prompt:<role>` of the instance, its value the text or `null` after a removal; that of a [text a flow adds](flow.md#the-texts-the-flow-adds) is `prompt:<name>`. The events of its changes are its versions, and the version of a prompt is the position of its event. `PromptVersionsTx` reads those in force for a decision. `SetPrompt` puts the SHA-256 of the built-in text of that time into the event, as `built_in`. A job made from one has `prompt_version`, and `part_versions` for the added texts, in its arguments and in its `job.leased` event. It needs no migration; a version before ignores these rows.

The [limits of a policy of `flows`](configuration.md#limits-of-a-flow) are the setting `flow:<policy>` of the instance, its value an object with the keys that are set, `{}` or `null` for none ([ADR 0018](adr/0018-limits-and-rules-of-the-flows-live-in-the-store.md)). `InstanceSettingHistory` reads its changes, from which `partition settings` says who set each key. It needs no migration; a version before ignores these rows.

The [targets](configuration.md#targets) are four settings of the instance, `target_lead_p85_seconds`, `target_handover_rate`, `target_conflicts_per_merged_item` and `target_release_success_rate`, each a number or `null`. `Targets` reads them; a value it cannot use is an error. It needs no migration; a version before ignores these rows.

The [last good backup](read.md#backups) of the state is the newest `backup.finished` with the result `done`, found by the partial index `events_backups` (migration `0017`, compatible from release 0.4.0).

## Issues and tasks

Every key of an item carries its kind, `issue`, `task` or [`release`](#releases) ([ADR 0006](adr/0006-sessions-that-deliver-no-issue.md)). A task runs a session and delivers no issue: a row of `items` with a flow named after its kind ([flow.md](flow.md#tasks)).

- **Identity.** `ItemRef` is repository, number and kind; the zero value of the kind is `issue`. An issue is written `owner/repo#7`, a task `owner/repo#task-7`, and the `item` of its session is `task-7`. Event keys and advisory locks are built from that name, so an issue and a task of one number never share state, events, jobs or a lease. Tasks take their numbers from the sequence `task_numbers`, one for all repositories.
- **Start.** `StartTask` takes a number, appends `task.requested` (source `dispatcher`; the payload holds `kind` and `cause` and, where the start gives them, `input`, the tags as `needs`, `ref`, `given`, `base`, `limit`, `allow_cost` and `answers`) and writes the row with the flow, its version and the step `new`, in one transaction. The key is `task/<repo>/<kind>/<cause>`, so **the same cause starts one task**; a second start returns the first. Without a cause it returns the task of that kind and repository that has not ended (of `refine` only one with the same input, the issue), else starts one with its number as the cause. A lock on repository and kind holds both.
- **Order.** A task has priority 4, the last one. After an hour in the queue it is ordered as priority 3, by age, so it stays behind fixes and reviews and no newer implement session passes it. The session that tries a release candidate (the role `candidate` of a task) is the exception: it is ordered ahead of every other waiting job of its user.
- **Apart from the items.** The read side lists [tasks apart](read.md#tasks) from the items, and the stream leaves them out. The report counts them in [a section of their own](report.md#report). The order by `Touches:`, the messages to the owner, `partition item take` and `partition item resume` leave them out. A task takes a slot of its worker, so the figures per worker count its sessions.
- **Jobs.** A job without `item_kind` is a job of an issue.
- **Migration `0008`.** It adds `items.kind`, `leases.item_kind` and `events.item_kind`, all with the default `issue`, builds the primary key of `items` and the indexes `leases_live_item` and `events_item` anew with the kind, and creates `task_numbers`. No row of the log is rewritten and no queued job is changed; an item in work goes on. Stop the dispatcher and dump the database first ([updating.md](updating.md#update)).

## Releases

A release ([ADR 0008](adr/0008-releases-through-tested-candidates.md), [flow.md](flow.md#releases)) is the third kind: a row of `items` with the flow `release`.

- **Identity.** It is written `owner/repo#release-3`. Releases take their numbers from the sequence `release_numbers`, one for all repositories, so a release, a task and an issue of one number never share state or events.
- **Start.** `StartRelease` takes a number, appends `release.requested` (key `release/<repo>/<number>`) and writes the row, in one transaction. While a release of the repository is in none of the steps `released`, `failed`, `stopped` and `empty`, it returns that one. A lock on the repository holds it, and the unique index `items_open_release` guards it.
- **Configured.** `dispatcher.started` names the repositories with a `release` section (`release_repos`); `partition release start` refuses any other.
- **The last merged release** is the last `release.merged` of the repository; the flow writes it when the release is merged ([flow.md](flow.md#the-release-pull-request-and-the-approval)), and the next release takes only commits after it.
- **Apart from the items.** The [read side](read.md#releases) lists releases apart from the items, its stream carries their events, and the [report](report.md#report) has a section of its own for them. The order by `Touches:`, `partition item take` and `partition item resume` leave releases out; of the messages to the owner only the one about a [conflicting release pull request](watching.md#notifications) concerns a release. A release has no jobs and no leases.
- **Migration `0013`.** It allows the kind `release` in `items.kind`, `leases.item_kind` and `events.item_kind`, and creates `release_numbers` and `items_open_release`. No row is rewritten.

## Guarantees

- **An event is stored once.** `AppendEvent` returns the existing position and reports a duplicate for a second `(source, key)`. A new event sends `NOTIFY partition_events` with its position; Postgres delivers it on commit.
- **Stream positions follow the commits.** A log position is given out before the commit, so a later one can become visible before an earlier one. A deferred trigger on `events` gives each event a stream position at the commit, under one advisory lock that is held until the commit ends, so a stream position becomes visible only after every smaller one. Only the commits that append events are serialized. `ReadState` and `ReadStream` serve the [read side](read.md) from it ([`read.go`](../internal/store/read.go)).
- **The viewer follows the commits.** `ViewerEvents` returns the events after a stream position that are not older than a given time, and `SetViewerPosition` stores how far the viewer has taken them ([logs.md](logs.md#the-events-of-the-log)). The log stays the authority.
- **The last state of a subject.** `LatestPerSubject` returns, for each number of a repository that starts a key (`<repo>#<n>/…`), the last event of a source among the given types; a source derives withdrawals and closed pull requests from it.
- **Versions are in the log.** `RegisterWorker` appends `worker.version` in the transaction that stores a changed version, under a lock of the worker, so a change is recorded once. The dispatcher appends `dispatcher.started` at a start, not when its build has no version and not when it goes on after a refused [exchange](updating.md#exchange-the-running-dispatcher), and again when the repositories a release can start for change ([read.md](read.md#versions)).
- **The log is append-only.** The API has no update or delete of events, and a trigger refuses `UPDATE`, `DELETE` and `TRUNCATE` on `events`.
- **An item advances with its decision.** `MarkProcessed` runs in the caller's transaction, the one that stores the flow's decision; a rollback leaves the position where it was.
- **One item at a time.** `LockItem` takes an advisory lock of the item until the caller's transaction ends. `HoldItem` takes the same lock on a connection of its own and holds it while a function runs outside any transaction, bounded by its context only, not by the query timeout; the reaction loop calls the tracker under it. The function runs its queries on the held connection (`Held.InTx`), never on a second one of the pool: the callers waiting in `LockItem` for the item each hold a pool connection, and with a small pool a second one would never come free. `GetItemTx` and `NextEventTx` read the item and its next event in that transaction; `ItemsBehind` lists the items with an event after their processed position, also those without state yet ([flow.md](flow.md)).
- **Timers are events.** `DueTimers(now)` returns the `timer.set` events of the dispatcher whose `at` has passed and whose `timer.fired`, under the key `fired_key` of the payload, is not in the log. The fixed key makes a fired timer one event however often it is appended, also after a restart.
- **Requests without an outcome.** `OpenRequests(type, prefixes…)` lists the items with a request of the dispatcher, such as `item.merge_requested`, for which no event of the dispatcher has the key of the request behind one of the prefixes. The reaction loop does such a request again after a stop (migration `0002` indexes both kinds).
- **Waking on new events.** `Listen` holds a connection of its own with `LISTEN partition_events` and wakes the caller once it listens and after each notification. A notification sent while no one listened is lost, so the caller sweeps as well.
- **Owner of an item.** Each `item.accepted` sets `items.owner_user_id` anew, in the transaction that takes the event: the [user of the releaser](items.md#whom-an-item-belongs-to), whose grant and state are read in it, else the user of the repository. When the user changes, the jobs and leases of the item are cancelled in the same transaction, on a flow that hears of a dropped job (`default`, `draft` and `report` from v2).
- **No double take.** `ClaimJob` leases at most one job in one transaction with the River job state and a `job.leased` event. It leases none to a worker of a switched-off user and none of a repository that is not granted to the worker's user. In a repository with a limit of open items (`Capabilities.Work`) it leases no first job of an issue while as many items as the limit are in work, not counting those at the step the caller names as merging unless the base of the repository is red, or while all items in work are twice the limit; it counts them under the advisory lock named below. Among the jobs that match it takes the first priority; within it first the jobs that are in the queue for six hours, the oldest first, then those that overlap least with the items in work, then those that are in the queue for an hour, the oldest first, then those with the most issues waiting for their item (`waiting` of the job), then the oldest. The [priority of the issue](#priorities) orders its implement jobs: those of a high one come after priorities 1 and 2 and before all others, those of a low one after the tasks. The overlap compares the `paths` of the job with those of the last `item.accepted` of each item of the repository that has had a lease, is in none of the steps the caller names as ended and is not withdrawn (`Capabilities.Work`); how two paths weigh is in [flow.md](flow.md). The claim reads the jobs that match and then locks the chosen one with `SKIP LOCKED`; when a job names paths, claims run one at a time under an advisory lock, so two at the same moment see each other. It matches the user of the job, who must be the worker's user, the repository grant of that user, the repositories the pull is restricted to, as for the [shares](worker.md#shares) of a worker, the job's `needs` against the worker's tags, a free slot of the worker under its slots and their [limit](#slot-limits) or schedule, and an account of the job's harness that is not at its limit. It gives out no job while the instance is [paused](#pauses) or the [cost of the day has reached its limit](queue.md#daily-cost-limit), none of a paused repository, and none to a revoked worker. A partial unique index allows one live lease per job and one per item (repository, kind and number); a claim that loses the race for an item retries without it.
- **Fencing.** Every lease gets a random token from 1 to 2^53 - 1, which a JSON number holds exactly. Two things make it unique: chance, since no sequence that a [restore](restore.md) puts back gives it out again as it does the number of a lease, and a unique constraint on the leases of the database, on which a claim tries again. Tokens do not grow; they are only compared for equality. `Heartbeat`, `Complete`, `AppendSessionEvents` and `CheckLease` refuse a lease of another worker, another token, a released lease, an expired one or one from before a restore with `ErrLeaseLost`.
- **A lease ends with a restore.** Each lease keeps the id of the database that gave it out (`leases.database_id`), and holds only while that is the id of the database it is in, `current_database_id()`: the Postgres cluster, its timeline, the database and the table `leases`. A dump holds none of them, so a lease in a backup is lost after the restore, also before it expires; `SpareLeases` leaves it out, and the expiry releases it. A restart changes none of them. An upgrade of Postgres to a new major version and the promotion of a standby do, and end the running sessions as well. Not noticed is a copy of the files of Postgres put back without a recovery: a lease in it goes on, while the tokens given out since are refused.
- **The job of a lease.** `Lease` returns the job, item and session of a lease of the worker with its token, whether it still holds or not, so the dispatcher can check a late result's shape and log its job.
- **A result and its event are one.** `Complete` releases the lease, finalizes the River job and appends `job.result` with the outcome, result, summary and, when the worker reports it, usage in one transaction. A result on a lease that no longer holds is `ErrLeaseLost` and is appended as `job.result_refused` (on the lease's item when the lease exists); a resent refusal is stored once.
- **Session events name their worker.** `AppendSessionEvents` stores each event with the source `worker:<user>/<worker>` and the key `<lease>/<id>`.
- **A job can be taken back.** `CancelJobsTx` ends the jobs of an item, waiting or running, in the caller's transaction: the lease is released as `expired`, so every later call of its worker is `ErrLeaseLost` and its result is kept as `job.result_refused`, the job is cancelled and `job.dropped` is appended. It waits for a claim that is under way and ends that lease too. No `job.lease_lost` follows, and the report does not count the lease as lost. `partition item take` uses it with `item.taken_over` in one transaction under the lock of the item.
- **Expiry.** `ExpireLeases(now)` releases every expired lease, discards its job and appends `job.lease_lost`; the flow of the item decides whether the session runs again. It and `Complete` lock the lease row, so exactly one of them wins a race. It records `now` as its last run.
- **Sparing after a start.** `SpareLeases(now)` extends every unreleased lease whose expiry lies after the last run of the expiry to at least `now` plus 5 minutes (`SparingTime`), but none from before a restore; before the first run it extends none ([leases and outages](protocol.md#leases-and-outages)).
- **Timeouts.** Every call is bounded by `Options.QueryTimeout`. A lost connection is an error, and the transaction leaves no lease behind.
- **A fake clock.** Times come from `Options.Now` or the `now` argument of `ExpireLeases`, not from the database, but for two: the claim compares the time a job was queued with the database's `now()`, for the one-hour rule above, since River sets that time, and `partition_migrations.applied_at` is the database's.

No River client works the queue: River's job lock is not visible to remote workers, so leases are a table of their own and only `ClaimJob` hands out jobs.

## Tests

The tests of the store, the dispatcher, the reports and the commands run against Postgres when `PARTITION_TEST_DATABASE_URL` is set, and `scripts/verify.sh` provides the server. Each test gets a database of its own ([`storetest`](../internal/store/storetest/)), which is dropped when the test ends:

- **Migrated.** `NewMigratedDatabase(t, store.Migrate)` copies a template (`CREATE DATABASE … TEMPLATE …`). The first call of a test binary creates and migrates it, so the migrations run once per package, and then nobody may connect to it. A package that asks for one has `os.Exit(storetest.Run(m))` in its `TestMain`; without it the call fails. `Run` drops the template at the end, also when a test failed.
- **Empty.** `NewDatabase(t)` creates an empty database, for the tests of the migrations themselves.

Each run gives its template a random name (`partition_tpl_…`), so packages that run at the same time against one server do not disturb each other. A run that is aborted leaves its databases on the server; no later run uses them.
