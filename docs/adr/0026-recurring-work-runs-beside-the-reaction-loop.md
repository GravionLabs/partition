# ADR 0026: Recurring work runs as routines beside the reaction loop

- Status: Accepted (by the owner on 2027-01-02)
- Date: 2027-01-02
- Issues: #1457, #1456, #1455
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0016](0016-the-reactions-leave-the-package-of-the-dispatcher.md)

## Context

The reaction loop waits for new events and hands them to the flow of each item. Over time it also got all work that recurs: reading milestones and alerts, starting red base tasks, refine runs and rhythms, writing proposals. `processAll` in `internal/dispatcher/reactor.go` runs 25 such steps one after the other before it looks at the items, and seven after them. On 2026-12-19 it had none.

Nobody decided this. It had an advantage: nothing runs at the same time, so the steps share state freely, and a restart is simple.

On 2027-01-02 it showed its price (#1455). A repository with a milestone of 181 issues began to make releases. Steps of items then came about 350 s apart, in every repository, while their events had arrived within seconds. After the milestones of that repository were no longer read, the gaps were at most 34 s in the minutes that were watched. The time of each step was not measured.

Other parts already run beside the loop: the reader of GitHub, the notifier and the daily backup.

## Decision

**Recurring work leaves the reaction loop and runs as routines beside it. The loop fires timers and handles the events of items, and nothing else.**

```text
GitHub ──> reader ────┐
routines ─────────────┼──> events in Postgres ──wakes──> reaction loop ──> jobs, merges, writes
API, workers ─────────┘            │
    ▲                              │
    └────────── wakes ─────────────┘
```

A **routine** has a name, an interval, a mark whether a new event wakes it, and one function.

- Each routine runs in a goroutine of its own and never overlaps with itself.
- It reads, appends events, starts tasks and makes the writes it owns, each under the key it has today. The key keeps a start or a write from happening twice.
- It never decides the step of an item. Only the loop does, under the lock of the item.
- State in memory belongs to one routine. Steps that share state or need an order, such as those of the refine runs, are one routine.
- A routine that hangs, fails or panics stops neither the loop nor another routine. The health of the dispatcher and the log name it.
- All routines are in one list. A new one is a file and an entry; the loop does not change.

**What stays in the loop:** the timers, which only read the store and which items wait for, and the merges and writes of items, which hold the lock of their item. Merge trains are merges and stay too.

**Extensions from outside** are a later decision (#1463). The list of routines is where one would attach: a routine whose function runs a configured program, as ADR 0004 plans for flows, a subprocess that speaks JSON over stdio. This ADR decides only the place, not what such a program may do.

### Steps

Each is a pull request of its own, and the work can stop after each.

1. The read of the milestones leaves the loop, and known merges are not asked again (#1455).
2. The routine with its runner, list and health (#1458).
3. The other steps move in three parts (#1459, #1460, #1461). With the last one a test fails when the loop gets a recurring step again.
4. The docs list the routines and say how to add one (#1462).

The move of the reactions to `internal/reactor` (ADR 0016, step 3) comes before or after these steps, not at the same time. After them it is smaller, as less hangs on `Reactor`.

## Consequences

- A slow read of GitHub delays one routine, not every item.
- Work that ran in a fixed order now runs at the same time. A hidden dependency shows as a double or missing task. The keys, one routine per shared state and tests with the race detector stand against that.
- More queries and calls to GitHub run at the same time. They share the connections of the store and the limits of GitHub; the number of calls stays the same.
- Merges and writes of items still run one item after the other, so a slow call there still holds up the others. Whether items should be handled at the same time is decided with figures taken after step 3.
- Tests and the demo keep `ProcessAll`, one pass of everything in a fixed order, so they stay deterministic.

## Alternatives

| Option | For | Against |
| :-- | :-- | :-- |
| **Routines beside the loop** (recommended) | one slow piece delays only itself; the loop stops growing; no new part to run | shared state has to be taken apart |
| Only make the milestones faster | small | the next slow step holds up everything again |
| A time limit for each step in the loop | small | a step that needs longer never ends, and all limits add up |
| A queue or broker beside Postgres | made for this | one more service to run, back up and secure, for work that Postgres with `LISTEN` already carries |
| Every recurring step as a job on a worker | uses what exists | jobs are sessions of agents; most steps are short reads with the tokens of the dispatcher |
