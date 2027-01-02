# Routines

The dispatcher does two kinds of work.

- **The reaction loop** fires the timers, hands the events of each item to its [flow](flow.md#the-reaction-loop), does what the decisions ask for and drives the [merge trains](flow.md#merge-train). Nothing else runs in it.
- **Routines** do the recurring work beside it ([ADR 0026](adr/0026-recurring-work-runs-beside-the-reaction-loop.md)). A [routine](../GLOSSARY.md#routine) has a name, an interval, a mark whether a new event wakes it, and one function. It never changes the step of an item.

Each routine runs in a goroutine of its own, at the start of the dispatcher and then at its interval, and never twice at a time. The events that arrive during a run give one run after it. A routine that hangs, fails or panics stops neither the loop nor another routine: the [log](logs.md#slow-passes) and the [health](read.md#health) name it. The end of the dispatcher cancels all routines and waits for them. A run that takes more than 10 s is [logged with its duration](logs.md#slow-passes).

## The list

The rows are in the order of [`routines.go`](../internal/dispatcher/routines.go), and a test fails when the names differ from it. The interval of 30 s is that of the sweep. *Store* is the event log and the other tables of the [store](store.md).

| Routine | What it does | Reads | Writes | Interval | Woken by an event |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `milestones` | [starts releases by done milestones](flow.md#the-start-by-a-done-milestone) and closes the milestones | store: pauses, releases, what was judged; GitHub: milestones and merges | store: releases and their events; GitHub: closes milestones | 5 min | no |
| `flaky` | writes the issues of [flaky checks](github-app.md#flaky-checks) | store: flaky cases and what was reported | GitHub: issues; store: what was reported | 30 s | yes |
| `alerts` | writes the issues of [dependency alerts](github-app.md#dependency-alerts) | store: the last read; GitHub: alerts, at most once an hour | GitHub: issues; store: that they were read | 30 s | yes |
| `red-base` | starts and drops the [tasks of red bases](flow.md#a-red-base-leads-to-a-bug-issue), then writes, releases and takes back [their repairs](flow.md#the-dispatcher-releases-the-repair) | store: the state of the bases, open tasks and their answers | store: tasks; GitHub: repair issues and their release | 30 s | yes |
| `release-sync` | solves [conflicting release pull requests](flow.md#a-conflicting-release-pull-request) by a session and checks what it opened | store: conflicts, tasks, pauses; GitHub: the pull requests and commits | store: tasks and what was checked; GitHub: comments for a person | 30 s | yes |
| `onboard` | checks the pull request of a done [`onboard` task](flow.md#onboarding-a-repository) | store: done tasks and their events; GitHub: the text of the pull request | store: the result of the check | 30 s | yes |
| `replay` | writes what the running [replay run](replay.md#what-the-dispatcher-does) lacks, then [cleans up](replay.md#clean-up) the ended ones | store: the runs, the sandbox mark, pauses | GitHub: branches, issues and releases in the sandbox, and their removal; store: progress of the run | 30 s | yes |
| `plans` | starts the [planning tasks](flow.md#planning-an-issue) that are asked for, then takes the plan label off where one is done | store: requests and tasks | store: tasks and their records; GitHub: removes the label | 30 s | yes |
| `breakdowns` | writes [the sub-issues](flow.md#the-sub-issues-of-a-breakdown) of done breakdowns, starts those [the label](flow.md#starting-a-breakdown-with-a-label) asks for, then takes the label off where one is done | store: requests, done tasks, pauses; GitHub: the Feature and its sub-issues | GitHub: sub-issues, removes the label; store: tasks and records | 30 s | yes |
| `accept` | writes the [releases](github-app.md#a-mark-of-the-app) that are recorded and not written, then works [the accepted label](github-app.md#the-accepted-label) | store: releases and settings of the label; GitHub: the issue | GitHub: release marks, labels and comments; store: the outcomes | 30 s | yes |
| `refine` | starts the [refine runs](flow.md#refine-runs) that are due and their tasks, works the answers in, writes the clear versions, releases, and last writes the collecting issues | store: requests, schedules, tasks and answers; GitHub: the issues | store: tasks and records; GitHub: issues, sub-issues, blockers, labels and comments | 30 s | yes |
| `waits` | records what the released issues [wait for](read.md#issues-that-wait-for-a-blocker), then removes the label of a handover that [waits only for blockers](handover.md#when-the-item-only-waits-for-a-blocker), or adds it again | the blockers the reader of GitHub knows; store: handed-over items | store: the waits, and the writes of the label, which the loop carries out | 30 s | yes |
| `base-moves` | tells the items in the step `merge` that [their base moved](flow.md#when-the-base-moves) | store: waiting merges, merges and pauses | store: `item.base_moved` | 30 s | yes |
| `patterns` | notices the [patterns](flow.md#patterns), adds new figures to their proposals and starts an observation | store: the events of the repositories | store: notices and tasks; GitHub: comments on proposals | 30 s | yes |
| `rhythms` | starts the [reviews](flow.md#reviews-on-a-rhythm), [observations and `learn` tasks](flow.md#observe-and-learn-on-a-rhythm) whose rhythm is due | store: rhythms noted, tasks and sessions; GitHub: the head of a base | store: `rhythm.noted` events and tasks | 30 s | yes |
| `proposals` | writes the [proposals](flow.md#proposals-from-a-report) and reads their states, then writes the [figures after the change](flow.md#the-figure-after-the-change) | store: reports and events; GitHub: the states of the proposals | GitHub: issues and comments; store: what was written | 30 s | yes |
| `worker-update` | takes the [update of the workers](updating.md#update-every-machine-with-one-command) one step further | store: the update of the instance and the workers | store: the next step, which the answers to the workers ask for | 30 s | yes |

**No item waits for the milestones.** A read of a large [milestone](flow.md#the-start-by-a-done-milestone) takes minutes. A repository that gets a release section while the dispatcher runs is read at the next run. The start of a release stays one transaction. A merge commit that GitHub once said the base or the default branch holds is not asked again until the dispatcher restarts; one that was not found is asked at the next read.

## Add a routine

1. **The struct.** Put the work in a file of `internal/dispatcher/` as a struct of its own that names what it needs, as `baseMoves` in [`basemoved.go`](../internal/dispatcher/basemoved.go) does. Its fields are:
   - the store, as an interface declared in that file with only the methods the routine calls, such as `patternStore`;
   - what it asks of GitHub, nil while the dispatcher does not read GitHub;
   - the settings of the repositories, as a function that returns an interface with only those it follows;
   - the clock, the log and its [state](#state).

   It holds no `*Reactor`, also not embedded or as a method passed in, and it reaches no other routine. What another part does is passed in as a function. The same holds for the loop: what it asks about the work of a routine, such as the branch the merge of a replay run may go into, it gets as functions, see `replayAsks` in [`replayitem.go`](../internal/dispatcher/replayitem.go). A method `routine(every time.Duration) routine` returns the routine: `name` (what the log and the health call it), `every` (the interval of the sweep, which the list passes in, unless the work is dear; three intervals, at least 90 s, without a good run make the health fail, so it is longer than a run takes), `onEvent` and `run`.
2. **The entry.** Put the struct together in the list in [`routines.go`](../internal/dispatcher/routines.go). What only routines need of the outside is a field of `RoutineOptions` there, not of `Reactor` or `ReactorOptions`. `TestTheRoutinesNameWhatTheyNeed` fails when a routine is built from the `Reactor`; its list of those that still are only shrinks. The loop does not change: it knows no routine, and `TestTheLoopHasNoRecurringStep` fails when it gets a recurring step.
3. **The row.** Add it to [the list](#the-list), in the same place.
4. **Tests.** Test the work with the run of the routine alone: `due("<name>")` runs it by its interval, as after a lost notification. Add a test for what two runs or two routines at the same time could do twice, with `-race` and a database. A rule that decides from facts and the time is a function without I/O with a table test ([design](architecture.md#events-and-reactions)).

### State

State in memory, such as retries or the times of the last reads, belongs to one routine: it is a field of its struct, made where the list is put together. Work that shares state or needs an order is one routine, its parts one after the other. What something else also reads or changes is a small type of its own with a lock of its own, and each part that uses it is given the same one:

- `IssueReleases`: the release of an issue and the writes that failed, for the web app and the routines that release an issue.
- `observations`: held from the look at the running observations to the start of one, for `patterns` and `rhythms`.
- `SeenProposals`: what `proposals` last read of each proposal, for the web app.
- `refineReads`: when the issues of each refine run were last read, for `refine`, and for `accept`, which has a run read at once.

A routine starts empty after a restart, so what must not happen twice is in the store.

### Keys

A routine can run again at any time, and other routines, the loop and the web app run beside it. Each event it appends has a key made of what caused it, so that a second run is a no-op. A write to GitHub is recorded in the log, and what it wrote is found again by a mark in the text before it is written again. What looks at something and then writes it holds a mutex across both when another part writes the same, as the release of an issue does.

### Pauses and settings

Read the settings of the repositories once for a run and hand them on, so that all of it sees one state. Skip a repository that is switched off. A routine that starts new work reads the pauses from the store (`Pauses`) and starts nothing for a paused repository; what is due stays open and is looked at again at the next run.

### Failures

Return an error: it is logged, and the routine runs again at its interval. Wrap several parts with `errors.Join` so that one failing part does not stop the others. A call that keeps failing waits longer each time (`callRetries`), so a GitHub that is down is not asked at every sweep.
