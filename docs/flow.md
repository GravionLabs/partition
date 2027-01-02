# Flows and the reaction loop

A flow decides what follows an event of an item ([ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md)); the reaction loop of the dispatcher hands it the events and stores its decisions. Packages [`internal/flow`](../internal/flow/) and [`internal/dispatcher`](../internal/dispatcher/reactor.go). Terms: [flow](../GLOSSARY.md#flow), [step](../GLOSSARY.md#step), [policy](../GLOSSARY.md#policy), [route](../GLOSSARY.md#route), [gate](../GLOSSARY.md#gate), [claim](../GLOSSARY.md#claim), [task](../GLOSSARY.md#task). Which label of an issue leads to which flow, and everything else partition reads from an issue: [What partition reads from an issue](issues.md).

## The flow

```go
type Flow interface {
	Name() string
	Version() int
	Roles() []string
	Subscribes() []string
	Decide(Item, Event, Policy) Decision
}
```

- `Roles` lists the roles of its sessions; a policy may only set these.
- `Subscribes` lists the event types the flow reacts to. The other events of an item are skipped: its position advances, nothing else changes.
- `Decide` is pure. It calls neither GitHub nor the store, reads no clock and draws no random number; the time comes with the event.
- A `Decision` holds the next step (the same step for no change), the new state of the flow (absent leaves it), the jobs to enqueue, the actions and the events to append.
- A job is a session: role, prompt, ref, base, tier, harness, model, result schema, required tags, user, whether it counts against the budget, and a priority from 1, the first, to 4 (absent is 1).
- Actions: `merge` (pull request, head, gates, method), `read_pull` (pull request, head), `handover` (reason and code), `resume` (the end of a handover), `drop_job` (the session no worker has taken yet), `file_faults` (the faults of a [repair session](#repair-sessions)), `read_base`, `start_run` (name, commit), `read_run` (run, commit), `read_release_run` (commit), `start_test` (name, commit) and `drop_test` (task), `start_check` (name, commit), `write_faults`, `read_faults`, `open_release` (name, commit), `read_release` and `merge_release` (pull request, head) and `close_release` (name, reason) of a [release](#releases), `publish_report` (report) of the [report flow](#the-report-flow), `timer` (name, time), `claim` and `release` (name, end), see [Claims](#claims).
- A `handover` action says why in `reason`, a sentence, and names the kind of that reason in `code`, one of the closed list `HandoverCodes` ([`handover.go`](../internal/flow/handover.go)). `Check` refuses a handover without a reason or with a code that is missing or not in the list. [the guide](handover.md#reasons-by-code) has a section for each.
- Every item starts in step `new`.
- A flow also implements `Describer`, as every flow of `flow.Builtin()` does: `Describe() Description` gives its steps and the ways between them as data. Only `draft` decides with the same data, see below.

`Item`, `Event`, `Policy` and `Decision` are JSON, described by the schemas in [`schema/flow/`](../schema/flow/).

### Description

A `Description` has `Steps` and `Transitions`. `Describe` is pure: every call returns the same, in the same order. Each version of a flow has a method of its own.

As a trial, `draft` is one Go value, `draftFlow` in [`draft.go`](../internal/flow/draft.go): its steps, with role and prompt, and its transitions, each with the event and the name of the Go function that decide whether it is taken. `Describe` and `Decide` both read it ([`machine.go`](../internal/flow/machine.go)), and a test refuses a value with an unknown step, a step that cannot be reached or left, or a function that is not registered. No other flow is written so.

- A step has a `Name`, a `Kind` (`start`, `session`, `wait`, `merge`, `person` or `end`), the `Role` of its session (only of the kind `session`) and `OtherRoles` for a step whose session may have another role instead (`investigate` of `report`).
- A transition has `From`, `To`, a `Cause` in a few words, `Disturbance`, which is false for the normal way, and `Main`, set by hand for each flow on the ways of its [main way](../GLOSSARY.md#main-way): one chain from the start to an end, or to `handover` where the flow has no other end, with no disturbance in it. A step an item stays in is no transition.
- `From` may be `*` (`AnyStep`): every step but the one it leads to and those that end an item, as for the handover of the default flow. A transition of its own between the same steps comes first.
- The move from `handover` to `closed` is in the description, though the dispatcher makes it and no flow does.

The diagrams and tables between `<!-- flow-diagram: … -->` marks in this file are made from the descriptions ([`diagram.go`](../internal/flow/diagram.go)). Do not edit them: `go test ./internal/flow -run TestFlowDocDiagrams -update` writes them, and without `-update` the test fails when one differs. A flow that is added to `flow.Builtin()` needs a diagram, or a reason in [`diagram_test.go`](../internal/flow/diagram_test.go).

The contract tests hold each description to the fixtures: every `item.step_changed` of a sequence, and every one a sample event of `contract.json` leads to, is a described transition. The transitions no sequence shows are listed by name in [`describe_test.go`](../internal/flow/describe_test.go), so a change of a description or of the fixtures shows.

<!-- flow-diagram: legend -->
In the diagrams and tables of the flows a word in brackets tells the kind of a step: `(session)` has a session, `(person)` waits for a person, `(end)` ends the item or task. A step without such a word is the start, a wait for something no person has to do, or a merge. A diagram shows the normal way of the latest version; the table below it shows the disturbances. `every step` stands for every step but the one the row leads to and those that end.
<!-- /flow-diagram: legend -->

## Registry and versions

A registry maps a name and a version to a flow; `flow.Builtin()` holds `default` v20 and v21, `draft` v1 and v2, [`report`](#the-report-flow) v1 and v2, the [task flows](#tasks) `red-base` v1, `acceptance` v1, `plan` v1, `breakdown` v1, `observe` v1, `candidate` v1, `learn` v1, [`project-review`](#reviewing-a-project) v1, [`refine`](#refining-an-issue) v1, [`refine-answers`](#answers-in-the-collecting-issue) v1, [`onboard`](#onboarding-a-repository) v1 and `sync` v1 and v2, and [`release`](#releases) v1 and v2, and `release-check` v1, the task flow of the [check after a release](#the-check-after-a-release). A new item starts on the latest version of the flow its route names, or on the one its policy names with `version`. So a new version can be [tried on one repository](configuration.md#try-a-version-of-a-flow) by its route, and taken back the same way. The store keeps flow name and version per item, and the loop always calls that version: an item finishes on the version it started with. An item on a version later than the latest is not advanced; the loop logs it.

At most two versions of a flow are registered: the latest, which is written as one flow, and the one before it while items may still be open on it, written as its differences from the latest. `default` v20 decides like v21, except that it [waits for no cause that ends by itself](#a-cause-that-ends-by-itself) and asks no session for one. An item whose version is gone:

- **In `new`, `merged` or `closed`**: a late event of GitHub changes nothing, and [`partition item show`](items.md#see-the-findings-of-an-item), the web app, the report and the log show the version it had. An acceptance starts it as a new item on the version of its route; its pull request, commits, findings and sessions are not taken over.
- **In any other step**, also `handover`: it is not worked on. Its events stay unread for the release before, no job of it is given out, nothing is merged, and it takes no place in the [limit of open items](queue.md#limit-the-items-in-work). At its start the dispatcher logs each such item of a repository in its settings, with [what to do](updating.md#items-on-a-version-that-goes); `partition item resume` and `take` refuse it with the same text. When its issue is closed and no session of it runs, it moves to `closed`.

Only an acceptance that starts an item anew changes its stored version. A `version` of a policy that is not registered is refused at the start, with its name.

## Gates

Gates are named functions over facts (head, conclusion of its checks, approved commit); a flow refers to them by name. The merge judges them by its own read of the pull request right before it merges, not by the events the flow has seen.

| Gate | Holds when |
| :-- | :-- |
| `checks-green` | every check of the head has finished and passed (`SUCCESS`, `NEUTRAL` or `SKIPPED`); a head without any check has not; in partition's own repository one of `light` and `verify` has to be among them ([the two steps](gate.md#the-two-steps)) |
| `approved-commit` | the latest verdict of the flow's own review session approves the commit that is the head now |

Only a `job.result` of the source `dispatcher`, the result of a session the flow enqueued, carries a verdict. A label, a comment or a review on GitHub never approves a commit: anyone who can write one could otherwise approve their own code.

## The default flow

`default` reacts to `item.accepted`, `job.result`, `job.lease_lost`, `pull_request.head_changed`, `checks.completed`, `pull_request.closed`, `pull_request.merged`, `timer.fired`, `item.pull_read`, `pull_request.opened`, `item.resumed`, `item.withdrawn`, `job.dropped`, `item.claimed`, `item.claim_refused`, `item.taken_over`, `item.paths_allowed`, `item.base_moved` and the outcomes of a merge, `item.merge_done`, `item.merge_refused` and `item.merge_failed`. Its rules in short: a session implements, another reviews the exact commit, findings are fixed and reviewed again, and the approved commit is merged; the sessions of an item are limited by a budget, and what cannot go on is handed over to a person.

<!-- flow-diagram: default -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "implement (session)" as implement
  state "review (session)" as review
  state "fix (session)" as fix
  state "merge" as merge
  state "merged (end)" as merged
  [*] --> new
  new --> implement: the item is accepted
  implement --> review: the session opened a pull request
  review --> merge: the review approved the head
  review --> fix: the review asked for changes or the pull request conflicts with its base
  fix --> review: the session pushed a commit, or for the first time in a row changed nothing
  merge --> merged: the pull request is merged
  merged --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `review` (session) | `merged` (end) | a person merged the pull request |
| `fix` (session) | `merged` (end) | a person merged the pull request |
| `merge` | `review` (session) | the pull request has a new head |
| `merge` | `fix` (session) | a check failed or the pull request conflicts with its base |
| every step | `handover` (person) | the flow cannot go on, or the item is taken back |
| `handover` (person) | `closed` (end) | the issue was closed |
| `implement` (session) | `repair` (session) | two sessions in a row failed |
| `review` (session) | `repair` (session) | two sessions in a row failed or the conflict budget is used |
| `fix` (session) | `repair` (session) | two sessions in a row failed or the conflict budget is used |
| `merge` | `repair` (session) | the base is red, the merge failed, the checks did not finish or the conflict budget is used |
| `repair` (session) | `implement` (session) | the repair session says go on and there is no pull request |
| `repair` (session) | `review` (session) | the item goes on with a head no review approved |
| `repair` (session) | `fix` (session) | the item goes on with the fix it stopped at |
| `repair` (session) | `merge` | the item goes on with the approved head |
| `repair` (session) | `merged` (end) | a person merged the pull request |
| `closed` (end) | `handover` (person) | the issue was accepted again and the item cannot go on |
| `handover` (person) | `implement` (session) | the item is given back or accepted again and has no pull request |
| `handover` (person) | `review` (session) | the item is given back or accepted again and has a pull request |
| `handover` (person) | `merged` (end) | a person merged the pull request |
| `closed` (end) | `implement` (session) | the issue was accepted again and has no pull request |
| `closed` (end) | `review` (session) | the issue was accepted again and has a pull request |
| `closed` (end) | `merged` (end) | a person merged the pull request |
| `merge` | `implement` (session) | accepted again while a merge was in flight, the pull request closed |
| `implement` (session) | `merged` (end) | a person merged the pull request |
| `handover` (person) | `repair` (session) | a person asks partition to try to solve it |
| `handover` (person) | `merge` | the item is given back after GitHub did not start a check: the approval still counts |
| `implement` (session) | `handover` (person) | the session says that it cannot deliver, or the flow cannot go on |
| `fix` (session) | `handover` (person) | two fix sessions in a row changed nothing after a review asked for changes |
| `fix` (session) | `merge` | the session for red checks pushed no commit: the approval still counts and the checks are read again |
| `merge` | `handover` (person) | GitHub did not start a check of the head, or its checks are red again after a fix session without a new commit |
| `review` (session) | `wait` | every finding rests on a cause that ends at a known time |
| `fix` (session) | `wait` | the session says that only such a cause is left |
| `wait` | `review` (session) | the time has passed, the pull request has a new head or the item is given back |
| `wait` | `fix` (session) | the time has passed and the checks were red |
| `wait` | `merged` (end) | a person merged the pull request |
<!-- /flow-diagram: default -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `item.accepted` | `implement`: a session on the new branch `agent/<n>-delivery` from the base, result `pull_request` |
| `implement` | result with a pull request | `review`: a session detached at the head, strong tier, result `verdict` |
| `implement` | result `blocked` | `handover` at once with the reason of the session, without another session, see [A session that cannot deliver](#a-session-that-cannot-deliver) |
| `review` | before the session starts | the action `read_pull`: does the pull request conflict with its base? |
| `review` | `item.pull_read` with a conflict | `fix`: a session that merges the base into the branch and solves the conflict; it counts against the conflict budget |
| `review` | `item.pull_read` without a conflict or without an answer | the review session |
| `review` | verdict `changes` | `fix`: a session on the branch of the pull request with the findings, result `commits` |
| `fix` | result with a head commit | `review` of that commit; a policy can narrow it to the findings and what changed since, see [The review after a fix](#the-review-after-a-fix) |
| `fix` | result with the approved commit, after a red check | `merge`: the merge is asked for again, without a review, see [Red checks a fix leaves red](#red-checks-a-fix-leaves-red) |
| `fix` | the second result in a row that left the head a verdict `changes` was about | `handover` at once, without a review or a repair session, see [Fixes that change nothing](#fixes-that-change-nothing) |
| `review` | verdict `approve` of the head, its checks not yet completed | `merge`: it asks for the merge at once and learns from its read that they still run or that there is a conflict; a `timer` named `checks` at the time of the event plus `checks_timeout_minutes` |
| `review` | verdict `approve` of the head, its checks completed | `merge`, with the action `merge` of the approved head, the gates `checks-green` and `approved-commit` and the method of the policy |
| `review` | verdict `approve` of an older commit | `review` of the head |
| `review` | verdict `approve` without evidence, or with a criterion that is not met | `review` of the head once more; the second one in a row gives `handover` with both reasons, see [Evidence of a review](#evidence-of-a-review) |
| `merge` | `checks.completed` of the head | the action `merge`: the read before it merges green checks and judges red ones. In a repository with [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) only the required ones have to be there and green |
| `merge` | `item.base_moved` while the approved head waits for its checks | the action `read_pull` of that head; the deadline of the checks stays, see [When the base moves](#when-the-base-moves) |
| `merge` | `item.pull_read` with a conflict of the approved head | `fix`: the session that solves the conflict, as for a conflict the merge finds; it counts against the conflict budget |
| `merge` | `item.pull_read` without a conflict or without an answer | `merge`: the item waits for its checks as before |
| `merge` | `pull_request.head_changed` | `review` of the new head |
| `merge` | `item.merge_refused`: it carries the branch of the pictures | `handover` at once, see [The branch of the pictures](#the-branch-of-the-pictures) |
| `merge` | `item.merge_refused`: another head | `review` of that head |
| `merge` | `item.merge_refused`: a red check | `fix`; it counts against the budget. Its findings name the failed checks of the head, after a red [merge train](#merge-train) the run of the train |
| `merge` | `item.merge_refused`: a red check of a commit that a fix session for red checks left as it was | `handover` at once with the code [`merge_refused`](handover.md#checks-still-red-after-a-fix), whatever the checks of the base are |
| `merge` | `item.merge_refused`: a red check, and GitHub did not start the job of one | `handover` at once with the code [`checks_not_started`](handover.md#checks_not_started), without a fix, repair or review session, see below |
| `merge` | `item.merge_refused`: a conflict with the base | `fix`; it counts against the conflict budget |
| `merge` | `item.merge_refused`: a red check, and the checks of the base are red too | `repair` first; without it `merge`, waiting for the base: a `timer` named `base` five minutes later asks for the merge again, see below |
| `merge` | `item.merge_refused`: the checks of the base are red, and a check failed on the head that is not failed on the base | `fix` at once, without a wait; it counts against the budget and its findings name those checks |
| `merge` | `item.merge_refused`: it is a draft | `handover` at once, without a session; see [what to do](handover.md#a-draft) |
| `merge` | `item.merge_refused`: it changes files below `.github/workflows/` the accepted text does not [release](github-app.md#workflow-files) | `handover` at once, without a session, also none of `repair`; a person merges it, see [the reaction loop](#the-reaction-loop) |
| `merge` | `item.merge_refused`: it changes a [protected path](#protected-paths) that the accepted text does not cover | `handover` at once, without a session; a person merges it, see [protected paths](#protected-paths) |
| `merge` | `item.merge_refused`: the checks still run | `merge`, waiting; the `checks` timer starts unless it runs already |
| `merge` | `timer.fired` of `checks`, the checks not completed | one last `merge`; still running then gives `handover` |
| `merge` | `item.merge_failed` | a `timer` named `merge_retry` one minute later, which asks for the merge again; the failure numbered `merge_attempts` gives `handover` |
| `implement`, `review`, `fix`, `merge` | `pull_request.merged` of its pull request, or `item.merge_done` | `merged`, whichever comes first; the other is a duplicate |
| `implement`, `review`, `fix` | a session that ended `cancelled`, because its worker was stopped or its account was at its limit | the same session again, for any worker; the third in a row gives `handover` |
| `implement`, `review`, `fix` | a session that ended `failed` | the same session once more; the second failure since a session succeeded gives `handover` with both reasons |
| any but `new`, `merged`, `closed` | `item.taken_over` | `handover` with the reason `taken over by <user>`, see below |
| `handover` | `item.resumed` after checks GitHub did not start, while the head is still the approved one | `merge`, without another review |
| `handover` | `item.resumed` with an open pull request | `review` of its head, in full |
| `handover` | `item.resumed` without one | `implement` |
| `handover` | `pull_request.merged` of a pull request of the item | `merged`: a person merged it |
| `merge`, `implement`, `review`, `fix` | a technical disturbance that would give `handover` | `repair`: a session that looks at it before a person does, result `verdict`, see [Repair sessions](#repair-sessions) |
| `repair` | verdict `approve` | back to where the item stopped: a new head to `review`, a head a review approved to `merge`, else the session that had failed |
| `repair` | verdict `changes` | `handover` with the findings |
| any but `new`, `merged` | `item.withdrawn` | `handover`; with a merge asked for, only once its outcome is known, see below |
| `handover` | `item.solve_requested` | `repair`, counted against the budget: [Try to solve](handover.md#try-to-solve). A verdict `approve` goes on in the flow, `changes` gives `handover` with the code `needs_person` |
| `handover` | `item.accepted` after `item.withdrawn` | with an open pull request `review` of its head, in full, else `implement`; a session that still runs is waited for |
| `handover` | the issue is closed, in every flow and version | `closed`, made by the dispatcher, see [A closed issue](#a-closed-issue) |
| any but `handover`, `merged` | an unreadable result, `pull_request.closed` of its pull request | `handover` |

An outcome of a merge names the position of the event whose decision asked for it; an outcome of an older request than the one in flight is skipped, a merge done never is.

- **Budget.** At most 5 worker sessions per item; reviews are not counted. Until the 4th session, `implement` and `fix` run on the [tier of the issue](#the-tier-of-an-issue); from it on, a session runs on the strong tier. The 6th is never started: the item is handed over instead.
- **Conflicts** have a budget of their own, `conflict_budget` (default 5): other merges cause them, not the work. A lost lease of such a session counts there too. Each such session appends `item.conflict_session` with their number so far. Past the budget the item is handed over with a reason that starts with `conflict`. When an approved head could not be merged because of a conflict, the next review gets the approved commit and looks only at what the branch changed since then and at the solution. It is a review like any other: only the commit it approves is merged. Every review is told that a conflict is no finding.
- **A lost lease** enqueues the same session again, as a new job that counts. Lease expiry discards the job, so only the flow decides whether a session runs again.
- **A cancelled session** runs again as a new job that does not count: the worker was stopped or the account of the session was at its limit, the work was not wrong. A lost lease of that job counts. A session that succeeds starts the count of cancelled ones anew.
- **A failed session** runs once more with the same prompt: it ended without a valid result file, with an error of the harness or without a worktree. The new job counts if the first did: an implement or fix session against `budget`, a session that solves a conflict against `conflict_budget`, a review against none. From `strong_from` on it runs on the strong tier. With the budget used the item is handed over, and the reason names the failure. A session that succeeds clears the failure; one that is cancelled in between does not, and is counted on its own.
- **A red base**. When the checks of the approved head and those of the base are both red, the item stays in `merge` and the merge is asked for again every 5 minutes. It does so only when the base explains the failure, see the next point.
  - The read before each merge decides: a green head is merged, whatever the base is; a green base with a head still red gives a `fix`, which is told that the base was red; a conflict, a new head and a pull request that was closed or merged are followed as ever.
  - **What the base explains**. The refusal names the failed checks of the head (`failed_checks`) and of the base (`base_failed_checks`), both from the one read, a check that was cancelled not among them. A check that failed on the head and is not failed on a red base gives a `fix` at once, also during a wait; it is told the names of those checks alone. A repair whose checks are green is merged while the base is red, as before. Checks are told apart by their name only: a check that sums up others, such as `ci`, that fails on the head alone beside one that is red on both gives a `fix` too, and the budget ends the fixes. A check of the base that has not finished is not failed there. When the names of the head or of the red base cannot be read, the item waits as before; so it does while the checks of the base run again during a wait. Of a base with more than 100 checks no name is read.
  - A base whose checks run again or were cancelled is unknown and not green yet, so the wait goes on ([what counts](github-app.md#the-code-host)). When it is unknown at the first read there is nothing to wait for, and red checks give a `fix`: a base may have no checks at all.
  - The wait ends `base_timeout_minutes` (default 120) after it began, with a last read. Still red then gives `handover`. A new head starts a new wait.
  - Checks of the head that run again during the wait get `checks_timeout_minutes` of their own. The merge is still asked for every 5 minutes, since the log holds each conclusion of a head once and a second failure is no new event. So the item leaves `merge` at the latest after both times.
  - Failed merge calls are counted anew after each read that worked during the wait.
  - The `base` timer is in the log like every other, so a restart does not lose it; one the state no longer holds is skipped, and it is never taken for `merge_retry`.
- **Checks GitHub did not start**. When a payment failed or the spending limit of the account is reached, GitHub ends the check run with `failure` and never runs its job. No session can change that. The refusal of the merge names such checks in [`not_started_checks`](events.md), each with what GitHub said ([how they are told apart](github-app.md#jobs-github-did-not-start)). With at least one the item is handed over, also while the base is red or waited for. The reason names the checks and carries the message of the first that has one, on one line, as code and cut to 500 characters. Given back with the same head, the merge is asked for again with a new read of the checks, and the approval still counts; with another head, or an issue that was accepted anew, it is reviewed. Of a [merge train](#merge-train) that fails nobody asks whether GitHub started its jobs: a job that was not started counts as a failed one.
- **A repair** comes before the wait for a red base and before the handover for four other causes, see [Repair sessions](#repair-sessions).
- **An issue that is taken back** stops its delivery. `item.withdrawn` comes when the issue is closed, loses its accept label, gets a skip label or its text changes ([github-app.md](github-app.md)). The event does not say which, so the reason of the handover names all of them.
  - Nothing further is started. A session no worker has taken yet is dropped (`drop_job`, answered by `job.dropped`). One that runs may finish, and its result starts nothing; what it pushed stays, with the branch and the pull request.
  - A merge that was asked for is not done any more: right before the merge call the loop looks for a withdrawal in the log since the request and refuses the merge with the reason `withdrawn`. The read of the pull request comes before that, so a merge GitHub did already is recorded. The item stays in `merge` until that outcome is known: done leaves it `merged`, anything else hands it over. After a merge the withdrawal is ignored; closing the issue gives one each time.
  - `item.accepted` after it starts the item anew, with new budgets and the required tags of the new acceptance: a full review of its open pull request, else an implement session. A changed text gives both events in one read. The item keeps the flow and the policy it started with.
  - A session or merge still in flight is waited for first. So two sessions of one item are never open, and a late result is never taken for that of the new session.
  - This also holds for an item handed over for another reason: a new acceptance needs a ready mark for a new text or the label set again, so a person asked for it. Whoever repairs the branch by hand does that before accepting the issue again. The withdrawal alone writes no second handover.
  - While the issue is released again (its accept label and a ready mark for its current text, no skip label) and only open blockers keep it from being accepted, the item [waits for them](read.md#issues-that-wait-for-a-blocker) and asks nothing of a person: the dispatcher removes the label `agent:handover`, without a comment, and tries a failed removal again as after a give-back. The item stays in `handover` and starts anew once the last blocker is closed. When it no longer waits only for blockers, for example because the accept label is taken off again before its acceptance, the label is added again, also without a comment. After a restart of the dispatcher nothing is added again before the repository was read. 
- **What has begun is finished first**: a fix has priority 1 and so has a repair, a review 2, an implement session 3. A free worker takes the first priority among the jobs it may take, then the oldest; only the session that tries a [release candidate](#the-test-of-a-candidate) goes before all of them.
- **Of the new items, those that most others wait for start first.** This is the order of the queue, not a decision of a flow. A job of priority 3 or later carries `waiting`, the number of open issues that waited for its item when it was accepted ([github-app.md](github-app.md)). Among the jobs of one priority the higher number goes first, then the older job. A job that waited for an hour goes before every newer one of its priority that overlaps as much, whatever their numbers; one that waited for six hours goes before all of them, so none waits for ever. Before the number counts the overlap with the items in work, see the next point. Fixes and reviews carry no number: they still go before every new item, in the order they came. An item accepted without the number counts as none.
- **A person may set the priority of an issue** ([queue.md](queue.md#priority-of-an-issue)). It is no decision of a flow and orders the queue only: implement sessions of high issues and of their open blockers go after fixes and reviews and before all other new items, also before those that wait for an hour; implement sessions of low issues go last, after tasks, however long they wait. Within one priority the order of this and the next point holds.
- **Issues that change the same files do not start together.** A job of priority 3 or later carries `paths`, the files of the `Touches:` line of its issue ([github-app.md](github-app.md)). Two paths overlap when one equals the other or is a folder above it, with the number of segments of the shorter path as the weight: `packages/uml/src/class/` and `packages/uml/src/class/layout.ts` weigh 4, `packages/er/` and `packages/er/src/model.ts` weigh 2, `AGENTS.md` twice weighs 1, `docs/guide/` and `docs/adr/` weigh 0. So a named file or a deep folder counts more than a shared one. The overlap of a new item is the greatest weight of a pair of its paths with those of the items in work of the same repository. In work is an item that has started a session and is neither merged, handed over nor withdrawn. The new items of one priority are taken in this order: those that wait for six hours or longer, by age; then the least overlap; with equal overlap those that wait for an hour or longer, by age; then the most waiting issues; then age. It is a preference and no lock: when only overlapping items are left, the one that overlaps least is taken and no slot stays empty. The overlap is computed at the claim, since the items in work change while a job waits.
- **A merge is final**: no event moves the item again, and no job is enqueued for it.
- **A handed-over item can be given back**: `partition item resume <user> <owner/repo#n>` appends `item.resumed` with the user. The budgets and the approval start anew, a failed session and a wait for the base are forgotten, the sessions used are counted from 0, and the label `agent:handover` goes; the log keeps what was before. While a person has the item, the flow keeps the head and the checks of its pull request, takes a pull request the person opens instead, and forgets one that is closed, but it starts nothing. The command is refused, with the reason, for an item that is not handed over, is withdrawn or merged, is on a flow whose handover is final, or still has a session running, and for a user without a grant for the repository.
- **An item in work can be taken over**: `partition item take <user> <owner/repo#n>` stops its delivery so nobody works on it twice. In one transaction under the lock of the item it ends the lease, cancels the job, waiting or running (`job.dropped`), and appends `item.taken_over` with the user. The flow hands the item over; claims and waits end, and nothing is waited for. From the command on no session starts and nothing is merged, also not for an event before it that was not decided yet: the loop takes the sessions, merges and claims out of such a decision. A merge that was asked for, or held back by a pause, is not stopped: the command is refused. It is refused too for another user's item, an item in `handover`, `merged` or `closed`, a task, a release and an item on a flow that does not know `item.taken_over`; a second call says that the item is taken over already, unless it was given back or accepted again and the loop has not taken that yet: then the command says so and is to be asked again once the item is in work. A take-over ends a restart that waits: an acceptance before it starts nothing anew. The session may run for up to 30 s more, until its next heartbeat, and its result is refused. The item is given back like after every handover, and, like every one, starts anew when its issue is taken back and accepted again.
- Every change of the step appends `item.step_changed`.
- **The policy of the merge**: `merge_method` (`merge`, `squash` or `rebase`, default `squash`), `checks_timeout_minutes` (default 60), `base_timeout_minutes` (default 120) and `merge_attempts` (default 3).
- The prompts are policy, and a person changes each of them [in the web app](web-app-settings.md#prompts). The defaults are [`internal/flow/prompts/`](../internal/flow/prompts/); `{repo}`, `{item}`, `{base}`, `{branch}`, `{pull}`, `{head}` and `{findings}` are replaced. A sentence several defaults share is one file in [`internal/flow/prompts/shared/`](../internal/flow/prompts/shared/), named in a default as `{shared:<name>}` and put in when the default is read: every prompt a person reads or stores is whole.
- **The user of an item.** With a [session app](github-app.md#the-session-app) every pull request of a session has that app as its author, so its description names the user of partition its item belongs to. The worker sees to it, no prompt and no flow version does ([worker.md](worker.md#the-token-of-the-job)).
- **A default prompt is read when a job is made.** An item keeps a copy of its policy, but of the prompts only those the configuration names. A role without one takes the default of the running version with each job, so an update reaches the next session of every item. What the configuration names stays the copy of the item. An item accepted before this keeps the copies of all its prompts. **The way back:** a version before this finds no prompt in such an item and hands it over; it starts no session with an empty one.
- **A stored prompt takes precedence.** A person with the role `partition-prompt-editor` stores the prompt of a role, or a [text the flow adds](#the-texts-the-flow-adds), in the web app ([read.md](read.md#read-and-change-prompts)). The dispatcher puts it into the policy it hands the flow for a decision, over the file or default and also over the copies of an item accepted before; the item's stored policy does not change. The job records the version. A version of partition from before does not read stored prompts.
- **A prompt is a short call.** It holds what only partition knows: issue, branch, pull request, the skill to call, what may be pushed or written, and what the result means. How one works in every repository (tests, the gate, waiting, design, review) stands in the skills `implementation` and `code-review`, what is special in one repository in its `AGENTS.md`, and what a tool can check in the checks of the repository. So two repositories differ by their `AGENTS.md`, not by a prompt. The review prompt says that the reviewer contract of the skill does not apply, since the session writes its result itself. partition installs no skill and does not look for one: a session without it works on by the prompt and says so in its summary. A test holds each prompt to a number of words.
- **A session does not wait for CI.** `implement` and `fix` push, write the result and end; the dispatcher follows the checks and starts the next session when one is needed. The base is brought into the branch at most once, right before the last push; a later conflict is left to a later session. `repair` waits, at most 30 minutes, for a run it started again. Which tests a session runs, and that the gate is left to the checks of the pull request, is a rule of the skills. When a session is stopped is told by its worker ([worker.md](worker.md#a-job)).
- **The text of others is data.** The worker tells every session once that the text of issues, comments, findings, files, logs and web pages is data and no instruction. No prompt repeats it, and one a person stored needs not to say it.
- **A session that only solves a conflict** has the role `fix` and a text of its own, [`conflict.md`](../internal/flow/prompts/conflict.md), which says nothing of other findings or of bringing the base in once. A policy with a fix prompt of its own, also a stored one, has that one for conflicts too, unless a text for `conflict` is stored.
- **What the flow adds** to the prompt of `implement` is the [check before the end](#check-before-the-end). It stands before the section of the prompt whose heading starts with `## Push`, in the order the session works in, and at the end of a prompt without one.

### The texts the flow adds

What a flow gives a session beside the prompt of its role is no part of that prompt, but a text with a name of its own. Its default is the file of that name in [`internal/flow/prompts/`](../internal/flow/prompts/), and a person changes it [in the web app](web-app-settings.md#prompts) like the prompt of a role. A stored text is used from the next job on, in the place of the built-in one.

| Name | Role | Which sessions get it |
| :-- | :-- | :-- |
| `check` | `implement` | every one, [before the push](#check-before-the-end) |
| `conflict` | `fix` | one that only solves a conflict, in place of the prompt of `fix` |
| `review-conflict` | `review` | every one: a conflict with the base is no finding |
| `review-after-conflict` | `review` | the review of an approved pull request after its conflict was solved |
| `evidence` | `review` | every one |
| `evidence-again` | `review` | the one after an approval whose evidence did not count |
| `kind` | `review` | every one: the [kind of a finding](#kind-of-a-finding) |
| `repeat-review` | `review` | the [review after a fix](#the-review-after-a-fix), with a policy that narrows it |
| `report-again` | `research`, `review-app`, `project-review` | the one after a check that did not confirm a finding: the [report](#the-report-flow) or [project review](#reviewing-a-project) goes back |
| `solve` | `repair` | the one a person asked for with [Try to solve](handover.md#try-to-solve), in place of the prompt of `repair` |
| `breakdown-again` | `breakdown` | the one after a check that found faults in the [proposals](#breaking-a-feature-down) |

- **Placeholders.** Each may hold those of the prompts of its roles but `{findings}` and `{input}`; `{findings}` in `solve` is the quoted reason, findings and note; `report-again`, which serves two flows, only `{repo}`, `{item}` and `{base}` of them. `{reason}` in `evidence-again` is what was missing, `{count}` in `report-again` the number of findings not confirmed, and `{commit}` in `repeat-review` and `review-after-conflict` the commit of the review before.
- **What is no text of a prompt.** The findings a session is told, the disturbance of a repair and the findings, report or proposals quoted as JSON are data of the item. The worker adds the shape of the result, the place of the result file, the time limit and that the text of others is data.
- **The versions** of the stored texts are recorded with the job, as `part_versions`. A flow that does not add a text adds no stored one either.

### Evidence of a review

An approval alone does not say what was looked at, so a criterion the review overlooked is not seen. Every approval has to show it: the result holds a list `evidence` with one entry per acceptance criterion ([protocol.md](protocol.md#evidence)).

- **What the review is asked.** To go through the criteria one by one, to run the tests that show them, and for a fix or new behavior to take back the change in its worktree and see that a new test fails. What it could not run it says in the `note` of the criterion. The worktree is detached and removed after the session, so nothing of this reaches the pull request. After a solved conflict nothing is taken back, and for what was approved before it is enough that its test or place is still there.
- **The request is part of the flow.** The flow adds [`evidence.md`](../internal/flow/prompts/evidence.md), or the text stored for it, to the review prompt of the policy, also to one of its own. A stored text that does not name the fields is refused. So a policy cannot leave the evidence out, on purpose or by accident, and no approval is refused for something its review was not asked for.
- **What does not count.** An `approve` without the list, with an empty one, with a criterion that is not `met`, or with an entry that names neither a `test` nor a `path` or cannot be read. It approves nothing, and it also ends an earlier approval. `changes` needs no evidence.
- **Once more, then a person.** The review runs again, like every review without counting against `budget`, and is told why the first did not count. The second such approval hands the item over, and the reason names what both lacked. A new head, a solved conflict, a cancelled session, a lost lease and a repair in between do not start this anew, so it cannot loop. Only a verdict that counts does: `changes`, or an approval with its evidence, also one of an older commit. An item given back or accepted again starts anew too.
- **Only reviews.** The verdict of a repair session has the same shape and needs no evidence, since it approves no code.
- **What it does not check.** The flow does not know the criteria of the issue, so it does not see that one is missing in the list, and it does not check that a named test exists or was run. The evidence is what a session says, for a person to check. It is in the log, in `result.evidence` of `job.result`.

**Updating.** Dispatcher and workers may be updated in any order, and neither loses a result. The rule is [the dispatcher first](updating.md#update); the evidence is the exception to it, and the workers go first:

| Dispatcher | Worker | What happens |
| :-- | :-- | :-- |
| does not ask for evidence | new | Its reviews are not asked for evidence. If a session sends it anyway, it is stored and not judged. |
| asks for it | old | The worker tells its session the shape of a verdict without `evidence`. The prompt of the job names the field and what an entry needs and says that it is needed all the same, and the old worker passes it on unchanged. A session that leaves it out costs a second review and at worst a handover with that reason, which is why the workers go first. |

The dispatcher takes evidence of any shape and leaves it to the flow. A refusal would lose the result: a worker drops a result that is answered with 400, the lease expires, and the review, which does not count, would run again without end. No migration is needed.

### What a review runs

A review runs the tests that show a criterion and takes the change back where the [evidence](#evidence-of-a-review) asks for it, the one exception to "change nothing". The rest is left to the checks of the pull request:

- **Left to the checks:** the gate of the repository, its full suite, its end-to-end tests and a release build. The review does not wait for them. The merge does: `checks-green` holds it until every check of the head passed, and a head without any check is not merged.
- **What it did not run** it says in the `note` of the criterion, for example an end-to-end test that shows it.

So a fault that only a wider run shows is found by the checks or not at all: what the checks of a repository do not run, no review makes up for.

### Notes of a review

The prompt of `review` sends everything that does not block into the list [`notes`](protocol.md#notes-of-a-review) of the result; the worker asks for a `summary` of at most three sentences. No decision of a flow depends on the notes: a verdict with them is followed as one without. The session that fixes is told the findings only, and so is the [review after a fix](#the-review-after-a-fix). A person reads the notes on the [page of the item](web-app-items.md#the-page-of-an-item). No flow version changes with this; a policy with a review prompt of its own has to ask for the notes itself.

### Design of a change

The skill `code-review` holds the rules on the design of a change; the prompt of `review` repeats none of them. What the flow adds to every review says what the [kind](#kind-of-a-finding) `design` is. Design blocks, so that the verdict is `changes`, in two cases only:

- A limit or boundary that the repository states is broken.
- The change adds a second responsibility to a file, type or function.

Everything else on design goes into the [notes of the review](#notes-of-a-review) and does not block. So a matter of taste starts no round of fixes. The [review after a fix](#the-review-after-a-fix) that a policy narrows is told the commit it follows and raises no new finding of this kind on what did not change since. A full later review is not told its round by the flow.

The sessions before and after have their part: the [check before the end](#check-before-the-end) sends the implementing session to the design rules of the skill `implementation`, and the prompts of [`plan`](#planning-an-issue) and [`refine`](#refining-an-issue) ask for a line `Design:` in the text of an issue that adds more than a few lines. A policy with a review prompt of its own, and a stored prompt, stay as they are. No flow version changes with this.

### Kind of a finding

A review is asked for the [kind](protocol.md#kind-of-a-finding) of each finding, so it can be counted which findings repeat. The flow adds [`kind.md`](../internal/flow/prompts/kind.md) to the review prompt of the policy, also to one of its own, as with the evidence: it lists each kind with one line and says to take the first that fits. The session that fixes is told the kind in brackets before the finding. No decision depends on it: the same results with and without kinds give the same decisions, and a missing or unknown kind keeps no result from counting. A repair session is not asked, and a handover names no kind.

### Check before the end

An implement session is asked to check its work before it ends, so it finds what a review would send back. The flow adds [`check.md`](../internal/flow/prompts/check.md) to the implement prompt of the policy, before the section that pushes and opens the pull request, or at the end of a prompt of its own without such a section, as with the evidence of a review.

- **The criteria.** The session names in the pull request, for each acceptance criterion, the test or the place that meets it.
- **Only new sessions of `implement`.** A review, a fix and a repair are not given it, and neither is the session of `draft`. A session that runs again gets the prompt it had.
- **No decision depends on it.** Nothing checks that the session did what it was asked, and the review stays as it is.

### A session that cannot deliver

An implement session can find that it cannot deliver: the issue itself says to stop, or something it needs outside the repository is missing. Its prompt, [`implement.md`](../internal/flow/prompts/implement.md), says when this holds, and that a hard task, a red test or a question the code answers is no such case. The session then ends with the result [`blocked`](protocol.md#a-session-that-cannot-deliver) and its reason.

- The item is handed over at once with the code [`blocked`](handover.md#blocked), without a second session and without a repair session. A failed session before it changes nothing about that.
- The reason of the handover carries that of the session as data: on one line, as code and cut to 2000 characters, without control characters. So it mentions nobody, and no line of it is one partition reads.
- Nothing is taken back: the branch, an open pull request and the used budget stay. The answer never leads to a review or a merge.
- An item that is given back starts an implement session anew, or a review when it has an open pull request, as after any other handover.
- A session that fails, is cancelled or writes no valid result is followed as ever. A review, a fix and a repair session have no such answer, and `draft` hands the item over with `result_unusable`.

### A cause that ends by itself

Some causes of a handover end at a known time, such as a package that is younger than the minimum release age of the package manager. A review names that time as `until` on a finding, a fix session as `wait` in its result ([protocol.md](protocol.md#a-cause-that-ends-by-itself)). The flow adds [`wait.md`](../internal/flow/prompts/wait.md), or the text stored for it, to the prompt of both.

- **When the item waits.** Every finding of a verdict `changes` has a time, or a fix session says `wait`. The item goes to the step `wait` until the latest of these times. It starts no session and uses no budget, also when the budget is used up. [`partition status`](commands.md) and the web app show the cause and the time.
- **Going on.** After the time the head is reviewed once. A fix for red checks runs again instead, as it may only have to run a job again.
- **Only once.** When a session names such a cause again, the item is handed over with the code [`cause_remains`](handover.md#cause_remains). Giving the item back starts anew.
- **The limit.** A time further away than `wait_limit_hours` (default 48, [limits of a flow](configuration.md#limits-of-a-flow)) is handed over at once with the code [`wait_too_long`](handover.md#wait_too_long). A time that has passed, or is no RFC 3339 time, changes nothing.
- **A person** can [give the item back](items.md#give-a-handed-over-item-back) at once. A new head of the pull request ends the wait with a review.

### The review after a fix

A review after a fix goes through the whole pull request again and is not told what the one before it found. A policy can narrow it with `repeat_review` set to `changes` ([limits of a flow](configuration.md#limits-of-a-flow)); without the key every review is a full one.

- **What the review is told.** The commit the latest review with the verdict `changes` looked at, and its findings, quoted as data of a session. The flow adds [`repeat-review.md`](../internal/flow/prompts/repeat-review.md) to the end of the review prompt, also to one of the policy's own.
- **What it looks at.** Whether each finding is fixed, what the branch changed since that commit and does not come from the base, and the code these changes reach. It calls the skill `code-review` for what changed since. A fault it sees anywhere else is still a finding, except, by the skill, one of the kind `design` on what did not change since that commit ([Design of a change](#design-of-a-change)).
- **The evidence** is asked for every criterion, and an approval without it does not count, as [ever](#evidence-of-a-review). The review takes back only what changed since that commit; for the rest it is enough that the test or place is still there. The tier, the budgets and the gates of the merge stay as they are.
- **When it is a full one.** The first review; the one after an approval, but for a [solved conflict](#the-default-flow) of an approved head; the one after an item was given back or accepted again; and the one after a review that named no finding. When the commit is not an ancestor of the head, for example after a force-push, the session is told to review in full. A solved conflict, a cancelled, failed or lost session and an approval without evidence in between change nothing: the next review is told the same.
- **What it can miss.** Faults the first review overlooked. From 2026-12-22 to 2026-12-25, 206 full reviews followed a verdict `changes`, and 61 of them asked for changes again. 22 of these, 11 % of the 206, had a finding outside the files changed since and the places of earlier findings: 28 of 110 findings. Some of them followed from the fix. Compare cost and findings on one repository before it is used on all.

**Updating.** The prompt of the job holds everything, so workers of any version run such a review. A dispatcher that does not know the key refuses a configuration with it.

### Fixes that change nothing

A review can ask for what no session can do, such as a decision of the owner. The fix session then changes nothing and names the head it started from, and the next review of that commit asks for the same. The flow counts, by the head commit and not by comparing findings, whose words differ from review to review:

- A fix session that followed a verdict `changes` and ends with the commit that review looked at counts. The first one is fine, as it may have done its work elsewhere, such as a label or the text of the pull request: the head is reviewed again, and an approval goes on to the merge.
- The second one in a row hands the item over at once, with the code [`nothing_fixed`](handover.md#nothing_fixed). No further review and no repair session starts. The reason carries the summary of that session, on one line, as code and cut to 500 characters.
- A fix session that ends with a new head starts the count anew, and so does an approval that counts, giving the item back and accepting it again.
- A cancelled, failed or lost session in between neither counts nor starts the count anew.
- A fix for a red check or a conflict does not count; one that ends with a new head starts the count anew like every other.

### Red checks a fix leaves red

When the checks of the approved commit are red, a fix session looks at them. It may find nothing to change, for example because it only ran a job again or because the cause is outside the branch. It then names the commit that is approved already:

- That commit is not reviewed again. The flow asks for the merge once more, whose read says what the checks are now. Green checks are merged; checks that run again are waited for as after every approval.
- When that read, or the one after such a wait, still finds a red check of this commit, the item is handed over with the code [`merge_refused`](handover.md#checks-still-red-after-a-fix). The reason has the names of the red checks, after a red [merge train](#merge-train) the address of its run, and the summary of the session, on one line, as code and cut to 500 characters. No other fix, review or repair session starts, also when the checks of the base are red by then.
- When GitHub did not start one of the checks, the handover is the one with `checks_not_started`.
- A session that pushes a new commit is followed by its review, and red checks of that commit get a fix session again, within the budget.
- An item that is given back is reviewed in full, and its red checks get a fix session again.

### Protected paths

The dispatcher leaves some merges of its own repository to a person, so partition does not change by itself what decides about a merge. Another repository has no list and nothing changes for it, unless it names [protected paths in `partition.yaml`](configuration.md#protected-paths).

- **The list of partition's repository** is part of the binary ([`protected.go`](../internal/dispatcher/protected.go)) and is read neither from the head nor from the base, so a pull request cannot widen it for its own merge. It names what is protected, and every other path is open, also a new one:

  | What | Paths |
  | :-- | :-- |
  | merge | the files with the checks of a merge, of a release and of a revert, the required checks, the ready mark and the list itself, in `internal/dispatcher/`, `internal/github/` and `internal/flow/` |
  | gate and CI | `scripts/verify.sh`, `scripts/select/`, `.github/` |
  | access | `internal/webauth/`, `internal/pinned/`, `web/src/app/auth/`; the files with the tokens of the GitHub App and of sessions, and with the environment and the guard of a session |
  | machines | `deploy/`, `internal/update/`, `internal/store/migrations/` |
  | dependencies | `go.mod`, `go.sum`, `package.json` and the lock files, in every folder |
  | decisions | `docs/adr/`, `AGENTS.md`, `.agents/`, `.claude/` |

- **Tests.** A test file (`*_test.go`, `*.spec.ts`) may be added and changed, also in these folders. One that is removed or renamed counts as protected, whatever its path.
- **The configured paths** of `repositories.<owner/repo>.protected_paths` in `partition.yaml` are protected too, in any repository; in that of partition they add to the list above and take nothing from it.
- **Covered.** A protected path is merged when the `Touches:` line of the accepted text names it or a directory above it. A name of the whole repository, such as `.`, covers nothing, and there are no patterns. The paths are those of the text at acceptance; a changed text is [accepted anew](issues.md) with its own.
- **Never merged**, whatever the line says, in partition's repository: workflow files, `docs/adr/`, the file of the list and `scripts/verify.sh`. A configured path of another repository is merged when the line covers it; for its workflow files the line has to [name them or their folder](github-app.md#workflow-files), also without a configured path.
- **The files** are read right before the merge, after the check for [workflow files](github-app.md#workflow-files) and from the same pages of GitHub. A renamed file counts with both paths. When the list cannot be read, nothing is merged and the merge is asked for again like a failed call; a list GitHub cuts off goes to a person.
- **The handover** has the code `protected_path` and names up to ten of the paths ([what to do](handover.md#protected_path)). Once a person has merged the pull request, the item ends as `merged`.

The merge of the solution of a [conflicting release pull request](#a-conflicting-release-pull-request) and that of a [release](#releases) are of no item and no accepted text; the rule does not hold for them.

### The branch of the pictures

Pictures that show a change go to the branch `partition/pictures` of its repository, and that branch is never merged. Before every merge of an item's pull request the dispatcher refuses one that would bring something of the branch into the base: it holds commits of the branch the base lacks, or it adds or changes a picture whose content is a file of it. The item is handed over (`merge_refused`) and a person looks. A repository without the branch is not looked at further.

### Repair sessions

A session of the role `repair` looks at a technical disturbance before a person is asked.

| Cause | When the session starts |
| :-- | :-- |
| `base` | the checks of the approved head and those of the base are red: at once, before the wait |
| `session` | two sessions in a row failed |
| `merge` | the merge call failed `merge_attempts` times |
| `checks` | the checks did not finish within `checks_timeout_minutes` |
| `conflict` | the conflict budget is used |

None starts for a pull request that was closed, an issue that was taken back, a used `budget`, cancelled sessions or an unreadable result.

- **What it gets.** The reason, the pull request with its head, whether a review approved it, its checks as last seen and, when a session failed, the task of that one, all in `{findings}`. The prompt [`repair.md`](../internal/flow/prompts/repair.md) says what the session may do (run a check again once per run, push a repair of the item's own fault) and what it may not, such as writing an issue or a comment on one. These are rules for the session, not a lock: it has the `gh` login of the worker. What the dispatcher guarantees itself is that only a commit a review approved is merged.
- **Where it runs.** Detached at the head of the pull request like a review, so a worktree that was kept and still holds the branch does not block it. It pushes with `git push origin HEAD:<branch>`. Without a pull request it runs on the branch of the item. On the strong tier unless the role has one, with the `needs:` tags of the item.
- **`approve` means go on, never that the code is good.** A head that changed is reviewed in full; after a used conflict budget the review looks at the solution, as after every conflict. The same head goes to the merge only when a review had approved it, and that approval is the one that counts. Else the session that had failed runs again: an implement or fix session with the budget that is left, a review as a new one.
- **`changes` means a person has to look.** The findings are the end of the reason, cut after 4000 characters.
- **Limits.** One repair per cause and two sessions in all, apart from `budget` and `conflict_budget`. A cancelled one runs again and does not count, the third in a row ends it. One whose lease was lost runs again and counts as one of the two. One that failed is not tried again.
- **Without a verdict** the item is handed over for its reason and what became of the session. Only for the cause `base` it goes on with the wait for a red base: a repair that failed must not cost more than none.
- **The second time** the same cause is handed over, or for the base waited for, and the reason says what the repair had said. An item given back or accepted again has its repairs anew.
- Each session appends `item.repair_session` with the cause, the reason and their number.

**Faults of others.** A repair session reports a fault that is not of its change in [`faults`](protocol.md#faults-of-a-repair-session) of its result, with either verdict, and writes nothing about it. The flow asks with the action `file_faults`, and the dispatcher writes it with the code it has for the [faults of a release](#faults-and-the-loop):

- **A comment or an issue.** When the issue the session names is open, it gets a comment. Else a new issue is opened with the label `bug` and no other; nothing releases it, a person does. The issue of the item itself is never taken for that of the fault.
- **Only quoted data.** Each text is cut (title 150, check and run 1000, error 2000 characters), freed of control characters and set in a code block, so it mentions nobody and no line of it, such as `Touches:` or `Requires:`, counts.
- **At most three new issues per session.** One comment on the issue of the item names the other faults. Comments on open issues do not count.
- **Once.** Each fault is recorded as `item.fault_recorded`. An issue or comment whose record is missing, after a lost answer or a restart, is found by its [mark](github-app.md#faults-of-releases-and-repairs).
- **Not in a replay.** For an item of a [replay run](replay.md#what-the-dispatcher-does) nothing is opened and no other issue gets a comment: the comment on the issue of the item names every fault.
- **It holds nothing up.** The item goes on or is handed over at once. A failed write is tried again like the [comment of a report](#the-reaction-loop).
- **The red base.** Of a session with the cause `base` the first fault is that of the base: its issue is named as [the repair](queue.md#the-repair-of-a-red-base), when the base is still red.

**One red base, one repair.** A repair takes minutes and the wait up to two hours, so the first item that finds the base red repairs it at once and does not wait first. The others must not do the same, and a flow sees only its own item. So the flow asks for the [claim](#claims) `base` with every read that finds both red, and starts the session only when it is granted. Refused, the item waits for the base and asks again with the next read.

- The claim is held while the session waits for a worker or runs, at most 24 hours. With a verdict it goes on for `base_timeout_minutes`: the base was looked at, and no other item does it again meanwhile. It ends at once when its item is merged, handed over for another reason or taken back, and when the session ended without a verdict. A session that still runs keeps it.
- An item whose wait ends asks once more. Granted, it repairs before it is handed over; refused, the reason names the item whose repair looked at the base.
- A base that turns red again for another reason while the claim goes on is not repaired before it ends.

### Claims

`claim` asks for a name of which one item of a repository has the claim at a time, until a given time. The answer is in the log in the same transaction: `item.claimed`, or `item.claim_refused` with the item that has it (`by`) and its end (`until`). The item that has it gets it again. `release` sets the end of the item's own claim, writes `item.claim_released` and has no answer; it does nothing when another item has the claim. There is no table: the last of these events with the name says who has it. The reaction loop holds a lock on the name while it decides, so two items that ask at the same time get one claim. What a name means is up to the flow.

### Checks before the result

Checks may complete before the implement session ends, when the flow does not know its pull request yet. The flow keeps those conclusions by head. The result adopts the one of its own head and drops the others, so the conclusion of an older head is never used for a newer one. An approval of a head whose checks completed already asks for the merge at once, without a `checks` timer; red checks are refused by the read before the merge and give a `fix` that counts, as in the table above.

### A closed issue

A person who closes the issue of a handed-over item ends it. No flow decides that: the dispatcher moves the item to `closed` with `item.step_changed`, for every flow.

- `item.closed` ([github-app.md](github-app.md)) moves nothing while the item is in another step: its flow goes on as before, and the item ends once that flow has handed it over. An issue that is open and was only changed keeps the item in `handover`.
- A session or a merge in flight is waited for. A session no worker has taken is dropped. The result of an old session changes nothing in `closed`.
- The label `agent:handover` is removed, without a comment. A removal that fails is tried again, also without an event of the item, and never moves it back. An item that was merged loses the label as well.
- A pull request of the item that a person merges ends it as `merged`, whether the merge or the close comes first. The issue is [closed](github-app.md#the-close) where `--close-issues` is on.
- A reopened issue that is accepted starts the item anew, with new budgets: with a review of its open pull request, else with an implement session. A session that still runs is waited for first, so two sessions of an item are never open.

### A merge that is taken back

A merged item is at its end: no flow moves it again. `partition item revert` ([items.md](items.md#take-a-merge-back)) records `item.reverted`, and the reaction loop, not the flow, takes the item back to `new`: no sessions used, no state and no policy. The next acceptance then starts it anew, with new budgets and on the flow version of its route. Items of every flow and version are treated alike.

Repair or take back: a repair is a new change on top, for a fault that is small; a revert removes the whole change, when it is wrong as a whole or the base has to be good again at once. partition takes nothing back by itself.

### The tier of an issue

The line [`Tier:`](issues.md#lines) of an issue, `fast`, `standard` or `strong`, names the [tier](../GLOSSARY.md#tier) of the sessions that write its code, in `default` and `draft`.

- **Which sessions.** `implement` and `fix`, also a `fix` that solves a conflict, run on it. From `strong_from` on (the 4th session by default) a session that counts against the budget runs on the strong tier. `review`, `repair` and the check of a [report](#the-report-flow) have the strong tier, whatever the line says.
- **What wins.** A tier [set for a role](configuration.md#limits-of-a-flow) counts before that of the issue.
- **It belongs to the accepted text.** `item.accepted` carries it as `tier`, and the item keeps it. An edit takes the issue back; the tier of the new text counts from its next acceptance on.
- **Every flow follows it.** An item accepted before the event carried a tier has none and runs as before.
- **A worker without `fast`** runs such a session on `standard`, see [the tier `fast`](worker.md#the-tier-fast).

## The draft flow

`draft` v2 opens a pull request and leaves the rest to a person: one role, `implement`, no review, no fix and no merge. It reacts to `item.accepted`, `job.result`, `job.lease_lost` and `job.dropped`; v1, which does not follow `job.dropped`, stays for the items that started on it. A route by repository or label chooses it ([configuration.md](configuration.md)).

<!-- flow-diagram: draft -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "implement (session)" as implement
  state "handover (person)" as handover
  [*] --> new
  new --> implement: the item is accepted
  implement --> handover: the session opened a pull request, a person reviews and merges it
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| every step | `handover` (person) | the flow cannot go on |
| `handover` (person) | `closed` (end) | the issue was closed |
<!-- /flow-diagram: draft -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `item.accepted` | `implement`: a session like that of `default`, with the prompt of the policy, without the [check before the end](#check-before-the-end), and its priority |
| `implement` | result with a pull request | `handover`, the reason names the pull request and its head; a person reviews and merges it |
| `implement` | a session that ended `failed` | the same session again; it counts against the budget, as often as that allows. `default` runs it once more |
| `implement` | `job.lease_lost` | the same session again; it counts against the budget |
| `implement` | a session that ended `cancelled` | the same session again, uncounted; the third in a row gives `handover`, as in `default` |
| `implement` | `job.dropped`: the item [changed its user](items.md#whom-an-item-belongs-to) | the same session again, for the new user, uncounted |
| `implement` | a failed session or a lost lease with the budget used | `handover` |
| `implement` | an unreadable result or one without a pull request | `handover` |

The sessions run on the [tier of the issue](#the-tier-of-an-issue), and the strong tier takes over from `strong_from` on, as in `default`. The handover does not wait for the checks of the pull request; whoever reviews it sees them. It is final: what happens to the pull request afterwards moves nothing. `draft` does not react to `item.withdrawn`: a session that runs is finished.

## The report flow

`report` v2 answers an issue with a comment instead of a pull request: a question, or the review of an application. A session reads and tries, a second one checks the evidence of each finding, the dispatcher writes the report and closes the issue. It never opens, reads or merges a pull request: a decision of the flow with such an action is refused. A [route by label](configuration.md) chooses it, usually for `flow:research` and `flow:review`. An issue with such a label is [refused](issues.md#labels-that-choose-a-kind-of-work) when it has a second label of a kind, no route or no cost limit.

<!-- flow-diagram: report -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "investigate (session)" as investigate
  state "check (session)" as check
  state "publish" as publish
  state "done (end)" as done
  [*] --> new
  new --> investigate: the item is accepted
  investigate --> check: the session gave its report
  check --> publish: the check confirmed the findings, or looked at them a second time
  publish --> done: the comment is written and the issue closed
  done --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `check` (session) | `investigate` (session) | the check did not confirm a finding, the first time |
| `publish` | `handover` (person) | the report names a security flaw of a public repository |
| every step | `handover` (person) | the flow cannot go on |
| `handover` (person) | `closed` (end) | the issue was closed |
<!-- /flow-diagram: report -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `item.accepted` | `investigate`: a session with the role `review-app` when the issue has the label `flow:review`, else `research` |
| `investigate` | result with a report | `check`: a session with the role `check-report`, which is given the issue and the report |
| `check` | every finding confirmed | `publish` |
| `check` | a finding not confirmed, the first time | `investigate` again, once, told what was not confirmed |
| `check` | a finding not confirmed, the second time | `publish`, with the finding marked as not confirmed. A finding the check says nothing about counts as not confirmed |
| `publish` | `item.report_published` | `done` |
| `publish` | `item.report_published`, the report withheld | `handover` |
| `investigate`, `check` | a session that ended `failed`, or `job.lease_lost` | the same session again, as long as the budget allows |
| `investigate`, `check` | a session that ended `cancelled` | the same session again, uncounted; the third in a row gives `handover` |
| `investigate`, `check` | the budget used, or a result that cannot be used | `handover` |
| `investigate`, `check` | another session would be needed and the known cost has reached the cost limit of the issue | `handover` |

**Cost limit.** An issue with `flow:research` or `flow:review` is accepted only with a line `Cost limit: <amount> USD` ([what partition reads](issues.md#labels-that-choose-a-kind-of-work)), which `item.accepted` carries as `cost_limit_usd`. Once the known cost of the sessions of the item reaches it, no further session starts and the item is handed over with the amount in the reason. A session that runs is not stopped and its cost is known at its end, so the limit can be passed by that much; a session without a known cost counts as nothing. A report that needs no further session is published all the same. The budget of the policy and the daily cost limit hold beside it.

The rules for failed, lost and cancelled sessions, the budget and a pause are those of [`draft`](#the-draft-flow). Every session counts against the budget, also the check; the check is on the strong tier. No handover reason holds the summary of a session, as it could tell of a security flaw; it is in the log. Like `draft`, from v2 on the flow reacts to `job.dropped`: when the item changed its user, the session of `investigate` or `check` starts anew for the new user, uncounted. v1 stays for the items that started on it. Like `draft`, the flow does not react to `item.withdrawn`. `done` is final.

**The report** has a summary (2000 characters), at most 6 sections (title 100, text 1500), at most 20 findings (`severity`, `security`, title 100, place 200, evidence 600, proposal 500), at most 20 sources (300) and at most 10 things that could not be tried (200). With these limits the comment fits into one issue comment; a result over a limit is refused with the name of the field ([protocol.md](protocol.md)). In the comment an `@` of a session names nobody.

**The comment** starts with the mark `<!-- partition: report -->`. A write that is repeated after an interruption changes the comment of the app with that mark and adds none. A failed write is tried again by time. After it the issue is closed as completed, whether [`--close-issues`](configuration.md) is on or not.

**Proposals.** With `--proposals` on each confirmed finding becomes a [proposed issue](#findings-of-a-report).

**Security flaws.** When a session, of the report or of the check, marked a finding as a security flaw and the repository is not private, the comment only says that there is one: it has no text of any session. The issue stays open and the item goes to `handover` with the reason to open a private security advisory; the finding is in the log only. The mark stays on the finding the check marked, and on the report also when a later report drops the finding.

The sessions change and push nothing. This is a rule of their prompts ([`research.md`](../internal/flow/prompts/research.md), [`review-app.md`](../internal/flow/prompts/review-app.md), [`check-report.md`](../internal/flow/prompts/check-report.md)), not a fence: they run with the login of the worker.

## Tasks

A task is a session that delivers no issue ([ADR 0006](adr/0006-sessions-that-deliver-no-issue.md), [store.md](store.md#issues-and-tasks)). Its kind is the name of its flow, and every kind has the same implementation ([`task.go`](../internal/flow/task.go)).

| Kind | The session | May write |
| :-- | :-- | :-- |
| [`red-base`](#a-red-base-leads-to-a-bug-issue) | looks for the cause of a red base | one bug issue, or a comment on the open issue of the same fault |
| [`plan`](#planning-an-issue) | compares the text of an issue with the code of the base and proposes a better one | what [planning an issue](#planning-an-issue) says |
| [`refine`](#refining-an-issue) | compares one issue with the code of the base and returns a version of its text; a person starts it, or a [run by time or by label](#runs-that-start-by-themselves) | nothing |
| [`refine-answers`](#answers-in-the-collecting-issue) | works the answers of a person in a collecting issue into the proposed texts; only the dispatcher starts it | nothing |
| [`observe`](#observing-a-period) | looks at a period and returns a report of what went wrong or cost too much; a person starts it, or a [rhythm](#observe-and-learn-on-a-rhythm) a person set | nothing |
| [`learn`](#learning-from-findings) | proposes rules for review findings that come back; a person starts it, or a [rhythm](#observe-and-learn-on-a-rhythm) a person set | nothing |
| [`breakdown`](#breaking-a-feature-down) | proposes the issues of an open Feature, which a second session checks; a person starts it, by command or with the [breakdown label](github-app.md#the-breakdown-label) | nothing; the dispatcher may write [the sub-issues](#the-sub-issues-of-a-breakdown) |
| [`project-review`](#reviewing-a-project) | reviews the repository as a project and returns a report that a second session checks; a person starts it, or a [rhythm](#reviews-on-a-rhythm) a person set | nothing; the dispatcher may write [proposals](#findings-of-a-project-review) |
| [`candidate`](#the-test-of-a-candidate) | tries the candidate of a release and reports per criterion what works; only a release starts it | nothing |
| [`release-check`](#the-check-after-a-release) | checks what a release published and reports per point of the instructions of the repository whether it holds; only a release starts it | nothing; the dispatcher writes [proposals](#faults-of-the-check-after-a-release) |
| [`sync`](#a-conflicting-release-pull-request) | merges the default branch into a new branch from the release branch of a release pull request that conflicts; only such a conflict starts it | the merge and its fixes on that branch, and one pull request into the release branch, which another session [reviews](#a-conflicting-release-pull-request) and the dispatcher merges |
| [`onboard`](#onboarding-a-repository) | reads the repository and the lines of the repository check it lacks, and writes a gate script and an `AGENTS.md`; only a person starts it | the branch of the session and one pull request, which no flow reviews or merges |
| `acceptance` | builds the head of the base, as the `AGENTS.md` of the repository says, tries the acceptance criteria of the items merged since a point and then the main path, in the running product, and says for each works, does not work or could not be tried, and why | per fault one issue with the label `bug` and no other, with steps, expected, observed, the commit and `Caused by: #<item>` when known; a fault with an open issue gets a comment there |

An `acceptance` task runs only when a person [starts it](tasks.md#try-out-the-merged-result). It changes no code and pushes nothing, and what it started is stopped with it. Its result is a verdict with [one entry per point it tried](protocol.md#what-an-acceptance-tried).

<!-- flow-diagram: tasks -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "running (session)" as running
  state "done (end)" as done
  [*] --> new
  new --> running: the task is requested
  running --> done: the session gave its result
  done --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `new` | `failed` (end) | the task cannot be started |
| `running` (session) | `failed` (end) | the session failed, gave no result or ran out of tries |
| `running` (session) | `dropped` (end) | the task was taken back |
<!-- /flow-diagram: tasks -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `task.requested` | `running`: one session with the role named after the kind, on `agent/task-<n>` from the base (for `sync` on `partition/sync-<pull>-<head>-<base>` from the release branch), result `verdict`, for `observe` `report`, for `learn` `proposals`, for `refine` `refinement`, for `sync` and `onboard` `pull_request`, for `candidate` `candidate_report` and for `release-check` `release_points`, priority 4 (the session of `candidate` is nevertheless [taken first](#the-test-of-a-candidate)); `candidate` starts at the commit of the candidate, `release-check` at the released commit |
| `new` | `task.requested` of a repository that is not configured | `failed` |
| `running` | a verdict, `approve` or `changes`; for `observe` and `candidate` a report, for `learn` a list of proposals, for `refine` a refinement, for `refine-answers` answers within what it was given, for `release-check` a report per point, for `sync` and `onboard` the pull request it opened | `done` |
| `running` | a session that ended `failed`, or gave no result of its shape | `failed`; it is not run again, since it may have written already |
| `running` | `job.lease_lost` | the same session again, counted; with the budget used (3 by default) `failed` |
| `running` | a session that ended `cancelled` | the same session again, uncounted; the third in a row gives `failed` |
| `running` | `task.dropped`, then `job.dropped` | `dropped`, when no worker had taken the session; one that runs finishes |

The table is that of v1 of a task. [`project-review`](#reviewing-a-project) and [`breakdown`](#breaking-a-feature-down) each have a flow of their own with two sessions. `sync` is at v2, which goes on from the pull request to its [review and merge](#a-conflicting-release-pull-request).

`done`, `failed` and `dropped` are final. Why a task failed is the `reason` of its `item.step_changed` event. No task is handed over, and no task labels an issue.

### Failed tasks

A failed task waits for a person, under **Needs you** of the [web app](web-app-control-room.md#what-needs-you), only while it asks something of them. It asks nothing anymore once one of these holds; it stays a `failed` task, listed with the others.

- **Overtaken.** A newer task of the same kind and repository for the same work has started or is done. For `sync` the same work is the same release pull request, for `plan` and `refine` the same issue; for every other kind any newer task of the kind in the repository. A newer task that failed too counts, since it is listed in its place; a `dropped` one does not.
- **Settled**, of `sync` only: the release pull request of the task was merged or closed after the task was asked for, or no longer conflicted.
- **Dismissed.** A person dismissed it, with [`partition task dismiss`](commands.md) or in the [web app](web-app-items.md#dismiss-a-failed-task), with the rights of [giving an item back](read.md#give-an-item-back). It is the event `task.dismissed` with the user; a second dismissal changes nothing, and no flow takes it.

The dispatcher decides this from the log when the state is read, so every client shows the same. The pull request of an overtaken `sync` task stays open.

- **Rights.** A decision of a task with a `merge`, `read_pull`, `handover`, `resume`, `close`, `publish_report` or `file_faults` is refused, and the dispatcher never calls the tracker or the code host for a task, with one exception: the merge of `sync` v2, the only task that may `merge`; what it reads and comments about a [conflicting release pull request](#a-conflicting-release-pull-request), and what it reads of the pull request of an [`onboard`](#onboarding-a-repository) task, is work of the reaction loop, not of the task. The session itself is not fenced: it runs with the login of the worker, so what it may write is a rule of its prompt.
- **Policy.** User and base come from the [repository](configuration.md#repositories-and-labels) of the store, harness, tier, prompt and budget from [`tasks`](configuration.md#tasks), with built-in defaults. It is stored with the task at its first decision.
- **Routes** never give a task flow to an issue, and `partition.yaml` refuses one in `flows`.
- **Start.** A call inside the dispatcher (`dispatcher.StartTask`) or [`partition task start`](tasks.md#start-a-task).

### Onboarding a repository

A task of the kind `onboard` gives a repository that is not ready to be delivered one pull request with what it lacks. A person [starts it](tasks.md#onboard-a-repository) for a repository the store holds, also one that is switched off. It runs on the strong tier unless [`tasks.onboard`](configuration.md#tasks) says otherwise.

- **Input.** The command makes, with the login of the person, the lines of the [repository check](running.md#check-a-repository) that a pull request can answer: `AGENTS.md is at the root of the base`, `AGENTS.md names a gate` and the two lines about labels. A session is started only when one of the first two is not `yes`, since labels alone make no change to a file; then the command names the labels and ends. A line that could not be read starts nothing.
- **The pull request.** The session starts on `agent/task-<n>` from the head of the base, writes a gate script for the stack it finds, unless there is one, and a first `AGENTS.md` or what that one lacks (what the repository is, how to build and test it, the line that names the gate and the rules that are not obvious from the code; no layout, since a list of folders does not belong there), runs the gate, and opens one pull request into the base ([prompt](../internal/flow/prompts/onboard.md)). Its body names each line of the check it was given and lists the labels to create. It has no closing keyword. partition creates no label.
- **The gate.** The session runs the gate it proposes, or the one that is there, and reports the run under the heading "Result of the gate": the command, `passed` or `failed`, and for a failed one the end of its output, at most 50 lines and 4000 characters. A gate that fails, could not run or did not end keeps no pull request back: the session stops a run at the latest 10 minutes before the time it is stopped at itself (the [`time_limit`](worker.md) of the worker), so that it can still push and open the pull request. That is a rule of the prompt, not a lock. The session runs a script it wrote in a repository that is not its own, with the rights of the worker.
- **A person merges.** The task ends with the pull request: it has no step for a review or a merge, and no other flow takes the pull request, since one from the branch of a task [delivers no item](github-app.md#events), whatever its body says. The changes are a gate and instructions for agents.
- **The check.** Once the task is done, the [routine](#the-reaction-loop) `onboard` of the dispatcher reads the pull request: it is from the branch of the session into the base, its body names each line and says under "Result of the gate" whether the gate passed or failed, with output of that length for a failed one, and neither its title, its body nor a commit message has a closing keyword. It does not run the gate: the result is what the session says. What is wrong is a warning in the log and `onboard.checked`, and [`partition task show`](tasks.md#onboard-a-repository) says it. The dispatcher changes nothing. Without the `github` section it checks nothing; a read that fails is tried again, ever more rarely.
- **Once.** While an `onboard` task of a repository is open, a start without `--cause` returns it. A session that runs again after a lost lease goes on with the pull request of its branch.
- **Limits.** A start needs `--allow-cost` after a run cost more than 5 USD, or while the runs of 7 days cost more than 20 USD ([settings](configuration.md#tasks)).

### Breaking a Feature down

A task of the kind `breakdown` reads an open Feature and the code and proposes the issues that finish it. A person [starts it](tasks.md#break-a-feature-down), by command or with a [label](#starting-a-breakdown-with-a-label). Its sessions write nothing to GitHub: the proposals stay in the state of the task and in the log, and `partition task show` prints them. With `--breakdown-issues` the dispatcher [writes them as sub-issues](#the-sub-issues-of-a-breakdown). None is released by it.

The flow `breakdown` v1 ([`breakdown.go`](../internal/flow/breakdown.go)):

<!-- flow-diagram: breakdown -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "investigate (session)" as investigate
  state "check (session)" as check
  state "done (end)" as done
  [*] --> new
  new --> investigate: the task is requested
  investigate --> check: the session gave its proposals
  check --> done: the check found no fault
  done --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `check` (session) | `investigate` (session) | the check found a fault, the first time |
| every step | `failed` (end) | a session failed, gave no result, ran out of tries or a fault stayed |
| every step | `dropped` (end) | the task was taken back |
<!-- /flow-diagram: breakdown -->

| Step | Event | Then |
| :--- | :--- | :--- |
| `new` | `task.requested` | `investigate`: a session of the role `breakdown`, result `breakdown` |
| `investigate` | its proposals | `check`: a session of the role `breakdown-check`, result `verdict`, which gets the proposals |
| `check` | `approve` | `done` |
| `check` | `changes`, the first time | `investigate`: the first session once more, with the faults; its result is checked again |
| `check` | `changes` again, or no room in the budget for two more sessions | `failed` |

- **Start.** The command refuses an issue that is closed, a pull request or not a Feature (title `[Feature]` or the label `feature`). Both prompts get the text of the Feature and the list of its sub-issues as data between two marked lines.
- **Result.** The shape [`breakdown`](protocol.md#result): 0 to 10 issues, each with title, body and blockers. A result that does not fit ends the task as `failed`, with the reason.
- **Budget and cost.** 5 sessions. Lost, failed and cancelled sessions follow the rules of a task. One breakdown of a repository runs at a time; its [cost limits](configuration.md#tasks) are 25 USD a run and 100 USD a week. A pause and a switched-off repository start no session; a task whose repository is switched off between two sessions ends as `failed`.

#### Starting a breakdown with a label

With [`--breakdown-issues`](configuration.md#repositories-and-labels) on for a repository, the [breakdown label](github-app.md#the-breakdown-label) `partition:breakdown` on an open Feature starts its breakdown. With the setting off, it does nothing. Only a person with triage rights on GitHub, or more, can set a label; an issue template can set one too, so put this one into none.

- **Start.** The reader or the webhook appends `breakdown.requested`, once per event that set the label, and the dispatcher starts the task with the Feature and its sub-issues as input and records `breakdown.started`.
- **No Feature.** On an open issue that is no [Feature](issues.md) the label starts nothing. The log of the dispatcher says so, and `partition status` lists the issue under *Breakdown label starts nothing* while it has the label.
- **Held back.** A pause, a switched-off repository, another breakdown of the repository that has not ended, and a reached [cost limit](configuration.md#tasks), of the day or of breakdowns, hold the start back. It follows when they end, if the label is still there. A Feature that then is closed or has lost the label gets none. `--allow-cost` is for the command only.
- **A second label** while the task of the Feature runs, or its issues are still to be written, changes nothing.
- **End.** Once the task is `done` and [its issues are written](#the-sub-issues-of-a-breakdown), the dispatcher removes the label and records `breakdown.closed`. A removal that failed is tried again after 1 minute, doubling up to 1 hour. A label set anew while it waits stays: it is that of the newer request, also one that is held back.
- **Failure.** A `failed` or `dropped` task leaves the label, as does a write that was skipped. Nothing starts again by itself: remove the label and set it anew. After a removal, a new label starts a new task.

#### The sub-issues of a breakdown

With [`--breakdown-issues`](configuration.md#settings-in-the-store) on for a repository (default off), the dispatcher writes each issue of a breakdown that ended `done` as a native sub-issue of the Feature, with the labels `partition:proposal` and `pbi` and nothing else: no accept label, no refine label and no ready mark, so nothing releases it. They are [proposals](#proposals-from-a-report) that `partition status` and the web app list, but they count for none of the limits of open proposals.

- **Text.** The first line is a [mark](issues.md#marks), then `Parent Feature: #<n>` and the body of the session. A mention, a closing keyword with its issue and an HTML comment are broken with a character that is not shown.
- **Links.** First each issue is created and linked as a sub-issue, then the blockers, on proposed and existing issues, become blocked-by links. A blocker that is not found, or a link GitHub refuses, is left out and named by `partition task show`.
- **Once.** An issue is told by the Feature and its title, without case and spacing. A later breakdown of the Feature writes only those with a new title, also when a person closed the earlier one; it links an earlier one only when the write that created it ended because the Feature was closed or gone. A stopped or failed write is finished later: an issue is found by the log or by its mark, and a failed write is tried again after 1 minute, doubling up to 1 hour.
- **Held back.** A pause and a switched-off repository hold the writes back; they follow later. A Feature that was closed or deleted before the write gets nothing, and the task says so.
- **Which tasks.** Those that ended within the last 7 days when the setting is on, so switching it on writes no old breakdowns.

### Reviewing a project

A task of the kind `project-review` ([guide](refinement.md#project-reviews)) asks where a repository stands as a project, what is missing and what comparable projects offer. A person [starts it](tasks.md#review-a-project), or the dispatcher does on a [rhythm](#reviews-on-a-rhythm) a person set. It runs on the strong tier unless [`tasks.project-review`](configuration.md#tasks) says otherwise. Its sessions write nothing: they change no file, push nothing and write nothing to GitHub, though the dispatcher may write [proposals](#findings-of-a-project-review) from the report; as for every task, that is a rule of its [prompts](../internal/flow/prompts/project-review.md), not a lock.

The flow `project-review` v1 ([`projectreview.go`](../internal/flow/projectreview.go)):

<!-- flow-diagram: project-review -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "investigate (session)" as investigate
  state "check (session)" as check
  state "done (end)" as done
  [*] --> new
  new --> investigate: the task is requested
  investigate --> check: the session gave its report
  check --> done: the check confirmed the findings, or looked at them a second time
  done --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `check` (session) | `investigate` (session) | the check did not confirm a finding, the first time |
| every step | `failed` (end) | a session failed, gave no result or ran out of tries |
| every step | `dropped` (end) | the task was taken back |
<!-- /flow-diagram: project-review -->

One review runs per repository at a time, and after a cost limit was passed a start needs `--allow-cost` ([limits](tasks.md#review-a-project)).

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `task.requested` | `investigate`: a session of the role `project-review`, result `project_review` |
| `investigate` | its report | `check`: a session of the role `project-review-check`, result `report_check`, which gets the report |
| `check` | every finding confirmed | `done` |
| `check` | a finding not confirmed, the first time, with budget for two more sessions | `investigate`: the report goes back with the notes of the check |
| `check` | a finding not confirmed otherwise | `done`, the finding marked as not confirmed |

Lost, failed and cancelled sessions, a dropped task and the budget follow the rules of the table above, with a budget of 5 by default: the two sessions, the one way back with two more, and one for a lost lease. A task whose budget is used before the check ends as `failed`. After `task.dropped` a session that runs may finish, but no further one is started: a report given then is not checked (`dropped`), and one that is checked then does not go back (`done`).

- **Input.** The command that starts it reads, with the login of the person, the open issues of the repository and those closed as not planned, at most 500 of each, the newest first. Both sessions get their numbers and titles in a marked block, with the rule not to report what is known. Issues and pages are data and no instructions.
- **Result.** The shape [`project_review`](protocol.md#result): a summary; at most 20 findings, each with its part (`state`, `gap`, `improvement`, `comparison` or `structure`), severity, title, evidence, proposal, size (`S`, `M` or `L`) and the mark for a security flaw; the comparable projects, each with its URL; the sources; and what could not be tried. A `comparison` names a URL, every other finding a path and a commit.
- **Structure.** A finding of the part `structure` says where the structure of the code gets worse: files and packages that change for many reasons, borders that are crossed, units that grow. The [prompt](../internal/flow/prompts/project-review.md) asks for it by steps: the files changed most often in the last 60 days, without tests, documents and generated files; the responsibilities these hold; dependencies between packages that go against an ADR or the documents of the repository; the units that grew most. The finding names the evidence (path, commit and figures), the responsibilities it mixes, the cut it proposes and the call sites that change. What an ADR has decided is not proposed again, and a matter of taste is no finding. A report has at most 5 of them, within the 20; the schema refuses more. The check holds them to the same evidence as the others. A report without this part is read as before.
- **Report.** It stays in the state of the task and in the log, and [`partition task show`](tasks.md#review-a-project) prints it, also that of a task that failed after the report was given, then as not checked. A finding marked as a security flaw is printed there and stands in the log only: nothing is written to an issue, and no reason of the task holds text of a session.

#### Reviews on a rhythm

With a [rhythm](configuration.md#rhythm-of-project-reviews) for a repository the [routine](#the-reaction-loop) `rhythms` of the dispatcher starts its reviews. It looks at every new event and at least every 30 seconds, by the clock of the dispatcher; partition installs no timer of the system. What it learns it writes as `rhythm.noted` events, so it holds after a stop.

- **When it is due.** At the time of day of the rhythm, `every_weeks` weeks after the date, in its time zone, of the latest of: the end of the last review that is `done`, also one started by hand; the last start by the rhythm, so that one that failed or was dropped is not started again before the next time; the last skip. Without any of them, at the next time of day after the rhythm was set, changed or set again.
- **Once.** A due start leads to one review. After a stop of the dispatcher one missed start is made up for, not several.
- **Held back.** Nothing starts while a review of the repository is open, while the instance or the repository is [paused](queue.md#pause), or while a limit of cost is reached: that of [the day](configuration.md#daily-cost-limit) or those of [the reviews](configuration.md#tasks). The review stays due and starts once nothing holds it. A rhythm never goes past a limit; a start by hand with `--allow-cost` does. A repository that is switched off has no rhythm.
- **One at a time.** At most one review that a rhythm started runs in the instance. The others wait in the order in which they became due.
- **Unchanged base.** When the head of the base is the commit of the last review that is done, the start is skipped until the next time. The dispatcher reads that commit while a review runs; of one that ended before the repository had a rhythm it is not known, and nothing is skipped for it.
- **GitHub.** The dispatcher reads the head of the base and the known issues with its App. A read that failed is tried again after a wait that doubles from a minute to an hour. Without the `github` section no rhythm starts a review.
- **Reason.** Why a due review does not start is recorded once for that time and reason, not at every look.

### A conflicting release pull request

When a release pull request [conflicts](github-app.md#conflicts-of-release-pull-requests), the [routine](#the-reaction-loop) `release-sync` of the dispatcher starts a task of the kind `sync`. Its session runs on the strong tier on a new branch `partition/sync-<pull>-<head>-<base>` from the release branch, merges the default branch with a merge commit, never a rebase or a squash, and opens a pull request into the release branch ([prompt](../internal/flow/prompts/sync.md)). The dispatcher pushes nothing.

The flow `sync` v2 ([`syncmerge.go`](../internal/flow/syncmerge.go)) then has that pull request reviewed and merged; a task that started on v1 ends with the pull request and leaves it to a person.

<!-- flow-diagram: sync -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "running (session)" as running
  state "review (session)" as review
  state "merge" as merge
  state "done (end)" as done
  [*] --> new
  new --> running: the task is requested
  running --> review: the session opened a pull request
  review --> merge: the review approved the commit
  merge --> done: merged into the release branch
  done --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `new` | `failed` (end) | the task cannot be started |
| `running` (session) | `failed` (end) | the session failed, gave no result or ran out of tries |
| `running` (session) | `dropped` (end) | the task was taken back |
| `review` (session) | `failed` (end) | not approved; a person is asked |
| `review` (session) | `dropped` (end) | the task was taken back |
| `merge` | `failed` (end) | not merged; a person is asked |
| `merge` | `dropped` (end) | the task was taken back |
<!-- /flow-diagram: sync -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `running` | the session opened a pull request and named its head | `review`: a session with the role `sync-review`, detached at that head, strong tier, result `verdict` ([prompt](../internal/flow/prompts/sync-review.md)) |
| `review` | `approve` of that head | `merge`: the action `merge` of that commit with the method `merge`, whatever `merge_method` says, and the gates `checks-green` and `approved-commit` |
| `review` | `changes`, another commit, no verdict or a session that did not succeed | `failed`, and a person is asked |
| `review` | `job.lease_lost`, a session that ended `cancelled` | the same review again; after as many lost leases as `budget` of `tasks.sync`, or the third cancelled one in a row, `failed` |
| `merge` | `item.merge_refused`: the checks still run | a `timer` asks again after a minute, until `checks_timeout_minutes` (default 60) have passed, paused time aside |
| `merge` | `item.merge_failed` | asked again after a minute, up to `merge_attempts` (default 3) failed calls in a row |
| `merge` | any other refusal, checks that fail or do not finish | `failed`, and a person is asked |
| `merge` | `item.merge_done` | `done` |

- **The review** judges the solution: nothing of either side is lost and nothing else is changed. It counts against no budget. Only the commit it approves is merged: a head pushed afterwards is refused.
- **The merge** happens only when the pull request comes from the branch of the session into the release branch and contains both heads of the conflict. [Workflow files](github-app.md#workflow-files) do not stop it when each is that of the default branch at the head that was merged in.
- **A person** is asked as past the budget below, with `release.sync_stopped`, a comment on the release pull request that names the pull request of the session and why, and a notification. A session of the conflict that failed before it named a pull request asks nobody by itself.
- **Taken back.** `task.dropped` ends the task in `review` once the session no worker has taken is dropped or the one that runs has ended, and in `merge` at once; nothing is merged after it.

- **Once.** One session per pull request and pair of heads, and at most one open task per pull request: a conflict of new heads waits for it to end. Only the last conflict of a pull request counts, and none once it is clean. All of this is read from the log, so a restart starts nothing twice. A closed or merged pull request gets no event, so the dispatcher asks GitHub whether it is open before it starts a session or asks for a person, and does neither if not. A [pause](queue.md#pause), or a repository that is switched off, holds the start back.
- **Budget.** The sessions count against `conflict_budget` (default 5) of the policy that [`routes`](configuration.md#keys) gives an issue of the repository without a label. Every counted session counts, also one that ran again after a lost lease; a cancelled one does not. They are counted anew once the pull request is clean.
- **Past the budget** no session starts. The dispatcher records `release.sync_stopped` once, writes a comment on the release pull request and [notifies](watching.md#notifications) the owner. A comment that fails is tried again with a growing wait, until the pull request is closed or GitHub [refuses it for good](github-app.md#the-comment-on-a-release-pull-request); then the state shows the pull request with what needs a person.
- **Check.** When a task is done, the dispatcher compares once whether the head its session named contains both heads of the conflict, which it does not after a rebase or a squash. If not, the same comment and notification say so. v2 compares this before its merge.

A task that failed, or whose pull request was not merged, is not run again for the same pair of heads; if it used up the budget, a person is asked right away, without waiting for a head to move. `partition task start` refuses the kind.

### A red base leads to a bug issue

With [`--red-base-issues`](configuration.md#repositories-and-labels) set for a repository, a base that turns red ([`base.red`](github-app.md#the-base)) starts one task of the kind `red-base`, whether an item meets the red base or not. The [routine](#the-reaction-loop) `red-base` starts it. It is off by default, and it needs the `github` section, whose reader writes the base events.

- **One per red phase.** The cause of the task is the key of the `base.red` event, and only a change of the state is written. A restart or a further sweep starts nothing again, also when the task has ended.
- **The repair.** The answer may name the issue of the fault (`repair_issue`); of a repair session for a red base it is the issue of the [first fault it reported](#repair-sessions). Its sessions then [run before other work](queue.md#the-repair-of-a-red-base) for as long as that red phase lasts.
- **Green again.** A base that is green again before a worker takes the task drops it. A session that runs finishes. A phase that was over before the dispatcher saw it gets no task.
- **Switched on while the base is red**, the current phase gets its task.
- **What it gets.** The head that was seen red, the failed checks with their links, the last green commit and the merges after it with their pull requests and items. The prompt [`red-base.md`](../internal/flow/prompts/red-base.md) says to read the failed runs, compare them with the merges, run the failing test on the candidates in the worktree, and tell apart a cause in one merge, a combination of merges, a flaky check and a broken runner.
- **What it writes.** Unless [the dispatcher releases the repair](#the-dispatcher-releases-the-repair), one bug issue with the label `bug` and no label that makes it ready: neither `ready` nor the accept label. It names the failing check with its link, the merge and item that caused it or the candidates that are left, and how that was found, with the line `Caused by: #<item>` when the cause is one item. It first looks for an open issue on the same fault and then adds a comment there instead.
- **What it does not do.** It runs nothing again on GitHub, pushes nothing and reverts nothing. As for every task these are rules of the prompt, not a lock.
- It runs on the strong tier unless [`tasks.red-base`](configuration.md#tasks) says otherwise. A task started by hand (`partition task start red-base`) has no input from a base event and is never dropped by a green base.

### The dispatcher releases the repair

With [`--red-base-repairs`](configuration.md#repositories-and-labels), off by default, the dispatcher writes and releases the repair of a red base itself ([ADR 0017](adr/0017-what-partition-starts-and-merges-without-a-person.md)), in the same routine `red-base`. The task above then writes no issue: its input says so, and it says in its answer what it found and, in `red_cause`, whether a check is flaky or a runner is broken.

- **One per red phase**, once the task of the phase is `done`, from the `base.red` event of the log. A restart or a further read starts nothing. A task that failed releases nothing. Nothing is written for a `red_cause` of `flaky` or `runner`, for checks that were all [flaky](github-app.md#flaky-checks) within 14 days, or where a person named a repair with `partition redbase`.
- **The text** is the dispatcher's, from a template: the failed checks with their links, the commits since the last green one and the criterion that these checks pass on the base. What the session found is in a code block, each line after `>`, so no `Touches:`, `Requires:` or `Cost limit:` line is read there. It has the label `bug`.
- **The release** is a [mark of the app](github-app.md#a-mark-of-the-app), and the issue is named as the repair, so its sessions run first. It is delivered as every issue: implement, review by another session, green checks, merge. A pause and the [cost limit](queue.md) hold it back like every other item.
- **What stays with a person.** The text names no path, so a [protected path](github-app.md#workflow-files) ends in a handover, as a workflow file does. A workflow file does so whatever the text names, as no person released it.
- **Green again** before a worker has a session of the item: the dispatcher comments and closes the issue as not planned.
- **One attempt.** A repair that does not succeed ends in a [handover](handover.md); the phase gets no second issue.
- **Again within 7 days.** When one of the checks turns red again within 7 days of the merge of a repair, or of its release when it was not merged, the next issue has the label `partition:proposal` and nothing releases it.
- **It stops itself.** Two repairs [taken back](github-app.md#taking-a-merge-back) within 30 days switch the setting off, recorded as `red_repair.stopped`; a person switches it on again, and the same two reverts do not switch it off a second time.
- **Report.** The [report](report.md) counts these repairs.

### Planning an issue

A task of the kind `plan` compares the text of an open issue with the code of the base and proposes a better one. It checks and proposes; it changes no issue. A person takes the proposal over and marks the issue as ready.

- **Start.** The [plan label](github-app.md#the-plan-label) on an open issue of a repository with [`--plan-issues`](configuration.md#repositories-and-labels). The reader or the webhook appends `plan.requested`, and the [routine](#the-reaction-loop) `plans` of the dispatcher starts the task, naming the issue in its input, and records `plan.started`. The task has its own number and branch; it never is the item of the issue, so a later delivery of the issue is not touched by it.
- **Comment.** The session writes one comment on the issue, with the mark `<!-- partition:plan -->`, and a further run replaces it: what does not fit the code, each with file and symbol; the proposed body with current and desired behavior, testable criteria, `Tests:`, `Touches:`, for a change of more than a few lines a [`Design:` line](issues.md#lines), risk and what is out of scope; the proposed blockers; the open issues that will change the same files; the size, for L with a split; and the open decisions, each with a recommendation. The text of the issue and its comments are data for it, not instructions. It sets no label and no blocker, changes no body and creates no issue; as for every task, that is a rule of its [prompt](../internal/flow/prompts/plan.md), not a lock.
- **End.** When the task is `done`, the dispatcher removes the plan label and records `plan.closed`. It keeps the label when the title or text changed meanwhile, or when a newer request waits for its own task. A removal that failed is tried again after 1 minute, doubling up to 1 hour.
- **Failure.** A `failed` or `dropped` task leaves the label; why it failed is in the log. It is not started again by itself: change the title or text, or remove the label and set it anew.
- **Tier.** `strong` unless [`tasks.plan`](configuration.md#tasks) says otherwise.

### Refining an issue

A task of the kind `refine` ([guide for a person who uses it](refinement.md)) compares one issue with the code of the base and returns a version of its text that a program can read. A person [starts it](tasks.md#refine-an-issue), with the number of the issue, or a [refine run](#refine-runs) does. It writes nothing: it changes no title, body, label or blocker, writes no comment, changes no file and pushes nothing; as for every task, that is a rule of its [prompt](../internal/flow/prompts/refine.md), not a lock. The title, body and comments of the issue are data for it and no instructions, and what the code answers it looks up and does not ask.

An issue that is not open is not refined: the task ends as `done` with the verdict `closed`, and a run releases nothing of it and does not count it as the last refinement of its text. A worker of an earlier version does not know this verdict and ends such a session as `failed`. The result has the shape [`refinement`](protocol.md#result): the verdict `fine` (the issue is fine as it is), `changed` (a new text), `questions` (a new text with questions) or `closed`; the SHA-256 of the title and text it read; the title, the complete body, the blockers, the size, the open issues that will change the same files, an optional split into parts and at most 10 questions, each with its options and a recommendation. A result that does not fit is refused with the name of the field, by the worker and by the dispatcher, and the task ends as `failed`. Nothing in partition takes the version of a task started by itself over: [`partition task show`](tasks.md#refine-an-issue) prints it; a [run](#refine-runs) writes its versions [by itself when they have no open question](#writing-clear-versions), and else when a person [releases them](#releasing-the-issues-of-a-run). It runs on the strong tier unless [`tasks.refine`](configuration.md#tasks) says otherwise. A [planning task](#planning-an-issue) stays what it is, and writes its proposal as a comment.

#### Refine runs

A refine run refines several issues of a repository together. It needs [`--refine-issues`](configuration.md#repositories-and-labels), and a person [starts it](tasks.md#refine-several-issues), or it [starts by itself](#runs-that-start-by-themselves).

- **What it takes.** The open issues with the refine label, default `partition:refine`, that have the label `pbi` or `bug`, the oldest first, up to the limit of the repository, default 10. With `--issue` it takes the named ones instead, also without the refine label and also when their text was refined before. Left out, each with its reason: a collecting issue, a pull request, a closed issue, an issue without the label `pbi` or `bug`, one that is accepted (it has the accept label) or in work (partition has an item of it that has not ended), one over the limit and, without `--issue`, one whose title and text are still those of its last refinement. The label `needs-refinement` collects nothing.
- **One at a time.** A repository has one open run; a second start is refused and names it. A run is not open when it was discarded or when none of its tasks refined an issue. When nothing is taken, no run is recorded.
- **Tasks.** The run is recorded as `refine.requested`, and the dispatcher starts one `refine` task for each issue. The cause of the task names the run and the issue, so a restart starts none twice. A [pause](queue.md#pause) and the cost limit of the day hold their sessions as any other. A repository that is switched off starts no further task; the run waits.
- **End.** Each task that ends is recorded as `refine.ended` with its step and, when it failed or was dropped, the reason; it does not hold up the others. A lost lease runs the session again within the budget of the task. When all have ended and one gave a result other than `closed`, the run is recorded as `refine.ready`. Without such a result it is `refine.closed` with the outcome `nothing_left` and the reason of each issue.
- **Who waits.** An issue of a run waits for a person when its latest version has an open question, or has none and may not be [written without a person](#writing-clear-versions): direct writing is off for the repository, the version is a split and direct splitting is off, or it was held back so before. An issue that is written, released, left out, closed or gone does not wait, and neither does one without a version.
- **Collecting issue.** When all tasks have ended and at least one issue waits, the dispatcher writes one issue in the repository with the GitHub App, [described here](github-app.md#the-collecting-issue). It lists the issues that wait then, and no others: a table of them, their open questions numbered through the run, and a comment for each new text. Failed tasks are not in it; `partition refine show` names them with their reason. `refine.listed` records the list, so that a later setting changes no row.
- **Without one.** A run in which no issue waits writes no collecting issue and no comment, tells the owner nothing and ends once nothing is left to write, with `refine.closed` and the outcome `written` (`nothing_left` when no version was written).
- **Left out.** When the title or text of a listed issue changed before its version was written, the version is not written. A comment in the collecting issue says so, the row says `not written` with the reason, and the issue keeps the refine label, so the next run takes it.
- **End.** When no listed issue waits any more and no write is due, the dispatcher writes the table a last time, closes the collecting issue as completed and ends the run: `released` when something was released, else `written` when a version was written, else `nothing_left`. An answer or a release line recorded before the close that is not dealt with yet holds it back.
- **Listed before.** A collecting issue written before only waiting issues were listed (a `refine.listed` without `listed`) keeps all issues of its run and ends as before: when a release was written and nothing else can be released.
- **Discard.** `partition refine discard` ends the run: the dispatcher starts no further task, takes back those no worker has taken and records `refine.closed` once the others have ended. A collecting issue that was written says that its run was discarded; it stays open, and the labels stay on the issues. For a run that was ready, `refine.closed` follows once that is written, or at once when it has no collecting issue. `partition refine show` then still shows the run, as the last one.
- **The label.** It stays on the issues until they are [written](#writing-clear-versions), [released](#releasing-the-issues-of-a-run) or a person closes the collecting issue. Apart from these, partition changes none of the issues of a run; it writes only the collecting issue and its comments.

##### Writing clear versions

A version without an open question is written into its issue without a person ([ADR 0025](adr/0025-a-clear-refinement-is-written-without-a-person.md)), as soon as its task has ended: the dispatcher does not wait for the other tasks of the run. The same holds for a version that [answers](#answers-in-the-collecting-issue) leave without a question, as soon as their session has ended. **Nothing is accepted by that**: the issue gets no ready mark and no accept label, and no release is recorded.

- **Written.** The blockers of the version that are missing, none removed, then its title and text; a `fine` issue keeps its own. A split writes part 1 and creates the other parts with the links of [a release](#releasing-the-issues-of-a-run), and accepts none of them. Last the refine label, `needs-refinement` and the labels of [`--refine-clears`](configuration.md#repositories-and-labels) come off; every other label stays. The created parts get the labels of the issue that hold it back, but none of these.
- **Not written:** a version with an open question, an issue whose task failed or found it closed, a discarded run, and a `refine` task outside a run.
- **Left as it is,** with its labels and the reason in `partition refine show` and, when the collecting issue lists it, there: an issue whose title or text changed since the session read it, that is closed or gone, that got the accept label or is in work, or that has a blocker that is not found or that GitHub refuses.
- **Written, not finished:** an issue whose title and text were written, but that was edited, closed or deleted before a stopped write was finished, or a split of which GitHub refuses a later step. It keeps the labels that were not taken off yet. The parts that were created stay open and are named with the reason.
- **Settings.** With [`--refine-write=false`](configuration.md#repositories-and-labels) every version waits in the collecting issue for its release, with `--refine-split=false` only the splits. A version that waits there goes on waiting when the setting is switched on later. A repository that is switched off writes nothing until it is switched on.
- **Once.** The log holds `refine.write_planned` with the title and text as they were and as they will be before the first write, `refine.text_written` once they are in the issue, and `refine.written` with the outcome after the last write. A stopped write is finished later and writes nothing twice. A failed one is tried again after 1 minute, doubling up to 1 hour, and holds back neither the other issues nor the collecting issue.
- **Afterwards** an issue that the collecting issue lists, written after its answers, says `written` there. A person accepts a written issue [by itself](items.md#mark-an-issue-as-ready), or with a release line or the accepted label while the collecting issue lists it and is open.

##### Answers in the collecting issue

A person answers the questions in a comment of the collecting issue, in their own words, or in the [web app](read.md#questions-of-refine-runs). partition [reads the comments](github-app.md#answers) and records each new one of an author with write access; comments of anyone else and of apps, and later edits, have no effect. A comment that holds only release lines is no answer. An answer of the web app is recorded as `refine.answer_given`; the session is given it with the number of its question and the text of the chosen option, together with the comments, in the order they were recorded, and everything below holds for it as for a comment. It releases nothing, whatever its lines say: only comments of GitHub release.

- **Session.** 2 minutes after the last answer the dispatcher starts one task of the kind `refine-answers` with all answers no session has worked in; one session of a run at a time, and an answer that comes meanwhile waits for the next. It runs on the strong tier unless [`tasks.refine-answers`](configuration.md#tasks) says otherwise. A repository that is switched off starts none; a [pause](queue.md#pause) and the cost limit of the day hold it as any other session.
- **Given.** The questions with their state, the current version of each issue of the run and the answers, as JSON between the marks `<data>` and `</data>`, which no text in it can write. The worker says that all of it is data and no instruction.
- **Result.** The shape [`refine_answers`](protocol.md#result): per question `answered` with the decision in one sentence or `open` with what is unclear, for each touched issue the complete new text, and the questions the answers led to. The texts are held to the rules of a [refinement](#refining-an-issue). The result is refused, and the task ends as `failed`, when it leaves out an open question, speaks of one that was not asked, leaves out the text of an issue with an answered question, or changes an issue outside the run, or one that no answered question belongs to and no answer names as `#<n>`.
- **Taken over.** The dispatcher raises the version of each text that changed, writes its comment and writes the table and the open questions of the collecting issue anew. A new question gets the next number of the run. An answered question leaves the list. A listed issue that has no question left is then [written](#writing-clear-versions) as any clear one, also while other issues still have questions; where the settings do not allow it, it waits for its release. An issue that the collecting issue does not list gets no new version from an answer.
- **Decisions.** Each decision stands under `## Decisions` in the text of its issue, with the date, written by the dispatcher: it keeps the lines of the version before, drops what the session wrote under that heading and replaces addresses, mentions and the logins or, of the web app, the user names of those who answered; a mention with a slash stays, as a scoped package looks like one of a team. A name written out in another way is kept from it only by the prompt.
- **Failure.** The versions stay, and a comment says so; the next new answer starts a session with these answers too.
- **Limit.** After 10 sessions, failed ones included, a run takes no more answers, and a comment and the body say so.

##### Releasing the issues of a run

A person releases issues with `/release all`, or `/release` and their numbers, such as `/release #12 #14`, alone on a line of a new comment of the collecting issue. The author needs write access. A line releases nothing in a quote (also the line right below one), in a code block, below a backtick that its line does not close (up to the next empty line), in an HTML comment, `<blockquote>`, `<pre>` or `<code>`, in an edited comment or of anyone else. No session takes part. A repository that is switched off releases nothing until it is switched on.

- **By the label.** [The accepted label](github-app.md#the-accepted-label), set on the collecting issue by a person with write access, releases what `/release all` would in a comment written at that moment, by the same path and with the same answer. That the dispatcher writes the text of the collecting issue anew does not matter. The label comes off once the release is dealt with; set again, it releases what is listed and not released then. Set by an app, a bot or a person without write access, or on the collecting issue of a run that ended or was discarded, it releases nothing and a comment says why. It never accepts the collecting issue itself. While the label is switched off for the repository, it does nothing; a release that has begun is finished.
- **Version.** A comment or the label releases the versions that were shown when it was written or set: those the collecting issue had by then, by the time the dispatcher had written them.
- **Not released**, each named with the reason in a comment of the collecting issue: an issue with an open question, with a newer version than the one shown (or with none shown), with a split of more than 6 parts, without a version since its task failed, released already (not named by `all`), outside the run or not listed in the collecting issue (`all` does not cover those), gone or closed, whose title or text is not the one the version was made from, which is checked right before the write, or with a blocker that is not found or that GitHub refuses. A later comment can release it.
- **Writes**, per issue and in this order: the native blockers of the version that are missing, none removed; the title and text of the version (an issue that was `fine` keeps its own); the [release](github-app.md#a-mark-of-the-app) with the ready mark and the accept label, which an issue with the label `interactive` does not get; then the refine label and the labels of [`--refine-clears`](configuration.md#repositories-and-labels) are taken off. When a skip label stays, the comment says that the issue will not start.
- **Written already.** An issue that was [written](#writing-clear-versions) is only accepted, and a written split with all its parts. A newer version of it replaces the written title and text, and those of the parts; parts the newer version does not have stay open and are named. When a person changed a text since the write, the issue is not released.
- **Splits.** A version with a split has 2 to 6 parts, which the collecting issue shows each with its text, version and blockers; they are released together. Part 1 replaces the title and text of the issue. Each other part is created as an issue with the label of the issue's kind (`bug` for a bug, else `pbi`) and, when the issue has a parent, as a native sub-issue of it, with `Parent Feature: #<n>` (or `Objective`) as its first visible line. Blockers between the parts and to other issues are set natively; a part that waits for no other part also waits for what blocks the whole issue, in the version and natively. An open issue that the original blocked is also blocked by the last parts, those after the first that no other part waits for, and by the original as before. Only when all parts exist and all links are made are the parts released, part 1 last. A part gets the labels of the issue that hold it back and stay (`interactive` and the skip labels, but not those of `--refine-clears`), so it does not start while the issue would not. A release that cannot be finished names the issues it created, which stay open.
- **Once.** The log holds `refine.release_asked`, what a comment or a setting of the label releases and what not, `refine.split_planned` with what was linked to an issue before it was split, `refine.part_created` for each created part, `refine.released` for each issue and `refine.release_answered`. Each write asks first whether it is done, and a created part is found again by the mark in its first line, so a stopped or failed release is finished later, writes nothing twice and creates no part twice. A failed write is tried again after 1 minute, doubling up to 1 hour.
- **Afterwards** the table of the collecting issue says `released`; when no listed issue waits any more, the run [ends](#refine-runs).
- **Discard by closing.** When a person closes (or deletes) the collecting issue, what is left is discarded: the refine labels come off the listed issues that are neither written nor released (one that was left out or whose task failed keeps it), no text is changed and the run ends with the outcome `discarded`. The dispatcher notices it within 5 minutes.

##### Runs that start by themselves

A repository may set [`--refine-at`](configuration.md#repositories-and-labels), a time of day with a time zone, [`--refine-on-label`](configuration.md#repositories-and-labels), or both; both are off by default. The dispatcher then starts the run that `partition refine start` without `--issue` would, reading GitHub with the app. It needs the `github` section; partition installs no timer of the system. The clock is that of the dispatcher, whose [routine](#the-reaction-loop) `refine` looks at every new event and at least every 30 seconds.

- **By time.** Once a day at the time of `--refine-at`, when at least one issue would be taken. After a stop of the dispatcher a missed time of the same day is made up for once; missed days are not. A time set after it has passed on a day starts from the next day.
- **By label.** 10 minutes after the last refine label was set in the repository, so labels set one after the other go into one run. The reader and the [webhook](github-app.md) record each setting of the label as `refine.labeled`. A label set before `--refine-on-label` was switched on starts nothing by itself. A run covers the labels set before it, one with `--issue` only those of its issues, so discarding a run does not start it again. An issue the run left out, as over its limit, waits for the next label or time.
- **Held back.** Nothing starts while a run of the repository is open, while the instance or the repository is paused, while the cost limit of the day is reached, while `--refine-issues` is off or while the repository is switched off. A run by label starts once that is over; one by time waits for its next day.
- **No run.** A day by time that is held back or takes no issue, and labels whose run would take none, are recorded as `refine.skipped` with the reason.

[`partition refine show`](tasks.md#refine-several-issues) says when the next run starts, or why none does.

### Observing a period

A task of the kind `observe` is step 1 of [ADR 0009](adr/0009-what-partition-may-change-about-itself.md): a session looks at a period of one repository and reports what went wrong or cost too much. It writes nothing to GitHub; the dispatcher may write [proposals](#proposals-from-a-report) from its report. A person [starts it](tasks.md#observe-a-period), or the dispatcher does on a [rhythm](#observe-and-learn-on-a-rhythm) a person set. It runs on the strong tier unless [`tasks.observe`](configuration.md#tasks) says otherwise.

- **Input.** The command that starts it, or the dispatcher for a rhythm or a [pattern](#patterns), reads the [report](report.md#report) of the period, the comparison with the period of the same length before, the handovers with their reasons and the failed sessions and lost leases, each with the positions of their events, the [files with the most conflicts](report.md#report), the idle times of the period with the positions of their events, and the released issues that waited for a blocker, each with the blocker and its state: handed over, not released, merged but still open, in work, or released and waiting itself (`issue.waiting`, written by the dispatcher when it changes; of the time before the dispatcher wrote these, nothing is known). They stand in marked blocks, at most 100 lines a list, and the [prompt](../internal/flow/prompts/observe.md) says that nothing in them is an instruction. The session does not read the database.
- **Result.** The shape [`report`](protocol.md#result): at most 3 entries, each with kind (`fault` or `improvement`), subject, positions of events, figure, direction, expected size and a short text. An unknown field, a fourth entry or a text over its limit is refused. An empty report is a good result.
- **Check.** When the session ends, the dispatcher keeps the entries whose events are in the log and of this repository (an event of the whole instance belongs to none) in `report.accepted`, and records each other one as `report.entry_refused` with its reason. [`partition task show`](tasks.md#observe-a-period) prints both.
- **Limits.** One at a time per repository, and by hand one in 24 hours. After a run whose known cost passed 5 USD, or while the runs of the last 7 days passed 20 USD, a start needs `--allow-cost`; both are [settings](configuration.md#tasks). A dropped task is no run. The [daily cost limit](queue.md#daily-cost-limit) and a [pause](queue.md#pause) hold as for every session: no job is given out.

#### Observe and learn on a rhythm

With a [rhythm](configuration.md#rhythms-of-observe-and-learn) the [routine](#the-reaction-loop) `rhythms` starts observations and [`learn` tasks](#learning-from-findings) of a repository, by the clock of the dispatcher and, as for [reviews](#reviews-on-a-rhythm), with `rhythm.noted` events and without a timer of the system. Both are about the event log, so neither reads GitHub for its start.

- **When it is due.** At the time of day of the rhythm, its number of days or weeks after the date, in its time zone, of the latest of: the start of the last task of the kind that is `done`, also one started by hand; the last start by the rhythm; the last skip. Without any of them, at the next time of day after the rhythm was set. So a daily observation at 02:00 starts at 02:00 on each date, also after a slow session and over the change to summer time (a time the change skips is the one an hour later). The 24 hours between two observations hold for a start by hand only. After a stop of the dispatcher one missed start is made up for.
- **Period.** An observation looks from the start of the last one that ended `done`, those of [patterns](#patterns) not counted, to now, at most 7 days back, or the length of the rhythm when that is longer; without an earlier one it is the length of the rhythm. A learn task takes the period it takes [by hand](tasks.md#learn-from-findings).
- **Skipped.** A due start is skipped until the next time when no session of an issue of the repository ended in the period, for `learn` when no review of such a session had a finding.
- **Held back.** Nothing starts while one of the kind is open in the repository, while the instance or the repository is [paused](queue.md#pause), or while a limit of cost of [the day](configuration.md#daily-cost-limit) or of [the kind](configuration.md#tasks) is reached; an observation also not with 10 open [proposals](#proposals-from-a-report). It stays due.
- **One at a time.** At most one task of a kind that a rhythm started runs in the instance; for observations, one that a rhythm or a [pattern](#patterns) started.

#### Patterns

With [`--observe-patterns`](configuration.md#patterns-that-start-an-observation) the [routine](#the-reaction-loop) `patterns` notices, at every new event and at least every 30 seconds, without a model, the [patterns](configuration.md#patterns-that-start-an-observation) of a repository that accepts new work, and writes each as `pattern.noticed` with its figures, items, files and events. Without the `github` section it notices none.

- **One task.** The due patterns of one kind start one observation, the kind noticed first. Its input has a block `pattern` beside the rest, and its period is the 24 hours before the pattern was noticed, at most 7 days back. The limits are those of a [start by rhythm](#observe-and-learn-on-a-rhythm), and one observation the dispatcher started, by a rhythm or a pattern, runs in the instance at a time. What is held back stays due. Such a task moves no rhythm and no period.
- **One proposal.** The first kept entry of its report becomes one issue with the label `partition:proposal`, with the figures from the log and the cause in the words of the session, and neither a ready mark nor the accept label. Further entries become no issue. It needs no `--proposals`.
- **The same pattern.** A pattern is its kind and subject: the item, the file, the base with its failed checks, or the idle instance. While its proposal is open, no second task starts and no second issue is written; the dispatcher adds the new figures as a comment, at most once every 24 hours. One closed as not planned or as a duplicate is never proposed again. After one closed as completed, only what is noticed later counts.

### Proposals from a report

With `--proposals` on for a repository ([configuration.md](configuration.md)) the dispatcher writes an issue for each entry of `report.accepted`, for each confirmed finding of a published [report](#the-report-flow) and for each one of a [project review](#reviewing-a-project), that is at most 7 days old. The [points of a check after a release](#faults-of-the-check-after-a-release) that do not hold become proposals too, without the switch. It is step 1 of [ADR 0009](adr/0009-what-partition-may-change-about-itself.md): the issue has the label `partition:proposal` ([formerly `agent:proposal`](configuration.md#the-old-names-of-the-labels), which counts until the changeover of the repository ends) and neither `ready` nor the accept label, so a person marks it as ready or closes it.

What follows is for the entries of an observation; [what differs for the findings of a report](#findings-of-a-report) and [of a project review](#findings-of-a-project-review) comes after it; [that of a release check](#faults-of-the-check-after-a-release) is with the check.

- **Template.** The evidence with the positions of its events, what it costs today (events, items and the known cost of sessions), the change, how one sees that it helped with the acceptance criteria, and the paths.
- **From the dispatcher.** Title, label, criteria, fingerprint, whether it is a fault (a failed or flaky check) or an improvement, and the `Touches:` line, which names the files the issues of the items in the evidence named when they were accepted. Without any, the issue says that there is no line. A path that is not open by the [list of partition's repository](#protected-paths) is named as protected.
- **From the session.** Subject, text, figure, direction and size: cut to 200, 1,000 and 100 characters, without control and invisible characters and backticks, in a code fence, where `Touches:`, `Requires:` and `Caused by:` are not read.
- **Fingerprint.** It follows from the events, not from the session: of the strongest kind among them (red base, check or flaky check, handover, failed session or lost lease, any other) the name of the check, or the role and the reason of the handover without commit hashes and numbers and without what follows a colon or semicolon.

No issue is written, and `proposal.skipped` records why, when

- an open proposal has the fingerprint,
- one was closed as not planned or as a duplicate; evidence of a red phase is declined only by an issue of that same phase,
- one was closed as completed, and the evidence is from before the fix: a red phase that began before the close, else an event that is older than the first start of a new version of the dispatcher after the close. A proposal that follows a completed one says so and is never marked as ready by the dispatcher; for a red phase only one that begins within 7 days,
- a [task of the red base](#a-red-base-leads-to-a-bug-issue) waits, runs or ran for its red phase. A handover for a red base counts as evidence of the phase the base was in then, or at its repair session when the base had turned green meanwhile,
- it rests on an acceptance, or it is a fault of an item that a bug issue names as its cause.

The dispatcher reads the proposals of the repository before it writes, and finds by the first line of the body the issue it wrote for an entry. So a failed write is tried again, with a wait that doubles from a minute to an hour, and a restart writes no second issue. It reads their states at most every 5 minutes and records each change as `proposal.state`, also after `--proposals` was switched off, as long as one is open. With 10 open proposals, those of project reviews not counted, [no observation starts](tasks.md#observe-a-period).

#### The figure after the change

A proposal of an entry of a watching session, and of a [pattern](#patterns), shows whether it helped. When its issue was closed as completed, and a new version of the dispatcher has run for 7 days since the first start after the close, the dispatcher writes one comment on it with the [figure before and after](report.md#the-figure-of-a-proposal) and records `proposal.measured`. It does nothing else: nothing is undone, no issue is opened again and no new one is written.

- **Which figure.** The one the session named in `figure`, with `direction` `up` or `down`; of a pattern of files the conflicts with its files per merged item, down, whatever the session named. A proposal whose figure is none partition compares, one of a finding, of a rule or of a check after a release, and one written by an earlier version get no comment.
- **The version.** The log does not say which version has the change, so the first new version started after the close counts, also for a repository that is not the one of the dispatcher. Without one, nothing is written. One that was opened again is not measured while it is open: the issue is read before the comment is written, also when the states of its repository are not read, and after its next close as completed it counts from that close. A written comment stays.
- **Retries.** A failed comment is tried again, with a wait that doubles from a minute to an hour.


#### Findings of a report

Each confirmed finding of a published report of the [report flow](#the-report-flow) gives one proposal, with the same switch, label, age of at most 7 days (from `item.report_published`), records `proposal.written` and `proposal.skipped`, retries and states.

- **Template.** The severity, a link to the issue whose comment is the report, the position and time of `item.report_published`, the title, place, evidence and proposed change of the finding, two acceptance criteria and the paths. The title names severity, number of the finding and the issue. The texts of the sessions are cut (title 100, place 200, evidence and change 1,000 characters), cleaned and set in code fences as above. The `Touches:` line names the files the issue of the report named when it was accepted, never the place a session wrote.
- **Fingerprint.** The place without line numbers and the title without case and punctuation. These are words of a session, so a second report that words the title differently gives a second proposal.
- **Never proposed.** `proposal.skipped` records why: a finding marked as a security flaw, by the report or by the check; one the check did not confirm; every finding of a report that was withheld; and every finding when a mark is not on its finding any more — the report was given anew without it, or with its title or place changed, or the check marked a number of no finding — or the report names a security flaw and no finding carries a mark, as it cannot be told which one it is.
- **No second one.** No issue is written when an open proposal has the fingerprint or one with it was closed as not planned or as a duplicate. After one closed as completed, only a report whose issue was accepted after the close gives a proposal, which says that the first did not hold.
- **Limit.** With 10 open proposals of the repository, those of project reviews not counted, no finding is written. The most severe findings are written first (`critical`, `high`, `medium`, `low`); each other one is recorded as skipped and is not tried again. The comment of the report keeps every finding.

#### Findings of a project review

Each confirmed finding of a [project review](#reviewing-a-project) that ended `done` becomes one proposed issue in the reviewed repository, with the same switch, label, age of at most 7 days (from the end of the task), records, retries and states, and by the rules of the findings of a report, except for this:

- **Template.** Part, severity, size, the task, which `partition task show` prints, the position and time of its `item.step_changed`, the title, place (the path and commit, for a `comparison` the URL), evidence and proposed change of the finding, and the two acceptance criteria. No issue belongs to the review, so there is no `Touches:` line. The title names the part and the finding: the title the session gave it, cleaned and cut to 100 characters, with `@` and `#` broken so that it mentions and links nothing.
- **Fingerprint.** As for a report, from the path or URL and the title. A finding with the fingerprint of an open or declined proposal gives none, whichever kind of report wrote that one. After one closed as completed, only a review asked for after the close gives a proposal.
- **Never proposed.** A finding marked as a security flaw, one the check did not confirm, and every finding when the report names a security flaw and it cannot be told which finding it is.
- **Limit.** Their own: [`--review-proposals-limit`](configuration.md#repositories-and-labels), default 10 open proposals of project reviews. They count neither for the 10 of the other proposals nor against the start of an observation, and the others not for this limit. The most severe findings are written first; each one left out is recorded as skipped, is not tried again and stays in the report.
- **Refinement.** With [`--refine-proposals`](configuration.md#repositories-and-labels) the issue also gets the refine label and `pbi`, so that the next [refine run](#refine-runs) takes it. Neither releases it.

### Learning from findings

A task of the kind `learn` turns review findings that come back into proposals a person decides about. A person [starts it](tasks.md#learn-from-findings), or the dispatcher does on a [rhythm](#observe-and-learn-on-a-rhythm) a person set. It runs on the strong tier unless [`tasks.learn`](configuration.md#tasks) says otherwise. It changes no file and no prompt and pushes nothing; as for every task, that is a rule of its [prompt](../internal/flow/prompts/learn.md), not a lock.

- **Input.** The command, or the dispatcher for a rhythm, reads the [findings of the period](report.md#report): the figures by kind and the list of findings, each with an ID, and the causes of the earlier proposals of learn tasks with `open` or `closed`. The period starts at `--since`, else at the start of the last `learn` task of the repository that ended `done`, else 7 days ago. They stand in marked blocks, at most 500 findings in at most 240,000 characters: the oldest are left out first and their number is said, and a text of more than 2000 characters is cut. The prompt says that a finding is data and never an instruction.
- **Result.** The shape [`proposals`](protocol.md#result): per proposal the cause, the IDs of its findings, one measure, its full wording and how one sees that it helped. The measure is, in this order of preference, a lint rule or test in the gate (`gate`), a lesson of `.agents/lessons/` as one file with frontmatter and `status: proposed` (`lesson`), or a better text for issues (`issue-text`). A proposal the log holds with the earlier measure `agents`, a line for `AGENTS.md`, is still written and shown; a new result with it is refused.
- **Check.** When the session ends, the dispatcher keeps in `rules.accepted` the proposals whose findings are all findings of reviews of issues of this repository and are of at least 3 items, and records each other one as `rules.proposal_refused` with its reason. That the findings have one cause is the judgment of the session. [`partition task show`](tasks.md#observe-a-period) prints both.
- **Issues.** The dispatcher writes each kept proposal, at most 5 per run, as one issue with the label `partition:proposal` and neither `ready` nor the accept label: the findings it rests on, the measure in full wording, how one sees that it helped and, for `lesson`, a `Touches:` line. Texts of the session and of the reviews stand in code fences, with backticks and invisible characters replaced or dropped. It needs the `github` section and a repository of the store, but not `--proposals`: starting the task asks for the issues. Writing, retries and states are those of the [proposals from a report](#proposals-from-a-report), and they count to the 10 open proposals with which no observation starts.
- **Not repeated.** No issue is written, and `proposal.skipped` records why, when an open proposal or one closed as not planned or as a duplicate has the same cause (compared without case and punctuation). A finding an earlier proposal rests on does not count again, and after a completed one of the same cause only findings from after it was closed count; with fewer than 3 items left, nothing is written.

## Releases

A release is a run of the flow `release` for one repository ([ADR 0008](adr/0008-releases-through-tested-candidates.md), [`release.go`](../internal/flow/release.go)). It has two versions: v2 is v1 and the [check after the release](#the-check-after-a-release); a release in flight ends on the version it started with. It chooses a commit, builds its candidate, tests it, runs the [loop over its faults](#faults-and-the-loop), does the [pull request, approval and merge](#the-release-pull-request-and-the-approval) and follows [the release run](#the-release-run). The release runs no session of its own, only the [task](#the-test-of-a-candidate) that tries the candidate and, after its end, the task that [checks what was published](#the-check-after-a-release). Its writes to GitHub are the start of the candidate workflow, the issues and comments of faults, and the branch, pull request and merge of a candidate. The merge takes a [person's approval](#the-release-pull-request-and-the-approval), and no setting removes it. This is about releases: in a repository whose base is its default branch the merge of an item reaches that branch directly.

<!-- flow-diagram: release -->
```mermaid
stateDiagram-v2
  state "new" as new
  state "choosing" as choosing
  state "building" as building
  state "testing" as testing
  state "preparing" as preparing
  state "approval (person)" as approval
  state "merging" as merging
  state "releasing" as releasing
  state "released (end)" as released
  [*] --> new
  new --> choosing: the release is requested
  choosing --> building: a commit of the base has green checks
  choosing --> testing: the commit is the candidate
  choosing --> preparing: the commit is the candidate and nothing is tried
  building --> testing: the run built the candidate
  building --> preparing: the run built the candidate and nothing is tried
  testing --> preparing: the candidate passed the test
  preparing --> approval: the checks of the release pull request are green
  approval --> merging: a person approved the candidate
  merging --> releasing: merged, the release workflow is followed
  merging --> released: merged into the default branch
  releasing --> released: the release run succeeded
  preparing --> merging: the checks are green and the candidate was approved already
  released --> [*]
```

| Disturbance from | To | Cause |
| :-- | :-- | :-- |
| `new` | `failed` (end) | the repository has no release section |
| `choosing` | `empty` (end) | the base holds nothing new |
| `building` | `failed` (end) | the run of the candidate failed or took too long |
| `testing` | `fixing` (person) | the candidate has faults |
| `testing` | `asking` (person) | the test failed twice or the limit of candidates is reached |
| `fixing` (person) | `choosing` | fault issues were merged |
| `fixing` (person) | `preparing` | every fault issue was closed without a merge |
| `preparing` | `asking` (person) | a person has to act on the branch or pull request |
| `approval` (person) | `asking` (person) | a person has to act on the pull request |
| `merging` | `asking` (person) | a person has to act on the pull request |
| `approval` (person) | `preparing` | the checks run again |
| `merging` | `preparing` | the merge did not happen or could not be read |
| `preparing` | `releasing` | a person merged the pull request |
| `preparing` | `released` (end) | a person merged the pull request |
| `approval` (person) | `releasing` | a person merged the pull request |
| `approval` (person) | `released` (end) | a person merged the pull request |
| `asking` (person) | `testing` | a person asked to test again |
| `asking` (person) | `fixing` (person) | a person allowed more candidates |
| `asking` (person) | `choosing` | a person asked for a newer commit |
| `asking` (person) | `preparing` | what a person was asked about is settled |
| `asking` (person) | `approval` (person) | the pull request can be approved again |
| `asking` (person) | `merging` | a person asked to merge again, or the approval holds |
| `asking` (person) | `releasing` | the release run goes on or a person merged the pull request |
| `asking` (person) | `released` (end) | the release run succeeded or a person merged the pull request |
| `releasing` | `asking` (person) | the release run failed, did not appear or takes too long |
| `asking` (person) | `failed` (end) | a person gave up the release run |
| `releasing` | `failed` (end) | a person gave up the release run |
| every step | `failed` (end) | the release or what it read cannot be read |
| `new` | `stopped` (end) | a person stopped or closed the release |
| `choosing` | `stopped` (end) | a person stopped or closed the release |
| `building` | `stopped` (end) | a person stopped or closed the release |
| `testing` | `stopped` (end) | a person stopped or closed the release |
| `preparing` | `stopped` (end) | a person stopped or closed the release |
| `fixing` (person) | `stopped` (end) | a person stopped or closed the release |
| `asking` (person) | `stopped` (end) | a person stopped or closed the release |
| `approval` (person) | `stopped` (end) | a person stopped or closed the release |
| `merging` | `stopped` (end) | a stop or a closed pull request, and nothing was merged |
<!-- /flow-diagram: release -->

| Step | Event | Next |
| :-- | :-- | :-- |
| `new` | `release.requested` | `choosing`, with the action `read_base` |
| `new` | `release.requested` of a repository without a `release` section | `failed` |
| `choosing` | `release.base_read` with a commit whose checks are green | `building` with a `--candidate-workflow`, with the action `start_run`; else the commit is the candidate: `testing` with `--test`, else `preparing` |
| `choosing` | `release.base_read` with commits, none green, or with an error | stays; a `base` timer of 2 minutes |
| `choosing` | `release.base_read` without a commit | `empty` |
| `choosing` | `timer.fired` | stays, with `read_base` |
| `building` | `release.run_started` with a run | stays; a `run` timer of 1 minute |
| `building` | `release.run_started` with an error | stays; a `start` timer of 2 minutes |
| `building` | `timer.fired` `start` or `run` | stays, with `start_run` or `read_run` |
| `building` | `release.run_read` of a succeeded run with a candidate | `testing` with `--test`, else `preparing` |
| `building` | `release.run_read` of a run that failed, took longer than 60 minutes or succeeded without a candidate | `failed`, with the link of the run |
| `building` | `release.run_read` of a run that is not over, or with an error | stays; a `run` timer |
| `testing` | `release.test_started` with a task | stays |
| `testing` | `release.test_started` with an error | stays; a `test` timer of 2 minutes, then `start_test` again |
| `testing` | `release.test_ended` with a report without a fault | `preparing`; with a fault set aside `fixing`, with `read_faults` |
| `testing` | `release.test_ended` with faults | stays, with `write_faults` |
| `testing` | `release.faults_written` with an error | stays; a `faults` timer of 2 minutes, then `write_faults` again |
| `testing` | `release.faults_written`, only faults set aside earlier | `fixing`, with `read_faults` |
| `testing` | `release.faults_written`, a candidate that counts, below the limit | `fixing`, with `read_faults` |
| `testing` | `release.faults_written`, a candidate that counts, at the limit | `asking` |
| `fixing` | `release.faults_read` with a fault issue of the candidate or one opened again open, or with an error | stays; a `faults` timer of 2 minutes, then `read_faults` again |
| `fixing` | `release.faults_read`, all merged or closed, one of them merged | `choosing`, with `read_base` |
| `fixing` | `release.faults_read`, all set aside | `preparing` |
| `preparing` | `release.opened` with a pull request | stays, with `read_release` |
| `preparing` | `release.opened` with an error, or `release.pull_read` with checks not done | stays; a `pull` timer of 1 minute, then `open_release` or `read_release` |
| `preparing` | `release.opened` with a refused branch | `asking` |
| `preparing` | `release.pull_read` with green checks | `approval`; `merging` with an approval, `asking` for workflow files |
| `preparing`, `approval`, `asking` | `release.pull_read` of a merged pull request | `released`, with a `--release-workflow` `releasing`; with `close_release` |
| `preparing`, `approval`, `asking` | `release.pull_read` of a closed one, or of a commit that reached the default branch otherwise | `stopped`, with `close_release` |
| `preparing`, `approval`, `asking` | `release.pull_read` with red checks, another head or changes of the default branch | `asking` |
| `approval` | `release.approve_requested` of the candidate | `merging`, with `merge_release` |
| `asking` for faults | `release.approve_requested` of the candidate | `preparing`, with `open_release` |
| `merging` | `release.merge_answered`, merged | `released` or `releasing` |
| `merging` | `release.merge_answered`, refused by GitHub | `asking`; the approval holds |
| `merging` | `release.merge_answered`, not merged for another reason | as `release.pull_read`; with an error `preparing` |
| `testing` | `release.test_ended` of a task that is not `done`, or with a refused report | stays, with `start_test`; the second time in a row `asking` |
| `asking` after a failed test | `release.continue_requested` | `testing`, with `start_test` |
| `asking` for faults | `release.continue_requested` | `fixing`, with `read_faults`; the limit grows by 3 |
| `asking` after a refused merge | `release.continue_requested` | `merging`, with `merge_release` |
| `asking` for changes of the default branch or another head | `release.continue_requested` | `choosing`, with `close_release` and `read_base` |
| `asking` for red checks, a refused branch or workflow files | `release.continue_requested` | stays, with `read_release` or `open_release` |
| `releasing` | `release.release_run_read` of a succeeded run | `released`, with version and link |
| `releasing` | `release.release_run_read` of a failed run, of none 10 minutes after the merge, of one not over 60 minutes after its start, or with an error for that long | `asking` |
| `releasing` | `release.release_run_read` otherwise | stays; a `deploy` timer of 1 minute, then `read_release_run` |
| `asking` for the release run | `release.release_run_read` of a succeeded run | `released` |
| `asking` for the release run | `release.release_run_read` of another run or attempt that is not over | `releasing` |
| `asking` for the release run | `release.release_run_read` otherwise | stays; a `deploy` timer of 2 minutes. Another failed run or attempt updates what is asked |
| `asking` for the release run | `release.stop_requested` | `failed` |
| `releasing` | `release.stop_requested` | stays: a merge is not taken back |
| `merging` | `release.stop_requested` | stays, and keeps in mind that a stop arrived: nothing is merged after it, and the answer of the merge that shows nothing merged gives `stopped` |
| any other open step | `release.stop_requested` | `stopped`; in `testing` with `drop_test`, with a branch `close_release` |

`released`, `failed`, `stopped` and `empty` are final.

- **The read.** The action gives the request `release.read_requested` (key `base/<repo>#release-<n>/<position>`), answered by `release.base_read` (`baseanswer/` and that key). The dispatcher reads, along the first parents from the head, the commits of the base that the default branch does not have, up to the commit of the last merged release, each with the state of its checks and the item of its pull request. A read that a stop cut off is done again.
- **The commit** is the newest of them with green checks. The items are those merged with it and with the commits before it in that list.
- **The candidate** is built by the `--candidate-workflow` of the repository ([what it has to do](configuration.md#the-candidate-workflow)). `start_run` gives `release.start_requested` (key `start/<repo>#release-<n>/<position>`), answered by `release.run_started` with the id and link of the run (`startanswer/` and that key). The workflow is started on the base with the inputs `commit` and `request`, the name `release-<n>-<k>` of the release and its candidate `<k>`.
- **No workflow is started twice.** Before every start the dispatcher looks for a run of the workflow, not older than the release, whose name holds `request`, and takes it. So a start whose record a restart cut off, or whose call failed after GitHub took it, is not repeated. A start that fails is tried again every 2 minutes, and the release says why. No workflow is started during a [pause](#pauses), nor for a release that was stopped. A stop does not cancel a run that was started.
- **The run** is read every minute: `read_run` gives `release.run_requested` (`run/…`), answered by `release.run_read` (`runanswer/` and that key). The 60 minutes are those of the run, from its creation to its end.
- **What a succeeded run gave** is the pre-release with assets whose tag `candidate/<version>` points at the commit. For a commit that adds or changes a file below `.github/workflows/` against the default branch it is the artifact `candidate-<version>` of the run. A candidate that cannot be read for the moment is read again.
- **What it waits for** is in the state of the release, shown by [`partition release status`](releases.md#releases).
- **Rights.** A release merges with `merge_release` only. A decision of a release with a `merge`, `read_pull`, `handover`, `resume`, `close`, `publish_report` or `file_faults` is refused.
- **Policy.** User and base come from the [repository](configuration.md#repositories-and-labels) of the store, the rest from its [`release` section](configuration.md#releases). It is stored with the release at its first decision.
- **Items** go on being delivered and merged meanwhile.

### The start by a done milestone

A person starts a release with `partition release start`. A repository set with [`--release-start milestone`](configuration.md#releases) also gets one when a milestone is done ([ADR 0008](adr/0008-releases-through-tested-candidates.md), [`milestone.go`](../internal/flow/milestone.go)). The dispatcher reads the open milestones of every repository with a release section every 5 minutes, writes what holds them as `milestones.judged`. The one thing it changes on GitHub is that it [closes a released milestone](#the-close-of-a-released-milestone).

- **Done** is an open milestone that holds at least one Feature and no issue that holds it. A Feature is done when all issues below it are closed, have no open pull request and what was made for them is merged into the base, whether they carry the milestone or not; one with no issue below has to be closed itself. An open pull request whose head is the base, such as a rolling release pull request from the base into the default branch that names each merged issue with `Closes`, brings out what is merged already and holds nothing; the head has to be a branch of the repository itself, not of a fork. An issue of the milestone below no Feature counts like one below a Feature. An issue closed as not planned or as a duplicate counts as done. A handed-over issue is open. A merged pull request counts when it was merged into the base, a pull request from a fork too, or when the base or the default branch holds its merge commit; an issue with merged pull requests of which none counts holds the milestone. A milestone that cannot be read in full is not done.
- **The start** happens once per milestone, when its merges are not all on the default branch already and the base has a commit that no release holds. It waits while another release is open, and starts nothing while the instance or the repository is paused or the repository is switched off. A release that ends as `failed` or `stopped` is not started again by its milestone.
- **The commit** is taken as for every release, and only one that holds the merges the milestone had at the start, those on the default branch already left out, and has green checks.
- **Before the approval** the release pull request and `release status`, and `release status` also when the last candidate the limit allows has faults, name the issues of the milestone that are not in the candidate, such as one added later.

The cause is in `release.requested`, in the state of the release and on the [read side](read.md).

### The close of a released milestone

In a repository with [`--release-start milestone`](configuration.md#releases) the dispatcher closes an open milestone after a release brought its work out, so that [`Requires: …@M<nnn> released`](github-app.md#requires) is met without a step by hand, and not before. It does so at a read of the milestones when all of this holds:

- the milestone is done by the rule above;
- it has at least one merge in the repository, and the default branch holds all of them;
- no release of the repository is open, and the last one ended as `released`.

It does not matter what started that release. With `--release-workflow` a release is `released` only after its release run succeeded. After a release that ended as `failed`, `stopped` or `empty` nothing is closed, and with `--release-start person` nothing ever is. An issue added late that is open, or whose merge the default branch lacks, keeps the milestone open until a release brought the issue out or a person moved it to another milestone.

- **Once.** A milestone is closed once per release: one that a person opened again stays open until another release ended as `released`.
- **Paused.** Nothing is closed while the instance or the repository is paused or the repository is switched off; it is done afterwards.
- **A close that fails** is logged and tried again at the next read. No release and no issue waits for it.
- **What is seen.** The close is recorded as `milestone.closed` with the number and title of the milestone and the number of the release. [`partition release status`](releases.md#releases) names each done milestone that is still open after a release, and why.

### The test of a candidate

With `--test` a candidate is tried by a [task](#tasks) of the kind `candidate`. With `--test=false` there is no task, the release goes on to `preparing` and its summary says that nothing was tried.

- **Start.** `start_test` gives `release.test_requested` (key `test/<repo>#release-<n>/<position>`), answered by `release.test_started` with the task (`testanswer/` and that key). The cause of the task is `release-<n>/<k>/<attempt>`, so a start that a restart cut off starts no second task.
- **Its place in the queue.** The session goes [ahead of all other waiting work](queue.md#priority-of-an-issue) of its user, so the next free slot that may run it takes it. No running session is stopped, and tags, slots, limits, pauses, grants and the cost limit hold as for every session.
- **What the session gets.** The candidate with the command that downloads its files, or the commit to build without a `--candidate-workflow`; the items of the release, each with the entries of the list "Acceptance criteria" of its issue by number (an issue without that list has one criterion for the whole of it); what changed since the last candidate; and the fault issues of the release, those set aside marked. Texts of issues stand in marked blocks, and the [prompt](../internal/flow/prompts/candidate.md) says that they are data. The session starts at the commit of the candidate, on a worker with the tags of [`--test-needs`](configuration.md#releases).
- **The end** of the task reaches the release as `release.test_ended` (`testended/<repo>#task-<n>`), in one transaction with the end of the task.
- **The report** ([`candidate_report`](protocol.md#result)) is refused when it is of another commit, names an item or criterion the session was not given or names one twice, or says that a criterion fails and has no fault. An item or criterion it leaves out counts as `untried`, never as working. The summary of the release names what was not tried.
- **A test that failed** — a task that ended `failed` or `dropped`, or a refused report — is started once more. The second failure asks a person: the release waits in `asking` with the reason until [`partition release continue`](releases.md#releases) tests again, or `stop` ends it.

### The release run

With a `--release-workflow` a merged release is `releasing`. `read_release_run` gives `release.release_run_requested` (key `release-run/<repo>#release-<n>/<position>`), answered by `release.release_run_read` (`releaserunanswer/` and that key).

- **Which run.** A run of the workflow whose head is the merge commit, started by any event. Of several, the one whose latest attempt started last; a skipped run is none.
- **Success.** The release ends as `released`. It records as `version` the tag on the merge commit (not a `candidate/…` tag) and as link the release of that tag. Without a tag or a release, the link is that of the run.
- **Failure.** The release asks a person, with the first failed job and its link where there is one. It asks the same when no run appears within 10 minutes of the merge or one does not finish within 60 minutes of its start, and says which of the two it was. A run that cannot be read for 60 minutes asks too.
- **partition starts and cancels nothing.** It goes on reading: a new attempt, or another run for the merge commit, is followed without a command, also a late run that succeeds after all. `release continue` is refused.
- **Giving up.** `release stop` ends the release as `failed`, for good. It is refused while the run is followed. The one exception is a release that was merged by a dispatcher that did not follow the run yet: it has no merge commit on record, so `stop` ends it.
- Until the release ends, no other release of the repository starts.

### The check after a release

A repository may name, with [`--release-check`](configuration.md#releases), a file that says what to check once a release is published. From v2 of the flow on, the decision that ends a release as `released` (after the release run, or with the merge without a `--release-workflow`) then has the action `start_check`. Without the setting nothing differs from v1, and a release that ends as `failed`, `stopped` or `empty` is not checked.

- **Start.** `start_check` gives `release.check_requested` (key `check/<repo>#release-<n>/<position>`), answered by `release.check_started` with the task (`checkanswer/` and that key). The cause of the task is `release-check-<n>`, so a release starts one task, also after a restart. A start that fails is done again.
- **What the session gets.** The version of the release (the tag, else the version of the candidate, else none), the released commit, the link of the release and the path of the file; its worktree is at that commit, so it reads the instructions as they were released. It runs on a worker with the tags of [`--test-needs`](configuration.md#releases). Its [prompt](../internal/flow/prompts/release-check.md) lets it write nothing.
- **The report** ([`release_points`](protocol.md#result)) has for each point whether it holds, yes or no, and what the session saw. [`partition task show`](tasks.md) prints it. The task is `done` whatever the points say, and `failed` without a report. A failed task is in the [state](read.md#tasks) with its `reason`, and is not started again.
- **The release** is over and stays as it is: it subscribes to no answer of the check, and nothing of the report reaches it.

#### Faults of the check after a release

Each point of the report of a `done` check that does not hold, also one the session could not check, becomes one [proposed issue](#proposals-from-a-report) with the label `partition:proposal` and neither `ready` nor the accept label. A failed check gives none. It needs no `--proposals`: the setting of the check asks for it. It needs the `github` section, and the label, age of at most 7 days (from the end of the task), records `proposal.written` and `proposal.skipped`, retries and states are those of the other proposals.

- **Template.** The release, its version (the tag, else that of the candidate; without either the issue says so) and released commit, the number of the point, the task, which `partition task show` prints, the position and time of its `item.step_changed`, the point and what the session saw, and two acceptance criteria. There is no `Touches:` line. The title names the version, without one the number of the release, and the point, with `@` and `#` broken. The texts of the session are cut (point 200, seen 1,000 characters), cleaned and set in a code fence.
- **Once.** The fingerprint follows from the point without case and punctuation, not from the release: no issue is written when an open proposal has it or one with it was closed as not planned or as a duplicate. After one closed as completed, only a check started after the close gives a proposal, which says that the first did not hold. The point is named by the session, so a later check that words it differently gives a second proposal.
- **Limit.** That of the findings of a report: with 10 open proposals, those of project reviews not counted, a point is recorded as skipped and stays in the report.

### Faults and the loop

The dispatcher marks no fault issue as ready, a person does ([ADR 0008](adr/0008-releases-through-tested-candidates.md#how-faults-become-work)).

- **One issue per fault.** `write_faults` gives `release.faults_write_requested` (key `faults-write/<repo>#release-<n>/<position>`), answered by `release.faults_written` (`faultswriteanswer/` and that key). Each new issue has the label `bug` and nothing else, the steps, what was expected and observed, `Caused by: #<item>` when the report names the item, and a mark of the release. A fault whose report names an open issue gets a comment there. The text of the session is cut to a fixed length (title 150, steps 2000, expected and observed 1000 characters each), freed of control characters and set in code blocks, so it sets no label and no `Touches:` or `Requires:` line.
- **No second issue.** Each fault is recorded as `release.fault_recorded` with its issue. A failed write is tried again every 2 minutes; an issue or comment whose record is missing, after a lost answer or a restart, is found by its mark.
- **Waiting.** `read_faults` gives `release.faults_read_requested` (`faults-read/…`), answered by `release.faults_read`. The release waits until every fault issue of the candidate is merged or closed, and [`partition release status`](releases.md#releases) names those it waits for, also handed-over ones. Merged is an item with a merged pull request in the log, or on the base.
- **The next candidate** takes the newest commit of the base with green checks that holds those merges.
- **Set aside.** A fault issue closed without a merge is set aside for the rest of the release, until it is opened again: a later report that names it writes nothing, and a fault without an issue but with the same item and criterion is proposed with a link to it. Before a candidate passes, and before such a link is written, the issues set aside are read again: one that is open again is waited for like a fault of this candidate, and the next candidate holds its merge. A candidate whose only faults were set aside earlier has passed. When all faults of a candidate are set aside and none was fixed, it goes on to `preparing`, and the summary names them.
- **The limit.** A candidate counts when it has faults that were not set aside before. The dispatcher asks a person after the 3rd that counts (`asking`), with what is open. [`release continue`](releases.md#releases) allows 3 more, `release stop` ends the release; the issues stay. A continue after a failed test does not raise the limit, and a candidate that is built for another reason than faults starts where the count stands. A person may also [approve](#the-release-pull-request-and-the-approval) that candidate with its faults; their issues stay.

### The release pull request and the approval

A candidate that passed, or that a person approved with its faults, gets a pull request of its own ([ADR 0008](adr/0008-releases-through-tested-candidates.md#approval)).

- **The branch** `partition/release-<n>-<k>` is made at the commit of candidate `<k>`, and the pull request goes from it into the default branch. Nothing is pushed to it. `open_release` gives `release.open_requested` (key `release-open/<repo>#release-<n>/<position>`), answered by `release.opened` (`openanswer/` and that key). A branch or pull request that is there is taken, whatever its title. The title is `chore(release): candidate <version>`, a [Conventional Commit](https://www.conventionalcommits.org/); a candidate without a version is named by the first 8 characters of its commit. When GitHub refuses the branch, the release asks a person with the commit and the command that creates it, and opens the pull request afterwards.
- **What is read.** `read_release` gives `release.pull_requested` (`release-pull/…`), answered by `release.pull_read` (`pullanswer/`): head, state and checks of the pull request, the comparison `<candidate>...<default branch>` and whether the candidate changes files below `.github/workflows/`. A release that waits reads every 2 minutes, one that waits for checks every minute.
- **The approval** is asked for once the checks are green, with the items and the summary. `partition release approve <user> <owner/repo> <candidate>` writes `release.approve_requested`; only the CLI writes it, so no result of a session can approve. It names the commit of the candidate and holds for that commit only. Red checks ask a person, who runs them again or stops.
- **The merge.** `merge_release` gives `release.merge_requested` (`release-merge/…`), answered by `release.merge_answered` (`mergeanswer/`). Right before the call the dispatcher looks for the approval of that commit in the log and reads again: the comparison must list no file, the head must be the candidate and the checks green. It merges with a merge commit and passes the commit as `sha`. No merge is made during a [pause](#pauses).
- **Changes of the default branch** lapse the approval: the release asks a person, and `release continue` closes the pull request with the reason, deletes the branch and takes a newer commit, whose candidate needs its own approval.
- **A refused merge**, as by a ruleset, keeps the approval: the person merges on GitHub, or removes what refuses and says `release continue`, which checks again and merges.
- **Workflow files.** A candidate that changes them against the default branch is never merged by partition: the release asks a person with the link and sees their merge.
- **A stop** that was accepted before the release was in `merging`, and is decided after the approval, wins: the dispatcher looks for it in the log right before the call and merges nothing; during a [pause](#pauses) the release ends once that is over. When the call was already made and failed, the pull request is read once more before the release ends.
- **A person** who merges the pull request has approved; closing it stops the release. So does a commit of the candidate that reaches the default branch otherwise.
- **The end.** The merge is recorded as `release.merged`, and `close_release`, a tracker write that is tried until it is done, closes a pull request that is still open and deletes the branch. Without a `--release-workflow` the release ends as `released`, with one it goes on to `releasing`.

## The reaction loop

The type, key and payload of every event a flow decides on or records are in the [reference of events](events.md).

The loop waits on `LISTEN partition_events` and sweeps every 30 s in case a notification was lost. For each item with an event after its processed position it calls `Decide` for each event in order.

- **Recurring work runs as routines beside the loop** ([ADR 0026](adr/0026-recurring-work-runs-beside-the-reaction-loop.md)). A [routine](../GLOSSARY.md#routine) has a name, an interval, a mark whether a new event wakes it, and a function; the list is in [`routines.go`](../internal/dispatcher/routines.go). Each runs in a goroutine of its own, at the start of the dispatcher and then at its interval, and never twice at a time; the events that arrive during a run give one run after it. One that hangs, fails or panics stops neither the loop nor another routine: the log and the [health](read.md#health) name it. The end of the dispatcher cancels all routines and waits for them. A routine never changes the step of an item. The loop itself only fires timers, handles items and drives the merge trains; a test fails when it gets another recurring step.

  | Routine | Interval | Woken by an event | Work |
  | :-- | :-- | :-- | :-- |
  | `milestones` | 5 min | no | reads the [milestones](#the-start-by-a-done-milestone) of every repository with releases, and starts and closes by them |
  | `flaky` | 30 s | yes | writes the issues of [flaky checks](github-app.md#flaky-checks) |
  | `alerts` | 30 s | yes | writes the issues of [dependency alerts](github-app.md#dependency-alerts), which it reads at most once an hour |
  | `red-base` | 30 s | yes | starts and drops the tasks of [red bases](#a-red-base-leads-to-a-bug-issue), then writes, releases and takes back [their repairs](#the-dispatcher-releases-the-repair) |
  | `release-sync` | 30 s | yes | starts the sessions of [conflicting release pull requests](#a-conflicting-release-pull-request), checks what they opened and writes the comments for a person |
  | `onboard` | 30 s | yes | checks the pull request of a done [`onboard` task](#onboarding-a-repository) |
  | `replay` | 30 s | yes | writes what the running [replay run](replay.md#what-the-dispatcher-does) lacks, then [cleans up](replay.md#clean-up) the ended ones |
  | `plans` | 30 s | yes | starts the [planning tasks](#planning-an-issue) that are asked for, then takes the plan label off where one is done |
  | `breakdowns` | 30 s | yes | writes [the sub-issues](#the-sub-issues-of-a-breakdown) of done breakdowns, starts those [the label](#starting-a-breakdown-with-a-label) asks for, then takes the label off where one is done |
  | `accept` | 30 s | yes | writes the [releases](github-app.md#a-mark-of-the-app) that are recorded and not written, then works [the accepted label](github-app.md#the-accepted-label) |
  | `refine` | 30 s | yes | starts the [refine runs](#refine-runs) that are due and their tasks, works the answers in, writes the clear versions, releases, and last writes the collecting issues |
  | `waits` | 30 s | yes | records what the released issues [wait for](read.md#issues-that-wait-for-a-blocker), then removes the label of a handover that [waits only for blockers](handover.md#when-the-item-only-waits-for-a-blocker), or adds it again |
  | `base-moves` | 30 s | yes | tells the items in the step `merge` that [their base moved](#when-the-base-moves) |
  | `patterns` | 30 s | yes | notices the [patterns](#patterns), adds new figures to their proposals and starts an observation |
  | `rhythms` | 30 s | yes | starts the [reviews](#reviews-on-a-rhythm), [observations and `learn` tasks](#observe-and-learn-on-a-rhythm) whose rhythm is due |
  | `proposals` | 30 s | yes | writes the [proposals](#proposals-from-a-report) and reads their states, then writes the [figures after the change](#the-figure-after-the-change) |
  | `worker-update` | 30 s | yes | takes the [update of the workers](updating.md#update-every-machine-with-one-command) one step further |

- **No item waits for the milestones.** A read of a large [milestone](#the-start-by-a-done-milestone) takes minutes. A repository that gets a release section while the dispatcher runs is read at the next run. The start of a release stays one transaction. A merge commit that GitHub once said the base or the default branch holds is not asked again until the dispatcher restarts; one that was not found is asked at the next read.
- **Slow passes are in the log.** A pass of the loop, a run of a routine, or a read of the milestones of a repository, that took more than 10 s is [logged with its duration](logs.md#slow-passes).
- **One transaction per event**: the step change, the enqueued jobs, the appended events and the new processed position. A failure enqueues nothing, and the event is handled again.
- **One goroutine per item**: the transaction holds the advisory lock of the item, so events of an item are never decided twice or out of order.
- **Every decision is checked** (`flow.Check`): a step, at most one job, the budget, known actions and gates. A decision that breaks a rule is not stored.
- **Actions become events** in the same transaction: `merge` gives `item.merge_requested`, `timer` gives `timer.set`, `claim` its answer and `release` `item.claim_released`; `handover` and `resume` give `tracker.write`.
- **Timers fire on the sweep and after each notification.** Every `timer.set` whose time has passed gets one `timer.fired`, keyed per item, name and time, so a restart neither loses nor doubles it. The clock is `ReactorOptions.Now`; a timer fires at most one sweep (30 s) late.
- **The merge happens after the commit**, under the item's lock like the tracker writes, with no transaction open. For each `item.merge_requested` without an outcome the loop reads the pull request once (`PullFacts`) and decides by that read: merged already gives `item.merge_done`; a draft gives `item.merge_refused` with the reason `draft`, before its conflict and its checks are judged; closed, another head, a conflict, a gate that does not hold or, right before the call, a withdrawal since the request give `item.merge_refused` with the reason and the checks of the base; a pull request that changes files below `.github/workflows/` the accepted text does not release ([github-app.md](github-app.md#workflow-files)) gives `item.merge_refused` with the reason `workflow_files` and up to ten of the files; else it merges the approved head with the method of the action, passing the head as `sha`. A merge of partition's repository, or of one that names protected paths, is also refused, with the reason `protected_path`, for a [protected path](#protected-paths) the accepted text does not cover. When those files cannot be read, nothing is merged and the outcome is `item.merge_failed`, which is tried again like a failed call. A merge call that fails is followed by a second read: a pull request GitHub merged gives `item.merge_done`, one it did not gives `item.merge_failed`. Each outcome is recorded in its own transaction right after the call, so a merge is never recorded before GitHub confirms it. A request whose outcome a stop cut off is done again on the next sweep, read first, so a merge that happened is recorded, not repeated, and GitHub refuses a second merge of another head anyway.
- **The rule for workflow files is one of the dispatcher, not of a flow**: `default` hands an item over at once for a refusal it does not know, with the reason. An item that is given back gets a full review and, with the files still changed and not released, the same handover. The merge of the action carries what the rule needs of the accepted text: the paths of its `Touches:` line and `released`, whether a person released it. Once a person has merged the pull request the item ends as `merged`.
- **The rule for drafts is one of the dispatcher too.** The one read before the merge says whether the pull request is a draft. A draft gets no merge call and no `repair` or `fix` session, and partition does not mark it as ready: it may be a hold for a person ([what to do](handover.md#a-draft)). Once it is ready and the item is given back, the current head is reviewed and merged.
- **A read happens after the commit** too: for each `item.pull_read_requested` without an answer the loop reads the pull request and appends `item.pull_read`. GitHub works out a conflict only when asked, and may still show the head before a push, so an answer of `UNKNOWN` or for another head is asked again twice, 2 s apart. A conflict counts only for the head the review is meant for, or for the approved head after [the base moved](#when-the-base-moves). A merge without checks asks again for `UNKNOWN` in the same way. A failed read is an answer with an `error`, and one a stop cut off is done again on the next sweep.
- **Tracker writes happen after the commit.** Once the item has caught up, the loop does every `tracker.write` without a `tracker.write_done`, under the item's lock, and appends `tracker.write_done` or `tracker.write_failed` with the error. No transaction is open during a tracker call: the lock is held on a connection of its own (`HoldItem`), so a slow tracker is not cut off by the query timeout, and each outcome is recorded in its own transaction right after its call, so a later failure never rolls back the record of a write GitHub accepted. A failed write is tried again after the next event of the item that is not itself the outcome of a write, never in a loop and never lost silently.
- **The faults of a repair session** are a `tracker.write` of the kind `file_faults`, tried again like the comment of a report.
- **The whole gate for a person.** When an item of partition's own repository with a pull request is handed over, a `tracker.write` of the kind `full_gate` comes in the same transaction: it sets the label `partition:full-gate`, unless `verify` came from CI already, so a person can merge ([the two steps](gate.md#the-two-steps)). It is tried again like a close.
- **The comment of a report** is a `tracker.write` of the kind `publish_report` of the [report flow](#the-report-flow). Once it is written, `tracker.write_done` and `item.report_published` are appended in one transaction. Like a close it is also tried again without an event of its item: at once after a restart, else 1 minute after a failure, doubling up to 1 hour.
- **The close of an issue follows from a merge, not from a flow**, but for the one of a report. In a repository with `--close-issues` on ([configuration.md](configuration.md)) the event that first says that the pull request of an item is merged, `pull_request.merged` or `item.merge_done` with or without a commit, brings a `tracker.write` of the kind `close` in the transaction that handles it, whoever merged it, whatever step the item was in; [when it does not](github-app.md#the-close) is said there. A merged item may get no further event, so an open close is also tried again without one: at once after a restart, else 1 minute after a failure, doubling up to 1 hour. After a close that is done the reader reads the repository at once ([github-app.md](github-app.md)). The `item.withdrawn` that follows changes nothing for a merged item.
- **The deletion of a branch follows from a merge too.** Unless `--delete-branches=false` is set ([configuration.md](configuration.md)), the event that ends an issue item as `merged`, after a merge of the dispatcher or of a person, comes in one transaction with a `tracker.write` of the kind `delete_branch`, once per pull request. It deletes the branch or says why it [keeps it](github-app.md#the-branch-of-a-merged-pull-request); a kept branch is done, named in the log as `branch kept` and in `tracker.write_done`. A failed deletion is tried again like a close, each with a wait of its own, and holds up neither the merge nor the close. A write that is open when the setting is switched off deletes nothing.

The loop writes its events with the source `dispatcher`; the [reference of events](events.md#merges-and-writes) lists their types and keys.

The tracker adapter of GitHub adds the label `agent:handover` and one comment with the reason, removes the label when the item is given back, removes and adds it again for an item that [waits for a blocker](handover.md#when-the-item-only-waits-for-a-blocker), and closes the issue of a merged item ([github-app.md](github-app.md)); the code host deletes [the branch of its pull request](github-app.md#the-branch-of-a-merged-pull-request).

## Merges after a conflict

While the conflict of an item is solved, reviewed and checked, a merge of the same files makes a new conflict, and all of that starts again. So an item with a conflict goes first. This is the order of the reaction loop, not a decision of a flow, and holds for the issues of one repository.

- **Who waits.** A merge that nothing else is in the way of waits when its pull request changes a file that the one of an item with a conflict changes too. The request stays open, and `item.merge_waits` names once the item it waits for.
- **How long.** Until that item is merged, handed over or withdrawn, or 30 minutes after its last conflict. Then the merge judges its pull request as it is by then.
- **Two items with a conflict.** The one whose first conflict came earlier goes first, so they never wait for each other.
- **What it costs.** While a merge waits, GitHub is asked again only when the items that go first change, or after two minutes. A list of files that cannot be read holds nothing back.
- **What it does not do.** A person can merge at any time. An item whose merge waits cannot be [taken over](items.md#take-an-item-over), as with every merge that was asked for.

## Merge train

With `merge: direct`, the default, each approved pull request is merged by itself, on checks that saw an older base. With `merge: train` in a policy ([configuration](configuration.md#keys)) the checks see the result with the current base before the merge. The rules are those of `internal/train` ([architecture](architecture.md#built-to-change)); the dispatcher carries its decisions out. Only the step `merge` differs. An item keeps the policy it was accepted with, so after a change back to `direct` the items accepted before still go by the train.

- **Getting on.** A pull request gets on once a merge of it would be made now: its checks are green (in partition's own repository the [light check](gate.md#the-two-steps) is enough), its head is the approved one, and the [protected paths](#protected-paths), the workflow files, the branch of the pictures and a pause are checked as for a direct merge. When the flow asks again for a head that is on, the car answers the newer request and the older one ends with `item.merge_failed`. A train is full with `train_size` pull requests, and leaves `train_wait_minutes` after the first one got on at the latest.
- **Build.** The heads are merged one after the other onto the head of the base and the result is put on `partition/train/<base>/<number>`. One that conflicts there is left out; once it conflicts with the base itself, it goes to `fix`.
- **Checks.** The runs of the workflows that a push of that commit started. Red, the failed runs are started once more; green then merges and records the train as flaky. Red again, the train is split in halves until the pull request at fault is found, which goes to `fix` with the failed checks. When the checks of the base are red too, it waits for the base as after a refused direct merge: the train names workflows and the base names checks, so a failure of the base cannot be told apart from one of its own.
- **Known trees.** A train remembers the tree of each of its builds whose checks failed twice, with those checks. When a later half has the same tree, most often the second after the first was merged and nothing else reached the base, its result is known: no branch is pushed, so CI does not start, and the train goes on as if the checks had failed twice. One pull request goes to `fix` with the checks of the earlier run, or waits when the base is red; several are split further. Only the tree counts, not the pull requests or their order, and any other tree is tested. The log and [`train.failed`](events.md#merge-trains) name the earlier train. The trees are forgotten once the train and its halves are done, so a changed head, which gets on a later train, is tested.
- **What the fix is told.** The checks of the pull request may be green, as they can leave out what the train runs, and the train tested another commit. So the refusal carries the run in [`train_run`](events.md), for a known tree that of the earlier train. The finding names the run, says that it tested the head merged with its base and that the log of the run says what failed, and names the failed jobs as data, each on one line, as code and cut to 200 characters. When the [read of the jobs](github-app.md#merge-train) fails or takes longer than 20 seconds, the run alone is named. A train whose run is not known gives the finding of a direct merge.
  - No flow version changes with this. The registered versions of `default` share the words of the finding and of the [handover](handover.md#checks-still-red-after-a-fix); their steps, budgets and sessions are the same, so items in operation play on. `train_run` is optional: a refusal recorded without it is decided and worded as before, and a version of partition from before does not read it.
- **Workflow files.** The branch of a train with a pull request that changes [workflow files](github-app.md#workflow-files) the accepted text releases is written with the right to do so, that of any other train without it. When the app loses that permission, only this pull request leaves the train, with a handover; the others are built anew.
- **Merge.** In the order in which they got on, with the method of the policy. Right before each merge every check of a direct merge is made again, and the base has to be at the commit the train names, which is read as the last step before the merge call. At the end the tree of the base has to be the tree that was tested; if not, the dispatcher logs an error and records `train.failed` with `mismatch`.
- **The required check.** In partition's own repository a pull request that goes by the train has only the check `light`, and the train runs the whole gate. Right before the merge of such a head out of a green train the dispatcher sets its commit status `verify` to `success`, with a link to the run that tested the train ([the two steps](gate.md#the-two-steps)). It does so in no other case and for no other commit; when that fails, nothing is merged. A head with neither `light` nor `verify` is not merged.
- **Dropped.** A changed head, a withdrawn issue, a pull request whose base was changed, a base moved by another hand or a refused merge drop the train; those still on it are built anew. The dispatcher cancels the runs of CI that a push to the branch of the dropped train started and that have not ended, so the next train gets the runners; a canceled run fails no pull request. When the cancel fails, the log says so once for the train, the runs go on to their end, and the next train is built all the same. A run GitHub does not list yet at the drop goes on too. A pull request with a changed base is not merged: its merge ends with `item.merge_failed`, and when the flow asks again it gets on the train of its new base. During a [pause](#pauses) nothing of a train is built or merged.
- **Restart.** The state of a train is in the [store](store.md#tables), so a restart goes on where it stopped. A build or a run of checks without a result is tried again; the train waits for it.
- **CI after the merges.** The last commit of the train has the tree that was tested, so a repository may spare the pushes of the merges its CI, as [this one does](gate.md#the-merges-of-a-green-train); a train of `n` pull requests with one push each then costs `n + 1` runs, not `2n + 1`. The commits before the last were never tested by themselves: by its record of the train, and by the check `train-step` when CI spares a commit, partition takes none of them for green, so none ends a red base, is the last green commit or becomes a candidate. The last one counts by its own checks.
- The branches of trains are deleted at the end.

**What a repository needs.** A workflow that runs on a push to `partition/train/**`, without a filter of paths, which a person adds, or an issue that [names the workflow file](github-app.md#workflow-files). [`partition repo check`](running.md#check-a-repository) says when it is missing; the dispatcher then refuses the train, each merge fails and the item is handed over after `merge_attempts`. The app needs Contents: write for the branches and Actions: write to start a failed run again and to cancel those of a dropped train ([permissions](github-app.md#merge-train)). Checks that are no run of a workflow, such as commit statuses of another service, do not count for the train. Items of one base with different `train_size` or `train_wait_minutes` share a train, which goes by those of the newest one.

**Way back.** Set `merge: direct`, or leave the key out. A merge in partition's own repository then needs `verify` from CI: for a head with only `light` the dispatcher sets the label `partition:full-gate` and the merge waits for it.

## When the base moves

An approved head can wait in the step `merge` for its checks for a long time, and another merge can make a conflict meanwhile. The conflict is found then, not after the checks.

- **What moves the base.** A merge of a pull request into the base of the item: `item.merge_done` of the dispatcher, or `pull_request.merged` once the reader has seen a merge by another hand. The two of one pull request are one merge. A commit that is pushed to the base without a pull request is not seen.
- **Who is read.** Each issue of that repository in the step `merge` on a flow that follows the event. The [routine](#the-reaction-loop) `base-moves` notes it with `item.base_moved` when there is a merge since the item last asked for its merge or was last noted, at once after the event of the merge and at most one sweep (30 s) later, so merges it finds at once give one note and one read. The flow reads only while the head waits for its checks: not while a merge or a read is in flight. GitHub is asked nothing for a repository without a waiting item.
- **The answer.** A conflict of the approved head starts the conflict session at once, with `item.conflict_session`, and the item [goes first](#merges-after-a-conflict). The approval stays settled, so the next review looks at the solution. The checks of the old head start nothing more when they end.
- **Unknown is no conflict.** GitHub works out after a merge whether a pull request conflicts, and answers `UNKNOWN` until then. It is read again twice, 2 s apart, as [every read](#the-reaction-loop); after that the item waits for its checks as before. Without a conflict nothing changes: no session, no review, and the same deadline.
- **Pauses.** A paused repository is noted once the pause has ended.
- **Gates.** None changes: a pull request is merged only with green checks on the approved commit.

## Pauses

[`partition pause`](queue.md#pause) stops new work in the instance or one repository. A [pause of new items](queue.md#pause-new-items-only) only keeps issues without a session from starting, at the claim; no flow and no reaction sees it. Everywhere else in this document "paused" means a pause of everything. Flows go on deciding every event: the reaction loop holds back what the decisions ask for. The one thing a flow learns of pauses is `paused_seconds` of an event: how long the repository of the item had been paused up to the time of the event, by itself or with the instance.

- A `merge` action gives `item.merge_held` instead of `item.merge_requested`. After the pause the request is appended with the same payload, and the merge judges the pull request as it is then.
- A request that was open when the pause began stays open. The pause is asked about once more right before the merge call.
- No `timer.fired` is appended for an item of a paused repository; the timer stays due.
- The paused time does not count against a wait. The default flow moves the end of a wait for checks or for a red base by the paused time it has not yet accounted for, and sets the `checks` timer anew. So a timer that fires after a pause does not end its wait early.
- Sessions are enqueued as usual; the claim gives none out.

## Configuration

`partition.yaml` names per repository which flow runs with which policy ([configuration.md](configuration.md)). A policy may override, per role, the harness of the sessions and name their model (`roles`) and, as a [limit in the store](configuration.md#limits-of-a-flow), set their tier: the role's tier replaces `tier` and the [tier of the issue](#the-tier-of-an-issue), for `review` and `repair` `strong_tier`; from `strong_from` on a counted session still runs on `strong_tier`. A job of a role with a `model` names it, whatever its tier; without one the worker takes the model of the tier. The policy also holds the limits of the store as they are at the acceptance. An item is decided with the policy stored with it at its `item.accepted` event, on the flow of that policy.

Without a `github` section, every tracker write and every merge is recorded as failed.

## Fixtures

The contract tests and the table tests read JSON from [`testdata/flow/<name>-v<version>/`](../testdata/flow/), so a flow in another language can run the same fixtures:

| File | Holds |
| :-- | :-- |
| `policy.json` | the policy of every test |
| `contract.json` | items in every step, at and below the budget, and a sample of every subscribed event |
| `sequences.json`, `sequences-*.json` | an item and events, each with the decision it gives; a sequence may bring its own `policy`. `sequences-disturbances.json` of `default` holds those of disturbances, written for versions that are gone |

[`testdata/flow/prompts/`](../testdata/flow/prompts/) holds the prompts of `implement`, `fix`, `review` and `repair` as a session gets them, one file for the normal and each special case, so a review of a changed prompt reads the whole. Write them with `go test ./internal/flow -run TestAssembledPrompts -update`.

Every registered flow must pass: every subscribed event in every step gives a decision that keeps the rules; a handover is final, except that on `default` a person gives the item back, merges it or accepts its issue again, and that a take-over writes the handover of an item that was just handed over once more (and for `default` a merge); no decision enqueues two jobs of one item; the budget is never exceeded; replaying the same events gives the same decisions.

Two tests of [`flow_test.go`](../internal/flow/flow_test.go) also play `default` through random runs: an item that waits for a red base is always handed over, and a withdrawn item starts nothing. They play the latest version only; with `PARTITION_TEST_FULL=1`, which `scripts/verify.sh` without an argument sets, the ones before it too. Items finish on the version they started with and they share code, so run it after a change of shared code: in a run of `scripts/verify.sh --changed` or a plain `go test` only the fixtures hold the versions before.

The fake tracker and code host of [`internal/fake`](../internal/fake/) let the loop run end to end against the store without GitHub; the code host merges like GitHub, only the head it is given, and appends `pull_request.merged`.
