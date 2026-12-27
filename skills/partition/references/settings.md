# Slots, pause, priorities, schedules, settings of workers and cost limit

On the machine of the dispatcher, with `PARTITION_DATABASE_URL` set. All apply without a restart. Look first:

```sh
partition settings show
partition slots <user> <worker>
partition settings schedule <user> <worker>
partition settings worker <user> <worker>
partition settings worker-defaults
partition settings flow <policy>
partition settings task <kind>
partition settings backup
```

With the [write tools](../SKILL.md#mcp-tools) a signed-in person's agent can do a part of this from elsewhere: `pause`, `unpause`, `set_slots`, `set_cost_limit` and `set_schedule`. They need the same yes.

## Slots of a worker

For now ([limit the slots](https://github.com/GravionLabs/partition/blob/main/docs/queue.md#limit-the-slots-of-a-worker)): a number from 0 to the maximum of the worker. Running sessions go on.

```sh
partition slots <user> <worker> <n>
partition slots <user> <worker> <n> --until <time>
partition slots <user> <worker> --clear
```

The maximum itself is `slots` in the configuration of the worker, which only the person changes, followed by a restart of the worker.

## Limits of a flow

Budget, conflict budget, the two timeouts, `repeat_review`, `reproduction`, `pictures` and the tier of a role, per policy of `partition.yaml` ([limits of a flow](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#limits-of-a-flow)). A change holds for items accepted after it. Show the values first and ask for a yes.

```sh
partition settings flow <policy> --budget <n> --by <user>
partition settings flow <policy> --default budget --by <user>
```

## Limits of a kind of task and the backup

Tier, budget and the two cost limits of a kind of task ([tasks](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#tasks)), and the time of the backup of the day and when the last one is too old ([backup](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#backup)). A change holds without a restart. Show the values first and ask for a yes.

```sh
partition settings task <kind> --run-cost-usd <usd> --by <user>
partition settings task <kind> --default budget --by <user>
partition settings backup --at <HH:MM> --time-zone <zone> --by <user>
```

## Schedule

For times that repeat ([schedule of the slots](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#schedule-of-the-slots)). Setting it replaces the schedule before, so show that one first. A number set by hand comes before the schedule.

```sh
partition settings schedule <user> <worker> <file> --by <user>
partition settings schedule <user> <worker> --clear --by <user>
```

## Settings of workers

Slots, shares, time limits, paths and the model and effort of a tier that the store holds for all workers or one ([settings of the workers](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#settings-of-the-workers)). Setting a file replaces what was set before, so show that first. A running worker applies them from its next session on and refuses a value it cannot use, such as a path without `root` or a model that is not in `models` in its `worker.yaml` ([worker](https://github.com/GravionLabs/partition/blob/main/docs/worker.md#settings-of-the-dispatcher)).

```sh
partition settings worker <user> <worker> <file> --by <user>
partition settings worker-defaults <file> --by <user>
partition settings worker <user> <worker> --clear --by <user>
```

## Pause

Nothing new starts and nothing is merged, or with `--new-items` only no new item starts; running sessions end ([pause](https://github.com/GravionLabs/partition/blob/main/docs/queue.md#pause)). It holds until its unpause, also over a restart.

```sh
partition pause --reason <text>
partition pause --repo <owner/repo> --reason <text>
partition pause --new-items --reason <text>   # started items go on until they are merged
partition unpause
partition unpause --repo <owner/repo>
```

Before an unpause, read who paused and why (`state` or `partition status`). The instance and each repository are paused on their own.

## Priority of an issue

It changes the order of the queue only ([priority of an issue](https://github.com/GravionLabs/partition/blob/main/docs/queue.md#priority-of-an-issue)). The list without arguments only reads.

```sh
partition priority
partition priority <owner/repo#n> high
partition priority <owner/repo#n> normal
partition priority <owner/repo#n> low
```

## The repair of a red base

The sessions of the issue named here come ahead until the base is green ([repair of a red base](https://github.com/GravionLabs/partition/blob/main/docs/queue.md#the-repair-of-a-red-base)). It is refused when the base is not red.

```sh
partition redbase <owner/repo#n>
```

## Daily cost limit

No new session starts once the known cost of the day has reached it ([daily cost limit](https://github.com/GravionLabs/partition/blob/main/docs/queue.md#daily-cost-limit)).

```sh
partition settings cost-limit <usd> --time-zone <zone> --by <user>
partition settings cost-limit --clear --by <user>
```

Without `--time-zone` the day is that of UTC, also when the limit before had another zone: read it in `partition settings show` and pass it again. The tool `set_cost_limit` without `time_zone` keeps the zone of the limit before, and takes UTC when there is none.

## Targets of the report

A person sets when a figure is good enough ([targets](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#targets)). Without arguments the command only reads. A missed target starts and stops nothing; `partition report` and the dashboard show the result.

```sh
partition settings targets
partition settings targets <lead-p85|handover-rate|conflicts-per-item|release-success-rate> <value> --by <user>
partition settings targets <figure> --clear --by <user>
```

The person chooses the values; do not propose a change as a way to make a missed target met.

## Only after a yes

Unpause, and every other change here, by command or by write tool: it starts or stops work, or spends money. Say what will start or stop with it.
