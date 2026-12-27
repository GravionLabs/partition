# Tasks

## Settings of a kind

The tier, budget and cost limits of a kind are [settings of the store](configuration.md#tasks), shown and changed with `partition settings task <kind>` while the dispatcher runs.

## Start a task

A [task](flow.md#tasks) is a session that delivers no issue. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition task start answer acme/website
partition task start answer acme/website --cause 4f2a9c1
```

The running dispatcher goes on with it, and a worker of the repository's user takes it like any session. The same `--cause` starts one task; without one, the task of that kind and repository that has not ended is returned instead of a second one (of [`refine`](#refine-an-issue) the task of the same issue). A task of a repository that the [store does not hold](configuration.md#repositories-and-labels) ends as `failed`. [`partition status`](watching.md#read-the-state) lists the tasks, and the answer of `answer` is the summary of its `job.result`.

`--needs <tag>` names a tag the worker must have, such as `browser`, as the label `needs:<tag>` does for an issue; give it once per tag. When no worker of a user of the repository has all of them, the command says that the task waits.

The dispatcher also starts three kinds by itself, on a rhythm a person set per repository with `partition settings repo set`, within the limits of the kind and of the [day](queue.md#daily-cost-limit) and not while [paused](queue.md#pause): a [project review](configuration.md#rhythm-of-project-reviews) every few weeks, and an [observation and a `learn` task](configuration.md#rhythms-of-observe-and-learn) every few days or weeks. `partition settings repo show` says when each is due and why none starts. The guide [Refinement and project reviews](refinement.md) explains how to have issues refined and a project reviewed.

### Triage an issue

```sh
partition task triage alice acme/website#57
```

A [`triage`](flow.md#tasks) sorts one open issue into fixed fields: what it looks like, likely duplicates, what a delivery would miss and whether it may report a security flaw ([ADR 0021](adr/0021-triage-of-outside-issues-signals-and-dependency-updates.md)). It is meant for an issue of somebody without write access, and a person starts it: nothing triages by itself. The command reads the issue with your `gh` login (or `GH_TOKEN`); `alice` needs the [grant](running.md#3-the-user-the-repository-and-the-tokens) of the repository, and the session goes to their workers. The repository has to be in the store and switched on.

The session is [one without tools](worker.md#a-session-without-tools): it sees the title cut to 200 characters, the body cut to 8,000 and number and title of at most 100 other issues of the repository, open ones and those closed last, all marked as data, and no comment. So a worker needs Claude Code and a version that runs such a session and knows the result shape `triage`: [update the workers](running.md#with-partition-update) first. A task waits while no worker of the user can.

| Field | Values |
| :-- | :-- |
| `kind` | `bug`, `feature`, `question`, `documentation` or `unclear` |
| `duplicates` | at most 3 numbers of those it was given; another number is dropped |
| `missing` | of `steps to reproduce`, `expected behavior`, `actual behavior`, `version`, `environment`, `desired behavior`, `acceptance criteria` |
| `security` | whether the text may report a security flaw |

Any other value is refused and the task fails. For now the fields are only in the log, as [`task.triaged`](events.md#tasks): nothing is written to GitHub.

**An issue gets one session, ever.** A second call is refused and says when the first one was. A failed, cancelled or lost session is not run again, also when its worker was stopped or its account was at its limit. The task has the lowest priority; the [pause](queue.md#pause) and the [daily cost limit](queue.md#daily-cost-limit) hold. The session may spend at most 0.25 USD and run at most 5 minutes on the tier `standard`; an admin changes [these limits](configuration.md#tasks), and should set the tier to the cheapest one the workers have:

```sh
partition settings task triage --tier light --max-cost-usd 0.1 --time-limit-seconds 120 --by alice
```

### Onboard a repository

```sh
partition task start onboard acme/website
partition task show 'acme/website#task-16'
```

An [`onboard`](flow.md#onboarding-a-repository) task opens one pull request with what the repository lacks to be delivered: a gate script for its stack and a first `AGENTS.md`, which says what the repository is, how to build and test it, the line that names the gate and the rules that are not obvious from the code, and lists no folders; the session runs the gate, and the body says whether it passed or failed, names each line of the [repository check](running.md#check-a-repository) it answers and lists the labels to create. The command reads the repository with your `gh` login (or `GH_TOKEN`), as [`issue ready`](commands.md#partition-issue-ready) does, so [add the repository](configuration.md#repositories-and-labels) to the store first; it may still be switched off, and a worker of its user needs the [grant](running.md#3-the-user-the-repository-and-the-tokens). When only labels are missing, it names them and starts nothing.

Read the pull request and merge it yourself: partition never does. `task show` names it, says whether the gate passed and says when its body or a commit message is not as asked. Then create the labels. After a run that cost more than 5 USD, or while the runs of 7 days cost more than 20 USD ([settings](configuration.md#tasks), `partition settings task onboard`), a start needs `--allow-cost`.

### Observe a period

```sh
partition task start observe acme/website --since 2026-12-16
partition task show 'acme/website#task-12'
```

An [`observe`](flow.md#observing-a-period) task looks at the time from `--since` to now and returns a report of at most 3 entries. It is also given the idle times and the released issues that waited for a blocker, and with [`--observe-patterns`](configuration.md#patterns-that-start-an-observation) the dispatcher starts one by itself about a [pattern](flow.md#patterns). The session writes nothing to GitHub. With `--proposals` on for the repository the dispatcher writes each entry as an [issue that is not marked as ready](flow.md#proposals-from-a-report): read it, then mark it ready or close it (as not planned to decline it). With 10 open proposals of the repository, those of project reviews not counted, no observation starts, and the command says so. The same setting makes each confirmed finding of a [report](flow.md#findings-of-a-report) such an issue; over the limit of 10 the least severe are left out. `task show` prints the report of an ended task, with the refused entries (and that of a [`project-review`](#review-a-project) or a [`refine`](#refine-an-issue) task); for another kind it prints the verdict and findings.

Without `--since` the period starts where the last observation of the repository that ended `done` started, at most 7 days ago, or the length of its [rhythm](configuration.md#rhythms-of-observe-and-learn) when that is longer; without an earlier one it is the length of the rhythm, 7 days without one.

One such task runs per repository at a time and, by hand, one in 24 hours; a second start says when the next is possible. After a run that cost more than 5 USD, or while the runs of 7 days cost more than 20 USD ([settings](configuration.md#tasks)), a start needs `--allow-cost`. A worker of an earlier version ends the session as `failed` with the reason that it does not know the result schema; such a run counts for the day, so [update the workers](running.md#with-partition-update) first.

### Learn from findings

```sh
partition task start learn acme/website
partition task start learn acme/website --since 2026-12-01
partition task show 'acme/website#task-13'
```

A [`learn`](flow.md#learning-from-findings) task reads the review findings since `--since` and proposes rules for those that come back: a check in the gate first, then a lesson, then a better text for issues, and a line for `AGENTS.md` last, only for a rule every task needs that is not obvious from the code and that no check can hold. Without `--since` the period starts where the last `learn` task of the repository that ended `done` started, else 7 days ago. After a run that cost more than 5 USD, or while the runs of 7 days cost more than 20 USD ([settings](configuration.md#tasks)), a start needs `--allow-cost`. Both this and an observation can also start [on a rhythm](flow.md#observe-and-learn-on-a-rhythm). The session changes nothing. The dispatcher writes at most 5 proposals as [issues that are not marked as ready](flow.md#learning-from-findings): read each, then mark it ready or close it (as not planned to decline it). Putting an accepted one into effect is an ordinary issue. A worker of an earlier version ends the session as `failed`, so [update the workers](running.md#with-partition-update) first.

### Refine an issue

```sh
partition task start refine acme/website --issue 12
partition task show 'acme/website#task-15'
```

A [`refine`](flow.md#refining-an-issue) task compares issue 12 with the code of the base and returns the verdict `fine`, `changed` or `questions` with a title, a complete body, blockers, size and, when needed, a split and questions. It writes nothing to GitHub: take over what you want by hand. `task show` prints the whole result. Without `--cause` a second start for the same issue returns the task that has not ended; another issue gets a task of its own. [Update the workers](running.md#with-partition-update) first: one of an earlier version ends the session as `failed`.

### Refine several issues

```sh
partition settings repo set acme/website --refine-issues --by alice
partition refine start acme/website
partition refine start acme/website --issue 12 --issue 14
partition refine show acme/website
partition refine discard acme/website
```

`refine start` begins a [refine run](flow.md#refine-runs) with the open PBIs and bugs that have the label `partition:refine`, or with the named issues, and prints what it took and what it left out, with the reason. It needs `PARTITION_DATABASE_URL` and your GitHub login (`GH_TOKEN` or `gh auth login`); the running dispatcher starts the tasks. `refine show` prints the open run with the state of each issue, and when the next run [starts by itself](flow.md#runs-that-start-by-themselves) or why none does; `partition task show` prints the result of one task. When all tasks have ended, the dispatcher writes the results and questions into one [collecting issue](github-app.md#the-collecting-issue), and `refine show` names it. Answer its questions in a comment there, in your own words; a session [works the answers in](flow.md#answers-in-the-collecting-issue) about 2 minutes after your last one. [Release](flow.md#releasing-the-issues-of-a-run) the issues there with a line `/release all` or `/release #12 #14`: the dispatcher writes each text into its issue and marks it as ready. Closing the collecting issue discards what is left. `refine discard` ends the run, so that a new one can start.

### Break a Feature down

```bash
partition task start breakdown acme/website --issue 42
partition task show 'acme/website#task-7'
```

A [`breakdown`](flow.md#breaking-a-feature-down) task reads an open Feature, its sub-issues and the code and proposes at most 10 issues, each with acceptance criteria, `Touches:`, `Tests:`, `Level:`, `Size:` (`S` or `M`) and blockers. A second session checks them; a fault goes back once, a fault after that fails the task. You read the proposals with `task show`. With [`--breakdown-issues`](configuration.md#settings-in-the-store) the dispatcher [writes them as proposed sub-issues](flow.md#the-sub-issues-of-a-breakdown) of the Feature, which you read, change and mark ready, or close; else you create the issues yourself.

The command reads the Feature with your login, as `partition issue ready` does, and refuses an issue that is closed, a pull request or not a Feature. One breakdown runs per repository at a time. After a run that cost more than 25 USD, or while the runs of 7 days cost more than 100 USD in a repository, a start there needs `--allow-cost` ([settings](configuration.md#tasks)).

With `--breakdown-issues` on, you can instead set the label `partition:breakdown` on the Feature on GitHub: see [starting a breakdown with a label](flow.md#starting-a-breakdown-with-a-label).

### Review a project

```sh
partition task start project-review acme/website
partition task start project-review acme/website acme/shop
partition task show 'acme/website#task-14'
```

A [`project-review`](flow.md#reviewing-a-project) task reviews the repository as a project: its state, gaps, improvements, what comparable projects offer and where the [structure of the code gets worse](flow.md#reviewing-a-project). A second session checks the findings. The command reads the open issues and those closed as not planned, so it needs a login to GitHub as [`issue ready`](commands.md#partition-issue-ready) does. The sessions change nothing and write nothing to GitHub. `task show` prints the report; a finding marked as a security flaw is printed there and nowhere else but in the log, so treat the output as you would the flaw. With `--proposals` on for the repository each confirmed finding of a review that ended `done` also becomes a [proposed issue](flow.md#findings-of-a-project-review). [Update the workers](running.md#with-partition-update) first: one of an earlier version ends the session as `failed`, also one from before the part `structure` when the report has a finding of it.

The command takes several repositories and starts one task for each, naming it. A repository that is refused is named with the reason and does not stop the others; the exit code is then 1. `--cause`, `--needs` and `--allow-cost` hold for each of them.

One review runs per repository at a time. After a run that cost more than 25 USD, or while the runs of 7 days cost more than 100 USD in a repository, a start there needs `--allow-cost` ([settings](configuration.md#tasks)). A dropped task is no run.

#### Review on a rhythm

Instead of by hand, the dispatcher starts the review of a repository [every few weeks](configuration.md#rhythm-of-project-reviews), for [the reasons and limits](flow.md#reviews-on-a-rhythm) of a start. `partition settings repo show` says for each when the next one is due, in the time zone of the rhythm, and why none starts; the page of the repository in the web app says the same. A time in the past means that it is due and held back.

```text
acme/website: on {…}
  project-review every 4 weeks: next due 2027-01-22 02:00 CET; none starts: the instance is paused
```

### Try out the merged result

Items are checked one by one. An `acceptance` task builds the head of the base and uses the product as a user would:

```sh
partition task start acceptance acme/website --needs browser
partition task start acceptance acme/website --since 4f2a9c1
partition task start acceptance acme/website --since 2026-12-22T08:00
```

The session is given the items merged since a point, by partition or by hand, with their numbers and titles; merges that were [taken back](items.md#take-a-merge-back) are left out. `--since` names that point:

| `--since` | Items merged |
| :-- | :-- |
| a time: a day or a minute in UTC, or RFC 3339 | at or after it |
| a commit, at least 7 characters of its id | after it was committed; the command reads it from GitHub with your `gh` login (or `GH_TOKEN`) |
| not given | since the last `acceptance` task of the repository that ended as `done` was started, else in the last 7 days |

How the product is built and started belongs to its repository: the session reads the `AGENTS.md` there, and uses a local, throwaway setup only. The session runs on the machine of the worker with its login, so it is that login that writes.

What it writes:

- per fault one issue with the label `bug` and neither a ready mark nor the accept label, with the steps, what was expected, what happened, the commit and, when it is known, [`Caused by: #<item>`](items.md#name-the-cause-of-a-bug); a fault that has an open issue gets a comment there;
- the summary of its `job.result`: for each item and for the main path works, does not work or could not be tried, and why.

It changes no code, pushes nothing and sets no other label. What it started is stopped with it, as for every session. As with every kind, the same `--cause` starts one task, and without one an unfinished `acceptance` task of the repository is returned: its items are those it was started with.
