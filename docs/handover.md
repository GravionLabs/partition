# When an item is handed to you

partition hands an item over when a person has to decide or act. From then on it starts nothing for the item: no session runs and nothing is merged until you do something. This page leads through one example, an item whose pull request changes a workflow file, then the [other ways out](#other-ways-out) and the [reasons by code](#reasons-by-code). The pictures are from the [demo](running.md#a-demo): every name in them is invented. Here the words are those of the glossary: [handover](../GLOSSARY.md#handover), [take over](../GLOSSARY.md#take-over) and [give back](../GLOSSARY.md#give-back) (`partition item resume`).

## The example: a change to a workflow file

The pull request passed its review and its checks. The dispatcher still does not merge it, because a workflow runs with the secrets of the repository ([workflow files](github-app.md#workflow-files)). The item is now yours.

### Where you see it

- **The control room** of the [web app](web-app.md#the-control-room) lists it first, under **Needs you**, with a short sentence; **more** opens the reason ([a handover in the web app](web-app.md#a-handover-in-the-web-app)).
- **`partition status`** lists it under **Handed over**, with the reason and the title ([read the state](watching.md#read-the-state)).
- **On GitHub** the issue has the label `agent:handover` and a comment that starts with `Handed over to a person by the partition dispatcher:` and gives the reason.
- **A notification**, when you [set one up](watching.md#notifications): `partition: handover acme/mobile#44` with the link to the issue. It does not carry the reason.

### Read the reason and the timeline

Open the item in the web app. Its actions are in the header of the page, and the main one is [the step that solves the handover](web-app.md#the-action-of-a-handover), here **Review and merge #n**; **Open in poimen** and **Give back to partition** stand beside it. A short sentence, with the reason behind **more**, stands below the tags and figures of the item, and below it the [timeline](web-app.md#the-page-of-an-item), the newest entry first: who implemented it, what the review said, and the handover, whose details hold that the merge was asked for and refused.

![The page of the handed-over item acme/mobile #44 in the step handover: its header has the way back to the control room, the main action Review and merge #205, then Open in poimen, Give back to partition and Open issue; below are tags for repository, step, flow, priority and sessions used, figures, the choice of the priority and a box "Needs you" that says that only a person may merge a change to workflow files, above a timeline under a day heading with one entry for the handover with its details, the review session tagged Approved, with the reviewed commit and its criteria, and the implement session tagged Succeeded.](https://gravionlabs.github.io/partition/pictures/item-handed-over-light.png)

The recorded reason names up to three of the files, such as ``the merge was refused: workflow_files: pull request #205 changes `.github/workflows/build.yml`; workflows run with the secrets of the repository, so a person has to merge it``. The web app says `workflow_files` in plain words. On the machine of the dispatcher, [`partition item show`](items.md#see-the-findings-of-an-item) prints the reviews with their findings and the commit each one is of.

### What to check in the pull request

- **The workflow files.** What starts them (`pull_request_target` and `workflow_run` run with rights that a pull request of a stranger must not get), the `permissions` they ask for, which secrets they read and where those go, actions of others and whether they are pinned to a commit, and text from issues or branches inside a `run` step.
- **The commit.** The head of the pull request is the commit the review approved. What was pushed after that was not reviewed.
- **The checks** of that head are green.
- **The rest of the change**, as far as you would check it before any merge.

### Merge it

Merge the pull request on GitHub with your own account. Do not give the item back: it would be reviewed again and handed over for the same reason, as long as the pull request changes a workflow file.

### How it ends

The dispatcher reads the pull request of a handed-over item every 15 seconds, beside [its rounds over GitHub](github-app.md#the-two-paths), so it sees your merge within that time, however long a round takes, and records the item as `merged`; the item then leaves **Needs you** without a reload. A rate limit of GitHub delays this until its reset. A pull request you close without a merge is seen as soon; the item stays handed over. A pull request that you close and open again without a new commit is read by the rounds of the reader only. The page says that a person merged it after the handover, and the [report](report.md#report) counts it as merged by hand. Where `--close-issues` is on for the repository ([configuration.md](configuration.md)), the dispatcher closes the issue, also when you merge before any handover ([when it does not](github-app.md#the-close)); else GitHub closes it only after a merge into the default branch, or you close it. The label `agent:handover` goes once the issue is closed.

![The page of the item acme/shop #103 in the step merged: its header has Open pull request #206 as the main action beside Open issue, it says that a person merged it after the handover, and the timeline shows the merge of pull request #206 by a person above the entry for the handover, each with its details, and the sessions tagged with their outcomes, the review with the reviewed commit and its criteria.](https://gravionlabs.github.io/partition/pictures/item-merged-by-person-light.png)

## When the item only waits for a blocker

An item whose issue was taken back and is released again (its accept label, a ready mark for its current text, no skip label) while an issue that blocks it is open asks nothing of you. The label `agent:handover` goes, without a comment. The web app and `partition status` list it with the issues that [wait for a blocker](read.md#issues-that-wait-for-a-blocker), as "waits for #796", not under **Needs you** or **Handed over**, and it starts anew once the last blocker is closed. Take the accept label off again before that and it is a handover again, with its label. `partition issue ready --check <owner/repo#n>` names the open blockers.

## Other ways out

`partition item` commands run on the machine of the dispatcher, with `PARTITION_DATABASE_URL` set.

### Repair the branch and give the item back

When the change needs work, not your judgment: repair it on the branch of its pull request, push, then

```sh
partition item resume <user> <owner/repo#n>
```

Or use the button **Give back to partition** in the header of the page of the item or in its row under **Needs you** in the web app ([give back in the web app](web-app.md#give-back-to-partition)). The dispatcher reviews the current head in full and **merges it when the review approves**, with a new budget. Without an open pull request it implements again. You can also repair the branch and merge it yourself. Not every item can be given back, see [give a handed-over item back](items.md#give-a-handed-over-item-back). An item whose issue was taken back is accepted again instead: a new [ready mark](items.md#mark-an-issue-as-ready) after a changed text, or the accept label set again. Repair the branch before that.

### Take over an item in work

You need not wait for a handover. `partition item take <user> <owner/repo#n>`, or **Hand over to poimen** in the header of the page of the item, stops the delivery and hands the item to you with the reason `taken over by <user>`. Changes a running session had not committed are lost. What may be taken over is in [take an item over](items.md#take-an-item-over); give it back as above.

### Close the issue

When the change is not wanted: close the issue. The item ends as `closed`, the label goes, and there is nothing to give back or clean up. The pull request and its branch stay; close and delete them as you like ([a closed issue](flow.md#a-closed-issue)).

## A merge that was taken back

With [`--red-base-revert`](flow.md#the-revert-of-a-red-base) the dispatcher hands you the issue of a merge it took back because it turned the base red. The issue is open again, without the accept label and `ready`, with the label `agent:handover`; the comment names the failed check and the pull request of the revert. Look at why the check failed, change the issue if need be, remove `agent:handover` and [mark it as ready](items.md#mark-an-issue-as-ready) again. The item then starts anew.

When the message is `revert_asks`, nothing was merged, or the base is still red after the revert: the number is the pull request of the revert, or of the merge that is the cause. The event log has `red_revert.asked` with the reason. Repair the base, or take the merge back with [`partition item revert`](items.md#take-a-merge-back).

## Reasons by code

The web app offers for each code [the step that solves it](web-app.md#the-action-of-a-handover). The reason of a handover is a sentence of the dispatcher. Beside it every handover carries a code, which names the kind of the reason; the event `tracker.write` holds it as `code` ([events](events.md#merges-and-writes)). The web app shows one short sentence per code, with the reason behind **more**. The comment on the issue and `partition status` show the reason only, and a handover recorded before there were codes has none. Find the sentence in a section below; `<n>` and `<commit>` stand for what yours names. When each one happens is in [the default flow](flow.md#the-default-flow) and [repair sessions](flow.md#repair-sessions).

A reason may go on after a semicolon or colon with what a repair session found or the last failed session: the code is that of its start. After a repair session that ended without a verdict, the code is that of the disturbance it looked at, such as `merge_failed`.

### `workflow_files`

- The reason says: `workflows run with the secrets of the repository`
- What to do: check the workflow files and merge the pull request yourself, as above. Do not give the item back.

### `protected_path`

Only for items on `default` v12 or later, of the repository of partition itself and of a repository that names `protected_paths` in `partition.yaml` ([protected paths](flow.md#protected-paths), [the setting](configuration.md#protected-paths)).

- The reason says: `changes protected paths a person has to merge`
- What to do: read the change of the paths the reason names and merge the pull request yourself. Giving the item back leads to the same handover while the pull request changes them. When the `Touches:` line should have named a path, change the issue and [mark it as ready](items.md#mark-an-issue-as-ready) anew: the item starts again with that line. In the repository of partition an admin can also [allow the issue all protected paths](web-app.md#allow-protected-paths) on the page of the item: from `default` v14 on the approved head is then merged without another review, on an earlier version give the item back afterwards. There you always merge workflow files, `docs/adr/`, the list of protected paths, `scripts/verify.sh` and `templates/` yourself.

### `merge_refused`

- The reason says: `the merge was refused`
- What to do: read the cause that follows; remove what stands in the way, such as a rule of the repository, then give back or merge yourself.

#### A draft

The approved pull request is a draft, which GitHub does not merge. The dispatcher hands the item over at once, on every version of the flow, without a merge call and without a session, and it does not mark the pull request as ready itself: a session may have left it a draft as a hold for you.

- The reason says: `the merge was refused: draft: pull request #<n> is a draft; mark it as ready for review and give the item back`
- What to do: look for why it is a draft. Then mark it as ready for review on GitHub (**Ready for review**, or `gh pr ready <n>`) and [give the item back](#repair-the-branch-and-give-the-item-back), or merge it yourself. A draft of a sync, which is a task, is not given back: mark it as ready and merge it.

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
- What to do: see why in [`partition status`](watching.md#read-the-state): a stopped worker or an account at its limit; give back once it works again. Default v1 hands over at the first cancelled session.

### `result_unusable`

- The reason says: `session cannot be read`, `session named no pull request`, `session named no head commit`, `session gave no report`, `session gave no check`
- What to do: look at the branch and at the worker; give back. An item of the flow `draft` or `report` cannot be given back.

### `criteria_unproven`

- The reason says: `without showing that every criterion is met`
- What to do: check the criteria yourself and merge, or make them clearer in the issue and accept it again.

### `no_reproduction`

- The reason says: `named no reproduction of the bug`
- What to do: add to the issue how to reproduce the bug and accept it again, or deliver the fix yourself.

### `nothing_fixed`

Only for items on `default` v15 or later ([fixes that change nothing](flow.md#fixes-that-change-nothing)).

- The reason says: `two fix sessions in a row changed nothing`
- What to do: read the last finding, decide it, and change the issue or the branch before you give the item back; an issue with a changed text is accepted again instead ([repair the branch](#repair-the-branch-and-give-the-item-back)). Given back as it is, it goes the same way once more. The reason ends with what the last session said.

### `repair_escalated`

- The reason says: `a repair session looked at it and a person has to decide`
- What to do: read the findings at the end of the reason and do what they ask, then give back, merge or close.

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

### `review_off`

- The reason says: `review is off, a person decides on the merge of`
- What to do: review the pull request and merge or close it.

### `switched_off`

- The reason says: `review is off; no`, `review is off; the dispatcher does not merge`
- What to do: the item needs a session or a merge that its policy switches off with the review: do that work yourself, then merge or close the pull request. The item keeps the policy it was accepted with.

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
