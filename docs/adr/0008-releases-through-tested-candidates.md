# ADR 0008: Release candidates are built, tested and released by a flow of their own

- Status: Accepted
- Date: 2026-12-22
- Issues: #103, #216, #397, #867
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0006](0006-sessions-that-deliver-no-issue.md)

## Context

partition ends with the merge into the base of a repository. From there a person opens the release pull request, waits for green checks while further merges move its head, merges it and watches the release run. Nobody uses the merged result before it reaches its users.

The owner asked on 2026-12-22 for a loop: build a candidate, test it, turn its faults into issues, deliver them, build the next candidate, release when one passes.

Facts that shape the decision:

- The release pull request has the base as its head, so every merge moves it.
- A release is a merge commit on the default branch (`main` below), and its tag is on that commit. So the tag of the last release is not an ancestor of the base.
- GitHub starts a workflow by `workflow_dispatch` for a branch or a tag, not for a bare commit, and only when the workflow file is on the default branch. The answer holds the id of the run.
- The GitHub App of partition reads Actions and does not ask for the `workflows` permission ([github-app.md](../github-app.md)).
- To publish a release on a commit that adds or changes a file below `.github/workflows/` against the default branch, a token needs the `workflows` permission, and the `GITHUB_TOKEN` of Actions cannot get it ([Create a release](https://docs.github.com/en/rest/releases/releases#create-a-release)).
- A ready mark counts only from an owner, member or collaborator with write access, which the app is not.

## Decision

A release is a run of a flow `release` for one repository. It is decided like the flow of an item: pure decisions over events, stored with their version. It takes one commit of the base, has the workflows of the repository build it as a candidate, has a session try the candidate, turns its faults into issues and, once a person approves, merges that commit into `main`.

Items go on being delivered and merged meanwhile. Their flow does not change.

### What stands for a release

| Option | For | Against |
| :-- | :-- | :-- |
| **A third kind `release` beside `issue` and `task`** | event log, reactor, jobs and timers are used as they are; `merge` and writes stay forbidden to tasks | one more migration; every query by kind gets a third case |
| A kind of task | no migration | a task flow has one session and may not merge (ADR 0006) |
| Tables of its own | items stay untouched | event log and reactor exist twice |

**Decision:** the kind. A release is written `owner/repo#release-<n>`, with numbers from a sequence of their own. One release per repository is open at a time.

### Start

| Option | For | Against |
| :-- | :-- | :-- |
| **A person asks** (first) | no release, and no cost of a test, that nobody wants | merged work waits until somebody asks |
| **A milestone is done** (later, without a person) | work that was planned together is released together, as soon as it is there | only for a repository that plans with milestones; one open issue holds it |
| A schedule | regular releases | needs a rule for an empty or unfinished base |
| A number of merged items | follows the work | counts items, not whether they belong together |

**Decision:** at first a person asks, with `partition release start <owner/repo>`. A second start returns the release that runs. Later partition also starts a release by itself when a milestone is done: by the milestone, not by the clock. Neither a schedule nor a number of items starts one. Only the start needs no person then; the approval stays with one. (Note of 2026-12-24, proposed: a [label on an issue](#note-of-2026-12-24) asks for a release too.)

#### When a milestone is done

A repository asks for this start with `start: milestone` under `release` in `partition.yaml`; without it only a person starts. The setting comes when the start by milestone is built.

- **Done** is an open milestone that holds at least one Feature, when every Feature in it is done. A Feature is done when all issues below it are closed and what was made for them is merged into the base, whether they carry the milestone or not. A Feature with no issue below it has to be closed itself. An issue of the milestone below no Feature counts like one below a Feature, so no open work of the milestone is passed over. An issue closed as not planned or as a duplicate has nothing to merge and counts as done. A closed issue whose pull request is still open does not.
- **The start** happens once per milestone, when the base has a commit that no release holds. The release takes its commit as every release does, and waits until that commit holds the merges of the milestone and its checks are green. It holds whatever else was merged by then, of other milestones too. When another release is open, partition waits for its end; a milestone whose merges that release took to `main` starts nothing more. A release that ends as `failed` or `stopped` is not started again by the milestone: a person says `release start`. A milestone that was closed starts nothing.
- **An issue added late**, before the start, holds the start like every other. After the start it neither stops nor holds the release: it is in it when it is merged before the commit of a candidate, else in the next one. The summary for the approval names the issues of the milestone that are not in the candidate, so the person can stop and start again later. The milestone starts no second release for them.
- **An issue that is handed over** is open, so its milestone is not done and nothing starts. It counts once a person has given it back and it is merged, has merged it themselves, has closed it as not planned or has moved it out of the milestone. `partition release status` names the issues that hold a milestone. A person may start a release by hand at any time, whatever a milestone lacks.
- **A repository without milestones**, or with milestones that hold no Feature, gets no start by itself: a person asks, as before.

**Note of 2026-12-26** (#867), decided by the owner: in a repository that asks for the start by milestone, partition also closes a milestone after a release brought its work out. Until then only a person closed one, and an issue with `Requires: <owner>/<repo>@M<nnn> released` waited for that step.

- It closes an open milestone that is done, when `main` holds all of its merges, no release of the repository is open and the last one ended as `released`, whoever started it. After `failed`, `stopped` or `empty` it closes nothing.
- An issue added late keeps the milestone open until a release brought it out or a person moved it to another milestone.
- One that a person opened again stays open until another release ended as `released`.
- The milestone stays the one source for the scope and the start of a release.

*Not taken:* a release issue that others are blocked by, which would be a second list of what belongs to a release beside the milestone; a close in every repository with releases, also in those that did not ask partition to work with their milestones.

### The commit

The release takes the newest commit of the base whose checks are green and that is not in a release yet. A commit is in a release once that release merged it into `main`. A release that ended as `failed` or `stopped` without a merge holds nothing: a new `release start` may take its commit again, so a build that failed for a passing reason is simply started anew. Without such a commit the release waits for the checks, and when the base holds nothing new it ends at once. The items of the release are those whose merge is between the last merged release and that commit.

### How it stays on one commit

| Option | For | Against |
| :-- | :-- | :-- |
| The release pull request has the base as head | what a person does today | every merge moves the head, checks and test are of another commit |
| No merge into the base while a release runs | one head | work stops for hours, a fix of a candidate included |
| **A branch `partition/release-<n>-<k>` at the commit of candidate `<k>`** | the head does not move; work goes on | one more branch |
| Merge the commit into `main` without a pull request | no branch | no checks, no record, refused by a ruleset that asks for a pull request |

**Decision:** the branch, one for each candidate that gets that far. It is created when the candidate has passed or a person approved it with its faults, nothing is ever pushed to it, and the release pull request goes from it into `main`. partition merges with a merge commit and passes the commit of the candidate as `sha`, so GitHub refuses when the head is another. The branch is deleted when the release ends.

**A candidate that is replaced** may have a branch and a pull request already, when `main` changed before the merge. partition then closes that pull request with a comment that names the reason, and deletes its branch, before the next candidate is chosen; the next one gets a branch and a pull request of its own. So a pull request always shows one commit, and an approval never moves to another. The log records that partition closes it, so this is not the closing by hand that stops the release.

Before it asks for the approval and again right before the merge, partition checks that `main` holds no change the candidate has not: the comparison `<candidate>...main` lists no file. Then the tree of the merge commit is the tree of the candidate. Else the release asks a person to bring `main` into the base, and goes on with a newer commit; how that candidate counts is in "Limits and what ends the loop".

A fault is fixed on the base, as every change is. The next candidate takes a newer commit, which also holds whatever else was merged meanwhile. Picking only the fixes onto the old candidate was not taken: it releases a combination that was never on the base, and it needs a person at every conflict.

**This replaces the rule of #103 that no item of the repository is in work.** A candidate holds only merged commits, so an open item is simply not in it, and with work going on there may never be a moment without one. The price: a feature delivered in part can be released. The test and the approval are what guards against it.

### Who builds

The workflows of the repository. partition builds nothing and holds no key of a registry. `partition.yaml` names per repository:

```yaml
repos:
  - repo: acme/shop
    release:
      candidate_workflow: candidate.yml   # absent: see "Without candidates"
      release_workflow: release.yml       # absent: the merge ends the release
      test: true
      faults: propose                     # or release
```

**Starting.** `POST /repos/{repo}/actions/workflows/{candidate_workflow}/dispatches` with the base as `ref` and the inputs `commit` and `request`, a name of this release and candidate. So the workflow that runs is the one on the base; a person merged every change of it. The workflow has to:

- have `run-name` contain `request`, and refuse a commit that is not on the base,
- run the gate, build the commit, and publish a pre-release that is never the latest one, with the tag `candidate/<version>` on that commit and each file with a `.sha256` file beside it,
- publish no pre-release and no tag for a commit that changes workflow files against `main`, but keep the files as described below,
- succeed when a pre-release of that commit exists already, without a second one,
- keep the job that runs the code of the commit apart from the job that may write the release.

The tag does not match the version tags of `GitVersion.yml` and `cliff.toml` of this repository; a repository with other patterns has to see to that. Notes of a candidate are taken from the range `<tag of the last release>..<commit>`, since that tag is not an ancestor of the base.

**A candidate that changes workflow files** cannot be published by the workflow: GitHub refuses the release to its `GITHUB_TOKEN`.

| Option | For | Against |
| :-- | :-- | :-- |
| **The files are artifacts of the run** | no further right and no further token | no tag and no pre-release; artifacts expire |
| A token with the `workflows` permission as a secret of the repository | one way for every candidate | a lasting key that can change workflows, held by a job beside code nobody has used yet |
| A person makes such a release | nothing to build | no test and no loop for it |

**Decision:** artifacts. The workflow uploads the files, each with its `.sha256`, as the artifact `candidate-<version>` of the run. A test that is started again after the artifacts expired fails; the person stops the release and starts a new one, which takes the same commit again.

**Finding.** partition keeps the run id of the answer. After a restart between the call and its record it looks for a run of that workflow with `request` in its name before it starts one. When the run succeeded, the candidate is the pre-release whose tag `candidate/…` points at the commit, and its files are the assets of that pre-release; for a commit that changes workflow files it is the artifact `candidate-<version>` of that run. A run that fails, does not finish within 60 minutes or succeeds without either ends the release as `failed`, with the link to the run.

**Rights.** The app needs **Actions: write**, which the owner has to accept on the installation; today it reads Actions. It is used in a token of its own for the dispatch only. The permission would also let its holder cancel, rerun and disable workflows. Contents: write and Pull requests: write, for the branch and the pull request, the app has already. It does not ask for `workflows`, and no token with that permission is stored anywhere. The artifacts of a run need no further right of the app or of the `GITHUB_TOKEN`.

**The files that are released are built again.** The release workflow builds from the merge commit on `main`: the same tree as the candidate, another version and other bytes. Publishing the files of the candidate instead was not taken: the version is built into a binary, and a release that runs today would have to change.

### The test

The release starts a task of ADR 0006 of the new kind `candidate`, with the release and the number of the candidate as its cause. It uses the way of the acceptance session of #141: it gets the items with their criteria, what changed since the last candidate and the fault issues of this release, those set aside marked as such, downloads the files, checks their SHA-256 and uses the product as a user would. A worker with the tools it needs is chosen by tags.

| Option for what the session does with faults | For | Against |
| :-- | :-- | :-- |
| It writes the issues itself, as `acceptance` does | no new result | limits and duplicates rest on the prompt |
| **It reports them, and the dispatcher writes the issues** | the dispatcher counts, checks and limits | a new result shape, and workers have to be updated first |
| A `verdict` with a text per finding | no protocol change | no item and no criterion can be checked |

**Decision:** it reports. The result shape `report` holds the commit, per item and criterion `works`, `fails` or `untried` with what was done, and per fault a title, steps, what was expected, what happened and, when known, the item, the criterion and the issue that has it: an open one, or one set aside in this release. The candidate task writes nothing to GitHub. That is a rule of its prompt, since the session has the login of the worker (ADR 0006); it runs code that nobody has used yet on that machine.

**Note of 2026-12-23** (#294): the result shape is called `candidate_report`, since `report` is taken by the watching session of [ADR 0009](0009-what-partition-may-change-about-itself.md), which has other fields.

An item that could not be tried is named in the summary and never counted as working. A test task that fails is started once more, since it wrote nothing; the second failure asks a person.

### How faults become work

The dispatcher creates one issue per fault, with the label `bug`, the steps, what was expected and what happened, `Caused by: #<item>` when known, and a mark of the release. A fault with an open issue gets a comment there. The log records which issue belongs to which fault of the release, for both.

| Option | For | Against |
| :-- | :-- | :-- |
| **Proposed: no ready mark, no accept label; the owner releases it** (the beginning) | no work that nobody saw | the release waits for the owner |
| **Released by the dispatcher, within limits** (the aim) | the loop runs without a person | a text that a session wrote starts sessions unattended |
| Released by the test session | no new code | the session that finds a fault would order its own work, without a limit that holds |

**Decision:** the aim is that partition creates the issues for faults and releases them itself, within the limits below: option B of #235. Proposing them is the beginning, and the default (`faults: propose`). The step to the aim is `faults: release`, set per repository. With it the dispatcher releases a fault only when all of this holds, and proposes every other one:

- it names an item of this candidate and a criterion that the issue of that item has, and the report says it `fails`,
- it has no open issue yet, and none that was set aside in this release,
- no fault set aside in this release has the same item and criterion,
- it is among the first 3 released for this candidate.

To release, the dispatcher sets the mark and the accept label and records `release.fault_released` with the issue and the SHA-256 of its text. The reader accepts a mark of the app only when the log holds that record; every other mark counts as before. No session sets `ready` or the accept label: the rule of ADR 0006 stands.

The next candidate starts when every fault issue of this one is merged or closed, and takes the newest green commit that holds those merges. When all are set aside and none was fixed, there is nothing new to build: the same candidate waits for the approval, and the summary names what was set aside.

**A fault set aside.** A person sets a fault aside by closing its issue without a merge that fixes it. That holds for the rest of this release, also after `continue`, and ends when the issue is opened again. Later candidates still have the fault, so the test may report it again:

- When the report names the closed issue, the dispatcher checks in the log that it is a fault issue of this release that was set aside. Then it creates no issue, writes no comment and releases nothing; the summary for the approval names the fault with that issue. This is so with `propose` and with `release`.
- When the report names no issue, but the item and the criterion of a fault set aside, it may be the same fault or another one. The dispatcher proposes it with a link to the closed issue and never releases it, so a person decides.
- A candidate whose only faults were set aside earlier has passed. Such a candidate does not count toward the limit below.

An issue closed by a merge is not set aside: when its fault comes back, it is a new fault.

### Limits and what ends the loop

| Option | For | Against |
| :-- | :-- | :-- |
| **A fixed number of candidates, then a person** | known before the start; bounds the issues released unattended; what was built and found is kept | the number is a guess; the release may wait for a person when one more candidate would do |
| A limit by cost or time | bounds what is spent | the cost of a session is known only afterwards; time passes while an issue waits for a person or a worker; says nothing about how many issues are released |
| End as `failed` at the limit | no release waits for a person | the last candidate may be good enough, and only a person can say so; a new release starts the count and the faults set aside from zero |
| No limit while the faults decrease | stops only when it no longer helps | a session finds other faults each time, so the count is no measure; many small steps release many issues unattended |

**Decision:** 3 candidates, then a person. The first finds the faults of the merged work, the second shows whether the fixes hold, and the third leaves room for one fix that did not. Faults after that suggest that a further round of the same kind may not help, and whether to release with them, go on or give up is a judgment about the product, so a person makes it.

**What counts.** A candidate counts toward the 3 when its test reports faults that were not set aside before; setting them aside afterwards does not undo that. A candidate that passed does not count. Below and in the diagram, the 3rd candidate is the one whose faults would be the third to count, however many were built.

When the 3rd candidate has faults that were not set aside, the dispatcher creates their issues as proposals and releases none of them, also with `faults: release`. A person is asked first, with what is open, and chooses:

- `partition release approve`: release this candidate with its faults; their issues stay proposals,
- `partition release continue`: allow 3 more candidates; with `faults: release` the dispatcher now releases the faults of this one, by the conditions above, and with `propose` the owner does,
- `partition release stop`: end the release; the issues stay proposals.

The same holds for the last candidate that a `continue` allowed. So with `faults: release` a release releases at most 6 issues before a person is asked, 3 for each of the first two candidates that count, and at most 9 more after each such `continue`: those of the candidate it was said for and of the next two that count.

**A candidate built because `main` changed.** When `main` holds a change of its own, the release needs another candidate although no fault asked for one. The `continue` that a person says then only goes on with a newer commit; it does not raise the limit, which only a `continue` for faults does. What the next candidate may do follows from the count:

- The candidate before it passed: it did not count, so the next one stands where that one stood. After a 3rd candidate that passed, the next is again the 3rd: when it has faults, a person is asked first and none is released, also with `faults: release`.
- The candidate before it had faults, all set aside afterwards: it counted, so the next one is one further.
- The candidate before it was the 3rd, and a person approved it with its faults: the limit is used up, and the next one takes its place as the 3rd. Its faults ask a person again. A proposal of the replaced candidate that the test finds again is a fault of the new one; a `continue` for its faults may release it, as one of the 3 of that candidate.

So the totals of 6 and 9 hold however often `main` changes, and each such candidate is built only after a person said `continue`.

Each fault issue also has the budget of an item. A fault issue that is handed over stays open and the release waits; `release status` says for which one.

A release ends as `released`, `failed` (the build failed, or a person gave up a failed release run), `stopped` (a person) or `empty` (nothing to release). A release that waits for a person does not expire.

`partition release stop` works until partition has asked for the merge, and while a person has the merge. It closes the pull request and deletes the branch; candidates and fault issues stay. After the merge it works only while a failed release run waits for a person (see "The release run"). Closing the release pull request of the current candidate by hand stops the release too; the one of a replaced candidate, which partition closes itself, does not. A person who merges a pull request from the base into `main` meanwhile ends the release as `stopped`.

### Approval

| Option | For | Against |
| :-- | :-- | :-- |
| **A person approves each release** | nothing reaches users that nobody looked at | the release waits |
| A repository may release by itself when a candidate passes | the loop needs no one | the test of a session is the only guard of `main` |
| A review or label on the release pull request | no command | a session with the login of a person could give it |

**Decision:** a person approves every release with `partition release approve <user> <owner/repo> <candidate>`, where the user is that of the repository and the candidate its version. It is refused when that candidate is not the one that waits. Candidates need no approval, since they reach nobody by themselves. A person who merges the release pull request on GitHub has approved by doing so.

The command writes to the database, as `partition item resume` does. A session that runs on `server` with access to the database could call it; that is not fenced by this decision.

The approval is asked for once the checks of the release pull request are green, with a short summary: the items, what was tried, what could not be, and the faults set aside. Red checks ask a person, who runs them again or stops.

An approval is for one commit. When `main` turns out to hold a change of its own after the approval, it lapses: the release asks a person, and the candidate of the newer commit needs an approval of its own. When a ruleset refuses the merge, the release asks a person too, and the approval holds: the person merges on GitHub, or removes what refuses and says `partition release continue`, and partition checks `main` and merges without asking for a second approval.

### The release run

After the merge partition follows the run of `release_workflow` for the merge commit and records version and link, or the failed job with its link. A merge is not taken back.

**A time limit.** The run has to appear within 10 minutes of the merge and to finish within 60 minutes of its start, as the build of a candidate has. A run that never appears (a wrong file name, a path filter, a workflow that is disabled) or does not finish counts as failed, and the question to the person says which of the two it was. partition does not cancel a run that is late; when it succeeds after all, the first way below applies.

A failed run does not end the release: it asks a person, with the failed job and its link where there is one, and stays open. partition does not run it again by itself. The person has two ways:

- **Run it again on GitHub**, or start it there when it never appeared. partition sees the new attempt, or another run of `release_workflow` for the merge commit, and follows it without a command. When it succeeds, the release ends as `released` with the version and link of that run; when it fails, the release asks again.
- **`partition release stop`**, when a new attempt cannot help, for example because the workflow needs a fix. The release ends as `failed`, not as `stopped`, since its commit is on `main`. That is final: a later run is not followed. The fix comes with the next release, which takes a newer commit.

Until one of them no other release of the repository starts, since this one is open.

### Releases that change workflow files

A release whose commit changes a file below `.github/workflows/` against `main` is built, tested and approved like every other, with the files of its candidates as artifacts of the run (see "Who builds"), but **a person merges it**, as for an item. partition opens the pull request, hands it over with its link, sees the merge and goes on with the release run. GitHub lists the `workflows` permission also for creating a branch; when it refuses the branch, the hand-over names the commit and the command that creates it, and partition opens the pull request afterwards.

The candidate workflow has to be on `main` before GitHub starts it. So the release that brings it there is made by hand.

**Note of 2026-12-27, proposed** (#526, [ADR 0019](0019-a-new-product-starts-from-a-template.md#what-changes-in-other-adrs)): not so for a product started from a template, whose first commit on `main` holds the workflow.

**Note of 2026-12-28** (#1163, [ADR 0019](0019-a-new-product-starts-from-a-template.md)): partition starts no new products for now, and the template is removed.

### Without candidates

| Repository | What a release does |
| :-- | :-- |
| no `release` section | none; `release start` is refused and says so |
| no `candidate_workflow` (no build, or a site only) | the commit is the candidate: the test session builds and starts it as the `AGENTS.md` of the repository says, as in #141; then branch, pull request, approval and merge as above. An approval names the commit |
| `test: false` (nothing that can be tried) | no test; the summary says that nothing was tried |
| no `release_workflow` | the merge ends the release as `released` |

A site built from `main` needs no release workflow of its own unless the owner wants the run followed; then it is named there.

### Steps

```mermaid
stateDiagram-v2
    [*] --> choosing: release start, later also a milestone done
    choosing --> empty: nothing new on the base
    choosing --> building: green commit
    choosing --> testing: no candidate workflow
    choosing --> preparing: no candidate workflow and test false
    building --> testing: candidate published
    building --> preparing: test false
    building --> failed: build failed or timed out
    testing --> preparing: passed, or only faults set aside earlier
    testing --> fixing: faults in the 1st or 2nd candidate
    testing --> asking: faults in the 3rd candidate, or the test failed twice
    fixing --> choosing: faults merged
    fixing --> preparing: all faults set aside
    asking --> fixing: continue after faults in the 3rd candidate
    asking --> testing: continue after a test failed twice
    asking --> choosing: continue after main was brought into the base, old pull request closed
    asking --> preparing: approve, or checks green again
    asking --> merging: continue after a refused merge
    asking --> releasing: merged by a person, or failed release run started again
    asking --> failed: stop after a failed release run
    preparing --> approval: checks green
    preparing --> asking: checks red, or main has changes of its own
    approval --> merging: approved
    merging --> releasing: merged, by partition or a person
    merging --> asking: main changed or merge refused
    releasing --> released: release run succeeded, or none
    releasing --> asking: release run failed, never appeared or took too long
    choosing --> stopped: taken back by a person
    building --> stopped: taken back
    testing --> stopped: taken back
    fixing --> stopped: taken back
    asking --> stopped: taken back before the merge
    preparing --> stopped: taken back
    approval --> stopped: taken back
    merging --> stopped: taken back while a person has the merge
    empty --> [*]
    released --> [*]
    failed --> [*]
    stopped --> [*]
```

An `approve` out of `asking` passes `approval` without a second question, since it names the candidate already. Where `continue` leads depends on why the release asks. The 1st, 2nd and 3rd candidate are counted as in "Limits and what ends the loop", and the 3rd stands for the last one allowed: after a `continue` for its faults that is the 6th, and so on. A `continue` after `main` was brought into the base leaves the count and the limit as they are. Red checks that a person ran again and that are green now lead on to `approval`.

## What this changes in earlier decisions

- **ADR 0004:** a third kind, and a second flow of the dispatcher that merges, here into `main`. The merge stays behind gates read right before the call.
- **ADR 0006:** the new task kind `candidate`, which writes nothing; the result shape `report`; `release.fault_released` and the mark of the app, which the dispatcher sets and no task.

## Consequences

- #218 and #220 need a migration for the kind, after that of #209.
- The start by milestone is not part of #217 to #220 and needs an issue of its own under #103.
- Workers have to know the result shape `report` before the dispatcher starts a `candidate` task.
- The owner accepts Actions: write for the app before the first candidate.
- At the beginning, with `faults: propose`, the loop waits for the owner once per candidate with faults. That is not where it is meant to stay.
- With `faults: release`, a fault that a session got wrong is delivered and merged like any other issue. The limits bound how many.
- Candidates cost a build and a test session each, at most 3 of each per release until a person says to go on.

## Note of 2026-12-24

**Status: Proposed.** It holds once the owner accepts it. It adds a third way to start a release to [Start](#start). The owner decided on 2026-12-24 that an issue can say that a candidate is wanted; the label and the rules below are proposed. Each paragraph "Not taken" names the alternatives to the choice before it.

The label `release:candidate` on a PBI, a Bug or a Feature asks for a release of the repository of that issue. The level is read from the title or the label of the issue, as elsewhere.

*Not taken:* a line in the text of the issue, which changes the text that its ready mark covers; a command in a comment, which shows in no list of issues; a label name set in `partition.yaml` as `plan_label` is, which no repository has asked for.

### When the label starts a release

- **A PBI or Bug:** when it is merged, that is when a pull request that closes it is merged into the base, by partition or by a person.
- **A Feature:** when it is done by the rule of [When a milestone is done](#when-a-milestone-is-done): all issues below it are closed and what was made for them is merged into the base. A Feature with no issue below it has to be closed itself.

The dispatcher then starts a release when the work of the issue has a merge that `main` does not have and no release of the repository is open. The release takes its commit as every release does, and waits until that commit holds the merges of the issue and its checks are green. Its cause is the issue.

*Not taken:* a start at once, when the label is set, which builds a candidate without the work the label stands on; a Feature that counts each time one of its PBIs is merged, which builds candidates of half a feature.

### Who may ask

A person with write access to the repository, as for a ready mark. The dispatcher reads the events of the issue, takes the latest one that set the label and asks GitHub for the permission of its actor on the repository. It counts when the actor is a user, not an app or a bot, and the permission is `write` or `admin`. It checks when it first sees the label and again right before the start, and the label must still be on the issue then. When GitHub names no such event, the label is refused. A read that fails is no refusal: it is tried again.

So a person with the role `triage`, who may set labels, starts nothing. The app of partition never sets the label, on a fault issue neither, and no session sets it. A session runs with the login of a person ([ADR 0006](0006-sessions-that-deliver-no-issue.md)) and could: that is a rule of its prompt and not fenced, as for the approval.

*Not taken:* every label counts, as for the `flow:` labels of [ADR 0012](0012-kinds-of-work-and-the-flow-each-one-takes.md), although a start costs a build and a test session; a list of names in `partition.yaml`, a second place for who has access; a marker comment with a hash, as `ready` has, since the label says nothing about the text.

### At most one release for a label

A label is **used up** once. Then the dispatcher records that in the event log under the id of the label event, comments on the issue with the release, and takes the label off. So a restart or a second read starts nothing twice. A refusal is recorded in the same way, so its comment is written once. A person who wants another release sets the label again.

A label is used up when

- it starts a release, or
- a release that started otherwise takes a commit that holds the work of its issue: by hand, by a milestone or by another label. That holds also when this release has ended meanwhile, if it took the commit after the label was set.

The work of an issue is what was merged for it and, for a Feature, for every issue below it. A commit holds it when each of these merges is in the commit or on `main`. Merges of another repository are in no release of this one; the summary for the approval names them.

A release that ends as `failed` or `stopped` is not started again by a label it used up, also when it ends before it takes a commit: a person says `release start` or sets the label again. A label set after such a release has ended asks anew.

*Not taken:* the label stays on the issue, so it does not show whether it was answered, and asking again takes two steps; a label that waits until its work is on `main`, which starts a release after release while one fails or is stopped.

### The cases

| Case | What happens |
| :-- | :-- |
| A release is open and its commit holds the work | the label is used up by that release; nothing more starts |
| A release is open and its commit does not hold the work, or it has none yet | the label waits. A later commit of that release that holds the work uses it up; else a release starts when this one ends |
| Two issues with the label are merged shortly after each other | one release when the commit it takes holds both, which uses up both. When the second is merged after the commit, it is the case above. All that waits when a release ends is answered by one start |
| The label comes after the merge | as at the merge: a release starts, or the open one is followed as above |
| The work is on `main` already | refused: it is released already, or a person has brought it to `main` |
| The label is taken away before it is used up | nothing starts |
| The label is taken away after it was used up | nothing: partition took it off itself. A release is stopped with `release stop` only, since it may hold other work |
| The issue is handed over | it is not merged, so the label waits. It starts once the issue is merged, by a person or after it was given back |
| The issue is closed as not planned or as a duplicate | refused: its label asks for nothing any more. Below a Feature it counts as done |
| A PBI or Bug is closed as completed with nothing merged and no open pull request | refused: there is nothing to release |
| A Feature is done with nothing merged in its repository | refused: there is nothing to release |
| A PBI or Bug is closed and its pull request is open, or the pull request is closed without a merge and the issue is open | the label waits |
| An issue is added below a Feature before the start | it holds the start like every other |
| An issue is added below a Feature after the start | it neither stops nor holds the release; the summary for the approval names it when it is not in the candidate |
| An issue below a Feature has the label too | each label is answered on its own, by the rules above |
| partition or the repository is paused, or the repository is switched off | the label waits |
| The issue is no PBI, Bug or Feature | refused |

*Not taken:* a quiet time after a merge to collect further ones, which delays every release for a case the choice of the newest commit mostly covers; a queue of one release for each label, which builds and tests commits that one release holds already; stopping a release when the label is taken away.

### What a person sees

- **Waiting:** `partition release status <owner/repo>` and the read side name each issue whose label waits, and what it waits for: the merge, the open issues of a Feature, a handover, the open release, a pause.
- **Refused:** the dispatcher comments on the issue once with the reason and takes the label off. Setting it again asks again.
- **Used up:** the comment with the release and the label taken off.

*Not taken:* further labels for waiting and refused, which have to be kept in step with the state; a refusal that only `release status` shows, which the person who set the label may never look at.

### A repository without a release section

It starts nothing. The label is refused with that reason as soon as the dispatcher sees it, so nobody waits for a release that cannot come. A repository with a release section needs no further setting for the label.

*Not taken:* the label is ignored without a word; it waits for a release section that may never be written; a setting `start: label` beside `start: milestone`. A milestone exists for other reasons and needs a repository to ask, while the label is set for this one only, by a person who may.

### Label and milestone

They are two ways to the same start, and neither needs the other. `start: milestone` switches on the start by milestone and says nothing about the label. An issue with the label does not wait for its milestone: its release may come first and holds whatever else was merged by then. The milestone follows its own rule and starts nothing when its merges are on `main` by then. One start answers both when both wait: it uses up the labels whose work it holds and is the start of the done milestone.

*Not taken:* the label counts only in a repository with `start: milestone`; the label of one issue starts the release of its whole milestone early, which would wait for work nobody asked about.

### The approval

It stays with a person. A label starts a release as `release start` does: the candidate, the test, the faults and their limits are the same, and nothing is merged into `main` without `partition release approve` or a merge by a person.

*Not taken:* a release by label that is merged when its candidate passes, for the reasons in [Approval](#approval).

## Note of 2026-12-27

**Status: Proposed.** It holds once the owner accepts it. [ADR 0022](0022-a-release-is-brought-to-an-environment-by-a-workflow.md) adds what may follow the end of a release: a person has a workflow of the repository bring the published release into an environment. That deployment is a run of its own; the release still ends as described here.
