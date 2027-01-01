# When an item is handed to you

partition hands an item over when a person has to decide or act. From then on it starts nothing for the item: no session runs and nothing is merged until you do something. This page leads through one example, an item whose pull request changes a workflow file, then the [other ways out](#other-ways-out) and the [reasons by code](#reasons-by-code). The pictures are from the [demo](running.md#a-demo): every name in them is invented. Here the words are those of the glossary: [handover](../GLOSSARY.md#handover), [take over](../GLOSSARY.md#take-over) and [give back](../GLOSSARY.md#give-back) (`partition item resume`).

## The example: a change to a workflow file

The pull request passed its review and its checks. The dispatcher still does not merge it, because a workflow runs with the secrets of the repository and the accepted issue did not name the file ([workflow files](github-app.md#workflow-files)). The item is now yours.

### Where you see it

- **The control room** of the [web app](web-app-control-room.md#the-control-room) lists it first, under **Needs you**, with a short sentence; **more** opens the reason ([a handover in the web app](web-app-control-room.md#a-handover-in-the-web-app)).
- **`partition status`** lists it under **Handed over**, with the reason and the title ([read the state](watching.md#read-the-state)).
- **On GitHub** the issue has the label `agent:handover` and a comment that starts with `Handed over to a person by the partition dispatcher:` and gives the reason.
- **A notification**, when you [set one up](watching.md#notifications): `partition: handover acme/field-service-mobile-app#44` with the link to the issue. It does not carry the reason.

### Read the reason and the timeline

Open the item in the web app. A notice that begins with **Needs you** is the first thing below the header of the page. It holds a short sentence, with the reason behind **more**, and the main action, [the step that solves the handover](web-app-control-room.md#the-action-of-a-handover), here **Review and merge #n**; **Open in poimen** and **Give back to partition** are in the header. Below the notice stand the tags and figures of the item, and further down the [timeline](web-app-items.md#the-page-of-an-item), the newest entry first: who implemented it, what the review said, and the handover, whose details hold that the merge was asked for and refused. A session shows its outcome, one line and its summary; its [**Details**](web-app-items.md#the-page-of-an-item) hold the criteria and notes of a review.

![The page of the handed-over item acme/field-service-mobile-app #44 in the step handover: its header has the title and the actions Open in poimen, Give back to partition and Open issue; directly below it a box "Needs you" says that only a person may merge a change to workflow files and holds the main action Review and merge #205; below are tags for repository, step, flow, priority and sessions used, figures, the choice of the priority and a timeline under a day heading with one entry for the handover with its details, the review session tagged Approved, with a line that counts its criteria and notes, its summary and Details, and the implement session tagged Succeeded, closed in the same way.](https://gravionlabs.github.io/partition/pictures/item-handed-over-light.png)

The recorded reason names up to ten of the files that are not released, such as ``the merge was refused: workflow_files: pull request #205 changes `.github/workflows/build.yml`; workflows run with the secrets of the repository, so a person has to merge it; the `Touches:` line of a text a person marks as ready can release them, by the name of each or as `.github/workflows/` ``. The web app says `workflow_files` in plain words. On the machine of the dispatcher, [`partition item show`](items.md#see-the-findings-of-an-item) prints the reviews with their findings and the commit each one is of.

### What to check in the pull request

- **The workflow files.** What starts them (`pull_request_target` and `workflow_run` run with rights that a pull request of a stranger must not get), the `permissions` they ask for, which secrets they read and where those go, actions of others and whether they are pinned to a commit, and text from issues or branches inside a `run` step.
- **The commit.** The head of the pull request is the commit the review approved. What was pushed after that was not reviewed.
- **The checks** of that head are green.
- **The rest of the change**, as far as you would check it before any merge.

### Merge it

Merge the pull request on GitHub with your own account. Do not give the item back: it would be reviewed again and handed over for the same reason, as long as the pull request changes a workflow file the issue does not release.

To let partition merge it, name the file in the `Touches:` line of the issue and [mark it as ready](items.md#mark-an-issue-as-ready) anew: the item starts again with a review of the pull request ([workflow files](github-app.md#workflow-files)). In the repository of partition only a person merges them.

### How it ends

The dispatcher reads the pull request of a handed-over item every 15 seconds, beside [its rounds over GitHub](github-app.md#the-two-paths), so it sees your merge within that time, however long a round takes, and records the item as `merged`; the item then leaves **Needs you** without a reload. A rate limit of GitHub delays this until its reset. A pull request you close without a merge is seen as soon; the item stays handed over. A pull request that you close and open again without a new commit is read by the rounds of the reader only. The page says that a person merged it after the handover, and the [report](report.md#report) counts it as merged by hand. Where `--close-issues` is on for the repository ([configuration.md](configuration.md)), the dispatcher closes the issue, also when you merge before any handover ([when it does not](github-app.md#the-close)); else GitHub closes it only after a merge into the default branch, or you close it. The label `agent:handover` goes once the issue is closed.

![The page of the item acme/shop #103 in the step merged: its header has Open pull request #206 as the main action beside Open issue, it says that a person merged it after the handover, and the timeline shows the merge of pull request #206 by a person above the entry for the handover, each with its details, and the sessions tagged with their outcomes and closed, each with one line, its summary and Details.](https://gravionlabs.github.io/partition/pictures/item-merged-by-person-light.png)

## When the item only waits for a blocker

An item whose issue was taken back and is released again (its accept label, a ready mark for its current text, no skip label) while an issue that blocks it is open asks nothing of you. The label `agent:handover` goes, without a comment. The web app and `partition status` list it with the issues that [wait for a blocker](read.md#issues-that-wait-for-a-blocker), as "waits for #796", not under **Needs you** or **Handed over**, and it starts anew once the last blocker is closed. Take the accept label off again before that and it is a handover again, with its label. `partition issue ready --check <owner/repo#n>` names the open blockers.

## Try to solve

A handed-over item of the flow `default` has **Try to solve** beside **Give back to partition**: on the [page of the item](web-app-items.md#try-to-solve), in its row under **Needs you** and on its card of the board, for who may give it back. You can add a note with what you know about the cause. A session gets the reason of the handover, the findings of the latest review and your note, each as quoted data, and works on the cause. It runs with the role `repair` and the text [`solve`](flow.md#the-texts-the-flow-adds), counts against the budget and the cost limit of the item, and releases and merges nothing.

- **The cause is gone:** the item goes on in its flow, without a new budget: a head no review approved is reviewed, an approved one is merged as its rules allow, and without a pull request it is implemented.
- **Only a person can remove it,** such as a payment, a secret, a right or a decision: the item is handed over again with the code [`needs_person`](#needs_person) and the step to take.
- **No session may start,** as the budget or the cost limit is used: the item is handed over with that code.

The request, who made it and how it ended are the events `item.solve_requested` and `item.solve_ended` and stand in the timeline. Per handover the dispatcher takes one of Try to solve and Give back.

## Other ways out

`partition item` commands run on the machine of the dispatcher, with `PARTITION_DATABASE_URL` set.

### Repair the branch and give the item back

When the change needs work, not your judgment: repair it on the branch of its pull request, push, then

```sh
partition item resume <user> <owner/repo#n>
```

Or use the button **Give back to partition** on the page of the item (in the notice **Needs you** when it is the main action, else in the header) or in its row under **Needs you** in the web app ([give back in the web app](web-app-items.md#give-back-to-partition)). The dispatcher reviews the current head in full and **merges it when the review approves**, with a new budget. Without an open pull request it implements again. You can also repair the branch and merge it yourself. Not every item can be given back, see [give a handed-over item back](items.md#give-a-handed-over-item-back). An item whose issue was taken back is accepted again instead: a new [ready mark](items.md#mark-an-issue-as-ready) after a changed text, or the accept label set again. Repair the branch before that.

### Take over an item in work

You need not wait for a handover. `partition item take <user> <owner/repo#n>`, or **Hand over to poimen** in the header of the page of the item, stops the delivery and hands the item to you with the reason `taken over by <user>`. Changes a running session had not committed are lost. What may be taken over is in [take an item over](items.md#take-an-item-over); give it back as above.

### Close the issue

When the change is not wanted: close the issue. The item ends as `closed`, the label goes, and there is nothing to give back or clean up. The pull request and its branch stay; close and delete them as you like ([a closed issue](flow.md#a-closed-issue)).

## When the item waits

An item in the step `wait` needs nobody: it waits for a [cause that ends by itself](flow.md#a-cause-that-ends-by-itself), and goes on at the time that `partition status` and the web app show. To go on at once, [give it back](#repair-the-branch-and-give-the-item-back) with `partition item resume`.

## Reasons by code

The web app offers for each code [the step that solves it](web-app-control-room.md#the-action-of-a-handover). The reason of a handover is a sentence of the dispatcher. Beside it every handover carries a code, which names the kind of the reason; the event `tracker.write` holds it as `code` ([events](events.md#merges-and-writes)). The web app shows one short sentence per code, with the reason behind **more**. The comment on the issue and `partition status` show the reason only, and a handover recorded before there were codes has none. Find the sentence in a section below; `<n>` and `<commit>` stand for what yours names. When each one happens is in [the default flow](flow.md#the-default-flow) and [repair sessions](flow.md#repair-sessions).

A reason may go on after a semicolon or colon with what a repair session found or the last failed session: the code is that of its start. After a repair session that ended without a verdict, the code is that of the disturbance it looked at, such as `merge_failed`.

### `workflow_files`

- The reason says: `workflows run with the secrets of the repository`
- What to do: check the workflow files and merge the pull request yourself, as above. Do not give the item back. Or name the files in the `Touches:` line and mark the issue as ready anew.
- When the reason says `the app needs the permission Workflows: write`, the issue names the files but the app may not merge them: add the permission ([settings of the app](github-app.md#settings-of-the-app)) and give the item back, or merge the pull request yourself.

### `protected_path`

Only for items on `default`, of the repository of partition itself and of a repository that names `protected_paths` in `partition.yaml` ([protected paths](flow.md#protected-paths), [the setting](configuration.md#protected-paths)).

- The reason says: `changes protected paths a person has to merge`
- What to do: read the change of the paths the reason names and merge the pull request yourself. Giving the item back leads to the same handover while the pull request changes them. When the `Touches:` line should have named a path, change the issue and [mark it as ready](items.md#mark-an-issue-as-ready) anew: the item starts again with that line. In the repository of partition you always merge workflow files, `docs/adr/`, the list of protected paths and `scripts/verify.sh` yourself.

### `merge_refused`

- The reason says: `the merge was refused`
- What to do: read the cause that follows; remove what stands in the way, such as a rule of the repository, then give back or merge yourself.

#### A draft

The approved pull request is a draft, which GitHub does not merge. The dispatcher hands the item over at once, without a merge call and without a session, and it does not mark the pull request as ready itself: a session may have left it a draft as a hold for you.

- The reason says: `the merge was refused: draft: pull request #<n> is a draft; mark it as ready for review and give the item back`
- What to do: look for why it is a draft. Then mark it as ready for review on GitHub (**Ready for review**, or `gh pr ready <n>`) and [give the item back](#repair-the-branch-and-give-the-item-back), or merge it yourself. A draft of a sync, which is a task, is not given back: mark it as ready and merge it.

#### Checks still red after a fix

The checks of the approved pull request were red, a fix session found nothing to change, and they are red again. Only for items on `default` ([when it happens](flow.md#red-checks-a-fix-leaves-red)).

- The reason says: `the merge was refused: checks_failed: the checks of <commit> are still red after a fix session without a new commit`, the names of the red checks, after a red [merge train](flow.md#merge-train) the address of its run, and what the session said.
- What to do: read what the session said and the log of the checks. After a red train that is the log of the run the reason names; the checks of the pull request may be green. Repair the branch, or what the checks need outside of it, such as a secret, a service or the base, and run them again. Then [give the item back](#repair-the-branch-and-give-the-item-back), which reviews the head in full, or merge it yourself once the checks are green.

### `merge_failed`

- The reason says: `the merge of #<n> failed <n> times`
- What to do: read the last error, often a permission of the app or a rule of the repository; repair it and give back, or merge yourself.

### `cost_limit`

- The reason says: `of the issue is reached with a known cost of`
- What to do: read what the sessions found so far in the log of the item. The limit of an item cannot be raised: ask the rest in a new issue with its own `Cost limit:` line.

### `budget_used`

- The reason says: `the budget of <n> worker sessions is used`
- What to do: read the last findings; fix them on the branch and give back, or split the issue.

### `conflict_budget_used`

- The reason says: `sessions that solved conflicts`
- What to do: merge the base into the branch, solve the conflict, push and give back.

### `session_failed`

- The reason says: `two sessions in a row failed`, `session ended`
- What to do: read what failed; repair the cause on the worker or in the issue, then give back. Older versions of the default flow hand over at the first session that fails.

### `sessions_cancelled`

- The reason says: `sessions in a row were cancelled`
- What to do: see why in [`partition status`](watching.md#read-the-state): a stopped worker or an account at its limit; give back once it works again.

### `result_unusable`

- The reason says: `session cannot be read`, `session named no pull request`, `session named no head commit`, `session gave no report`, `session gave no check`
- What to do: look at the branch and at the worker; give back. An item of the flow `draft` or `report` cannot be given back.

### `blocked`

Only for items on `default` ([a session that cannot deliver](flow.md#a-session-that-cannot-deliver)).

- The reason says: `the implement session cannot deliver`, and then why, in the words of the session.
- What to do: read why and check that it is so. Bring what is missing, such as a release of another project, then [give the item back](#repair-the-branch-and-give-the-item-back): without an open pull request it is implemented anew. When the issue itself says to stop, change its text and [mark it as ready](items.md#mark-an-issue-as-ready) anew, or close it. When the session was wrong, give the item back, better with a clearer issue.

### `criteria_unproven`

- The reason says: `without showing that every criterion is met`
- What to do: check the criteria yourself and merge, or make them clearer in the issue and accept it again.

### `nothing_fixed`

Only for items on `default` ([fixes that change nothing](flow.md#fixes-that-change-nothing)).

- The reason says: `two fix sessions in a row changed nothing`
- What to do: read the last finding, decide it, and change the issue or the branch before you give the item back; an issue with a changed text is accepted again instead ([repair the branch](#repair-the-branch-and-give-the-item-back)). Given back as it is, it goes the same way once more. The reason ends with what the last session said.

### `repair_escalated`

- The reason says: `a repair session looked at it and a person has to decide`
- What to do: read the findings at the end of the reason and do what they ask, then give back, merge or close.

### `needs_person`

- The reason says: `only a person can solve this; the step to take:`
- What to do: take the step it names, then give the item back or [ask to solve it](#try-to-solve) again.

### `checks_timeout`

- The reason says: `the checks of <commit> did not finish within <n> minutes`
- What to do: find out why the checks do not end, run them again, then give back or merge.

### `checks_not_started`

- The reason says: `GitHub did not start these checks of`, the names of the checks, and what GitHub said, such as a failed payment or a spending limit that is reached.
- What to do: read the message of GitHub, fix the billing or the limit, run the failed jobs again, then give the item back. The approval of the head still counts: the merge is asked for again with a new read of the checks, without another review. Given back before the jobs ran again, the item is handed over again.

### `base_red`

- The reason says: `are red too`, `were red too and have not turned green`
- What to do: repair the checks of the base first, then give back.

### `pull_closed`

- The reason says: `was closed without a merge`
- What to do: give back to start a new pull request, or close the issue.

### `withdrawn`

- The reason says: `the issue was taken back`
- What to do: the issue was closed, lost its accept label, got a skip label or its text changed: accept it again when it should still be done.

### `taken_over`

- The reason says: `taken over by`
- What to do: the person named works on it; they give it back or merge it.

### `person_merges`

- The reason says: `a person reviews and merges`
- What to do: the flow `draft`: review and merge; it cannot be given back.

### `state_unreadable`

- The reason says: `the state of the item cannot be read`
- What to do: see the item with [`partition item show`](items.md#see-the-findings-of-an-item), report it as a fault of partition and finish the work yourself.

### `no_prompt`

- The reason says: `the policy has no prompt for the`
- What to do: finish the work yourself, and give the role a prompt in the [configuration](configuration.md) of the repository for the items accepted from then on; this one keeps the policy it was accepted with.

### `no_verdict`

- The reason says: `the review gave no verdict`
- What to do: look at the review session on the worker; give back.

### `unknown_session`

- The reason says: `a result of an unknown session`
- What to do: report it as a fault of partition; give back.

### `head_unknown`

- The reason says: `the merge found a new head and did not name it`
- What to do: look at the head of the pull request on GitHub, then give back or merge yourself.

### `repair_unexpected`

- The reason says: `the repair session answers no disturbance`
- What to do: look at the pull request and the timeline; give back.

### `report_withheld`

- The reason says: `the report names a security flaw`
- What to do: open a private security advisory and take the finding from the log of the item, where alone it is. The report is not published.

### `wait_too_long`

- The reason says: `which is later than the <n> hours an item waits`
- What to do: give the item back after the time, remove the cause, or raise [`wait_limit_hours`](configuration.md#limits-of-a-flow).

### `cause_remains`

- The reason says: `the item has waited once for a cause that ends by itself`
- What to do: check whether the cause and its time are right, remove it or wait, then give the item back.
