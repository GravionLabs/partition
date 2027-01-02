# Your part with items

What a person does with an issue and its item: accept it, read what the reviews found, take it over, give it back and take a merge back. [When an item is handed to you](handover.md) says what to do for each reason.

## Mark an issue as ready

The dispatcher takes an issue only with the accept label of its repository and a ready mark for its current text ([why and how](github-app.md#the-ready-mark)). On a machine with your `gh` login, read the issue and accept it:

```sh
partition issue ready <owner/repo#n>
```

Or set the label `partition:accepted` on the issue on GitHub, with write access to the repository: the dispatcher accepts the title and text of that moment and takes the label off ([the accepted label](github-app.md#the-accepted-label)). A comment says why when it accepts nothing.

With `PARTITION_DATABASE_URL` set the accept label is that of the repository in the store. Without it, name the label: `partition issue ready --label ready <owner/repo#n>`. `--check` instead says whether the issue would be accepted and why not, and names the open blockers with repository and number. Both also [warn](github-app.md#the-ready-mark) of what the text lacks for a session that delivers code, such as acceptance criteria, and hint at [tests that `Touches:` leaves out](issues.md#why-the-tests-belong-into-touches); neither refuses anything. Neither needs the dispatcher.

## Whom an item belongs to

An item belongs to the person who released its issue: only their workers take its jobs, on their machines and their subscriptions. A release is one of three:

- a [ready mark](github-app.md#the-ready-mark) or [accepted label](github-app.md#the-accepted-label) of a GitHub login: the person is the user the login is [linked](running.md#github-logins-of-a-user) to;
- [handing the issue over](read.md#hand-an-issue-over) in the web app: the person is the signed-in user;
- a [release in a refine run](flow.md#releasing-the-issues-of-a-run): the person is the user the GitHub login of the comment is linked to.

The person needs a user of partition that is switched on and has a grant for the repository. Without one, the item belongs to the user of the repository (`--user`), and `item.accepted` [says why](events.md#whom-an-item-belongs-to). The same holds for tasks, releases, an issue partition releases itself, such as the repair of a red base, and for what was recorded before the releaser was kept. A repository set to [`--item-user repository`](configuration.md#settings-in-the-store) gives every item to its user.

- The user is set at each acceptance. A changed text that another person releases makes the item theirs; a session still running for the user before is stopped, and its late result is refused. An item on v1 of `draft` or `report` changes its user without that: a job it already has stays with the user before.
- A second release of an unchanged text changes nothing.
- The user of the item may [take it over](#take-an-item-over) and give it back. The user of the repository cannot do that for an item of another person; an admin with the role operator can.
- An item of a person whose machines are off waits for them.

## Name the cause of a bug

In an issue with the label `bug`, write on a line of its own which delivered issue brought the fault in:

```
Caused by: #<n>
```

`<n>` is the number of the issue that was delivered, not of its pull request. The line is not read in a code fence or an HTML comment. The dispatcher reads it with the next interval of its reader, and [the report](report.md#report) counts it. The issue needs no accept label and no ready mark. Remove the line or the label, or close the issue as not planned, and it no longer counts ([what is recorded](github-app.md#bug-issues)).

## See the findings of an item

`partition item show <owner/repo#n>` prints the flow, its version and the step of an item and the findings of its reviews, the oldest first. Each finding has its [kind](protocol.md#kind-of-a-finding) in brackets, when the review named one, and its place. Set `PARTITION_DATABASE_URL` as for the other `item` commands.

```text
acme/shop#42 of kind default v20: fix

Review job-16 of commit 0123456789abcdef0123456789abcdef01234567: changes
- [wrong-behavior] basket.go:27: The total ignores the discount.
```

## Take an item over

To [take over](../GLOSSARY.md#take-over) an [item](../GLOSSARY.md#item), that is to go on with it yourself while partition works on it, on the dispatcher host, with `PARTITION_DATABASE_URL` set:

```sh
partition item take <user> <owner/repo#n>
```

It ends the lease of the item, cancels its job, waiting or running, and the item is handed over with the reason `taken over by <user>`: it gets the label `agent:handover` and the comment as every handover does. From the command on partition starts no session of the item and merges nothing of it. A session that runs may go on for up to 30 s, until its worker's next heartbeat, and then stops: **changes it had not committed are lost**, and its result is refused. What it pushed stays, with the branch and the pull request.

The command is refused, with the reason, when a merge of the item was asked for, also one a pause holds back, since a merge is not stopped; for a user who is [switched off](running.md#take-a-right-away) or has no grant for the repository, for an item of another user, one that is handed over, merged or closed, a task or a release, an item on the flow `draft`, and an open item on a [version of its flow that is gone](flow.md#registry-and-versions). A second call says that the item is taken over already. An item that was given back, or whose issue was accepted again, while the dispatcher has not taken that yet, is refused too: ask again once it is in work. To give it back, [`partition item resume`](#give-a-handed-over-item-back).

A signed-in person can do the same through the web listener, with the role `partition-operator` ([the call and the roles](read.md#take-an-item-over)); the event then says `"via":"web"`.

## Give a handed-over item back

An item with the label `agent:handover` waits for a person ([handover](../GLOSSARY.md#handover); the web app says **Needs you**). One that only [waits for a blocker](handover.md#when-the-item-only-waits-for-a-blocker) has no label and waits for nobody. [When an item is handed to you](handover.md) says how to read why, what to do for each reason and the other ways out. The web app shows a handover as one short sentence, with the recorded reason behind **more** ([a handover in the web app](web-app-control-room.md#a-handover-in-the-web-app)); `partition status` and the comment on the issue show the recorded reason.

An item that [waits for a cause that ends by itself](flow.md#a-cause-that-ends-by-itself) needs nobody; giving it back the same way ends its wait at once.

To [give it back](../GLOSSARY.md#give-back) to partition, on the dispatcher host, with `PARTITION_DATABASE_URL` set:

```sh
partition item resume <user> <owner/repo#n>
```

The running dispatcher goes on with a review of the current head and merges it when the review approves, with a new budget. Without an open pull request it starts again with an implement session. Items of the flow `draft` cannot be given back, as their handover is final, nor can open items on a [version that is gone](flow.md#registry-and-versions): the command says what to do. An item whose issue was taken back is not given back but accepted again: it then starts anew by itself. The command is also refused for an item that is not handed over, is merged, still has a session running, whose repository the user has no grant for, or whose user is [switched off](running.md#take-a-right-away).

## Take a merge back

A merge turned out wrong. There are two ways out:

| Repair | Take back |
| :-- | :-- |
| the fault is small and the rest of the change is wanted | the change as a whole is wrong, or `release/next` must be good again at once |
| a new issue (with a [`Caused by:`](#name-the-cause-of-a-bug) line), delivered like any other | `partition item revert`, then later the same issue again |

To take it back, on a machine with your `gh` login and `PARTITION_DATABASE_URL`:

```sh
partition item revert --reason "<why>" <owner/repo#n>
```

It finds the merged pull request of the item in the event log and shows its title, merge commit and time, and the items merged since whose `Touches:` line names the same files. Then it asks; `--yes` skips the question. On a yes it

1. opens a pull request against the base that reverts the merge, with the reason and links to the pull request and the issue. It has no `Closes` line, and partition neither reviews nor merges it: check it and merge it yourself;
2. removes the accept label and `ready` from the issue, opens it again and comments with the reason and the link;
3. records `item.reverted` in the event log.

With a conflict, files changed on the base since the merge, it names them and changes nothing: take the change back by hand then. It writes with `GH_TOKEN` or else `gh auth token`, never with the GitHub App, and refuses a login without write access and an item with a session that still runs. A second call finds the pull request that is open and says so; after a call that stopped half way, it finishes what is left.

The issue is built again only after you marked it as ready again (`partition issue ready`). The item then starts anew, with new budgets. Its branch is `agent/<n>-delivery` again. partition [deletes it after the merge](github-app.md#the-branch-of-a-merged-pull-request), so as a rule there is nothing to do. When the branch is still there, delete it by hand before you mark the issue as ready, else the session starts from the old commits. It stays when:

- `--delete-branches=false` is set for the repository;
- partition kept it: it moved on after the merge, is protected, or is the base or head of another open pull request (the log of the dispatcher says `branch kept` and why);
- the deletion still fails (the log says `tracker write failed` with the kind `delete_branch`);
- the pull request was merged before partition deleted branches, or the item did not end as `merged`.

The report counts such an item as taken back, not as merged.
