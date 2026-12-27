# The queue

What decides which waiting job starts, and how to hold work back: the cost limits of a day, pauses, priorities, slots and the items in work.

## Daily cost limit

The [daily cost limit](configuration.md#daily-cost-limit), a setting of the store, stops new sessions once the known cost of the day has reached it. It stops them as a [pause](#pause) does, with another reason, and nothing else: running sessions end, so the cost of a day can go beyond the limit, approved items are still merged and timers of flows go on. The limit of the instance gives out no job at all, of issues and tasks, of any repository. The next day goes on by itself, and so does a higher limit or none, set with `partition settings cost-limit`, without a restart.

The dispatcher logs one line at 80 % of the limit and one at the limit, per day, again after a change of the limit and after a restart. At its start it also prints the limit, or that none is set. [`partition status`](watching.md#read-the-state) shows the day, the known cost and the limit, and a waiting job names `daily_cost_limit` as its reason. A session that ended without a known cost counts nothing; the lines and `status` give their number and name their items.

With a subscription the cost is what the harness names, a figure and not a bill.

### Limits of a repository and of a user

A repository and a user can have a limit of their own, beside that of the instance ([ADR 0023](adr/0023-users-grants-and-budgets-in-the-web-app.md)). Each is optional and holds for itself: the first one reached stops new jobs in its scope. No command and no page sets these two yet.

| Limit | Counts the sessions | At it no job is given out |
| :--- | :--- | :--- |
| instance | all | at all |
| user | of the workers of the user, in every repository | to a worker of the user |
| repository | of the repository, of every user | of the repository; a worker takes other jobs |

A session counts, as for the instance, on the day it ended, also one whose result was refused; one without a known cost counts nothing and is numbered in each limit it falls in. Sessions of tasks count too. All limits have one day, in the time zone `cost_time_zone` ([configuration](configuration.md#daily-cost-limit)). A waiting job names `daily_cost_limit` and the [`cost_scope`](read.md#why-a-job-waits). A running session goes on, and so do results, merges and timers. The log lines, `partition status`, the [cost of the day](read.md#cost-of-the-day) and what holds back [rhythms](flow.md#reviews-on-a-rhythm) know the limit of the instance only.

## Pause

Before an update, or while something is wrong, stop new work without ending what runs. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition pause --reason "update of the machines"
partition unpause
```

Both take `--repo <owner/repo>` for one repository. A pause of a repository that is granted to no user is refused, so a mistyped name does not look like a pause.

While everything is paused (for new items only, [see below](#pause-new-items-only)):

- no job is given out, and no merge is asked for or done: an approved item waits;
- running sessions end as usual, with their heartbeats and results;
- events and new issues come in, and their sessions wait in the queue;
- [the conflicts of release pull requests](github-app.md#conflicts-of-release-pull-requests) are not read; they are recorded after the pause, and no [session that resolves one](flow.md#a-conflicting-release-pull-request) is started;
- no task starts on a rhythm ([reviews](flow.md#reviews-on-a-rhythm), [observations and learn tasks](flow.md#observe-and-learn-on-a-rhythm)); it stays due;
- no timer of a flow fires. A timer that was due fires after the pause;
- the paused time does not count against a wait of a flow, for checks or for a red base: its end moves by the length of the pause, so no wait ends in a handover because of it.

A merge call that was already on its way to GitHub when the pause began still ends.

A pause lasts until its `unpause`, also over a restart of the dispatcher. [`partition status`](watching.md#read-the-state) shows it with its kind, its reason, since when and who asked, and a waiting job names `paused` as its reason. The web app [shows it on every page, and sets and lifts it](web-app.md#pause-and-unpause-in-the-web-app). A second `pause` or `unpause` changes nothing, except that a pause of everything replaces one of [new items](#pause-new-items-only); a new reason needs `unpause` first. The instance and each repository have their own pause: `partition unpause` without `--repo` ends the one of the instance only, and names the repositories that stay paused.

### Pause new items only

To let the work in hand be finished without starting more, pause the new items:

```sh
partition pause --new-items --reason "too many open pull requests"
partition pause --new-items --repo acme/website
```

No issue gets its first session; a waiting one names `paused` as its reason. What was started goes on until it is merged: reviews, fixes, conflicts, merges and timers, also an item a person gives back. Tasks, rhythms and releases go on too. The [limit of the items in work](#limit-the-items-in-work) of a repository stays as it is and holds again after the pause.

`partition unpause` ends this pause as every other. To go from a pause of everything to one of new items, end it first.

## Priority of an issue

An issue that cannot wait is given the priority high, one that can is given low, while partition runs. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition priority owner/repo#12 high
partition priority owner/repo#12 normal
partition priority
```

The [web app](web-app.md#priority-in-the-web-app) sets it too. It counts from the next claim on, without a restart, for an item, for an issue that waits for a blocker and for one that is not accepted yet; the command says which of the last two it is. It changes the order only: no running session is stopped, and tags, slots, limits, pauses and the cost limit hold as before.

A worker takes waiting jobs in this order:

1. the session that [tries the candidate of a release](flow.md#the-test-of-a-candidate), ahead of all other work: the open release waits for it;
2. every session of [the repair of a red base](#the-repair-of-a-red-base);
3. fixes, repairs and reviews, whatever the priority of their issue: what has begun is finished first;
4. implement sessions of high issues, also before those that wait for more than an hour;
5. implement sessions of normal issues, and all other tasks, in [the order without priorities](flow.md);
6. implement sessions of low issues, after those tasks, however long they wait.

No running session is stopped for the first two: theirs takes the next free slot that may run it, and tags, slots, limits, pauses, grants and the cost limit hold for it as for every session.

Within one priority that order holds too.

### The repair of a red base

While a base is [red](github-app.md#the-base), merges into it wait, so the issue that repairs it runs before other work. All sessions of that item, also `review` and `fix`, come right after the test of a release candidate and before all other fixes, repairs and reviews. Tags, slots, limits, pauses, grants and the cost limit hold, and no running session is stopped.

With [`--red-base-repairs`](flow.md#the-dispatcher-releases-the-repair) the dispatcher names the issue it released itself.

Which issue is the repair the dispatcher knows from its log, never from a label or a text on GitHub:

- the answer of the [task of the red base](flow.md#a-red-base-leads-to-a-bug-issue) names the issue it wrote or found;
- so does a [repair session](flow.md#repair-sessions) for a red base;
- or a person names it on `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition redbase owner/repo#12
```

The log records it as `base.repair` for the red phase. Of several answers of sessions the last counts; what a person named counts before every session, and the last naming of a person before earlier ones. An issue of another repository is refused, and so is the command when the base is not red. Once the base is green, or the red phase is another one, the order is as before. Naming an issue does not release it: it is worked on once it is accepted.

The [web app](web-app.md) and `partition status` say at a waiting session of that item that it is ahead as it repairs a red base.

**Blockers.** The open blockers of a high issue count as high, over any number of steps and also in another repository of the same user, for as long as the issue is open and high. A blocker set to low by hand counts as high too, and the list names the issue that raises it. A blocker that nobody marked as ready (no accept label, ready mark or met `Requires:` line) is not worked on, whatever its priority; the command and the list name it. The dispatcher knows the blockers from its reads of GitHub: those of an issue that waits for a blocker at once, those behind an issue that is not accepted or not marked as ready from its next read on, at most 100 issues per read.

A priority ends when the item is merged or the issue is closed; an issue opened again starts as normal. The dispatcher sees the close of an issue that is no item at its next read or webhook. Each change, also such an end, is the event `priority.changed`. The priority of an issue in a repository that is granted to no user is refused. Tasks and releases have none.

## Limit the slots of a worker

To have a running worker do less, for example while someone works on its machine, lower how many of its slots it uses. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition slots alice laptop 1
partition slots alice laptop 0 --until 2026-12-23T18:00:00+01:00
partition slots alice laptop             # maximum, limit and use
partition slots alice laptop --clear
```

The number goes from 0 to the maximum, which is the `slots` the worker registered: those of [`worker.yaml`](worker.md#configuration) or of the [settings in the store](worker.md#settings-of-the-dispatcher), never above `max_slots` of the file, so whoever owns the machine says what it can bear. More than the maximum and a worker that is unknown or revoked are refused.

- It holds from the next pull of the worker, without a restart of worker or dispatcher, and also after a restart of both.
- Running sessions go on. No new job is given out until fewer run than allowed.
- With 0 the worker gets none. It stays registered and goes on pulling, so it is not silent.
- `--until <time>`, a later time in the forms [`report`](report.md#report) takes, ends the limit by itself. A new number replaces the limit, with its end or without one.
- A limit stays with the worker. When it registers with fewer slots than the limit, its slots count.

For times that repeat, give the worker a [schedule](configuration.md#schedule-of-the-slots) on `server`, for example one slot by day and all at night:

```sh
partition settings schedule alice laptop laptop.yaml --by alice
```

```yaml
# laptop.yaml
time_zone: Europe/Berlin
schedule:
  # One slot by day, all at night and on the weekend.
  - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
```

A number set by hand comes before the schedule until it ends or is cleared; then the schedule counts again. `partition slots` knows only the number set by hand.

[`partition status`](watching.md#read-the-state) and the [read side](read.md#slot-limits) show use, what holds now, why (maximum, schedule or by hand), until when, and the maximum. A job that waits only because of a limit names [`slot_limit`](read.md#why-a-job-waits) as its reason.

## Limit the items in work

To let the work on a repository drain for a while, [pause its new items](#pause-new-items-only). To keep the number of its open items small all the time, give it a limit:

```sh
partition settings repo set acme/website --open-items-limit 5 --by alice
partition settings repo set acme/website --open-items-limit 0 --by alice         # start nothing new
partition settings repo set acme/website --inherit open-items-limit --by alice   # no limit again
```

The web app has it on the page of the repository, under Labels, as "Items in work".

- With as many items in work as the limit, no new issue is started. Reviews, fixes, conflicts, merges and tasks go on.
- An item is in work from its first session until it is merged, handed over or taken back. One that was started goes on, also above a limit that was lowered, and one a person gives back.
- It holds from the next pull of a worker, without a restart.
- A job that waits for it names [`open_items_limit`](read.md#why-a-job-waits) as its reason.

Many open pull requests change the same files, and each merge can bring the others into conflict; fewer at a time mean fewer sessions that only solve conflicts.
