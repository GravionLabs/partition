# Replay

A replay delivers closed issues of a sandbox repository again, each from the commit it started from. partition marks the repository, checks the set of issues and delivers it again under the flows, models and prompts of a configuration file.

## Mark a sandbox

```sh
partition settings repo set acme/sandbox --sandbox on --by alice    # off ends it
```

The default is `off`. In the web app only an admin changes the mark, in the settings of the repository. No other repository can be in a set.

## The set

A replay set is a YAML file with a name, one repository and 1 to 20 issues:

```yaml
name: first-set
repository: acme/sandbox
issues:
  - number: 12
    commit: 3f786850e387550fdab836ed7e6dc881de23001b
  - number: 15
    commit: 89e6c98d92887913cadf06b2adb97f26cde4849b
```

| Key | Meaning |
| :-- | :-- |
| `name` | the name of the set; required |
| `repository` | `owner/name` of the sandbox; required |
| `issues` | 1 to 20 entries; an issue is named once |
| `issues[].number` | the number of a closed issue |
| `issues[].commit` | the full id, 40 hex digits, of the commit the issue started from |

A file with an unknown key, a short commit or an issue named twice is refused, and the message names the place in it.

## Check a set

```sh
partition replay check set.yaml --config partition.yaml
```

The command needs the database of `PARTITION_DATABASE_URL` and the GitHub App, which `--config` or `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE` name. It refuses a set whose repository partition does not have or has not marked as a sandbox. It then reads every issue and commit and names each fault: an issue that does not exist, is open or is a pull request, and a commit the repository does not have. It ends with 0 only for a set without a fault. It writes nothing, neither to GitHub nor to the store.

## Start a run

```sh
partition replay start set.yaml --config replay.yaml --name strong-review --cost-limit 8 --by alice
```

| Flag | Meaning |
| :-- | :-- |
| `--config` | the [partition.yaml](configuration.md) whose flows, routes, models and prompts the run uses; its `github` section or [the environment](environment.md) names the app; required |
| `--name` | the name of the run: up to 40 lower-case letters, digits and single hyphens; no other run of the instance has had it; required |
| `--cost-limit` | the cost in USD at which the run starts no further session, above 0 and at most 10; it covers the whole run; required |
| `--by` | who starts the run; the texts of the set are released in this name; required |

The command refuses what [the check](#check-a-set) refuses, a name a run has already, a second run while one runs and a repository that is switched off. It reads the title, text and labels of each issue, gives each the flow and policy of its route in the file, with the limits of the flows of the store, and records the run. It writes nothing to GitHub: the dispatcher does.

## What the dispatcher does

For each issue of the set, in the order of the set, the dispatcher:

1. creates the branch `partition/replay-<run>-<n>` at the start commit; `<n>` counts the issues from 1;
2. creates a new issue with the title and the text of the old one, followed by a hidden line that names the run; it adds no link to the old issue or its pull request, and none of its labels;
3. [releases](github-app.md#the-ready-mark) the text in the name of `--by`, with the reason `replay run <run>`.

Each branch and issue is written once, also after a stop of the dispatcher. The next issue of the set follows once the one before it is released: when one cannot be released, the run stops and nothing of the issues behind it is written.

- The items of the run use the policies of the file, with its prompts. A [prompt stored in the web app](configuration.md) does not reach them. Every other item keeps its own.
- A pull request of the run has the branch of its item as base, and an approved one is merged into it. A merge into any other branch, above all the base of the repository, is refused and the item is handed over. A run merges directly, without a [merge train](flow.md#merge-train).
- The checks of the sandbox have to run on a pull request into any branch.
- A [fault that a repair session reports](flow.md#repair-sessions) and that is not of its change gets no issue and no comment on another issue. One comment on the issue of the item names these faults.

## One session at a time, up to the limit

At most one session of a run is given out at a time. Before each one the known cost of the sessions of the run is compared with the limit. At the limit, or after a session whose cost is not known, no further session starts and the run is `stopped` with the reason. **The last session can pass the limit**, because its cost is known only at its end. The [daily cost limit](queue.md) of the instance holds beside it; the first one reached counts.

## How a run ends

- `done`: every item is merged, handed over, closed or done.
- `stopped`: a person [stops it](#stop-a-run), the limit is reached, the cost of a session is not known, an issue of the run cannot be released, or the repository is no longer marked as a sandbox (`--sandbox off` stops the run). The jobs of a stopped run are not given out. Without the mark an open pull request of the run is not merged.

A [pause](queue.md) holds a run back and does not end it. A run that is `done` or `stopped` starts no further session, also not for an item that a person gives back.

## Show the runs

```sh
partition replay show                  # every run with its state and clean-up
partition replay show strong-review    # one run
```

For one run it prints the set, the state with the reason of a stop, the known cost against the limit, the sessions without a known cost, the clean-up and, for each issue of the set, the issue written for it and its outcome: `merged`, `handed over`, `done`, `closed`, `not started`, or the step it was on when the run ended. While the run runs, the outcome is the step now. The command needs the database of `PARTITION_DATABASE_URL`.

## Stop a run

```sh
partition replay stop strong-review --by alice
```

The run is `stopped` with the reason `stopped by alice`. Its waiting jobs are cancelled, a running session loses its lease and stops at its next heartbeat, what it still sends is refused, and no session follows. A run that is not running is refused with its state.

## Compare two runs

```sh
partition report --replay cheap-review --compare-replay strong-review
```

The command shows [two ended runs of one set beside each other](report.md#compare-two-replays). A set has few issues, so a difference can be chance.

The items of a run are work of the replay only: the [report of a period](report.md#report), the [totals of the read side](read.md#figures-of-a-period) and the targets leave them out. The [daily cost limit](queue.md) counts their sessions.

## Clean-up

When a run ended, for any reason, the dispatcher removes what the run left open. It cancels the jobs of the run, waits until no session of it can write any more (the time of a lease, 2 minutes, after a lease was taken back), and then, for each issue:

1. closes the open pull requests from the branches `agent/<issue>-delivery` and `agent/<issue>-report`;
2. closes the issue as not planned, so nothing counts it as delivered work; also a merge does not close it as completed;
3. deletes those two branches, and then `partition/replay-<run>-<n>`.

- Only what the run wrote is touched: branches of an issue only when it had a session, and a base branch whose writing was not recorded only when it is at the start commit.
- A branch with another open pull request from or into it is kept, as its deletion would close that one. This is a failed clean-up until the pull request is closed or merged.
- An issue that version 0.15.0 opened for a [fault a repair session of the run reported](flow.md#repair-sessions) is closed as not planned with the issue of its item. One that only got a comment stays open.
- Each issue is recorded once it is done, so after a stop of the dispatcher the clean-up goes on. A failed one is repeated; [`replay show`](#show-the-runs) says why it failed.
- A [pause](queue.md) holds the clean-up back.
- A run stopped because the mark was taken off is cleaned up too.

A handed-over item of a run [sends no message](watching.md#notifications) and does not count as waiting for a person: the [read side](read.md#what-an-item-is) marks it inactive as `replay_run`. GitHub can restore a deleted branch.

The log holds `replay.started`, `replay.finished` and `replay.stopped` ([events](events.md#replays)). Before going back to a version of partition without replay runs, switch the mark off: such a version holds no run to its limit.
