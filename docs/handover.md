# When an item is handed to you

partition hands an item over when a person has to decide or act. From then on it starts nothing for the item: no session runs and nothing is merged until you do something. This page leads through one example, an item whose pull request changes a workflow file, then the [other ways out](#other-ways-out) and the [common reasons](#common-reasons). The pictures are from the [demo](running.md#a-demo): every name in them is invented. Here the words are those of the glossary: [handover](../GLOSSARY.md#handover), [take over](../GLOSSARY.md#take-over) and [give back](../GLOSSARY.md#give-back) (`partition item resume`).

## The example: a change to a workflow file

The pull request passed its review and its checks. The dispatcher still does not merge it, because a workflow runs with the secrets of the repository ([workflow files](github-app.md#workflow-files)). The item is now yours.

### Where you see it

- **The control room** of the [web app](running.md#the-control-room) lists it first, under **Needs you**, with the reason.
- **`partition status`** lists it under **Handed over**, with the reason and the title ([read the state](running.md#read-the-state)).
- **On GitHub** the issue has the label `agent:handover` and a comment that starts with `Handed over to a person by the partition dispatcher:` and gives the reason.
- **A notification**, when you [set one up](running.md#notifications): `partition: handover acme/mobile#44` with the link to the issue. It does not carry the reason.

### Read the reason and the timeline

Open the item in the web app. The reason stands on top, and below it the [timeline](running.md#the-page-of-an-item), the newest entry first: who implemented it, what the review said, that the merge was asked for and refused.

![The page of the handed-over item acme/mobile #44 in the step handover: a box "Needs you" says that only a person may merge a change to workflow files, then the button Give back to partition, above a timeline with the refused merge, the approving review and the implement session.](images/item-handed-over-light.png)

The recorded reason names up to three of the files, such as ``the merge was refused: workflow_files: pull request #205 changes `.github/workflows/build.yml`; workflows run with the secrets of the repository, so a person has to merge it``. The web app says `workflow_files` in plain words. On the machine of the dispatcher, [`partition item show`](running.md#see-the-findings-of-an-item) prints the reviews with their findings and the commit each one is of.

### What to check in the pull request

- **The workflow files.** What starts them (`pull_request_target` and `workflow_run` run with rights that a pull request of a stranger must not get), the `permissions` they ask for, which secrets they read and where those go, actions of others and whether they are pinned to a commit, and text from issues or branches inside a `run` step.
- **The commit.** The head of the pull request is the commit the review approved. What was pushed after that was not reviewed.
- **The checks** of that head are green.
- **The rest of the change**, as far as you would check it before any merge.

### Merge it

Merge the pull request on GitHub with your own account. Do not give the item back: it would be reviewed again and handed over for the same reason, as long as the pull request changes a workflow file.

### How it ends

The dispatcher sees the merge with its next read of GitHub (every 5 minutes by default) and records the item as `merged`. The page says that a person merged it after the handover, and the [report](running.md#report) counts it as merged by hand. Where `--close-issues` is on for the repository ([configuration.md](configuration.md)), the dispatcher closes the issue; else GitHub closes it only after a merge into the default branch, or you close it. The label `agent:handover` goes once the issue is closed.

![The page of the item acme/shop #103 in the step merged: it says that a person merged it after the handover, and the timeline shows the handover followed by the merge of pull request #206 by a person.](images/item-merged-by-person-light.png)

## Other ways out

`partition item` commands run on the machine of the dispatcher, with `PARTITION_DATABASE_URL` set.

### Repair the branch and give the item back

When the change needs work, not your judgment: repair it on the branch of its pull request, push, then

```sh
partition item resume <user> <owner/repo#n>
```

Or use the button **Give back to partition** on the page of the item or in its row under **Needs you** in the web app ([give back in the web app](running.md#give-back-to-partition)). The dispatcher reviews the current head in full and **merges it when the review approves**, with a new budget. Without an open pull request it implements again. You can also repair the branch and merge it yourself. Not every item can be given back, see [give a handed-over item back](running.md#give-a-handed-over-item-back). An item whose issue was taken back is accepted again instead: a new [ready mark](running.md#mark-an-issue-as-ready) after a changed text, or the accept label set again. Repair the branch before that.

### Take over an item in work

You need not wait for a handover. `partition item take <user> <owner/repo#n>`, or **Hand over to poimen** on the page of the item, stops the delivery and hands the item to you with the reason `taken over by <user>`. Changes a running session had not committed are lost. What may be taken over is in [take an item over](running.md#take-an-item-over); give it back as above.

### Close the issue

When the change is not wanted: close the issue. The item ends as `closed`, the label goes, and there is nothing to give back or clean up. The pull request and its branch stay; close and delete them as you like ([a closed issue](flow.md#a-closed-issue)).

## Common reasons

The reason is a sentence of the dispatcher. Find the part that matches; `<n>`, `<commit>` and `<branch>` stand for what yours names. When each one happens is in [the default flow](flow.md#the-default-flow) and [repair sessions](flow.md#repair-sessions). A reason may end with what a repair session found, or with the last failed session.

| The reason says | What to do |
| :-- | :-- |
| `workflows run with the secrets of the repository` | check the workflow files and merge the pull request yourself, as above |
| `the merge was refused` with another cause | read the cause; remove what stands in the way, such as a rule of the repository, then give back or merge yourself |
| `the merge of #<n> failed <n> times` | read the last error, often a permission of the app or a rule of the repository; repair it and give back, or merge yourself |
| `the budget of <n> worker sessions is used` | read the last findings; fix them on the branch and give back, or split the issue |
| `sessions that solved conflicts` | merge the base into the branch, solve the conflict, push and give back |
| `two sessions in a row failed` | read what failed; repair the cause on the worker or in the issue, then give back |
| `sessions in a row were cancelled` | see why in [`partition status`](running.md#read-the-state): a stopped worker or an account at its limit; give back once it works again |
| `session cannot be read`, `session named no pull request`, `session named no head commit` | look at the branch and at the worker; give back |
| `without showing that every criterion is met` | check the criteria yourself and merge, or make them clearer in the issue and accept it again |
| `named no reproduction of the bug` | add to the issue how to reproduce the bug and accept it again, or deliver the fix yourself |
| `a repair session looked at it and a person has to decide` | read the findings at the end of the reason and do what they ask, then give back, merge or close |
| `the checks of <commit> did not finish within <n> minutes` | find out why the checks do not end, run them again, then give back or merge |
| `are red too`, `were red too and have not turned green` | repair the checks of the base first, then give back |
| `was closed without a merge` | give back to start a new pull request, or close the issue |
| `the issue was taken back` | the issue was closed, lost its accept label, got a skip label or its text changed: accept it again when it should still be done |
| `taken over by` | the person named works on it; they give it back or merge it |
| `review is off, a person decides on the merge of` | review the pull request and merge or close it |
| `a person reviews and merges` | the flow `draft`: review and merge; it cannot be given back |
