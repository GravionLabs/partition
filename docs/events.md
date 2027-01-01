# Events

Every event type partition writes into the event log ([store](store.md)): its source, key and payload, who writes it and who reads it. An event is stored once per source and key. `<item>` is `<repo>#<number>`, `<position>` is a position in the log. The table lists the names of the fields of a payload; a field that is empty may be left out. A test compares the types it lists with those the code writes.

Every event a reader may see is also on the event stream and the page of its item ([read side](read.md#data-of-an-event)); "Read by" names the code that acts on a type or computes from it. The read side, the web app and the log viewer show the others too, the report counts every type and a proposal may name any event as evidence: they are not named for that.

In that column "take-over" stands for [`partition item take`](items.md#take-an-item-over), [`partition item resume`](items.md#give-a-handed-over-item-back) and the same in the web app, "revert" for [`partition item revert`](github-app.md#taking-a-merge-back), "releases" for the [faults of releases](github-app.md#faults-of-releases-and-repairs), and observe, learn and acceptance tasks for what their start reads. The other references: [endpoints](endpoints.md) and [MCP tools](mcp-tools.md).

## Items, pull requests and repositories

Source `github`. Both ways in, webhooks and the reconciling reader, give a change the same key, so it is one event ([the two paths](github-app.md#the-two-paths)). What a field of these events means is said in [GitHub](github-app.md#events).

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `item.accepted` | `github` | `<repo>#<n>/ready/<body sha256>`; after a withdrawal `/<position of the withdrawal>` follows | `number`, `body_sha256`, `title`, `required_tags`, `labels`, `waiting`, `paths`, `cost_limit_usd`, `tier`, `released_by`, `released_by_kind`, `user`, `user_reason` ([whom the item belongs to](#whom-an-item-belongs-to)) | the source, in a repository that is switched on: the issue is open, with the accept label and no skip label, the [ready mark](github-app.md#the-ready-mark) holds, no open blocker, every [`Requires:`](github-app.md#requires) line met, no refusal of its [kind of work](issues.md#labels-that-choose-a-kind-of-work) | flows `default`, `draft`, `report`; the source, the reactor, the store, take-over, revert, proposals, acceptance tasks, read side, report |
| `item.withdrawn` | `github` | the key of the acceptance with `withdrawn` for `ready` | `number`, `body_sha256` | the source: an accepted item is closed, deleted or transferred, loses the accept label, gets a skip label or its mark no longer holds the body, also in a repository that is switched off; [`partition item revert`](github-app.md#taking-a-merge-back) writes it too | flow `default`; the source, the reactor, the store, take-over, revert, read side |
| `item.closed` | `github` | `<repo>#<n>/issue_closed/<time of the close>` | `number`, `reason` (`completed`, `not_planned` or `duplicate`), `closed_at` | the source: the issue of an accepted or withdrawn item is closed, also after a withdrawal | the reader; the reactor ([the close](github-app.md#the-close)), take-over, read side |
| `plan.requested` | `github` | `<repo>#<n>/plan.requested/<text sha256>/<id of the labeled event>`; `/<position of the request before>` follows, unless it is the first | `repo`, `issue`, `label`, `text_sha256`, `label_event` | the source: an open issue has [the plan label](github-app.md#the-plan-label), with another text or label event than at the last request | the source; the reactor, which starts a task |
| `breakdown.requested` | `github` | `<repo>#<n>/breakdown.requested/<id of the labeled event>`; `/<position of the request before>` follows an id of 0 | `repo`, `issue`, `label`, `label_event` | the source: an open Feature has [the breakdown label](github-app.md#the-breakdown-label), set by another event than at the last request | the source; the reactor, which starts a task |
| `refine.labeled` | `github` | `<repo>#<n>/refine.labeled/<id of the labeled event>` | `repo`, `issue`, `label`, `label_event`, `at` | the source: an open issue has the refine label of a repository with [`--refine-on-label`](flow.md#runs-that-start-by-themselves) | the reactor; `partition refine show` |
| `accepted.labeled` | `github` | `<repo>#<n>/accepted.labeled/<id of the labeled event>`; `/<id of the event that last took the label off>` follows an id of 0, when GitHub names no event | `repo`, `issue`, `label`, `label_event`, `after`, `at`, `by`, `by_kind` (`person`, `app` or `bot`), `write_access`, `text_sha256` of title and text, `body_sha256`, `edited_at`, `renamed_at`, `collecting` | the source: an open issue, or a closed collecting issue, has [the accepted label](github-app.md#the-accepted-label), once per setting of it | the source; the reactor, which accepts the issue, releases those of a collecting issue or says why not |
| `refine.commented` | `github` | `<repo>#<n>/refine.commented/<id of the comment>` | `repo`, `issue` (the collecting issue), `id`, `author`, `text`, `at`, `edited` | the source: a new comment of an author with write access in an open [collecting issue](github-app.md#answers) | the reactor, which works the answers in and [releases](flow.md#releasing-the-issues-of-a-run) |
| `pull_request.opened` | `github` | `<repo>#<pr>/head/<commit>` | `pull`, `head`, `head_ref`, `base_ref`, `fork`, `author`, `author_type` | the source: the first head of a pull request the log sees | flow `default`; the source, report |
| `pull_request.head_changed` | `github` | `<repo>#<pr>/head/<commit>` | as `pull_request.opened` | the source: every later head | flow `default`; the source, report |
| `pull_request.merged` | `github` | `<repo>#<pr>/merged` | as `pull_request.opened` | the source | flow `default`; the reactor, for [the close](github-app.md#the-close) and [a moved base](flow.md#when-the-base-moves); the reader, releases, take-over, revert, acceptance tasks, report, web app |
| `pull_request.closed` | `github` | `<repo>#<pr>/closed/<commit>` | as `pull_request.opened` | the source: closed without a merge | flow `default`; the reader |
| `checks.completed` | `github` | `<repo>#<pr>/checks/<commit>/<success or failure>` | `pull`, `head`, `conclusion`, `failed_checks` (`name`, `url`) | the source: every check suite of the head with check runs and every run of GitHub Actions, also one that has no jobs yet, has completed, or with [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) the required checks have passed | flow `default`; the source, for [flaky checks](github-app.md#flaky-checks), proposals |
| `check.flaky` | `github` | `<repo>#0/check.flaky/<commit>/<check>` | `repo`, `check`, `url`, `commit`, `pull`, `item`, `failed_at` | the source: a check that failed on a commit has passed on the same one ([flaky checks](github-app.md#flaky-checks)) | the reactor, proposals, report |
| `base.red` | `github` | `<repo>#0/base.red/<commit>`; `/<position of the base event before>` follows, unless it is the first | `repo`, `branch`, `commit`, `failed_checks`, `last_green`, `green_unknown`, `merges` | the source: the head of [the base](github-app.md#the-base) has a failed check and the base was not red | the source, the reactor, proposals, report |
| `base.green` | `github` | as `base.red`, with `base.green` | `repo`, `branch`, `commit` | the source: the head of a red base is green again | the source, the reactor, proposals, report |
| `base.repair` | `dispatcher` | `<key of the base.red event>/base.repair/<position of the result or of the tracker.write of the faults, or the time of the command>` | `repo`, `number`, `phase`, `via`, `by` | the dispatcher: the answer of a `red-base` task or a repair session, the first fault of a repair session for the base, or `partition redbase`, named the [repair of a red base](queue.md#the-repair-of-a-red-base) | the claim and the state |
| `red_repair.released` | `dispatcher` | `<key of the base.red event>/red_repair.released` | `repo`, `phase`, `issue`, `checks`, `body_sha256`, `proposed` | the dispatcher: it wrote the issue of the [repair of a red base](flow.md#the-dispatcher-releases-the-repair), with `proposed` one that nothing releases | the reactor and the report |
| `red_repair.withdrawn` | `dispatcher` | `<key of the base.red event>/red_repair.withdrawn` | as `red_repair.released` | the reactor: the base was green again before the item started, or the issue was closed before its release | the reactor and the report |
| `red_repair.stopped` | `dispatcher` | `<repo>#0/red_repair.stopped/<position of the last revert>` | `repo`, `issues` | the reactor: two repairs were taken back within 30 days, so it switched [`--red-base-repairs`](configuration.md#repositories-and-labels) off | the reactor |
| `release.conflicting` | `github` | `<repo>#<pr>/release.conflicting/<head>/<head of the default branch>` | `repo`, `pull`, `branch`, `head`, `base_branch`, `base` | the reader: [a release pull request](github-app.md#conflicts-of-release-pull-requests) conflicts, once per pair of heads | the reader, the reactor |
| `release.clean` | `github` | `<repo>#<pr>/release.clean/<position of the conflict>` | as `release.conflicting` | the reader: it no longer conflicts, once after a conflict | the reader, the reactor |
| `defect.reported` | `github` | `<repo>#<bug>/defect.reported/<cause, 0 for none>`; after a withdrawal of the pair `/<position of the withdrawal>` follows | `repo`, `issue`, `item`, `created_at` | the reader: a bug issue counts ([bug issues](github-app.md#bug-issues)) | the reader, proposals, report |
| `defect.withdrawn` | `github` | `<repo>#<bug>/defect.withdrawn/<cause>/<position of the report>` | as `defect.reported` | the reader: a reported pair counts no more | the reader, proposals, report |

## Releases of issues

Source `dispatcher`, of the repository: they make no item and wake no flow ([a mark of the app](github-app.md#a-mark-of-the-app)). `<repo>` is in lower case here. A later release of the same text, after the one before has an outcome, has `/<position of that outcome>` after its key.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `issue.released` | `dispatcher` | `<repo>#<n>/issue.released/<body sha256>` | `repo`, `issue`, `kind`, `body_sha256`, `by`, `by_kind` (`user` or `github`, what `by` names; absent for a release of the dispatcher and in a record from before), `reason`, `no_accept`, and for [the accepted label](github-app.md#the-accepted-label) `label_event`, also of a release on a collecting issue, and `text_sha256` of title and text | the dispatcher, for the repair of a red base with the `kind` `red_repair`, or when a person released a text, as in a [refine run](flow.md#releasing-the-issues-of-a-run), [in the web app](read.md#hand-an-issue-over) or by the accepted label | the source, which counts a mark of the app by it; the reactor |
| `issue.release_marked` | `dispatcher` | `release_done/<key of the release>` | as `issue.released` | the reactor: mark and accept label are written, or with `no_accept` the mark alone | the reactor |
| `issue.release_ended` | `dispatcher` | `release_done/<key of the release>` | as `issue.released`, with `ended` | the reactor: they are never written | the reactor |

### Whom an item belongs to

`released_by` of `item.accepted` is who released the text and `released_by_kind` what that name is: `user`, a user of partition, or `github`, a GitHub login, which is never taken for the name of a user. Both are absent when nobody is named. `user` is the user the item [belongs to](items.md#whom-an-item-belongs-to) from this acceptance. Without it the item belongs to the user of the repository, and `user_reason` says why:

- `no_linked_user`: the person has no user of partition;
- `user_off`: their user is switched off;
- `no_grant`: their user has no grant for the repository;
- `repository_rule`: the repository gives every item to its user;
- `released_by_partition`: partition released the issue itself;
- `unknown_releaser`: nobody is named, or the release was recorded before its `by_kind` was.

The dispatcher reads the state and the grant of `user` again when it stores the item, and takes the user of the repository when they no longer hold. An event from before has none of the fields.

## Replays

The events of a [replay run](replay.md). None has an item. A stop by a person and the [clean-up](replay.md#clean-up) also cancel the jobs of its items, which writes `job.dropped` for each; the clean-up has no event of its own.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `replay.started` | `dispatcher` | `replay.started/<run>` | `run`, `set`, `repo`, `config_sha256`, `limit_usd`, `started_by`, `state` | `partition replay start` | the log |
| `replay.finished` | `dispatcher` | `replay.finished/<run>` | as `replay.started` | the reactor: every item of the run has ended | the log |
| `replay.stopped` | `dispatcher` | `replay.stopped/<run>` | as `replay.started`, with `reason` | `partition replay stop`, with the reason `stopped by <user>`; the claim, at the limit or an unknown cost; the claim or the reactor, when the sandbox mark is gone; the reactor, when an issue cannot be released | the log |

## Jobs and sessions

Written by the store, source `dispatcher`, when a [lease](../GLOSSARY.md#lease) changes ([store](store.md)).

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `job.leased` | `dispatcher` | `leased/<lease>` | `job`, `lease`, `fencing_token`, `user`, `worker`, `expires_at`, `tier`, `prompt_version`, `part_versions` | a [pull](protocol.md#pull) that leases a job | read side, web app |
| `job.result` | `dispatcher` | `result/<lease>` | `job`, `lease`, `outcome`, `result`, `summary`, `usage` | a [result](protocol.md#result) under a live lease; the `result` of a session that solved a conflict may name the [files that conflicted](protocol.md#files-that-conflicted) | flows `default`, `task`, `draft`, `report`; the reactor, proposals, observe tasks, `partition task show`, read side, report, web app |
| `job.result_refused` | `dispatcher` | `result_refused/<lease>/<fencing token>/<worker id>` | `job`, `lease`, `fencing_token`, `worker_id`, `outcome`, `result`, `summary`, `usage` | a result whose lease no longer holds | report, web app |
| `job.lease_lost` | `dispatcher` | `lease_lost/<lease>` | `job`, `lease`, `fencing_token`, `worker_id` | the expiry of a lease | flows `default`, `task`, `draft`, `report`; the reactor, proposals, observe tasks, report, web app |
| `job.dropped` | `dispatcher` | `dropped/<job>` | `job`, `lease` (when a worker had it) | the store, when a job is taken from the queue or its session is stopped | flows `default`, `draft` and `report` from v2, `task`; the reactor, web app |

## Events of a session

A worker delivers the events of a session in the [agent-events](../schema/agent-events/) format with the [events](protocol.md#events) exchange. Source `worker:<user>/<worker>`, key `<lease>/<id of the event>`, the payload is the whole event. The store takes any type a harness sends; these are the ones partition itself writes.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `run.started` | `worker:<user>/<worker>` | `<lease>/<id>` | `profiles`, `host`, `agent`, `subject`, `origin` | the worker, when a session starts | the worker itself, which adds its profile to that of a harness |
| `partition.job` | `worker:<user>/<worker>` | `<lease>/<id>` | `partition`: `job`, `lease`, `item` | the worker, after `run.started` | nothing, it is only shown |
| `partition.quota` | `worker:<user>/<worker>` | `<lease>/<id>` | `partition`: `core`, `graphql`, each `used`, `limit`, `reset` ([protocol](protocol.md#events)) | the worker, at the start, every five minutes and at the end of a session | report ([quota](worker.md#quota-of-the-login)) |
| `step.started` | `worker:<user>/<worker>` | `<lease>/<id>` | `step`: `name`, `n` | the worker, for every tool the harness uses; the demo | web app |
| `progress` | `worker:<user>/<worker>` | `<lease>/<id>` | `done`, `total`, `label` | the worker | nothing, it is only shown |
| `run.finished` | `worker:<user>/<worker>` | `<lease>/<id>` | `outcome`, `text` | the worker, when a session ends | nothing, it is only shown |

## Steps of items, tasks and releases

What a [flow](flow.md) records with its decision, source `dispatcher`.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `item.step_changed` | `dispatcher` | `flow/<item>/<position of the cause>/step_changed`; for a closed issue `closed/<item>/<position>` | `from`, `to`, `at`, and for tasks and releases `reason` | flows `default`, `draft`, `report`, `task`, `release`; the reactor on [a close](github-app.md#the-close) | the reactor, `partition task show`, read side, report, web app, proposals |
| `item.conflict_session` | `dispatcher` | `flow/<item>/<position of the cause>/conflict_session` | `pull`, `head`, `conflicts`, `budget` | flow `default` | the reactor, which leaves it out for an item that is taken over |
| `item.fault_recorded` | `dispatcher` | `fault/<item>/<position of the tracker.write>/<number of the fault>` | `write`, `fault`, `result` (`created`, `commented` or `left`, over the limit of issues or of a [replay run](replay.md)), `issue`, `title` | the reactor, for every [fault of a repair session](flow.md#repair-sessions) it wrote or left | the reactor |
| `item.repair_session` | `dispatcher` | `flow/<item>/<position of the cause>/repair_session` | `cause`, `reason`, `pull`, `head`, `repairs`, `budget` | flow `default` | the reactor, which leaves it out for an item that is taken over; proposals |
| `release.merged` | `dispatcher` | `flow/<item>/<position of the cause>/merged` | `commit` | flow `release` | the reactor, for the merges since the last release |
| `task.sync_left` | `dispatcher` | `flow/<item>/<position of the cause>/sync_left` | `pull`, `why` | flow `task` of a sync task | the reactor ([conflicts](github-app.md#conflicts-of-release-pull-requests)) |

## What a person or the dispatcher asks of an item

Source `dispatcher`.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `item.solve_requested` | `dispatcher` | `resume/<item>/<processed position>`, shared with `item.resumed` | `by`, `owner`, `via`, `note`, `reason`, `code`, `findings` | `POST /v1/solve` | flow `default` |
| `item.solve_ended` | `dispatcher` | `flow/<item>/<position of the cause>/solve_ended` | `by`, `outcome`, `step` | flow `default` | the web app |
| `item.resumed` | `dispatcher` | `resume/<item>/<processed position>`, so once per handover | `by`, `owner`, `via` | [`partition item resume`](items.md#give-a-handed-over-item-back) and `POST /v1/give-back` | flow `default`; take-over |
| `item.taken_over` | `dispatcher` | `take/<item>/<processed position>` | `by`, `owner`, `via` | [`partition item take`](items.md#take-an-item-over) and `POST /v1/take-over` | flow `default`; the reactor, take-over |
| `item.reverted` | `dispatcher` | `reverted/<item>/<revert pull request>` | `pull`, `commit`, `revert_pull`, `reason`, `by` | [`partition item revert`](github-app.md#taking-a-merge-back) | the reactor, releases, revert, acceptance tasks, report, web app |
| `item.claimed` | `dispatcher` | `claim/<item>/<position>/<index>` | `request`, `name`, `until`, `by` | the reactor, when a flow claims a name | flow `default`; the reactor |
| `item.claim_refused` | `dispatcher` | `claim/<item>/<position>/<index>` | as `item.claimed`, `by` the item that holds it | the reactor | flow `default` |
| `item.claim_released` | `dispatcher` | `claim/<item>/<position>/<index>` | as `item.claimed` | the reactor, when a flow releases a name | the reactor |
| `item.report_published` | `dispatcher` | `published/<id of the write>` | `report`, `withheld` | the reactor, after the tracker took the report of an investigation | flow `report`; proposals |
| `item.restart_waiting` | `dispatcher` | `restart/<item>/<position of the acceptance>` | empty object | the reactor: a closed item that is accepted again waits for the end of what still runs | the reactor |

**No longer written.** Until 2026-12-27 an admin could allow one issue every [protected path](flow.md#protected-paths). The log keeps what was written then, and the read side and the web app still show it:

- `item.paths_allowed` and `item.paths_disallowed` of the source `dispatcher`, with `by`, `via`, `body_sha256` (of the accepted text it held for) and `at`. Flow `default` still decides on the first, so an old log gives the same steps.
- `allowed_paths` and `allowed_by` in an `item.merge_done` of a merge by that permission.

## Merges and writes

Source `dispatcher`, written by the reaction loop ([flow](flow.md#the-reaction-loop)).

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `item.merge_requested` | `dispatcher` | `merge/<item>/<position>`; after a pause `released/<key of the held one>` | `request`, the action of the flow (`kind`, `pull`, `head`, `method`, `gates`, `sync`) | the reactor | the reactor, take-over |
| `item.merge_held` | `dispatcher` | as `item.merge_requested` | as `item.merge_requested` | the reactor, for a merge during a pause | the reactor, take-over |
| `item.merge_waits` | `dispatcher` | `waits/<key of the request>/<item it waits for>` | `request`, `pull`, `head`, `behind` | the reactor, when [another item goes first](flow.md#merges-after-a-conflict); the request stays open | nothing, it is only shown |
| `item.base_moved` | `dispatcher` | `base_moved/<item>/<merged pull>` | `merged` (the newest of the merged pull requests), `base_ref` | the reactor, when [the base of an item in the merge step moved](flow.md#when-the-base-moves) | flow `default`; the reactor |
| `item.merge_done` | `dispatcher` | `merged/<key of the request>` | `request`, `pull`, `head`, `commit`, `reason`, `base_checks`, `failed_checks` and `base_failed_checks` (the names of the failed checks of the head and of the base, only with the reason `checks_failed`), `base_ref`, `error` | the reactor, after [the merge](github-app.md#the-merge) | flows `default`, `task`; the reactor, take-over, releases, revert, acceptance tasks, report, web app |
| `item.merge_refused` | `dispatcher` | `refused/<key of the request>` | `request`, `pull`, `head`, `commit`, `reason`, `base_checks`, `failed_checks` and `base_failed_checks` (the names of the failed checks of the head and of the base, only with the reason `checks_failed`), `not_started_checks` (`name` and `message` of the failed checks of the head [whose job GitHub did not start](github-app.md#jobs-github-did-not-start), only with that reason), `train_run` (the run of CI in which the [merge train](flow.md#merge-train) failed: its `url`, and `failed_jobs`, the names of [its failed jobs](github-app.md#merge-train), at most 20 and absent when they cannot be read; only with that reason, absent without a train and when the run is not known), `base_ref`, `error` | the reactor: GitHub or a gate refuses the merge | flows `default`, `task`; the reactor, take-over, report |
| `item.merge_failed` | `dispatcher` | `failed/<key of the request>` | `request`, `pull`, `head`, `commit`, `reason`, `base_checks`, `failed_checks` and `base_failed_checks` (the names of the failed checks of the head and of the base, only with the reason `checks_failed`), `base_ref`, `error` | the reactor: the merge could not be tried | flows `default`, `task`; the reactor, take-over |
| `item.pull_read_requested` | `dispatcher` | `read/<item>/<position>` | `request`, `pull`, `head` | the reactor, when a flow asks for the state of a pull request | the reactor |
| `item.pull_read` | `dispatcher` | `answer/<key of the request>` | `request`, `pull`, `head`, `conflict`, `error` | the reactor | flow `default`; the reactor, report |
| `tracker.write` | `dispatcher` | the id of the write: `write/<item>/<position>/<index of the action>`; of a close `write/<item>/<position of the first event of the merge>/close`; of removing the mark of a closed issue `write/closed/<item>/<position>`; of deleting the branch of a merged pull request `write/<item>/delete_branch/<pull>`; of running the [whole gate](gate.md#the-two-steps) on the pull request of an item that was handed over `write/<item>/<position>/full_gate`; of removing the label of an item that waits only for blockers `write/blocked/<item>/<position>`, and of adding it again `write/unblocked/<item>/<position>` | `id`, `action` (`kind` and what the write needs, such as `reason`, or `faults` of `file_faults`; of a handover also `code`, the kind of the reason, [one of a closed list](handover.md#reasons-by-code), absent in events from before there were codes) | the reactor, when a flow or a close asks for a write on the tracker, or when an item starts or ends waiting only for blockers | the reactor, notifications, proposals, observe tasks, take-over, revert, read side, report |
| `tracker.write_done` | `dispatcher` | `done/<id>` | `id`, `kind`, `dropped`; of a branch that was kept `branch` and `kept`, the reason | the reactor; `partition item revert` drops a close | the reactor, revert |
| `tracker.write_failed` | `dispatcher` | `failed/<id>/<position of the last handled event>`, 0 for a close tried again without one | `id`, `kind`, `error` | the reactor | the reactor |
| `timer.set` | `dispatcher` | `timer/<item>/<name>/<time>` | `name`, `at`, `fired_key` | the reactor, when a flow sets a timer | the reactor |
| `timer.fired` | `dispatcher` | `fired/<item>/<name>/<time>`, the `fired_key` of `timer.set` | `name`, `at` | the reactor, once the time has passed | flows `default`, `task`, `release` |

## Merge trains

Source `dispatcher`, of no item; written while a [merge train](flow.md#merge-train) runs. The outcomes of the items stay those of a merge.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `train.created` | `dispatcher` | `<repo>#0/<base>/<train>/train.created` | `repo`, `base`, `train`, `pulls`, `commit`; when the build starts a departure also `waited`, the seconds each of the `pulls` waited for it | the reactor, after a build | report |
| `train.passed` | `dispatcher` | `<repo>#0/<base>/<train>/train.passed` | as `train.created`, with `flaky` and the `checks` that failed first when the checks passed only when repeated | the reactor | report |
| `train.failed` | `dispatcher` | `<repo>#0/<base>/<train>/train.failed` | `repo`, `base`, `train`, `pulls` and `checks` of checks that failed twice, with `known_from`, the earlier train, when they were not run because the same tree had failed twice there; `commit` and `mismatch` when the base does not have the tested tree | the reactor | report |
| `train.merged` | `dispatcher` | `<repo>#0/<base>/<train>/train.merged` | `repo`, `base`, `train`, `commit`, `pulls` (absent in events from before the report read them) | the reactor, when all of a build is merged and the base has the tested tree | report |

## Releases

Source `dispatcher` ([releases](flow.md#releases)). A request is written before the call to GitHub, its outcome after it.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `release.requested` | `dispatcher` | `release/<repo>/<number>` | none; of a start by a milestone `cause` (`milestone`) and `milestone` (`number`, `title`) | `partition release start`, or the reactor for a [done milestone](flow.md#the-start-by-a-done-milestone) | flow `release`; report; the reactor |
| `release.stop_requested` | `dispatcher` | `release-stop/<item>/<processed position>` | none | `partition release stop` | flow `release`; the reactor |
| `release.continue_requested` | `dispatcher` | `release-continue/<item>/<position>` | none | `partition release continue` | flow `release` |
| `release.approve_requested` | `dispatcher` | `release-approve/<item>/<position>` | `user`, `commit` | `partition release approve` | flow `release`; the reactor |
| `release.read_requested` | `dispatcher` | `base/<item>/<position>` | `request` | the reactor, when flow `release` asks for it | the reactor |
| `release.base_read` | `dispatcher` | `baseanswer/<key of the request>` | `request`, `commits`, `lacks`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.start_requested` | `dispatcher` | `start/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.run_started` | `dispatcher` | `startanswer/<key of the request>` | `request`, `run`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.run_requested` | `dispatcher` | `run/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.run_read` | `dispatcher` | `runanswer/<key of the request>` | `request`, `status`, `conclusion`, `updated`, `candidate`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.check_requested` | `dispatcher` | `check/<item>/<position>` | `request`, `name`, `commit` | the reactor, when flow `release` v2 asks for it | the reactor |
| `release.test_requested` | `dispatcher` | `test/<item>/<position>` | `request`, `name`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.test_started` | `dispatcher` | `testanswer/<key of the request>` | `request`, `attempt`, `task`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.check_started` | `dispatcher` | `checkanswer/check/<item>/<position>` | `request`, `task` | the reactor, when the task of the check is started | the reactor |
| `release.test_ended` | `dispatcher` | `testended/<task>` | `attempt`, `task`, `step`, `reason`, `given`, `report` | the reactor, when the task of the test has ended | flow `release` |
| `release.faults_write_requested` | `dispatcher` | `faults-write/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.faults_written` | `dispatcher` | `faultswriteanswer/<key of the request>` | `request`, `faults`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.fault_recorded` | `dispatcher` | `fault/<item>/<candidate>/<number of the fault>` | `candidate`, `fault`, `result`, `issue`, `title`, `item`, `criterion`, `merges` | the reactor, for every fault it wrote ([faults](github-app.md#faults-of-releases-and-repairs)) | the reactor |
| `release.faults_read_requested` | `dispatcher` | `faults-read/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.faults_read` | `dispatcher` | `faultsreadanswer/<key of the request>` | `request`, `issues`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.open_requested` | `dispatcher` | `release-open/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.opened` | `dispatcher` | `openanswer/<key of the request>` | `request`, `branch`, `pull`, `url`, `left`, `refused`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.pull_requested` | `dispatcher` | `release-pull/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.pull_read` | `dispatcher` | `pullanswer/<key of the request>` | `request`, `pull`, `head`, `merged`, `closed`, `checks`, `changed`, `contained`, `workflows`, `refused`, `error`, `merge_commit`, `merged_at` | the reactor, with the outcome | flow `release`; the reactor |
| `release.merge_requested` | `dispatcher` | `release-merge/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.merge_answered` | `dispatcher` | `mergeanswer/<key of the request>` | `request`, `pull`, `head`, `merged`, `closed`, `checks`, `changed`, `contained`, `workflows`, `refused`, `error`, `merge_commit`, `merged_at` | the reactor, with the outcome | flow `release`; the reactor |
| `release.release_run_requested` | `dispatcher` | `release-run/<item>/<position>` | `request`, `name`, `run`, `pull`, `commit` | the reactor, when flow `release` asks for it | the reactor |
| `release.release_run_read` | `dispatcher` | `releaserunanswer/<key of the request>` | `request`, `run`, `status`, `conclusion`, `job`, `version`, `url`, `error` | the reactor, with the outcome | flow `release`; the reactor |
| `release.sync_stopped` | `dispatcher` | `sync-stopped/<repo>#<pr>/<position of the last release.clean, 0 without one>` past the budget, `sync-left/<repo>#task-<n>` or `sync-lost/<repo>#task-<n>` | `repo`, `pull`, `reason`, `budget`, `task`, `proposed`, `why` | the reactor: a conflicting release pull request needs a person | the reactor, notifications |
| `release.sync_commented` | `dispatcher` | `commented/<key of release.sync_stopped>` | none | the reactor, after the comment on the pull request | the reactor |
| `release.sync_comment_dropped` | `dispatcher` | `commented/<key of release.sync_stopped>` | `repo`, `pull`, `code` (`closed`, `forbidden` or `not_found`), `text`, what the comment would have said | the reactor, in place of `release.sync_commented`, when the comment [is not written and never will be](github-app.md#the-comment-on-a-release-pull-request) | the reactor, the [state](read.md#release-pull-requests-nobody-was-told-about) |
| `release.sync_checked` | `dispatcher` | `sync-checked/<task>` | none | the reactor, once it has judged an ended sync task | the reactor |
| `onboard.checked` | `dispatcher` | `onboard-checked/<task>` | `pull`, `gate`, `problems` | the reactor, once it has read the pull request of a done onboard task | the reactor, `partition task show` |

## Deployments

Source `dispatcher`, on the release ([deployment](releases.md#deployment)). Each payload has `deployment`, `repo`, `release`, `version` and, where known, `worker` and `reason`. No flow subscribes to them.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `deployment.requested` | `dispatcher` | `deployment/<id>/requested` | as above | the store, when a release ends as `released` | web app |
| `deployment.started` | `dispatcher` | `deployment/<id>/started/<time>` | as above | the store, when a worker takes it | web app |
| `deployment.succeeded` | `dispatcher` | `deployment/<id>/ended/<start>` | as above | the store, with the worker's result | web app |
| `deployment.failed` | `dispatcher` | `deployment/<id>/requested`, `ended/<start>` or `lost/<time>` | also `output`, the end of the output | the store | notifications, web app |
| `deployment.superseded` | `dispatcher` | `deployment/<id>/superseded` | as above | the store, when a newer release waits | web app |
| `deployment.retry_requested` | `dispatcher` | `deployment/<id>/retry/<time>` | as above | `partition release redeploy` | web app |

## Tasks

Source `dispatcher` ([tasks](flow.md#tasks)). Tasks are items of the kind task.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `task.requested` | `dispatcher` | `task/<repo>/<kind>/<cause>` | `kind`, `cause`, `input`, `needs`, `ref`, `given`, `base`, `limit`, `allow_cost`, `answers` | the store, when a task starts ([`partition task start`](commands.md) or the dispatcher) | flow `task`; the reactor, observe, learn and acceptance tasks, report |
| `task.dropped` | `dispatcher` | `task-drop/<task>` | none | the reactor, for the test of a stopped release and for a red-base task once the base is green | flow `task`; the reactor |
| `task.dismissed` | `dispatcher` | `task-dismiss/<task>`, so once per task | `by`, `via` | [`partition task dismiss`](commands.md) and `POST /v1/dismiss-task` | the state of the [read side](read.md#tasks) |

## The idle instance

Source `dispatcher`, events of no item.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `instance.idle_started` | `dispatcher` | `instance.idle_started/<start of the quiet time>` | `since`, `session` (the last lease before it, 0 without one), `repo` and `number` of the item that holds up the most, `holds_most` (the repository whose items hold up the most released issues) | the dispatcher, when the [instance is idle](watching.md#idle-instance) | the state, the notifier, report |
| `instance.idle_ended` | `dispatcher` | `instance.idle_ended/<start of the quiet time>` | `since` | the dispatcher, when it is idle no longer | the state, report |

## What the reactions of a repository record

Source `dispatcher`, events of no item unless the key names one.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `pattern.noticed` | `dispatcher` | `pattern/<repo>/<fingerprint>/<last event of the evidence>` | `repo`, `pattern`, `subject`, `at`, `figures`, `items`, `files`, `events` | the reactor, for a [pattern](flow.md#patterns) | the reactor |
| `pattern.commented` | `dispatcher` | `pattern-commented/<repo>#<issue>/<through>` | `repo`, `issue`, `through`, `at` | the reactor, after it added figures to a proposal of a pattern | the reactor |
| `issue.waiting` | `dispatcher` | `waiting/<repo>#<n>/<position of the one before, 0 without one>` | `repo`, `number`, `blockers` (`repo`, `number`, `state`; none when it waits no more) | the reactor, when what a released issue waits for changes | observe tasks |
| `proposal.written` | `dispatcher` | `proposal/<repo>/<entry>` | `repo`, `issue`, `entry`, `fingerprints`, `phase`, `cause`, of a pattern `through`, `at`, and for a [figure that is compared](flow.md#the-figure-after-the-change) `measure` (`figure`, `direction`, `files`, `evidence`) | the reactor, after it made an issue of a [proposal](github-app.md#proposals) | proposals, observe and learn tasks |
| `proposal.skipped` | `dispatcher` | `proposal/<repo>/<entry>` | `repo`, `issue`, `entry`, `reason` | the reactor, when it makes none | proposals, learn tasks |
| `proposal.measured` | `dispatcher` | `proposal-measured/<repo>#<issue>` | `repo`, `issue`, `figure`, `files`, `direction`, `before`, `after` (each `since`, `until`, `merged_items`, `value`), `result` | the reactor, after it wrote the [figure](flow.md#the-figure-after-the-change) on a completed proposal | the reactor |
| `proposal.state` | `dispatcher` | `proposal-state/<repo>#<issue>/<time>/<open>` | `repo`, `issue`, `open`, `declined`, and of one closed as completed `completed`, `closed_at` | the reactor, when the issue of a proposal opens or closes | proposals, observe and learn tasks |
| `report.accepted` | `dispatcher` | `report/<task>/<position>` | the kept entries of the report of an observe task | the reactor | proposals, `partition task show` |
| `report.entry_refused` | `dispatcher` | `report-refused/<task>/<position>/<entry>` | `entry`, `reason`, `report` | the reactor | `partition task show` |
| `rules.accepted` | `dispatcher` | `rules/<task>/<position>` | the kept rules of a learn task | the reactor | proposals, `partition task show` |
| `rules.proposal_refused` | `dispatcher` | `rule-refused/<task>/<position>/<entry>` | `entry`, `cause`, `reason` | the reactor | `partition task show` |
| `plan.started` | `dispatcher` | `plan-started/<key of plan.requested>` | `request`, `plan`, `task` | the reactor | the reactor |
| `plan.closed` | `dispatcher` | `plan-closed/<key of plan.requested>` | `request`, `outcome` | the reactor | the reactor |
| `breakdown.started` | `dispatcher` | `breakdown-started/<key of breakdown.requested>` | `request`, `breakdown`, `task` | the reactor | the reactor |
| `breakdown.closed` | `dispatcher` | `breakdown-closed/<key of breakdown.requested>` | `request`, `outcome` (`label_removed`, `label_kept`, `failed`, `dropped`, `superseded`, `task_running` or `not_asked`) | the reactor | the reactor |
| `accepted.judged` | `dispatcher` | `accepted-judged/<key of accepted.labeled>` | `request`, `repo`, `issue`, `label`, `label_event`, `by`, `outcome` (`accepted`, `stands_already`, `releases_run` on the collecting issue of an open run, `refused` or `left`), `reason` of the last two (`not_a_person`, `no_write_access`, `text_changed`, `unknown_setting`, `set_before`, `run_over` and `collecting_issue` on a collecting issue whose run is over or not known, `pull_request` or `closed`; `taken_off`, `set_again` or `gone`), `skip` (labels that keep the issue from starting) | the reactor, after the release or instead of it, and before the release of a run | the reactor |
| `accepted.closed` | `dispatcher` | `accepted-closed/<key of accepted.labeled>` | `request` | the reactor, after the comment is written and the label is off | the reactor |
| `refine.requested` | `dispatcher` | `refine-requested/<repo>/<run>` | `repo`, `run`, `issues` (`number`, `text_sha256`), `by` (`time` or `label`) and `day` for a run that [started by itself](flow.md#runs-that-start-by-themselves), `named` | `partition refine start`, the reactor | the reactor, which starts a task per issue |
| `refine.skipped` | `dispatcher` | `refine-skipped/<repo>/time/<day>` or `refine-skipped/<repo>/label/<id of the labeled event>` | `repo`, `run` (0), `by`, `day` or `through`, `reason` | the reactor, when a run that was due does not start | the reactor; `partition refine show` |
| `refine.ended` | `dispatcher` | `refine-ended/<repo>/<run>/<issue>` | `repo`, `run`, `issue`, `task`, `step`, `reason`, `verdict` | the reactor | the reactor; `partition refine show` |
| `refine.ready` | `dispatcher` | `refine-ready/<repo>/<run>` | `repo`, `run` | the reactor | `partition refine show` |
| `refine.discarded` | `dispatcher` | `refine-discarded/<repo>/<run>` | `repo`, `run` | `partition refine discard` | the reactor |
| `refine.closed` | `dispatcher` | `refine-closed/<repo>/<run>` | `repo`, `run`, `outcome` (`nothing_left`, `discarded`, `released` or `written`: versions were written and nothing was released), `reasons` (per issue, with `nothing_left` of a run in which no task gave a result) | the reactor | the reactor; `partition refine start` |
| `refine.answered` | `dispatcher` | `refine-answered/<repo>/<run>/<round>` | `repo`, `run`, `round`, `task`, `failed`, `comments` (ids of the answers), `questions` (`number`, `state`, `text`), `new_questions`, `versions` (as `refine.version`, with `text`) | the reactor, when a [session on answers](flow.md#answers-in-the-collecting-issue) has ended | the reactor, which writes the collecting issue |
| `refine.answer_given` | `dispatcher` | `refine-answer-given/<repo>/<run>/<random>` | `repo`, `run`, `by` (the user), `at`, `answers` (`question`, `issue`, and `option` with its text `chosen`, or `text`) | `POST /v1/refine-answers` | the reactor, which gives them to a [session on answers](flow.md#answers-in-the-collecting-issue); `GET /v1/refine-questions` |
| `refine.answer_noted` | `dispatcher` | `refine-answer-noted/<repo>/<run>/<position of refine.answer_given>` | `repo`, `run` | the reactor, after the collecting issue was told which questions were answered | the reactor |
| `refine.version` | `dispatcher` | `refine-version/<repo>/<run>/<issue>/<version>` | `repo`, `run`, `issue`, `version`, `sha256` (of title, body and blockers), `comments`, `direct` (it was still to be [written without a person](flow.md#writing-clear-versions) when it was recorded) | the reactor | the reactor, which writes the [collecting issue](github-app.md#the-collecting-issue) |
| `refine.listed` | `dispatcher` | `refine-listed/<repo>/<run>` | `repo`, `run`, `collecting`, `listed` (the issues it lists; without it all issues of the run) | the reactor, after it wrote or found the collecting issue | the reactor |
| `refine.shown` | `dispatcher` | `refine-shown/<repo>/<run>`, later ones with `/<time>` | `repo`, `run`, `collecting`, `questions` (open), `body_sha256`, `first`, `discarded`, `rounds`, `at` (when the body was written; decides which version a comment releases) | the reactor, after it wrote the body | the reactor; the notifier; `partition refine show` |
| `refine.release_asked` | `dispatcher` | `refine-release_asked/<repo>/<run>/<source>`, the id of the comment or `label-<id of the label event>` | `repo`, `run`, `comment` (0 for a label), `label_event` and `label` (of [the accepted label](github-app.md#the-accepted-label)), `by`, `issues` (`number`, `version`, `text`), `refused` (`number`, `reason`) | the reactor, for a comment or a setting of the label that [releases](flow.md#releasing-the-issues-of-a-run) | the reactor |
| `refine.released` | `dispatcher` | `refine-released/<repo>/<run>/<source>/<issue>` | `repo`, `run`, `comment`, `label_event`, `label`, `issue`, `reason` (why it was not released after all), `skip` (skip labels it keeps), `parts` (issues of the other parts of a split), `left` (issues of parts of an earlier version, which stay open) | the reactor, after the writes of an issue | the reactor, which writes the collecting issue |
| `refine.release_answered` | `dispatcher` | `refine-release_answered/<repo>/<run>/<source>` | `repo`, `run`, `comment`, `label_event`, `label` | the reactor, after it named what was not released | the reactor |
| `refine.split_planned` | `dispatcher` | `refine-split_planned/<repo>/<run>/<source, or 0 without a release>/<issue>` | `repo`, `run`, `comment`, `label_event`, `label`, `issue`, `kind` (`pbi` or `bug`), `hold` (labels the parts get), `parent`, `parent_kind`, `blockers`, `blocking` | the reactor, before the first write of a [split](flow.md#releasing-the-issues-of-a-run) | the reactor |
| `refine.part_created` | `dispatcher` | `refine-part_created/<repo>/<run>/<issue>/<part>/<hash of the text>` | `repo`, `run`, `issue`, `part` (from 1), `number`, `text_sha256` (of the title and body it was given) | the reactor, after it created or found the issue of a part, or wrote a newer version into it | the reactor |
| `refine.write_planned` | `dispatcher` | `refine-write_planned/<repo>/<run>/<issue>/<version>` | `repo`, `run`, `issue`, `version`, `split`, `before` and `after` (each `title` and `body`; with a split `after` is part 1) | the reactor, before the first write of a [version without an open question](flow.md#writing-clear-versions) | the reactor; `partition refine show` |
| `refine.text_written` | `dispatcher` | `refine-text_written/<repo>/<run>/<issue>/<version>` | `repo`, `run`, `issue`, `version` | the reactor, after the title and text (with a split those of part 1) are in the issue and before the writes that follow | the reactor, which finishes the write or says why it cannot |
| `refine.written` | `dispatcher` | `refine-written/<repo>/<run>/<issue>/<version>` | `repo`, `run`, `issue`, `version`, `reason` (why it was not written, or not finished), `started` (with a reason: the title and text were written), `parts` (issues of the other parts of a split, also of one that was not finished) | the reactor, after the last of these writes, or when it writes nothing | the reactor, which writes the collecting issue; `partition refine show` |
| `breakdown.issues_due` | `dispatcher` | `breakdown-due/<repo>#task-<n>` | `repo`, `feature` | the reactor, when a breakdown ended `done` and [its sub-issues](flow.md#the-sub-issues-of-a-breakdown) are to be written | the reactor, `partition task show` |
| `breakdown.issues_written` | `dispatcher` | `breakdown-ended/<repo>#task-<n>` | `repo`, `feature`, `issues` (those that stand for the proposed ones), `notes` (links not made) | the reactor, after it wrote and linked them | the reactor, `partition task show` |
| `breakdown.issues_skipped` | `dispatcher` | `breakdown-ended/<repo>#task-<n>` | `repo`, `feature`, `reason`, `issues` (those the task had written before) | the reactor, when the Feature is closed or gone | the reactor, `partition task show` |
| `milestones.judged` | `dispatcher` | `milestones/<repo>/<position of the one before>` | `repo`, `milestones` (`number`, `title`, `holding`, `error`, `unclosed`) | the reactor, when what holds the [milestones](flow.md#the-start-by-a-done-milestone) or why a done one is still open changed | the reactor, `partition release status` |
| `milestone.closed` | `dispatcher` | `milestone-closed/<repo>/<milestone>/<release>` | `repo`, `milestone` (`number`, `title`), `release` | the reactor, after it [closed a released milestone](flow.md#the-close-of-a-released-milestone) | the reactor, which closes it once per release |
| `rhythm.noted` | `dispatcher` | `rhythm/<kind>/<repo>/<position of the note before>` | `note` (`set`, `held`, `skipped` or `reviewed`), `kind`, `repo`, `at`, and by note `rhythm`, `due`, `code`, `reason`, `task`, `commit` | the reactor, for a [rhythm](flow.md#reviews-on-a-rhythm), of a [review](flow.md#reviews-on-a-rhythm) or of [`observe` and `learn`](flow.md#observe-and-learn-on-a-rhythm) | the reactor, read side |
| `check.flaky_reported` | `dispatcher` | `reported/<key of check.flaky>` | `repo`, `check`, `commit`, `issue` | the reactor, after it named the check in an issue | the reactor |
| `dependency.alerts_read` | `dispatcher` | `<repo>#0/<time>` | `repo`, `at` | the reactor, before it reads the [dependency alerts](github-app.md#dependency-alerts) | the reactor |
| `dependency.alerts_reported` | `dispatcher` | `dependency-alerts/<repo>#<issue>` | `repo`, `issue`, `alerts` | the reactor | the reactor |

## Why jobs wait

Source `dispatcher`, events of no item: they wake no flow.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `job.waiting` | `dispatcher` | `job_waiting/<job>/<position of the record of the job before, 0 for the first>` | `job`, `repo`, `number`, `kind`, `reason` (a code of [why a job waits](read.md#why-a-job-waits)), `at` (when the queue was judged) | the dispatcher, at most once a minute, when it [first judges a waiting job and when its reason changes](store.md#why-jobs-wait) | report |

## The instance, its users and workers

Source `dispatcher`, events of no item. An event names a user as they were called when it was written; a [rename](store.md#renames-of-a-user) changes no past event.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `backup.started` | `dispatcher` | `backup/<random>/started`; for the backup of the day `backup/daily/<unix time it is for>/<random>/started` | none | [`partition db backup`](updating.md#back-up-the-database), the dispatcher [once a day](configuration.md#the-backup-of-the-day) with `at` of the setting `backup` and the dispatcher in an [exchange](updating.md#exchange-the-running-dispatcher) with missing migrations, before [`backup.command`](configuration.md#backup) runs | nothing, it is only shown |
| `backup.finished` | `dispatcher` | that of the start, ending in `finished` | `result` (`done` or `failed`), `why` (`timed_out` or `interrupted`), `duration_ms` | as `backup.started`, at every end of the command | the store, for the last good backup of the [state](read.md#backups); the dispatcher, to decide whether the backup of the day is still to run |
| `backup_command.configured` | `dispatcher` | `backup-configured/<position>` | `command` (whether there is one, never the command) | the dispatcher at its start, when that changed | [`partition settings backup`](configuration.md#backup) |
| `dispatcher.started` | `dispatcher` | `dispatcher_started/<random>` | `version`, `release_repos` | every start of a dispatcher, and a change of the repositories with a release section | the dispatcher itself, proposals, `partition release start` |
| `user.grant_revoked` | `dispatcher` | `rights/<user>/<position of the event of a right before>` | `user`, `repo`, `by` | [`partition user revoke`](running.md#take-a-right-away) | the store, to say that a grant was revoked already |
| `user.disabled` | `dispatcher` | as `user.grant_revoked` | `user`, `by` | [`partition user disable`](running.md#take-a-right-away) | the store, for the key of the next one |
| `user.enabled` | `dispatcher` | as `user.grant_revoked` | `user`, `by` | [`partition user enable`](running.md#take-a-right-away) | the store, for the key of the next one |
| `user.github_linked` | `dispatcher` | `github_login/<login>/<position of the event of a GitHub login before>` | `user`, `login`, `by` | [`partition user link-github`](running.md#github-logins-of-a-user) | the store, for the key of the next one |
| `user.github_unlinked` | `dispatcher` | as `user.github_linked` | as `user.github_linked` | [`partition user unlink-github`](running.md#github-logins-of-a-user) | the store, for the key of the next one |
| `user.renamed` | `dispatcher` | `user_renamed/<user id>/<position of the rename before>` | `user_id`, `old`, `new`, `by` (by the name after the rename) | [`partition user rename`](running.md#rename-a-user) | the store, to find the user whom an event before it names |
| `update.requested` | `dispatcher` | `update.requested/<update id>` | `version`, `by`, `via` | [`partition update --workers`](updating.md#update-every-machine-with-one-command) and [`POST /v1/update-workers`](read.md#start-the-update-of-the-workers), unless that update goes on already | nothing, it is only shown; it wakes the reactor |
| `update.asked` | `dispatcher` | `update.asked/<update id>/<worker id>/<time>` | `version`, `user`, `worker` | the reactor, when a worker gets its turn | nothing, it is only shown |
| `update.stopped` | `dispatcher` | `update.stopped/<update id>` | `version`, `user`, `worker`, `reason` | the reactor, when a worker does not take the version or does not report it in time | nothing, it is only shown |
| `update.started` | `dispatcher` | `update.started/<number>` | `update`, `version`, `from`, `by`, `via` | [`POST /v1/update-partition`](read.md#start-the-update-of-partition) of the web listener, or the dispatcher with [`update.auto`](updating.md#update-partition-by-itself), then with `by` `partition` and `via` `dispatcher` | the state, which shows the last one, and `update.auto`, which starts no version a second time |
| `update.ended` | `dispatcher` | `update.ended/<update>` | `update`, `version`, `from`, `result` (`done` or `failed`), `reason`; `by` and `via` for one the dispatcher started | the process of that update, or the dispatcher when that one ended without a word | the state, which shows the last one |
| `worker.kept_removal_requested` | `dispatcher` | `kept/<request>/requested` | `user`, `worker`, `worker_id`, `job`, `lease`, `by` | [`POST /v1/kept-remove`](read.md#remove-kept-worktrees) of the web listener | nothing, it is only shown |
| `worker.kept_removed` | `dispatcher` | `kept/<request>/answered`, of one the worker removed by itself `kept/<worker id>/<job>/<lease>/<type>` | as `worker.kept_removal_requested`, without `by` for one the worker removed by itself; `reason` of what stayed | `POST /v1/kept-removed` of a worker | nothing, it is only shown |
| `worker.kept_refused` | `dispatcher` | as `worker.kept_removed` | as `worker.kept_removed`, with `reason` | as `worker.kept_removed` | nothing, it is only shown |
| `worker.version` | `dispatcher` | `worker_version/<worker id>/<count>` | `user`, `worker`, `worker_id`, `version` | the store, when a worker registers with another version | nothing, it is only shown |
| `worker.added` | `dispatcher` | `worker/<worker id>/<position>` | `user`, `worker`, `worker_id`, `by`, `via` | [`POST /v1/workers`](read.md#add-and-remove-workers) of the web listener | the store, for the key of the next one |
| `worker.token_replaced` | `dispatcher` | as `worker.added` | as `worker.added` | as `worker.added`, for a new token | the store, for the key of the next one |
| `worker.removed` | `dispatcher` | as `worker.added` | as `worker.added` | as `worker.added`, for a removal | the store, for the key of the next one |
| `worker.slots_limited` | `dispatcher` | `slots/<worker id>/<position>` | `user`, `worker`, `worker_id`, `limit`, `until`, `by`, `via` | [`partition slots`](queue.md#limit-the-slots-of-a-worker) and `POST /v1/slots` | the store, read side |
| `worker.slots_unlimited` | `dispatcher` | `slots/<worker id>/<position>` | as `worker.slots_limited` | a person who removes a limit: [`partition slots`](queue.md#limit-the-slots-of-a-worker) or `POST /v1/slots`; a person who removes a worker with a limit: `POST /v1/workers` | the store, read side |
| `dispatch.paused` | `dispatcher` | `pause/<repo>/<position of the pause event before>` | `repo`, `kind` (`new_items`; absent for everything), `reason`, `by`, `via` | [`partition pause`](queue.md) and `POST /v1/pause` | the store, the reactor, read side |
| `dispatch.unpaused` | `dispatcher` | `pause/<repo>/<position of the pause event before>` | `repo`, `by`, `via` | `partition unpause` and `POST /v1/unpause` | the store, the reactor, read side |
| `priority.changed` | `dispatcher` | `priority/<repo>/<number>/<position>` | `repo`, `number`, `old`, `new`, `by`, `via`, `reason` | [`partition priority`](queue.md#priority-of-an-issue), `POST /v1/priority`, and the end of a priority at a merge or close | the store, read side |
| `setting.changed` | `dispatcher` | `setting/<position>` | `repo`, `user`, `worker`, `name`, `old`, `new`, `removed`, `built_in`, `by` | a change of a [setting](store.md#settings), a [target](configuration.md#targets) among them | the store, workers' settings, read side |

## Measurements and the demo

These wake no flow.

| Type | Source | Key | Payload | Written by | Read by |
| :-- | :-- | :-- | :-- | :-- | :-- |
| `github.calls` | `dispatcher` | `github_calls/<time>` | `since`, `calls` (`route`, `token`, `calls`, `not_modified`) | the dispatcher: the calls to GitHub it counted | report |
| `demo.loaded` | `demo` | `loaded` | empty object | [the demo](running.md), once its data is in | the demo |
| `demo.blocked` | `demo` | `blocked/<repo>#<n>` | the issue that waits for blockers | the demo | the demo |
| `demo.intake` | `demo` | `intake/<repo>#<n>` | an issue of the [intake](read.md#intake), with its reason | the demo | the demo |
| `demo.open_issue` | `demo` | `open/<repo>#<n>` | an open issue with its text, to hand over | the demo | the demo |
