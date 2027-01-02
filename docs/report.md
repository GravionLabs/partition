# The report

[figures.md](figures.md) says how to read the figures that the web app shows.

## Report

On the dispatcher host, with `PARTITION_DATABASE_URL` set. It only reads, so it can run at any time:

```sh
partition report --since 2026-12-22 --until 2026-12-22T18:00 --repo acme/website
```

A time is a day or a minute in UTC, or RFC 3339 with an offset. Without `--until` the period ends now, without `--repo` it has every repository. The [items of replay runs](replay.md#compare-two-runs) are in none of its figures, sessions and costs; the [daily cost limit](queue.md) still counts their sessions. The default is Markdown for a finding of the [research log](research-log/); `--format json` gives the data.

- **Idle time.** The figure **Idle, everything waiting** is how long the [instance was idle](watching.md#idle-instance) in the period, and in how many idle times. An idle time counts from the start of its quiet time, is cut to the period and, without an end, lasts to the end of the period. It is of the instance: neither `--repo` nor the rights of a reader change it. In JSON it is `idle`, with `times` and `seconds`.
- **Red bases.** A table names each repository whose base was red in the period: how often, also a red that began before it, how long, and whether it is red at the end. The time runs from when the reader saw it turn red to when it saw it green ([github-app.md](github-app.md#the-base)). No table means no base was seen red; in JSON it is `bases`.
- **Flaky checks.** A table names each check that failed and later passed on the same commit in the period, with its repository, the number of commits and the fix sessions of the period that started for the item while such a head was red: work for a head that later passed unchanged. In JSON it is `flaky_checks`. No table means none was seen, not that no check is flaky: only a check that somebody ran again shows it ([github-app.md](github-app.md#flaky-checks)).
- **Faults that got through.** Of the items merged in the period, by partition or by hand: the faults per merged item, the share of items with a fault and the median time from merge to the creation of the bug issue. A fault is one bug issue that [names](items.md#name-the-cause-of-a-bug) one such item; it counts whenever the bug issue was created, also after the period, so **later periods can still get faults and a young period looks better than it is**. Bug issues created in the period without a cause, or with a number that is no merged item of the repository (*unknown*), are listed apart. Only what somebody wrote down is found. In JSON it is `defects`.
- **Review findings.** A table names per [kind](protocol.md#kind-of-a-finding) what the reviews that ended in the period found: the findings, the repeated ones, the items with one, the findings per merged item and links to the 3 items with the most. A finding is *repeated*, and not counted as new, when the review of the item before it, also one before the period, had one with the same path and kind; without a path or with the kind `unknown` it is always new. Per merged item counts the new findings in the period of the items merged in it, divided by their number, as review rounds do. A finding without a kind, such as one of a review before [kinds](protocol.md#kind-of-a-finding) were asked for, is `unknown`. No table means no finding. In JSON it is `findings.kinds`.
- **`--findings`** adds every finding of the period: item, pull request, commit, kind, whether it is repeated, path and text; in JSON `findings.list`. The text is what the session wrote.
- **Releases.** A table names each release that was open in the period: its step at the end of the period, the version, the number of items, candidates and faults found (the fault issues of its tests) and, once released, the time from the request to the release. Items, candidates, faults and version are those of the release when the report is made. In JSON it is `releases`; one that ended has also `ended_at` and `duration_seconds`, from the request to the end, and a released one whose release run published a version `url`, its release on GitHub.
- **Releases ended in the period.** A second table, and in JSON `release_figures`, counts the releases that ended in the period, each once: `released`, `failed`, `stopped` and `empty` (nothing to ship). `success_rate` is the released ones divided by those released, failed and stopped; a stopped one counts against it, whoever stopped it, and an empty one is not in it. Without a released, failed or stopped one it is `null`, never 0. `median_lead_seconds` is the median time from the request to the release of the released ones, `null` without one. A release that is open at the end of the period is in none of these figures. Each request is one release: a failed one is not joined with a later one of the same items. With `--compare` the six figures stand beside each other with their differences, the rate's in percentage points (`released_releases`, `failed_releases`, `stopped_releases`, `empty_releases`, `release_success_rate` and `median_release_lead_seconds` of each period and of `difference`).
- **Tasks.** A table of their own names per kind the sessions, their cost, lease losses and stopped sessions, and the tasks done, failed, dropped and open at the end; in JSON it is `tasks`. The items and totals count no task; the figures per worker do.
- **Times.** Accepted to merged is the whole time, also when the item was accepted before the period. It counts from the first acceptance of the item. An item that was withdrawn or whose issue was closed without a merge, and was then accepted again, counts from that new acceptance, as does one whose merge was taken back; a handover given back with `partition item resume` changes nothing. The sessions, cost and handovers from before still count in their periods. It is split at the start of the first session after that acceptance: *waited for start* before it, *from start to merged* after it (`waited_for_start_seconds` and `start_to_merged_seconds` of an item, and their medians in the totals). The two add up for each item, their medians do not. An item merged by hand or without such a session has neither. Time behind a blocker is before the acceptance and in none of the three. Working is the time with a session, waiting the time without one; both are cut to the period, and the time with a person is in neither.
- **Parts.** Where the time from accepted to merged went, for each item partition merged in the period that had a session after its acceptance; an item merged by hand or without one has no parts and counts in none of the figures below. No two parts overlap, and for an item they add up to its accepted to merged (`parts` of an item, `null` without):

  | Part | What it is | Field of `parts` of an item | `part` in the totals |
  | :-- | :-- | :-- | :-- |
  | Waiting for the first session | From the acceptance to the start of the first session: the same as *waited for start*. Whatever else happened in this time is in it. | `waited_for_first_session_seconds` | `waited_for_first_session` |
  | Sessions, per role | The sessions from their lease to their result, their lost lease or their cancelling. | `session_seconds`, by role | `session`, with `role` |
  | Waiting for a worker, per role | After the first session started: from when a job of the role was asked for until a worker took it, or until it was dropped. | `waited_for_worker_seconds`, by role | `waited_for_worker`, with `role` |
  | Handed over to a person | After the first session started, the time with a person and without a session, also with a job that waits. | `handed_over_seconds` | `handed_over` |
  | Without a job or session | The rest, such as the wait for the checks and the merge. | `no_job_seconds` | `no_job` |

  **Why jobs waited.** The wait for the first session and the later waits for a worker are each split by the reason the dispatcher [recorded](store.md#why-jobs-wait) for the job that waited, one of the codes of [why a job waits](read.md#why-a-job-waits): `waited_for_first_session_reason_seconds` and `waited_for_worker_reason_seconds` of the parts of an item, the latter for all roles together. For each item the reasons add up to its time of these parts. Time without a recorded reason is `unknown` and is never spread over the others: before the first record of a job, so up to a minute after it is queued, while the dispatcher did not judge the queue, without a waiting job, and for jobs from before there were records. The totals have in `wait_reasons` per wait (`part`: `waited_for_first_session` or `waited_for_worker`) and `reason` the `mean_seconds` and `median_seconds` over the items with parts and the `share` in the waiting time of that wait, the reason with the most time first; `null` without such an item. In Markdown a table lists them. A reason is exact to the minute between two judgments.

  The totals have `items_with_parts`, the number of these items, and in `parts` for each part `mean_seconds` and `median_seconds` over them and `share`, between 0 and 1, of the part in the sum of all parts. An item without a part counts with 0 in it. The roles listed are implement, review and fix, and every other role with time in a part. `session_minutes_per_merged_item` is the minutes of these sessions divided by `items_with_parts`, and `session_minutes_per_merged_item_by_role` the same by role. Without such an item the three are `null`. In Markdown one table lists the parts, and the figures have the session minutes.
- **Command time.** Per role, how long the shell commands of the sessions ran ([protocol.md](protocol.md#result)): the mean command time per session, the mean duration of the same sessions and the share of the command time in it. It is of the ended sessions of issues that started in the period, and of those only of the ones that reported the figure; the number of the others, such as sessions that were lost or ran on a worker of an older version, is named and they are never counted as 0. Without one that reported it, the means and the share are unknown. In JSON it is `command_time`, one entry per role with `role`, `sessions` (that reported it), `sessions_without_command_time`, `mean_duration_seconds`, `mean_command_seconds` and `command_share`, between 0 and 1. In Markdown a table lists the roles; no table means no such session ended.
- **Lean sessions.** Only when a session of the period was started with the setting [`lean_sessions`](worker.md#lean-sessions): per role, the sessions with and without it and the mean cost per session of those whose cost is known, and the number of the others; per item, the handover rate of the items whose sessions were all with it and of those whose sessions were all without it. Items with sessions of both are counted apart, as are sessions that reported no usage, of which it is not known. It is of the ended sessions of issues that started in the period. In JSON it is `lean_sessions` with `roles` (each `role`, `with` and `without` with `sessions`, `sessions_without_cost` and `mean_cost_usd`), `items_with` and `items_without` (`items`, `handed_over`, `handover_rate`), `mixed_items` and `unknown_sessions`. A comparison of two periods does not have it.
- **Sessions** count in the period they started in. A review round is a review that ended with a verdict. A conflict is one the dispatcher found before a review or at a merge. Conflicts per merged item are those in the period of the items merged in it, divided by their number (`conflicts_per_merged_item`).
- **Conflicting files.** A table names the at most 20 files with the most conflicts: the file, its repository, the number of sessions whose [result names it](protocol.md#files-that-conflicted) and the number of items these belong to, the most sessions first, then the most items. It counts the results of the period that succeeded, of sessions of items and also of tasks, such as those that resolve a [conflicting release pull request](flow.md#a-conflicting-release-pull-request); a task counts as an item here. A session of a worker of an older version names no file, so the table can miss conflicts the column Conflicts counts, and no table means none was named. In JSON it is `conflict_files`, one entry per file with `repo`, `path`, `sessions` and `items`.
- **Repair sessions** are part of the sessions, and their cost is part of the cost. One gave the item back when the item went on after it instead of going to a person.
- **Taken back in the period** (`reverted`) counts the items whose merge a person took back.
- **Self-released repairs** are the [repairs of a red base the dispatcher released](flow.md#the-dispatcher-releases-the-repair) in the period (`self_released_repairs`), without those proposed or withdrawn, and how long their bases were red in the period (`self_released_repairs_red_seconds`). Merged and taken back (`self_released_repairs_merged`, `self_released_repairs_taken_back`) count those merged or taken back in the period, also of repairs released before it.
- **Merged by hand** is an item partition did not merge itself, also one that was handed over before.
- **Closed** is a handed-over item whose issue was closed; its handovers count as before. A merge a person made of its pull request counts as merged by hand, whether it came before or after the close.
- **Workers.** Busy is the time of all sessions together, active the time from the first to the last. Busy by active is the average number of sessions at a time. The slots are those of the last registration, not those of the period.
- **Cost** is what the harness reported. A session that was stopped or lost, or ran before the worker reported it, is counted as unknown, never as free, so the sum is a lower bound.
- **Double takes** are two leases of one item at the same time. The store rules them out; the report checks it.

### Complexity

`partition report` ends with the section **Complexity**: whether partition gets more complicated. Its two columns are the period and the one of the same length right before it, with `--compare` the two periods of the comparison. The dashboard and [`GET /v1/report`](read.md#report-of-a-period) do not have it.

| Figure | What it is | Field in JSON |
| :-- | :-- | :-- |
| Flows, task kinds and flow versions with an item in 30 days | Of those the binary has, the share with an item that had an event in the 30 days before the end of the period. An item counts for the flow and version it is on when the report is made. With `--repo` only its items count. | `flows`, `task_kinds`, `flow_versions`, each with `used`, `of` and `use_not_visible` |
| Handovers by code per merged item | The handovers of the period with a code, divided by the items merged in it, by partition or by hand; in brackets the number of handovers. `unknown` without a merged item. | `handovers_by_code`: `code`, `count`, `per_merged_item` |
| Items of the repository of partition among all | The items, tasks and releases with an event in the period: those of the repository partition is developed in among those of every repository, also with `--repo`. | `own_items`, `all_items` |
| Release success rate, median time from accepted to merged, conflicts per merged item | As in the rest of the report. | `release_success_rate`, `median_lead_seconds`, `conflicts_per_merged_item` |

A flow, task kind or version without such an item is listed as **use not visible**, never as unused: that no event names it does not say that nobody needs it. The same holds in every period for what records no event: the commands that only read (`config check`, `db pending`, `health`, `help`, `item show`, `mcp`, `refine show`, `release status`, `repo check`, `replay check`, `replay show`, `report`, `settings repo show`, `settings show`, `status`, `task show`, `version`, `worker kept list`) and the pages of the web app. A command that reads only in one form, such as `priority` without arguments or `issue ready --check`, leaves no event in that form either, and is not in the list.

In JSON it is `complexity`, with `before` and `period`, each with `since`, `until` and the fields above, and `use_not_visible`, the parts that record no event.

The size of partition is not in the report. A test, `scripts/complexity`, holds the keys of `partition.yaml` and `worker.yaml` (`settings`) and the words of each prompt (`prompt-words/<name>`) to `numbers.txt`: a setting is one more thing to know, and each word of a prompt is paid in every session. Lines of code and words of the documents are not counted. A pull request that goes above a number says why in a file of `scripts/complexity/raises/`; lowering a number needs no reason.

### Rates

In JSON the report has `rates`, which [`GET /v1/report`](read.md#report-of-a-period) serves too. A rate without data is `null`.

| Field | What |
| :-- | :-- |
| `first_round_approval_share`, with `first_round_reviews` and `first_round_approvals` | Of the ended reviews that started in the period and were the first of their item to give a verdict, the share that approved, as in `--by model` |
| `review_rounds_per_item`, `handover_rate` | The review rounds, and the share of items handed over, of the items in work in the period, without the ones merged before it, as in `--by flow` |
| `new_findings_per_merged_item` | Per kind found in the period, `kind` and `findings_per_merged_item`, as in the table of the findings; `null` when no item was merged |
| `handover_codes` | `code` and `count` of the handovers of the period, the most frequent first; a handover from before there were codes is `unknown` |
| `faults_per_merged_item` | As under *Faults that got through* |
| `cost_usd_per_merged_item`, with `cost_per_merged_item_coverage` (`known_sessions`, `sessions`) | As in a [comparison](#compare-two-periods) |

### Direct merges and merge trains

`partition report` gives, for the items partition merged in the period, one row per way they were merged, `direct` and `train` ([merge train](flow.md#merge-train)), so that before and after the switch stand beside each other; a report of the time before has `direct` alone, and the text shows the table once an item went by a train. The JSON has them as `merges`.

| Figure | What it is |
| :-- | :-- |
| Median time to merge | from the first request of the merge to the merge |
| CI runs per item | one per head of the pull requests of the item, one for the push of the merge, but none when its train ended with the tree it tested, and of a train its share of each run of checks of the trains it was on: a run of three pull requests counts a third for each, checks that were repeated count twice, and a build that was not tested because its tree had failed already counts nothing. The report does not see whether CI [spares these pushes](gate.md#the-merges-of-a-green-train): in a repository that tests them again, add one per item. The merges of a train that was dropped before its end count their push |

With a [merge train](flow.md#merge-train) the report also has a table of the trains of the period, in JSON `trains`, so that a person sees whether a train is worth its waiting time. It counts the events of the period, of every repository or of that of `--repo`; without one there is no table and no `trains`.

| Figure | `trains` in JSON | What it is |
| :-- | :-- | :-- |
| Trains | `trains` | the builds of a train, also those built anew after a train was dropped and the halves of a split |
| Repeats | `repeats` | the builds whose checks ran a second time, whether they then passed or failed |
| Splits | `splits` | the builds of several pull requests whose checks failed twice, or whose tree had failed twice already |
| Pull requests at fault | `pulls_at_fault` | the pull requests whose checks failed twice with them alone, or whose tree had failed twice already |
| Median wait for a train | `median_wait_seconds` | from getting on to the build of the train that leaves; `null` when no train left |

### Targets

A person can set a target for four figures, with [`partition settings targets`](configuration.md#targets). They are those that say whether the deliveries are good enough; throughput and cost are context without a target.

| Figure | `figure` in JSON | Target is | Value |
| :-- | :-- | :-- | :-- |
| 85th percentile of the time from accepted to merged | `lead_p85` | at most | seconds, of the items partition merged in the period |
| Handover rate | `handover_rate` | at most | `rates.handover_rate`, from 0 to 1 |
| Conflicts per merged item | `conflicts_per_merged_item` | at most | as in the report |
| Success rate of the releases | `release_success_rate` | at least | `release_figures.success_rate`, from 0 to 1 |

With at least one target the report begins with a table of the targets, and in JSON it has `targets`: per figure with a target `figure`, `target`, `value` (`null` without data), `result` and, for the success rate, `releases`, the number of releases behind it. Without a target the report has neither. The `result` is:

- `met` or `missed`: the value itself, not the rounded one that is shown, against the target. A value equal to the target meets it.
- `too_few_items`: for the three figures of items, when fewer than 10 items were merged in the period, by partition or by hand, the limit of a [comparison](#compare-two-periods).
- `no_data`: the figure has no value; it is neither met nor missed.

The targets are of the instance. With `--repo` the figure of that repository is held against them; with `--compare` each period has its own `targets`, shown beside each other. [`GET /v1/report`](read.md#report-of-a-period) sends the same, which the [dashboard](web-app-dashboard.md#the-dashboard) shows. A missed target starts, stops and changes nothing.

### By flow version or model

`--by flow` and `--by model` add the figures of groups to the report; all other figures stay. A group counts no task.

```sh
partition report --since 2026-12-15 --by model
```

**`--by flow`** has one row per flow and version. The flow of an item is the one it is on when the report is made; an item of which none is stored is of the flow `unknown`. The items of a group are those in work in the period, without the ones merged before it.

- **Review rounds per item** and **handover rate** are of all these items: the review rounds in the period, and the share of items handed over in it, divided by their number.
- **Faults after the merge** are the [faults](items.md#name-the-cause-of-a-bug) of the items merged in the period, also of a merge taken back since; per merged item they are divided by these merges.
- **Cost per merged item** is that of the sessions of the period of the merged items, divided by their number, with the number of sessions it is known for.

**`--by model`** has one row per role and model, with the tiers of the jobs. It counts the ended sessions of issues that started in the period; a running one has not reported what it used.

- A session that used two models counts for each with its own tokens and cost, and with its whole duration.
- A session that reported no model is of the model `unknown`.
- **Cost, tokens and duration** are sums of what is known. The sessions missing in a sum are named, never counted as 0; for tokens each of the four counts names its own, as a session can know one and not another (a stopped one has no output tokens).
- **Approved at the first round** is, for reviews, of the reviews that were the first of their item to give a verdict, the share that approved.

In JSON the report has `groups`, with `by` (`flow` or `model`) and the list `flows` or `models`:

| List | Fields of an entry |
| :-- | :-- |
| `flows` | `flow`, `version`, `items`, `merged_items`, `review_rounds_per_item`, `handover_rate`, `faults_after_merge`, `faults_per_merged_item`, `cost_usd_per_merged_item`, `cost_per_merged_item_coverage` (`known_sessions`, `sessions`) |
| `models` | `role`, `model`, `tiers`, `sessions`, `cost_usd`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens`, `duration_seconds`, `sessions_without_cost`, `sessions_without_input_tokens`, `sessions_without_output_tokens`, `sessions_without_cache_read_tokens`, `sessions_without_cache_write_tokens`, `sessions_without_duration`, `first_round_approval_share`; for reviews also `first_round_reviews` and `first_round_approvals` |

Shares are between 0 and 1. A figure that is not known is `null`.

With `--compare`, each period has its own `groups` (absent for a period without data), and `group_differences` has `by` and `flows` or `models`: one entry per group of either period, with `flow` and `version` or `role` and `model`, and after less before of `items`, `merged_items`, `review_rounds_per_item`, `handover_rate`, `faults_after_merge`, `faults_per_merged_item` and `cost_usd_per_merged_item`, or of `sessions`, `cost_usd`, the four token counts, `duration_seconds` and `first_round_approval_share`. A group that a known period lacks has 0 items or sessions there, and its other figures are unknown. In Markdown a table lists each group with its figures before, after and the difference.

### By the value of a setting

`--by <setting>` puts the items and sessions of one period beside each other by the value that held for them, whenever the setting was changed. The history of the setting is not read: the value comes from the item or from the session.

```sh
partition report --since 2026-12-15 --by repeat_review
```

The settings are those an item or a session records, named as [`partition settings`](commands.md) names them: the keys of a flow `budget`, `conflict_budget`, `checks_timeout_minutes`, `base_timeout_minutes`, `wait_limit_hours`, `repeat_review` and `roles.<role>.tier`, and the worker setting [`lean_sessions`](worker.md#lean-sessions). Any other name is refused, and so is a setting with `--compare` or `--compare-replay`: one period already has the values beside each other.

- **Items.** One row per value, over the items in work in the period, without the ones merged before it. For a key of a flow it is the value in the policy the item was accepted with, so an item accepted before a change stays in the group of the old value. A key the policy does not set has the value `default`, an item without a stored policy `unknown`. For `lean_sessions` it is `on` or `off` when all sessions of the item in the period that reported usage had it, `mixed` with both, and `unknown` without one that reported usage. Review rounds per item, handover rate and cost per merged item are worked out as in `--by flow`.
- **Sessions by role.** One row per value and role, over the ended sessions of issues that started in the period. For a key of a flow a session has the value of its item, for `lean_sessions` its own. Cost, the four token counts and the start tokens are means per session, each over the sessions it is known for, with the number of the others; a mean without data is `unknown`, never 0.
- **Few items.** A group with fewer than 10 merged items is marked: its figures say little.
- **Other work.** The groups of a period can differ in their work and not only in the setting, so a difference can be chance. The report does not judge it; a [replay](#compare-two-replays) is the way to a decision.

In JSON `groups` has `by`, the name of the setting, and two lists:

| List | Fields of an entry |
| :-- | :-- |
| `items` | `value`, `items`, `merged_items`, `review_rounds_per_item`, `handover_rate`, `cost_usd_per_merged_item`, `cost_per_merged_item_coverage` (`known_sessions`, `sessions`), `says_little` |
| `sessions` | `value`, `role`, `sessions`, `mean_cost_usd`, `mean_input_tokens`, `mean_output_tokens`, `mean_cache_read_tokens`, `mean_cache_write_tokens`, `sessions_without_cost`, `sessions_without_input_tokens`, `sessions_without_output_tokens`, `sessions_without_cache_read_tokens`, `sessions_without_cache_write_tokens`, `mean_start_tokens`, `sessions_without_start_tokens` |

A figure that is not known is `null`.

**Start tokens** say how large the start context of a session is: the input, cache read and cache write tokens of its [first answer](protocol.md#result). Their mean is of the sessions that reported them, and `sessions_without_start_tokens` counts the others, such as those of a worker of an older version. Nothing is estimated for those.

### Compare two periods

`--compare <start>` adds a second period and shows both beside each other, with the difference. It is as long as the first one; `--compare-until <end>` gives it another length. Periods must not overlap; one may end where the other starts. `--repo` and `--format` work as above.

Before and after an update: you updated the dispatcher host and the workers on 2026-12-15 at 08:00 UTC, and a week has passed.

```sh
partition report --since 2026-12-15T08:00 --until 2026-12-22T08:00 --compare 2026-12-08T08:00
```

The earlier period is shown as *Before*, the later one as *After*, whichever option named it, and the difference is after less before.

- **Why jobs waited.** Both periods have `wait_reasons` with the same reasons, and `difference` has after less before of each; a reason a period with items with parts lacks had no time there.
- **Red bases.** A table names each repository whose base was red in either period, with how often and how long in both; with `--repo` also a repository whose base was red in neither. In JSON each period has its `bases`, `null` when nothing is known of it. It shows what [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) costs: compare a period before with one after it was switched on.
- **Per merged item.** Periods differ in size and in work, so compare the figures per merged item. They are of the items merged in the period, by partition or by hand: the sessions and review rounds in the period of those items, their conflicts and cost, and the handovers, lost leases and faults of the period, each divided by their number. The median time from accepted to merged, and those waited for start and from start to merged, are of the items partition merged.
- **Parts and session minutes.** One table shows mean, median and share of every [part](#report) for both periods with the difference, that of the shares in points; another the session minutes per merged item with parts, in all and by role. A role that a known period lacks has 0 there. A period without an item with parts is unknown. In JSON they are `parts`, `session_minutes_per_merged_item` and `session_minutes_per_merged_item_by_role` of each period and of `difference`.
- **Command time** is shown per role for both periods with the difference, that of the share in points. A role that a known period lacks has 0 sessions there, and its means and share are unknown. In JSON it is `command_time` of each period and of `difference`.
- **Handovers** are listed by their reason, with the number in each period.
- **Review findings** are shown per kind for both periods, with the difference of the findings per merged item, so that one sees whether a kind became rarer. A kind not found in a known period is 0 there. In JSON it is `findings` of each period and `finding_differences`; with `--findings` the list of each period is `finding_list`.
- **Cost** says for how many of the ended sessions it is known; the sum is a lower bound.
- **Unknown** is a figure without data in a period, never 0: all of them when the period has no event and no session, those per merged item when nothing was merged. The difference is then unknown too (`null` in JSON).
- With fewer than 10 merged items in a period the report says that the figures say little (`says_little`). It does not judge whether a difference is chance.
- Faults can still be added to a period later, so the *After* period looks better than it is.

### Compare two replays

```sh
partition report --replay cheap-review --compare-replay strong-review
```

It shows two ended runs of one [replay set](replay.md) beside each other: the run of `--replay` first, that of `--compare-replay` second, and the difference is the second less the first. Of each run it takes the items from its start to now.

- **Issues of the set.** How many were merged, handed over and not finished, by the step each was on when the run ended. *Not finished* is every other one: not started, still on a step, or closed without a merge. Also why the run ended. A run that is `stopped`, by its limit or else, is marked as **incomplete**.
- **Figures.** Those of [`--by flow` and `--by model`](#by-flow-version-or-model), with the differences; `--by` shows one of the two. A figure that is not known is `unknown` (`null` in JSON), never 0, and so is its difference. A cost is the sum of the known ones, and says for how many sessions that is.
- **Refused.** A run that is still running, runs of different sets, and runs of a set whose repository, issues or commits changed in between; the message names the difference.
- **Other flags.** `--since`, `--until`, `--compare`, `--compare-until`, `--repo` and `--findings` are of a period and are refused.
- **Chance.** A set has few issues, so a difference can be chance. The report does not judge it.

In JSON it has `set`, `repo`, `run` and `compared_run`, each with `run`, `state`, `reason` of a stopped one, `incomplete`, `merged_issues`, `handed_over_issues`, `not_finished_issues`, `flows` and `models`, and `difference` with `flows` and `models`.

### The figure of a proposal

The dispatcher compares the figure of a [proposal that was carried out](flow.md#the-figure-after-the-change) as `--compare` does, and writes the result on its issue.

- **Periods.** Both are 7 days long. *Before* ends with the last event of the evidence, which it includes. *After* begins with the first start of a new version of the dispatcher after the issue was closed.
- **Figure.** One of the figures per merged item, or one of the three median times. `handovers`, `conflicts`, `lease_losses`, `faults`, `sessions`, `review_rounds`, `session_minutes` and `cost_usd` are taken per merged item. For a pattern of files it is the [sessions whose conflicts had one of the files](protocol.md#files-that-conflicted), per merged item of the repository.
- **Result.** `better` when the figure moved in the expected direction, `worse` when it did not, also when it did not move. `too few items to tell` with fewer than 10 merged items in one of the periods, or when the figure is unknown in one.
- **Other changes** of the same time also count into the figure, and the comment says so. Nothing is undone or opened again by it.

### Counted figures

A figure without data in the period is shown as `missing` (`null` in JSON), never as 0.

| Figure | How to read it | JSON field |
| :-- | :-- | :-- |
| Events by source and type | Every event of the period. With `--repo`, those of its items and of the repository itself. | `events` |
| Refused results of lost leases | Results that came after their lease had expired. A result resent after it was taken is not one. It is missing only when the period has no event at all. | `refused_results_of_lost_leases` |
| From a GitHub event as read to the lease | Median and maximum over the sessions started in the period that an event of GitHub caused, directly or through a read of the pull request, a merge or a claim. It begins when the event was read, not when GitHub changed: the interval of the reader is not in it. It has the time in the queue. A session that follows from the result of another one or from a timer is not counted, nor is one whose job was made before this was recorded. | `github_event_to_lease` |
| Calls of the dispatcher | Per route and token, with those answered `304`. Always of all repositories. The dispatcher records them once an hour and when it stops, so the time they cover, which the report names, can begin before the period and end after it, and lacks what a killed dispatcher had not recorded. | `dispatcher_calls` |
| Quota per window | The greatest `used` that workers read before each `reset` of `core` and `graphql`: everything the login used, also what is not of partition, and always of all repositories. Windows are not added up over workers, as all machines share the login. A window of 2,500 or more is marked (`high`). One marked *seen in part* (`partial`) reaches out of the period or was not read in its last 6 minutes, so more may have been used. No session, no reading: then partition uses nothing of the quota. A reading that saw nothing used opens no window. | `quota` |

The quota readings of a worker and the calls of a dispatcher are in the report only once both run a version that records them.
