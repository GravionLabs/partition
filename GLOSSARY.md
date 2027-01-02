# Glossary

The words of partition. Use them in documents, issues, pull requests and prompts. Each term has one sentence, the names the command line, the protocol, the labels and the web app use for it, and the words to avoid. A new term belongs here.

## Release, ready mark and version

"Release" has meant three things. Each has a word of its own:

| What is meant | Word |
| :-- | :-- |
| A person accepts the text of an issue | [ready mark](#ready-mark): a person *marks an issue as ready*; a [release record](#release-record) when the dispatcher writes the mark for them |
| The software of a repository is published | [release](#release) |
| partition itself is published and installed | [version](#version) of partition |

Some commands and documents still say "release" for the first and the third; the names of commands, endpoints, labels and the web app stay as they are. The flow action `release` is a fourth use: it ends a [claim](#claim).

## Terms

### Accept label

The accept label is the label an issue needs, together with its ready mark, to be accepted.

Names: command line `--accept-label` and `settings labels`; protocol `accept_label`; labels `ready` unless another one is set; web app "Accept label".

_Avoid_: ready label, approval label

### Accepted label

The accepted label is the label a person with write access sets on an issue to accept its title and text as they are then, or on a collecting issue to release all versions shown there, and which partition takes off again; it is not the accept label, which an accepted issue keeps.

Names: command line `settings repo set --accept-by-label` and `--accepted-label`; protocol `accept_by_label`, `accepted_label` and the events `accepted.labeled`, `accepted.judged` and `accepted.closed`; labels `partition:accepted` unless another one is set; web app "Accepted label".

_Avoid_: approval label, go label

### Changeover

The changeover is the time in which the old names `agent:<action>` of the labels of a repository count as the new names `partition:<action>`, until a person ends it.

Names: command line `labels rename`, `settings repo set --old-labels-ended`; protocol `old_labels_ended`; labels `partition:auto`, `partition:plan`, `partition:proposal`; web app none, the names in force are shown in the settings.

_Avoid_: migration, transition

### Attestation

An attestation is the signature of a release of partition: a signed statement of which workflow of which repository built a file, from which branch ([how it is checked](docs/updating.md#the-signature-of-a-release)).

Names: command line `partition update --allow-unsigned`; protocol none; labels none; web app none.

_Avoid_: checksum for it, notarization

### Candidate

A candidate is the commit of a release, and what is built from it, that is tried before a person approves the release.

Names: command line `release status` and `release approve`; protocol `candidate`; labels none; web app "Candidate workflow" in the settings.

_Avoid_: release candidate for any other build, snapshot

### Done milestone

A done milestone is an open milestone that holds at least one Feature and no issue that is open or has an open pull request, also not below its Features ([the rule](docs/flow.md#the-start-by-a-done-milestone)).

Names: command line `settings repo set --release-start milestone`; protocol `milestone` of a release; labels none; web app none. In the log `milestones.judged`, and `milestone.closed` for the close partition makes [after a release brought its work out](docs/flow.md#the-close-of-a-released-milestone).

_Avoid_: finished milestone, closed milestone (which is one that a person, or partition after its release, closed, and starts nothing)

### Claim

A claim is a name that only one item of a repository holds at a time, until a given time.

Names: command line none; protocol none, the events are `item.claimed`, `item.claim_refused` and `item.claim_released`; labels none; web app none.

_Avoid_: lock, lease, taking a job (which is a lease)

### Activity

The activity is the merges of a period with their time, and its spans ([read.md](docs/read.md#activity-of-a-period)).

Names: command line none; protocol `GET /v1/activity`, `merges` and `spans`; labels none; web app none, the [time grid](#time-grid) and the page **Activity by repository** show it.

_Avoid_: history

### Span

A span is a time of trouble with a start and an end: a red base, a handover, a release that waits for a person or an idle time.

Names: command line none; protocol `spans` with the kinds `base_red`, `handover`, `release_waiting` and `idle`; labels none; web app none.

_Avoid_: incident, outage

### Time grid

The time grid is the picture of yesterday and today at the top of the control room, which shows the [activity](#activity) in columns of 15 minutes ([web-app-control-room.md](docs/web-app-control-room.md#the-time-grid)), the same columns that the page [Activity by repository](docs/web-app-control-room.md#activity-by-repository) shows per repository.

Names: command line none; protocol none; labels none; web app **Time grid**.

_Avoid_: timeline (which is the events of an item), heat map

### Fencing token

A fencing token is the random number of a lease, by which the dispatcher refuses a worker whose lease no longer holds.

Names: command line none; protocol `fencing_token`; labels none; web app none.

_Avoid_: lease token, token alone (tokens of workers and persons are something else)

### Flow

A flow is the code that decides what follows an event of an item.

Names: command line `flows` in `partition.yaml`; protocol `flow`, and `/v1/flows`; labels `flow:<name>` where a route names one; web app none.

_Avoid_: workflow (a file of GitHub Actions), pipeline, process

### Main way

The main way is the one chain of ways of a [flow](#flow) from its start to an end, or to `handover` where the flow has no other end, that its graph draws stronger, while the normal way is every way that is no disturbance and so also holds the branches beside the main way.

Names: command line none; protocol `main` of a transition; labels none; web app none, it is the straight and stronger line of the graph.

_Avoid_: normal way (for this one chain), happy path

### Gate

A gate is a named condition that a merge must meet.

Names: command line none; protocol `gates` of `item.merge_requested`; labels none; web app none. "The gate" of a repository also means its check script, such as `scripts/verify.sh`: say "check script" where both could be meant.

_Avoid_: check (a run on the code host), rule

### Gate turn

The gate turn is what lets one run of the check script, `scripts/verify.sh`, go on at a time on a machine, a lock on a file that a second run waits for, and not the turn of a [heavy test](#heavy-test).

Names: command line `PARTITION_GATE_TURN_FILE`; protocol none; labels none; web app none.

_Avoid_: gate lock, queue

### Try to solve

To try to solve is to have a session work on the cause of a handover.

Names: command line none; protocol `/v1/solve` and the events `item.solve_requested` and `item.solve_ended`; labels none, `agent:handover` is removed; web app the button "Try to solve".

_Avoid_: retry, auto fix

### Give back

To give back is to let partition go on with an item that was handed over.

Names: command line `item resume`; protocol `/v1/give-back` and the event `item.resumed`; labels none, `agent:handover` is removed; web app the button "Give back to partition", and "Given back to partition" in the timeline.

_Avoid_: resume (only as the name of the command), retry, unpause

### Grant

A grant is the right of a user's workers to take that user's jobs of one repository, which a switched-off user keeps and cannot use.

Names: command line `user grant` and `user revoke`; protocol the reason `not_granted`; labels none; web app "The repository is not granted to its user."

_Avoid_: permission, access

### GitHub login

A GitHub login, as a term of partition, is the name of a person on GitHub that an admin linked to a user; it says who the person is there and signs nobody in.

Names: command line `user link-github` and `user unlink-github`; protocol the events `user.github_linked` and `user.github_unlinked`; labels none; web app none.

_Avoid_: linked account (that of the identity provider), GitHub account

### Linked account

A linked account is an account of the identity provider, named by its `sub`, that signs in to the web app as a user of partition.

Names: command line `user link` and `user unlink`; protocol the code `account_not_linked`; labels none; web app "Your account is not linked".

_Avoid_: login (that is the signing in, or a [GitHub login](#github-login)), identity

### Handover

A handover is the passing of an item to a person, who has to decide or act.

Names: command line "Handed over" in `partition status`; protocol the step `handover`; labels `agent:handover`; web app "Handover" under "Needs you" and "Handed over" (`needs_person` of a release means that a release waits for a person).

_Avoid_: escalation, parked, blocked (an item that waits for a blocker)

### Fenced session

A fenced session is one that cannot do on its machine what only the owner may: release, merge, or reach the store and the keys of the dispatcher.

Names: command line `worker --check`, `--strict` and `--dispatcher-dir`; protocol `preconditions`; labels none; web app none. What says which preconditions for it hold is [in the worker's page](docs/worker.md#preconditions-of-fenced-sessions).

_Avoid_: sandboxed session

### Helper worker

A helper worker is the second process of a worker during its exchange for the installed binary: the new version, which pulls jobs while the old process ends its sessions.

Names: command line "helper" in the log of `partition worker`; protocol none, it registers with the token of its worker; labels none; web app none.

_Avoid_: child worker, second worker

### Idle instance

The instance is idle when nothing runs although a worker has a free slot, because all that is released waits for a person or for a blocker ([watching.md](docs/watching.md#idle-instance)).

Names: command line "Idle since" in `partition status`; protocol `idle` of the state, the events `instance.idle_started` and `instance.idle_ended`, the reason `idle`; labels none; web app "Idle".

_Avoid_: stalled, stuck

### Handover code

A handover code is the word from a closed list that names the kind of the reason of a handover.

Names: command line none; protocol `code` of the action `handover` in a flow decision and in the event `tracker.write`; labels none; web app none.

_Avoid_: error code, reason code, category

### Delivery log

The delivery log is the list GitHub keeps of the webhooks of a GitHub App, with their payloads, which the dispatcher reads in place of being posted them.

Names: command line `github.ingress: deliveries` in `partition.yaml`; protocol none; labels none; web app none.

_Avoid_: webhook log, ingress

### Harness

A harness is the program that runs the agent of a session, such as Claude Code, and a worker runs only a harness of a kind registered in it.

Names: command line `harnesses` in `worker.yaml`; protocol `harness` and `harnesses`; labels none; web app none.

_Avoid_: agent, model, tool

### Health

The health of the dispatcher says of each of its parts, the store, the reaction loop, the [routines](#routine) and the reader of GitHub, whether it is `ok` or `failing`.

Names: command line `health`; protocol `GET /healthz` with the parts `store`, `reactor`, `routines` and `reader`; labels none; web app none.

_Avoid_: liveness, status (that is `partition status`, the state of the items)

### Heavy test

A heavy test is a test of `deploy` that loads a machine with containers and a browser for minutes (the demo, the image, the pictures), so on one machine only one runs at a time: it takes the turn of the heavy tests, a lock on a file apart from the [gate turn](#gate-turn).

Names: command line `PARTITION_TURN_FILE`; protocol none; labels none; web app none.

_Avoid_: slow test, integration test, end-to-end test

### Intake

The intake is what waits before it can be an item: the open proposals and the issues with the accept label that are not accepted.

Names: command line none; protocol `/v1/intake`, with the codes `proposal`, `skip_label`, `no_mark`, `mark_outdated`, `blocked`, `requires` and `kind_refused`; labels none; web app "Intake".

_Avoid_: backlog, inbox

### Item

An item is an issue as partition delivers it, with its state in the dispatcher.

Names: command line `partition item`; protocol `item` and `items`; labels none; web app "item".

_Avoid_: ticket, card, task (a session without an issue)

### Releaser

The releaser of an item is the person who released the text of its issue, by a ready mark, in the web app or in a refine run, and to whose user the item belongs unless the repository keeps every item for its own user.

Names: command line `settings repo set --item-user`; protocol `released_by`, `item_user`; labels none; web app "Items belong to who released their issue".

_Avoid_: owner (the user of the item, who may be the user of the repository), author

### Items in work limit

The items in work limit is how many items of a repository, without those that only wait for their merge, may be in work before partition starts no new one; 0 starts none.

Names: command line `settings repo set --open-items-limit`; protocol `open_items_limit`, also the reason a job waits, and `open_items_bound`; labels none; web app "Items in work".

_Avoid_: slot limit (which is that of a worker), pause of new items (which starts none for a while, whatever the limit)

### Job

A job is one session that the dispatcher queues for a worker.

Names: command line "waiting" and "running" in `partition status`; protocol `job` and `job_id`; labels none; web app none, it shows waiting and running sessions.

_Avoid_: task, run, work item

### Lean session

A lean session is a session that a worker with the setting `lean_sessions` starts with a smaller start context: without some tools, the skills and connectors of claude.ai and the bundled skills ([docs/worker.md](docs/worker.md#lean-sessions)).

Names: command line `lean_sessions` in `partition settings`; protocol `lean_sessions` in `settings` and in `usage`; labels none; web app "Lean sessions".

_Avoid_: light session, minimal session

### Start tokens

The start tokens are the input, cache read and cache write tokens of the first answer of a session, added up: how large its start context is ([docs/protocol.md](docs/protocol.md#result)).

Names: command line the column "Start tokens" of `partition report --by`; protocol `usage.start_tokens`; labels none; web app none.

_Avoid_: start context size, initial tokens

### Kept worktree

A kept worktree is the worktree of a stopped session that stays on the machine of its worker because the session left commits no remote has.

Names: command line `partition worker kept` and "kept worktrees" in `partition status`; protocol `kept_worktrees`, `kept_bytes` and `kept`; labels none; web app "kept worktree". A **safe** one is of an item that is merged or ended with its issue closed.

_Avoid_: leftover, orphaned worktree

### Kind of work

A kind of work is what an issue asks for, such as a delivery or a report, and decides which flow and policy it takes.

Names: command line none; protocol none; labels `flow:research` and `flow:review` where a route names them, and `flow:bug`; web app none.

_Avoid_: issue type, category

### Lease

A lease is the right of one worker to run a job, for a limited time that its heartbeats extend.

Names: command line "running" in `partition status`; protocol `lease_id`, `lease_expires_at` and `lease_lost`; labels none; web app none.

_Avoid_: lock, claim, reservation

### Merge train

A merge train is the approved pull requests of one base that are tested together, on top of its head, and merged in the order in which they got on only when that run is green.

Names: command line `partition status` (section Trains); configuration `merge: train`; protocol the events `train.*`, `trains` and `train` of the state; labels none; web app merge train. `internal/train` holds its rules, the dispatcher drives it ([merge train](docs/flow.md#merge-train)).

_Avoid_: merge queue, batch, stack

### Light check

The light check is what CI runs on a pull request of partition's own repository that goes by a [merge train](#merge-train), without a database, containers, the race detector and tests that are named as too slow, while the whole gate runs in the train.

Names: command line `scripts/verify.sh --changed --light`; protocol none; labels `partition:full-gate` asks for the whole gate instead; web app none. On GitHub it is the check `light`, the whole gate the check `verify` ([the two steps](docs/gate.md#the-two-steps)).

_Avoid_: quick check, small gate

### Palette

The palette is the search of the web app that Ctrl K opens and that jumps to an item, a page, a worker, the settings of a repository or a control of the current page, and writes nothing.

Names: command line none; protocol none; labels none; web app "Search" at the top of the navigation.

_Avoid_: command palette, quick search

### Part

A part is one of the stretches the time from accepted to merged of an item is split into: waiting for the first session, the sessions of a role, waiting for a worker of a role, handed over to a person, and without a job or session.

Names: command line the table of the parts of `partition report`; protocol none; labels none; web app none.

_Avoid_: phase, stage

### Replay run

A replay run is one delivery of a [replay set](#replay-set) under one configuration, with a name of its own and a cost limit.

Names: command line `replay start`, `replay show`, `replay stop`; protocol `replay.started`, `replay.finished`, `replay.stopped`; labels none; web app none. It is [in the page of replays](docs/replay.md#start-a-run).

_Avoid_: experiment, benchmark run

### Replay set

A replay set is a file that lists closed issues of one [sandbox](#sandbox), each with the commit it started from, to be delivered again.

Names: command line `replay check`, `replay start`; protocol none; labels none; web app none. The file is [in the page of replays](docs/replay.md#the-set).

_Avoid_: benchmark, test set

### Sandbox

A sandbox is a repository an admin marked so that its closed issues may be delivered again as a replay.

Names: command line `settings repo set --sandbox`; protocol `sandbox`; labels none; web app "Sandbox of replays" in the settings.

_Avoid_: test repository, playground

### Session app

The session app is the second GitHub App of an instance, whose short-lived tokens for one repository the jobs carry for their sessions.

Names: command line none, the keys `github.session_app_id` and `github.session_app_key_file` of `partition.yaml`; protocol `github_token` of a job and `/v1/token`; labels none; web app none.

_Avoid_: worker app, second app alone

### Worker account

The worker account is a user of the system made for a worker and its sessions, without `sudo` and in no group with rights beyond its own ([the guide](docs/worker-account.md)).

Names: command line none; protocol none, the [preconditions of fenced sessions](docs/worker.md#preconditions-of-fenced-sessions) say what holds of it; labels none; web app none.

_Avoid_: service user, sandbox user

### Wait reason

A wait reason is the code that says why no worker takes a waiting job, such as `no_free_slot`; the dispatcher records it when it changes, and time without a record is `unknown` ([read.md](docs/read.md#why-a-job-waits)).

Names: command line the table "Wait, by reason" of `partition report`; protocol `reason` of a waiting job, the event `job.waiting`, `wait_reasons`; labels none; web app "Most frequent reasons".

_Avoid_: blocker, hold reason

### Pass

A pass is one stay of an item in a step, from the time it came into it, or began in it, to the time it left; a step can have several sessions in one pass, or none.

Names: command line none; protocol none, counted from `item.step_changed`; labels none; web app "pass".

_Avoid_: visit, round (of a step)

### Picture

A picture is an image of what a change shows, committed to the branch `partition/pictures`, which is never merged, and linked in the pull request.

Names: command line none; protocol the reason `pictures_in_change` of a refused merge; labels none; web app none.

_Avoid_: screenshot (those of `scripts/screenshots.sh` are of the web app for the site), attachment

### Note of a review

A note of a review is a point the review saw that does not block; it is no finding, never changes the verdict and is no input of a fix session.

Names: command line none; protocol `notes` in the result shape `verdict` and in the answer of the findings; labels none; web app "Notes".

_Avoid_: remark, minor finding

### Place

A place is the turn of a waiting job among the jobs of its user that a free slot is all they wait for, in the order the claim would take them.

Names: command line none; protocol `place`; labels none; web app "Place" in **Next** of the control room.

_Avoid_: position (that of an event in the stream), rank, queue number

### Policy

A policy is the settings a flow decides by, such as its budget, tiers and prompts.

Names: command line `flows.<name>` in `partition.yaml`; protocol `policy` of a route in `/v1/flows`; labels none; web app none.

_Avoid_: profile, configuration (the whole file), flow

### Repair of a red base

The repair of a red base is the issue that the event log names as the fix of the red phase a base is in; its sessions come ahead of all other work but the test of a release candidate, and a repository may let the dispatcher write and release it ([queue.md](docs/queue.md#the-repair-of-a-red-base)).

Names: command line `redbase`, `--red-base-repairs`; protocol `repair_issue`, `repairs_red_base`, the events `base.repair`, `red_repair.released`; labels none; web app "Ahead, as it repairs a red base".

_Avoid_: hotfix, urgent issue

### Pattern

A pattern is a disturbance that comes back or stops the work, noticed by a fixed threshold in the event log, without a model: conflicts of an item or in a file, a red base after green checks, or an idle instance ([flow.md](docs/flow.md#patterns)).

Names: command line `settings repo set --observe-patterns`; protocol `observe_patterns`, the events `pattern.noticed` and `pattern.commented`; labels none; web app "Observe patterns of disturbances" in the settings.

_Avoid_: anomaly, incident

### Protected path

A protected path is a file or directory that the dispatcher merges a change of only when the accepted text of the issue names it, and some of them never, as listed in the binary for the repository of partition and in `partition.yaml` for any repository.

Names: configuration `repositories.<owner/repo>.protected_paths`; command line none; protocol the reason `protected_path` and `protected` of the action `merge`; labels none; web app "The pull request changes a protected path, so a person has to merge it."

_Avoid_: forbidden path, locked file

### Proposal

A proposal is an issue that partition wrote and that nobody has marked as ready.

Names: command line `settings repo set --proposals`, `--review-proposals-limit` and `--refine-proposals`; protocol the events `proposal.written` and `proposal.skipped`; labels `partition:proposal`; web app "Proposals from reports" in the settings.

_Avoid_: suggestion, draft

### Read side

The read side is the state and the event stream that a display reads.

Names: command line `token create-read` and `partition mcp`; protocol `/v1/state` and `/v1/events`, with a read token; labels none; web app none, it is a reader of it.

_Avoid_: API alone, dashboard

### Ready mark

A ready mark is the comment by which a person accepts the current text of an issue, written by that person or, with a [release record](#release-record), by partition's app for them.

Names: command line `issue ready`; protocol none; labels none, it goes with the accept label; web app "ready mark".

_Avoid_: release (of an issue), approval

### Red base

A red base is a base of a repository on whose head a check has failed, and the red phase is the time from then until it is green again.

Names: command line none; protocol `red_bases` and the events `base.red` and `base.green`; labels none; web app "Red base".

_Avoid_: broken build, red main

### Release check

A release check is the task that tries what a release published and reports for each point of the instructions of the repository whether it holds.

Names: command line `settings repo set --release-check`; protocol `release-check`, the result shape `release_points`; labels none; web app "Check after the release" in the settings.

_Avoid_: smoke test, test of the candidate (which is before the release)

### Release record

A release record is the event in which the dispatcher records that a person released the text of an issue, so that a ready mark of partition's app counts for it.

Names: command line none; protocol none; labels none; web app none. In the log `issue.released`.

_Avoid_: release alone

### Release

A release is the publishing of the software of a repository, from a chosen commit to the published result.

Names: command line `partition release`; protocol `releases`; labels none; web app "Releases".

_Avoid_: release for the ready mark or for a version of partition, deployment (which brings a published release into an [environment](#environment))

### Deployment

A deployment is the bringing of a published [release](#release) to where it runs: a worker runs the deploy command configured on it; partition starts no workflow into an [environment](#environment) for it.

Names: command line `release redeploy`; protocol `/v1/deploy`, `deploys` and the events `deployment.*`; labels none; web app "Deployment"; the folder `deploy/` of partition and the flow timer `deploy` are other things.

_Avoid_: release, installation, rollout

### Environment

An environment is a named place where a release of a repository runs.

Names: command line none; protocol none; labels none; web app none; partition knows no environment.

_Avoid_: stage, [target](#target) (a term of the report), server (a role of a machine), environment alone for [environment variables](docs/environment.md) or the [environment of a session](docs/worker.md#environment-of-a-session)

### Release success rate

The release success rate is the share of the releases that ended in a period as released, among those that ended as released, failed or stopped ([how to read it](docs/figures.md#release-success-rate)).

Names: command line `report`; protocol `release_figures.success_rate`; labels none; web app "Release success rate".

_Avoid_: deployment frequency, change failure rate

### Target

A target is what a person wants one of four figures of the [report](docs/report.md#targets) to be at most or, for the release success rate, at least; it is met or missed, and nothing acts on it.

Names: command line `settings targets`; protocol `targets`; labels none; web app "Targets".

_Avoid_: goal, threshold, objective (which is an issue type)

### Route

A route is the rule that chooses the policy of an item by its repository or a label.

Names: command line `routes` in `partition.yaml`; protocol `routes` of `/v1/flows`; labels the one a route names; web app none.

_Avoid_: mapping, rule alone

### Session

A session is one run of a coding agent on a worker, which does one job.

Names: command line "running" in `partition status`; protocol `session` and the events of a session; labels none; web app "session" (its sign-in also speaks of a session).

_Avoid_: run (of a workflow), agent, task

### Session mark

A session mark is the variable in the environment of a session that names the worker, its run, the job and the lease, by which the worker [ends what the session left](docs/worker.md#what-a-session-leaves-behind).

Names: command line none; protocol none; labels none; web app none. The environment has `PARTITION_SESSION_MARK`.

_Avoid_: tag, marker (that is the `.cleanup` file of a worktree)

### Share

A share is the number of slots of a worker that are kept for one repository.

Names: command line `shares` in the settings of a worker; protocol `shares` of the settings and `repos` of a pull; labels none; web app none.

_Avoid_: quota, limit

### Slot

A slot is room for one session at a time on a worker.

Names: command line `partition slots`; protocol `slots` and `free_slots`, and `/v1/slots`; labels none; web app "Slots".

_Avoid_: thread, capacity

### Station

A station is one stage of the line from an idea to software in operation, such as intake, build or merge.

Names: command line none; protocol none; labels none; web app none.

_Avoid_: stage, step (of a flow)

### Details

The details are what the cards of the dashboard say beyond name, value, change, small chart and link: what a figure counts, its reasons, kinds and parts, and for a time the change of the period against the days before; one switch shows them on all cards ([how](docs/web-app-dashboard.md#the-dashboard)).

Names: command line none; protocol none; labels none; web app "Details", the switch in the header of the dashboard.

_Avoid_: explanations, expert view

### Status

The status is the judgment of the dashboard on the instance now: disturbed, needs attention, runs well or unknown ([how it is judged](docs/web-app-dashboard.md#the-dashboard)).

Names: command line none; protocol none, the web app works it out; labels none; web app "Status".

_Avoid_: health (that of a worker), state (what the dispatcher sends)

### Step

A step is the place an item has in its flow.

Names: command line "step" in `partition item show`; protocol `step`; labels none; web app "step".

_Avoid_: status, state (all of what is stored of an item), station

### Take over

To take over is for a person to stop the delivery of an item in work and have it handed over to them.

Names: command line `item take`; protocol `/v1/take-over` and the event `item.taken_over`; labels `agent:handover` afterwards; web app "Hand over to poimen".

_Avoid_: cancel, assign, claim

### Dismiss

To dismiss is to say that a failed task asks nothing of a person anymore.

Names: command line `task dismiss`; protocol `/v1/dismiss-task`, the event `task.dismissed` and `dismissed_by`; labels none; web app the button "Dismiss".

_Avoid_: delete, close, acknowledge

### Overtaken

A failed task is overtaken once a newer task for the same work has started or is done.

Names: command line none; protocol `overtaken_by`; labels none; web app "Overtaken by task".

_Avoid_: superseded, replaced

### Task

A task is a session that delivers no issue.

Names: command line `partition task`; protocol `tasks`; labels none; web app none.

_Avoid_: item, job

### Project review

A project review is a task that reports where a repository stands as a project, what is missing, what comparable projects offer and where the structure of the code gets worse; a second session checks the report.

Names: command line `task start project-review`; protocol `project_review`; labels none; web app none.

_Avoid_: project audit, `flow:review` (which reviews an application for an issue)

### Breakdown

A breakdown is a task that proposes the issues of an open Feature, each with its text and blockers and checked by a second session, whose sessions write nothing to GitHub and whose issues the dispatcher writes as proposals where that is switched on.

Names: command line `task start breakdown`, `settings repo set --breakdown-issues` and `--breakdown-label`; protocol `breakdown`, `refused_breakdowns` and the events `breakdown.requested`, `breakdown.started`, `breakdown.closed` and `breakdown.issues_*`; the breakdown label `partition:breakdown`, which starts the task on an open Feature; labels `partition:proposal` and `pbi`; web app "Sub-issues from breakdowns" in the settings.

_Avoid_: split (of one issue by a refine run), planning (the `plan` task)

### Onboarding

Onboarding a repository is giving it what it lacks to be delivered, a gate script and an `AGENTS.md`, in one pull request of an `onboard` task, which says whether the gate passed or failed in its session and which a person merges.

Names: command line `task start onboard`; protocol `pull_request`; labels none; web app none.

_Avoid_: setup, bootstrap

### Routine

A routine is recurring work of the dispatcher that runs beside the reaction loop at an interval of its own and never changes the step of an item.

Names: command line `health` names the part `routines`; protocol `GET /healthz` with the part `routines`; labels none; web app none.

_Avoid_: background job (a [job](#job) runs on a worker), cron, [rhythm](#rhythm) for it

### Rhythm

A rhythm is how often, set per repository, the dispatcher starts a task of a kind by itself: every so many days or weeks at a time of day of a time zone, for `project-review` in weeks only, and also for `observe` and `learn`.

Names: command line `settings repo set --review-every`, `--observe-every` and `--learn-every`; protocol `rhythms` and `rhythm.noted`; labels none; web app **Project review** of the page of a repository.

_Avoid_: schedule (which is that of the slots of a worker), timer, cron

### Refinement

A refinement is what a `refine` task returns for one issue: a verdict, the title, body and blockers it should have, and the questions a person has to decide.

Names: command line `task start refine`; protocol `refinement`; labels none; web app Refined.

_Avoid_: plan (which is the comment of a planning task), review

### Collecting issue

A collecting issue is the one issue of a repository in which the dispatcher lists the issues of a refine run that wait for a person, with their results and questions, and in whose comments that person answers and releases until none of them waits.

Names: command line none; protocol `refine.listed`, `refine.shown`, `refine.commented`, `refine.answered`, `refine.release_asked`, `refine.released`, `refine.release_answered` and the reason `refinement`; labels `partition:refinement`; web app none.

_Avoid_: summary issue, refinement issue

### Answer

An answer is a comment in a collecting issue, of an author with write access, that holds more than release lines; a `refine-answers` task works it into the proposed texts.

Names: command line none; protocol `refine.commented`, `refine.answered` and the result shape `refine_answers`; labels none; web app none.

_Avoid_: reply, feedback

### Split

A split is the parts, 2 to 6, that a [refinement](#refinement) proposes in place of one issue; a [direct write](#direct-write) or a release writes the first into the issue and creates the others beside it.

Names: command line none; protocol `parts`, `refine.split_planned` and `refine.part_created`; labels none; web app none.

_Avoid_: breakdown (which is that of a Feature)

### Direct write

A direct write puts a [refinement](#refinement) of a [refine run](#refine-run) without an open question into its issue, with a split also into new issues, without a person and without accepting any of them.

Names: command line `settings repo set --refine-write` and `--refine-split`; protocol `refine.write_planned`, `refine.written` and the settings `refine_write` and `refine_split`; labels none; web app the switches "Write clear refinements without a person" and "Split issues without a person", and `written` in the collecting issue.

_Avoid_: release (which accepts the issue), automatic release

### Refine run

A refine run is the refinement of several issues of one repository together, with one `refine` task for each, started by a person, at a time of day or shortly after the refine label was set.

Names: command line `refine start`, `refine show` and `refine discard`; protocol `refine.requested` and the other `refine.` events; labels `partition:refine`; web app the switches "Refine runs" and "Refine runs shortly after the label" and the fields "Refine at", "Refine label", "Issues of a refine run" and "Labels a refine release takes off".

_Avoid_: batch, refinement (which is the result for one issue)

### Lead time

The lead time is the time from when partition accepted an issue to its merge ([how to read it](docs/figures.md#lead-time)).

Names: command line `report`, "time from accepted to merged"; protocol `lead_seconds`, `median_lead_seconds`; labels none; web app "Lead time".

_Avoid_: accepted to merged as a name in the web app, cycle time

### Wait time

The wait time is the part of the lead time from the acceptance to the start of the first session for the item ([how to read it](docs/figures.md#wait-time)).

Names: command line `report`, "waited for start"; protocol `waited_for_start_seconds`, `median_waited_for_start_seconds`; labels none; web app "Wait time".

_Avoid_: waited for start as a name in the web app, queue time

### Delivery time

The delivery time is the part of the lead time from the start of the first session to the merge ([how to read it](docs/figures.md#delivery-time)).

Names: command line `report`, "time from start to merged"; protocol `start_to_merged_seconds`, `median_start_to_merged_seconds`; labels none; web app "Delivery time".

_Avoid_: start to merged as a name in the web app, work time

### Later waits

The later waits are the time partition had an item without a session after its first one, such as for a later worker, the checks or the merge ([where they are shown](docs/web-app-items.md#the-page-of-an-item)).

Names: command line none; protocol none; labels none; web app "Later waits", on the page of an item.

_Avoid_: time waited, idle time

### First-pass rate

The first-pass rate is the share of the first reviews of an item that approved ([how to read it](docs/figures.md#first-pass-rate)).

Names: command line `report`, "Approved at the first round"; protocol `first_round_approval_share`; labels none; web app "First-pass rate".

_Avoid_: reviews passed at the first try, approval rate

### Review rounds

The review rounds of a period are the reviews that ended with a verdict, divided by the items in work in it ([how to read it](docs/figures.md#review-rounds)).

Names: command line `report`, "Review rounds per item"; protocol `review_rounds_per_item`; labels none; web app "Review rounds".

_Avoid_: iterations

### Escaped faults

The escaped faults are the bugs that name an item merged in a period as their cause, divided by the number of these items ([how to read it](docs/figures.md#escaped-faults)).

Names: command line `report`, "Faults per merged item"; protocol `faults_per_merged_item`; labels none; web app "Escaped faults".

_Avoid_: defect rate, change failure rate

### Cost per item

The cost per item is the known cost of the sessions of the items merged in a period, divided by their number ([how to read it](docs/figures.md#cost-per-item)).

Names: command line `report`, "Cost per merged item"; protocol `cost_usd_per_merged_item`; labels none; web app "Cost per item".

_Avoid_: price per item

### Use not visible

The use of a part of partition is not visible when no event shows it, so that nothing says whether it is used ([how to read it](docs/figures.md#complexity)).

Names: command line `partition report`, "Use not visible"; protocol `use_not_visible`; labels none; web app none.

_Avoid_: unused, dead

### Merged

The merged items of a period are those partition merged in it ([how to read it](docs/figures.md#merged)).

Names: command line `report`, "Merged by partition"; protocol `merged`; labels none; web app "Merged".

_Avoid_: delivered, done

### Merged by hand

The items merged by hand are those merged in a period that partition did not merge itself ([how to read it](docs/figures.md#merged-by-hand)).

Names: command line `report`, "Merged by hand"; protocol `merged_by_hand`; labels none; web app "Merged by hand".

_Avoid_: manual merges

### Handed over

The handed over figure is the number of handovers in a period, also several of one item ([how to read it](docs/figures.md#handed-over)).

Names: command line `report`, "Handed over in the period"; protocol `handovers`; labels none; web app "Handed over".

_Avoid_: escalations

### Known cost

The known cost is the sum of the cost the sessions of a period reported, a lower bound ([how to read it](docs/figures.md#known-cost)).

Names: command line `report`, "Cost"; protocol `cost`; labels none; web app "Known cost".

_Avoid_: total cost, spend

### Lead time, 85th percentile

The 85th percentile of the lead time is the time that 85 of 100 merged items did not exceed ([how to read it](docs/figures.md#lead-time-85th-percentile)).

Names: command line `settings targets`; protocol `lead_p85`, `p85_lead_seconds`; labels none; web app "Lead time, 85th percentile".

_Avoid_: slowest time, maximum

### Conflicts per merged item

The conflicts per merged item are the conflicts of the items merged in a period, divided by their number ([how to read it](docs/figures.md#conflicts-per-merged-item)).

Names: command line `report`, "Conflicts per merged item"; protocol `conflicts_per_merged_item`; labels none; web app "Conflicts per merged item".

_Avoid_: conflict rate

### Findings per item

The findings per item are the new review findings of the items merged in a period, divided by their number ([how to read it](docs/figures.md#findings-per-item)).

Names: command line `report`, "Review findings by kind"; protocol `new_findings_per_merged_item`; labels none; web app "Findings per item".

_Avoid_: defects per item

### Reverted merges

The reverted merges are the items whose merge a person took back in a period ([how to read it](docs/figures.md#reverted-merges)).

Names: command line `report`, "Taken back in the period"; protocol `reverted`; labels none; web app "Reverted merges".

_Avoid_: rollbacks

### Median wait for the first session

The median wait for the first session is the middle time the merged items waited from their acceptance to their first session, a [part](#part) of the [report](docs/report.md#report).

Names: command line `report`, "Waiting for the first session"; protocol `median_waited_for_first_session_seconds`; labels none; web app none: the dashboard shows the [wait time](#wait-time), with the most frequent reasons of this wait.

_Avoid_: queue time

### Handover by rule

A handover by rule is one that leaves a merge to a person by design, with the code `protected_path`, `workflow_files` or `person_merges` ([how to read it](docs/figures.md#handover-rate)).

Names: command line none; protocol `handover_codes`; labels none; web app "by rule".

_Avoid_: expected handover

### Handover rate

The handover rate is the share of the items in work in a period that were handed over ([how to read it](docs/figures.md#handover-rate)).

Names: command line `report`, "Handover rate"; protocol `handover_rate`; labels none; web app "Handover rate".

_Avoid_: escalation rate

### Conflicts

The conflicts of a period are the times a conflict with the base was found, before a review or at a merge ([how to read it](docs/figures.md#conflicts)).

Names: command line `report`, "Conflicts"; protocol `conflicts`; labels none; web app "Conflicts".

_Avoid_: merge errors

### Repair sessions

The repair sessions of a period are the sessions that repair a disturbance ([how to read it](docs/figures.md#repair-sessions)).

Names: command line `report`, "Repair sessions"; protocol `repair_sessions`; labels none; web app "Repair sessions".

_Avoid_: retries

### Stopped sessions

The stopped sessions of a period are those cancelled before their result ([how to read it](docs/figures.md#stopped-sessions)).

Names: command line `report`, "Stopped sessions"; protocol `stopped_sessions`; labels none; web app "Stopped sessions".

_Avoid_: aborted runs

### Lease losses

The lease losses of a period are the sessions whose worker was not heard from until the lease expired ([how to read it](docs/figures.md#lease-losses)).

Names: command line `report`, "Lease losses"; protocol `lease_losses`; labels none; web app "Lease losses".

_Avoid_: timeouts

### Time a base was red

The time a base was red is the longest time the base branch of one repository was seen red in a period ([how to read it](docs/figures.md#time-a-base-was-red)).

Names: command line `report`, "Red bases"; protocol `red_seconds`; labels none; web app "Time a base was red".

_Avoid_: downtime

### Flaky checks

The flaky checks of a period are those that failed and later passed on the same commit ([how to read it](docs/figures.md#flaky-checks)).

Names: command line `report`, "Flaky checks"; protocol `flaky_checks`; labels none; web app "Flaky checks".

_Avoid_: unstable tests

### Releases released

The releases released are those that ended in a period as released ([how to read it](docs/figures.md#releases-released)).

Names: command line `report`, "Releases released"; protocol `release_figures.released`; labels none; web app "Releases released".

_Avoid_: deployments

### Median time to release

The median time to release is the middle time from the request of a release to the release ([how to read it](docs/figures.md#median-time-to-release)).

Names: command line `report`, "Median time from request to release"; protocol `release_figures.median_lead_seconds`; labels none; web app "Median time to release".

_Avoid_: release duration

### Tier

A tier is the model strength a session runs with, `fast`, `standard` or `strong`; an issue names one with its line `Tier:`.

Names: command line `--tier` of `partition settings flow`; protocol `tier`; labels none; web app "tier".

_Avoid_: level, model (a harness names a model per tier)

### Effort

Effort is how much a session is to think, as the harness names it, such as `medium` or `high`; a worker may set it per tier.

Names: command line `tiers.<harness>.<tier>.effort` in the settings of a worker; protocol `usage.effort`; labels none; web app none.

_Avoid_: thinking budget, reasoning level

### Command time

Command time is how long the shell commands of a session ran, as its worker saw them, time shared by commands that overlap counted once.

Names: command line the table of command time of `partition report`; protocol `usage.command_ms`; labels none; web app none.

_Avoid_: tool time, waiting time

### Version

A version of partition is one published state of its binary, which is installed on a machine by a person, or by a worker that follows the [wanted version](#wanted-version).

Names: command line `partition version` and `partition update`; protocol `version` of a worker; labels none; web app none. A flow and the software of a repository have versions too: say whose version is meant.

_Avoid_: release of partition

### Wanted version

The wanted version is the version of partition the dispatcher asks a worker to go on as.

Names: command line `partition update --workers` and **Update the workers** of the web app set it, and `follow_version` of `worker.yaml` lets a worker follow it; protocol `wanted_version`, `follows_version`, `refused_version`; labels none; web app **Update the workers**.

_Avoid_: target version, desired version

### Worker

A worker is the process on a machine that runs jobs of its user as sessions.

Names: command line `partition worker`; protocol `worker`, and `/v1/register`; labels `needs:<tag>` asks for a worker with that tag; web app "Workers".

_Avoid_: runner, agent, executor

### Regional format

The regional format is how the web app writes dates, times, numbers and amounts for one browser, chosen by the person or taken from its language, while the words stay English.

Names: command line none; protocol none; labels none; web app "Regional format".

_Avoid_: locale, language setting
