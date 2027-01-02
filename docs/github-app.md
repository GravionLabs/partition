# GitHub as an event source

`partition dispatch` is the only process of partition that reads GitHub for work, package [`internal/github`](../internal/github/). It reads with installation tokens of a GitHub App of your own ([create one](#create-your-app)). Its only writes are the handover of an item, its end, the merge of an approved commit, where configured the close of its issue, the comment of a [report](flow.md#the-report-flow) with the close of its issue, the start of the candidate workflow of a [release](flow.md#releases), the branch, pull request and merge of its candidate the issues and comments of its [faults](flow.md#faults-and-the-loop) and of those of [repair sessions](flow.md#repair-sessions), the issues and comments about [flaky checks](#flaky-checks) and [dependency alerts](#dependency-alerts), the issues of [proposals](#proposals) and the comments on those of [patterns](flow.md#patterns), the removal of [the plan label](#the-plan-label), the [ready mark and accept label of a recorded release](#a-mark-of-the-app) and the comment on a [conflicting release pull request](flow.md#a-conflicting-release-pull-request) ([flow.md](flow.md)). Your own login is never used by it. Terms: [ready mark](../GLOSSARY.md#ready-mark), [accept label](../GLOSSARY.md#accept-label), [proposal](../GLOSSARY.md#proposal). Every label, line and mark in one place, for the author of an issue: [What partition reads from an issue](issues.md).

## Create your app

partition has no app of its own and no default: each instance uses the app of the person who runs it.

1. On GitHub open Settings → Developer settings → GitHub Apps → New GitHub App; for an organization, its settings instead of yours. Give it a name that is free on GitHub and any homepage URL. Switch **Webhook → Active** off unless an ingress is open.
2. Under **Permissions**, set the repository permissions of [the table](#settings-of-the-app); where it names a permission as read and as write, choose *Read and write*. Under **Subscribe to events**, tick its events (GitHub shows them only with an active webhook). Choose **Only on this account**, then **Create GitHub App**.
3. Note the **App ID** on the page of the app. Under **Private keys**, choose **Generate a private key**; GitHub downloads a `.pem` file. Keep it outside the repository on the machine of the dispatcher, at mode 0600:

   ```sh
   mkdir -p ~/.config/partition
   mv <downloaded>.pem ~/.config/partition/app.pem
   chmod 600 ~/.config/partition/app.pem
   ```

4. On the page of the app choose **Install App**, then the account, and select the repositories: every configured one and every one a [`Requires:`](#requires) line names.
5. Put id and key file into `partition.yaml`, then run `partition config check partition.yaml`:

   ```yaml
   github:
     app_id: 123456
     app_key_file: ~/.config/partition/app.pem
   ```

## Settings of the app

| Setting | Value |
| :-- | :-- |
| Repository permissions, read | Metadata, Contents, Issues, Pull requests, Checks, Actions, Commit statuses; Dependabot alerts, for the [issue of dependency alerts](#dependency-alerts) |
| Repository permissions, write | Issues, for the handover, the close, the reports, the issues of flaky checks and of dependency alerts, the proposals, the sub-issues of a breakdown with their links, and the faults of releases and repair sessions, and the [close of a released milestone](#requires); Contents and Pull requests, for the merges, the [deletion of the branch of a merged pull request](#the-branch-of-a-merged-pull-request) and the release pull request; Pull requests alone, for the [comment on a release pull request](#the-comment-on-a-release-pull-request) whose conflict a person has to resolve; Actions, only with a [`--candidate-workflow`](configuration.md#releases), to start it, or with [`merge: train`](flow.md#merge-train), to start failed runs of a train once more and to cancel those of a dropped one ([Merge train](#merge-train)); Commit statuses, only in partition's own repository with `merge: train`, to report the check `verify` of a head its train tested ([Merge train](#merge-train)); Workflows, only to merge the [workflow files](#workflow-files) an accepted issue names |
| Subscribed events | Issues, Issue comment, Pull request, Check suite, Check run |
| Webhook URL | `https://192.0.2.1/webhooks` for the [delivery log](#the-delivery-log); `https://<public host>/webhooks/github` for a dispatcher GitHub can reach; none with the reader alone |
| Webhook content type | `application/json` |
| Webhook secret | the content of `github.webhook_secret_file`; none with the delivery log |

The app must be installed on every configured repository and on every repository a `Requires:` line names.

A token is limited to one repository and to read permissions, and is replaced 10 minutes before it expires. The handover and the close use a second token of the repository that may write issues and nothing else, the merge a third that may write contents and pull requests and nothing else, which also [deletes the branch of a merged pull request](#the-branch-of-a-merged-pull-request); a [release](flow.md#the-release-pull-request-and-the-approval) creates and deletes its branch, opens, comments on and closes its pull request and merges it with that third one. The [comment on a release pull request](#the-comment-on-a-release-pull-request) that needs a person uses one that may write pull requests and nothing else. The start of a candidate workflow and, with [`merge: train`](flow.md#merge-train), the second start of the failed runs of a [train](#merge-train) and the cancel of the runs of a dropped one use another that may write Actions and nothing else; no other token gets that right. GitHub would also let its holder cancel and rerun any run and disable workflows. [`partition repo check`](#check-a-repository) alone mints one that may write contents and nothing else, to read the merge settings; it writes nothing with it. The commit status of a tested head uses one that may write commit statuses and nothing else. The merge of [workflow files](#workflow-files) the accepted text releases, and the branch of a [train](#merge-train) with such a pull request, use one that may write contents, pull requests and workflows; no other merge has that right.

**Actions: write** is new with releases. Add it under **Permissions** of the app and accept the request on the installation. Until then a release with a `--candidate-workflow` waits in `building`, and `partition release status` says that the app needs the permission Actions: write.

**Commit statuses: write** is new with the [light check](gate.md#the-two-steps) of partition's own repository; no other one needs it. Add it under **Permissions** of the app and accept the request on the installation. Until then nothing gets stuck: the log says once per start what is missing, `partition repo check` names it as advice, and the dispatcher sets the label `partition:full-gate`, so CI runs the whole gate on each pull request before it gets on a train.

**Workflows: write** is new with the merge of [workflow files](#workflow-files) an accepted issue names; partition's own repository does not need it. Add it under **Permissions** of the app and accept the request on the installation. Until then only an item whose pull request changes such files is handed over, with a reason that names the permission, and every other merge goes on; `partition repo check` names it as advice. To take the right back from partition, take the permission from the app.

**Dependabot alerts: read** is new with the [issue of dependency alerts](#dependency-alerts). Add it under **Permissions** of the app and accept the request on the installation. Until then, and where Dependabot alerts are disabled for a repository, no such issue is written, the log says once per start what is missing, and everything else goes on.

`PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE` come before `github.app_id` and `github.app_key_file`, each on its own. A key file that others can read is refused. No error and no log line shows the key.

To share the app with another tool, name a JSON file of this form in `github.app_config` instead of the two keys; together with them it is refused. A `keyCommand` is not supported.

```json
{ "app": { "appId": "123456", "keyFile": "~/.config/partition/app.pem" } }
```

## The session app

A second GitHub App, the **session app**, is what a session acts with on GitHub ([ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md)). It is optional: without it everything is as without this section. The worker and the session use [the token of the job](worker.md#the-token-of-the-job) in place of the logins of the machine.

Create it like [your app](#create-your-app), without a webhook, and install it on the repositories the workers deliver. Its repository permissions: Contents, Pull requests, Issues, Actions and Workflows *Read and write*; Checks, Commit statuses and Metadata read. Without Workflows a session cannot push a change of a workflow file; without Issues a `plan`, `red-base` or `acceptance` session gets no token, and a repair session opens no issue; without Actions a repair session runs no check again. Name it beside the app of partition, with a key file of mode 0600:

```yaml
github:
  app_id: 123456
  app_key_file: ~/.config/partition/app.pem
  session_app_id: 234567
  session_app_key_file: ~/.config/partition/session-app.pem
```

It has to be another app than that of partition, whose tokens may merge. Restart the dispatcher to take it in.

With it, every job that is handed out carries a token of the session app for the one repository of the job ([the protocol](protocol.md#pull)), made new for each job and valid for the hour GitHub gives it. The worker that holds the lease gets a [new one](protocol.md#token). No token is stored or logged.

| Session | May write |
| :-- | :-- |
| `implement`, `fix`, and every one that delivers a pull request or commits | contents, pull requests; workflow files where the app may |
| `repair` | as above, and issues and Actions where the app may |
| `plan`, `red-base`, `acceptance` | issues |
| every other one, such as `review` | nothing |

Every token also reads what the installation grants of contents, issues, pull requests, metadata, checks, commit statuses and Actions. When GitHub gives no token, for example because the app is not installed on the repository or lacks a permission, the job stays in the queue, the dispatcher logs the reason and asks again a minute later at the earliest.

With a session app, a pull request its bot opened is that of the item its branch names (`<type>/<number>-<slug>`), whatever its body says, and a pull request of a bot that is neither the session app nor the app of partition is that of no item. The dispatcher knows the bot by the login `<slug>[bot]`, read with `GET /app`.

## List the repositories of the app

An admin lists the repositories the app can reach with [`GET /v1/github/repositories`](read.md#repositories-the-github-app-can-reach). For it the dispatcher reads `GET /app`, for the address where the app is installed, and `GET /app/installations` as the app, then `GET /installation/repositories` of each installation, every page.

The token for that last read asks for **Metadata: read** and nothing else and names no repository, so it covers those of its installation. It is used for this read alone and is neither held nor logged. The permission is one the app has already; nothing is to be added to it.

## Check a repository

[`partition repo check`](running.md#check-a-repository) reads with the app and writes nothing: besides the requests that mint its two tokens (for each the installation and `POST /app/installations/{id}/access_tokens`), it sends only `GET`. The token is a read token, but for one request: GitHub names the setting `delete_branch_on_merge` only to a token that may write contents, so `GET /repos/{repo}` is sent with a token that asks for **Contents: write** and nothing else, and with the read token when the app lacks that right. A policy with [`merge: train`](flow.md#merge-train) adds the listing of `.github/workflows` and its files up to the first that runs for trains. One check of a repository sends 12 requests: the installation for its permissions, the two that mint the read token, then the head of the base, the labels, the check runs and the commit statuses of the head, `AGENTS.md`, `.agents/config.json` (also when the repository has no such file), and, after the two that mint the other token, the repository. A `release` section that names both workflows makes it 14 requests, one more for each of them. An app without Contents: write makes it one request less, since no second token is minted. Each further 100 labels of the repository are one request more. When the app is not installed, or suspended, the first request is the only one. [`GET /v1/github/repository-check`](read.md#check-a-repository) sends the same requests and keeps what it read for an hour; for a repository the store holds no base of, it reads the repository first, for its default branch, and not again at the end.

## Configuration

The `github` section of `partition.yaml` ([configuration.md](configuration.md)):

```yaml
github:
  app_id: 123456
  app_key_file: ~/.config/partition/app.pem
  webhook_secret_file: ~/.config/partition/webhook.secret
  reconcile: 5m
```

The repositories read and their labels are in the store ([configuration.md](configuration.md#repositories-and-labels)):

| Field | Meaning |
| :-- | :-- |
| the [repositories](configuration.md#repositories-and-labels) of the store | the repositories read; a delivery of another one is acknowledged and ignored |
| `github.app_id` | the App ID of [your app](#create-your-app) |
| `github.app_key_file` | the file with its private key, mode 0600 |
| `github.app_config` | a file shared with another tool that names both, instead of the two keys |
| `github.session_app_id`, `github.session_app_key_file` | [the session app](#the-session-app) and its key file, mode 0600; both or neither |
| `github.webhook_secret_file` | a file with mode 0600. Without it the dispatcher runs reader-only and serves no webhook endpoint |
| `github.ingress` | `reader`, or `deliveries` for the [delivery log](#the-delivery-log); not together with `github.webhook_secret_file` |
| `github.deliveries_every` | the interval of the reads of that log, default 10 seconds |
| `github.reconcile` | the interval of the reader, default 5 minutes; set it lower in reader-only operation. `--reconcile` overrides it |
| `settings labels --accept`, `settings repo set --accept-label` | the accept label of the instance, default `ready`, and of one repository, which overrides it |
| `settings labels --skip`, `settings repo set --skip-labels` | the skip labels of the instance, default `interactive`, `needs-decision` and `needs-refinement`, and of one repository, which replaces them |
| `settings repo set --plan-issues`, `--plan-label` | switch [the plan label](#the-plan-label) on for a repository, and name it, default `partition:plan` |
| `settings repo set --breakdown-issues`, `--breakdown-label` | switch [the breakdown label](#the-breakdown-label) on for a repository, and name it, default `partition:breakdown` |
| `settings repo set --accept-by-label`, `--accepted-label` | switch [the accepted label](#the-accepted-label) off for a repository, which is on by default, and name it, default `partition:accepted` |

## Events

Source `github` for both paths, so the same change is one event.

The types, their keys, payloads and when each is written are in the [reference of events](events.md#items-pull-requests-and-repositories).

- **The labels** are compared without case. The accept label is `ready` unless configured; the ready mark is required with any accept label.
- **The ready mark** is required besides the accept label; see [the ready mark](#the-ready-mark).
- **Releaser.** `item.accepted` names who released the text and whom the item [belongs to](items.md#whom-an-item-belongs-to): the author of the [ready mark](#the-ready-mark) that counts, or for a [mark of the app](#a-mark-of-the-app) the `by` of the newest record of a release of the text that did not end. A record still waiting to be written counts before an older mark. A failed read accepts nothing.
- **Required tags** of an item's jobs are its `needs:<tag>` labels, in `required_tags` of `item.accepted`.
- **Labels** of `item.accepted` are all labels of the issue at acceptance, in `labels`; a route with `label` in [configuration.md](configuration.md) matches on them.
- **Kinds of work.** An issue its [kind](issues.md#labels-that-choose-a-kind-of-work) refuses gets no `item.accepted`: two labels of which one is `flow:research` or `flow:review`; `flow:research` or `flow:review` without a route; a research or review issue without a `Cost limit: <amount> USD` line that parses. partition comments once per text and reason, with a first line `<!-- partition: refused <hash> -->`, and reads the issue again at the next change. An acceptance that stands for the text is not judged again, and an item that was taken keeps its kind, so only a report is refused for a changed text without the line.
- **Cost limit** is `cost_limit_usd` of `item.accepted`: the amount of the line `Cost limit: <amount> USD`, read like `Requires:`. Absent without a line that parses.
- **Waiting** is `waiting` of `item.accepted`: how many open issues of the same repository wait for the item, directly or through others, each counted once. It orders new items in the queue ([flow.md](flow.md)). It is counted once, right before the acceptance, with conditional reads of `/issues/{n}/dependencies/blocking`: none for an issue that blocks nothing, which the issue itself says, else one per issue on the way that blocks others, at most 20. Beyond that, and when a read fails, it is the number seen until then. It is not counted again, so it may be old: issues closed, opened or linked later do not change it. An event without it stays valid and counts as none.
- **Paths** are `paths` of `item.accepted`: the files of the lines `Touches:` of the issue, separated by commas. The line is read like `Requires:`, not in a code fence or an HTML comment. A leading `./`, backticks and spaces do not matter, a text in brackets after a path is dropped, and an entry with a space in it is no path. The line is a plan, not a promise; it orders new items in the queue ([flow.md](flow.md)). An event without it stays valid and has no overlap with any item.
- **The item of a pull request** is the `#<n>` after the first closing keyword in its body, else that of its branch `<type>/<n>-<slug>`. The keywords are `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves` and `resolved`, without case, and a colon may follow one, as in `Closes #<n>`. A pull request from a fork belongs to no item, as does one from the branch `agent/task-<n>` of a [task](flow.md#tasks), whatever its body says, and so does one whose base branch is not the base its item was accepted with, such as a release pull request into `main`. With a [session app](#the-session-app), a pull request of its bot goes by the branch alone, and one of another bot than it and the app of partition belongs to no item. An item keeps that base when the `base` of its repository changes, so its pull request is still recognized; a number with no accepted item goes by the current `base`. A pull request retargeted to the base gets its item with its next head, or when it is closed or merged.
- **An item** exists in the store only once it has an `item.accepted`; earlier events of it wait until then.
- A blocker added after the acceptance does not withdraw it.
- **A close** is read for every item that is not merged or closed, also after its acceptance was withdrawn: by the webhook `issues` (`closed`), and by the reader, which lists the open issues of the repository once per read and reads those of the items that are not in the list. So the first read after a start finds the issues closed before. A reopened and closed issue gives a new event; without the webhook the reader sees that only when it read the issue as open in between.
- The same text can be accepted again after a withdrawal, for example when the accept label is set again or a closed issue is opened again. The position of the withdrawal in the log makes the key a new one, and both paths find the same position.
- What a withdrawal and a new acceptance do to an item is up to its flow ([flow.md](flow.md)).
- Checks are check suites; a commit status alone gives no `checks.completed`. `PullState` returns both. Of several runs [the newest counts](#which-run-of-a-workflow-counts). A run of GitHub Actions has no check runs before its first job, for example while it waits for its concurrency group; it is waited for all the same, so `checks.completed` comes after the last run has ended.
- **Only the required checks.** With [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) the `checks.completed` with `success` of the pull request of an item comes once the [required checks](#the-required-checks) have passed and no other has failed, not before and without waiting for the rest. One that fails later gives a `checks.completed` with `failure` besides. The source asks once a check suite has completed and none failed, one GraphQL query each time until the log has the success.
- **The author** of a pull request is in `author` and `author_type` (`Bot` or `User`) of its events. An event without them stays valid.
- **Failed checks** of `checks.completed` with `failure` are in `failed_checks`: `name` and `url` of the check runs of the head that failed, each name once, at most 20. A cancelled one did not fail. The names are read only for a failed head, with `GET /repos/{repo}/commits/{sha}/check-runs?filter=latest`. A read that fails leaves the field out and does not hold the event back. An event without the field stays valid; the key is the same with and without it, so the names are those of the first time the head was seen red.
- **Dependency alerts** give no event of GitHub: the dispatcher reads them itself ([dependency alerts](#dependency-alerts)). For that the app needs the repository permission **Dependabot alerts: read** (read only). For an app that exists, add it under **Permissions** of the app and accept the request on the installation; no subscribed event is needed.

## What counts as a text of partition

partition finds again what it wrote by a mark: its issues and comments, and the removal of [the plan label](#the-plan-label). Anybody can write a mark, another GitHub App too, so a text counts only when the app of the dispatcher wrote it: GitHub names that app in `performed_via_github_app`, by its App ID or client ID. Where GitHub names no app, the login of the app's bot, `<slug>[bot]`, decides; the dispatcher reads the slug with `GET /app`, once per start and only then. A failed read is an error, so nothing is written a second time. A text of another app or bot counts like that of a person without rights, and texts partition wrote with its app before this rule count as before.

Three things are a person's and not the app's, since `partition` writes them with their login: the [ready mark of `partition issue ready`](#the-ready-mark), the [revert and the comment on its issue](#taking-a-merge-back), and the withdrawal of a release.

## The plan label

With `--plan-issues` on for a repository, the label `partition:plan` (or that of `--plan-label`) on an open issue asks for a [planning task](flow.md#planning-an-issue). It needs no accept label and no ready mark: the issue is not accepted, so it is a task and no item. GitHub lets only people with access to the repository set a label, but an issue template can set one for anyone who opens an issue: do not put the plan label into one. The old name `agent:plan` [counts as the same label](configuration.md#the-old-names-of-the-labels) until the changeover of the repository ends: exchanging one name for the other asks for no second plan, and partition takes off whichever names the issue has.

`plan.requested` is an event of the repository, not of an item, with `repo`, `issue`, `label`, `text_sha256` of title and text and `label_event`. The same text asks once; a changed title or text, and the label set anew, ask again. The label set anew is known by the id of its latest `labeled` event, read with `GET /repos/{repo}/issues/{n}/events`, so it is seen also when the removal was not. The reader lists the open issues with the plan label besides those with the accept label, also with pinax from REST.

Once the task is done, the [routine](flow.md#the-reaction-loop) `plans` of the dispatcher removes the label with `DELETE /repos/{repo}/issues/{n}/labels/{name}`, after it has read the issue once more and found the same title and text. The comment is written by the session, not by the app.

## The breakdown label

With `--breakdown-issues` on for a repository, the label `partition:breakdown` (or that of `--breakdown-label`) on an open Feature asks for its [breakdown](flow.md#starting-a-breakdown-with-a-label). It needs no accept label and no ready mark. Only a person with triage rights on the repository, or more, can set it; an issue template can set one for anyone who opens an issue, so do not put this label into one. partition creates no label: a person creates it once, and `partition repo check` names it while it is missing.

`breakdown.requested` is an event of the repository, not of an item, with `repo`, `issue`, `label` and `label_event`, the id of the latest `labeled` event. One such event is one request, however often the reader and a webhook see it, also after a restart. The reader lists the open issues with the label besides those with the accept label.

The [routine](flow.md#the-reaction-loop) `breakdowns` of the dispatcher starts the task; for that it reads the issue and its sub-issues with the app. Once the issues are written, it removes the label with `DELETE /repos/{repo}/issues/{n}/labels/{name}`.

## The accepted label

A person with write access sets the label `partition:accepted` (or that of `--accepted-label`) on an open issue, and the dispatcher accepts the title and the text the issue had then. It is not the accept label, by default `ready`, which an accepted issue keeps: the accepted label comes off once it is worked. It is on for every repository; `--accept-by-label=false` switches it off. partition creates no label: a person creates it once, and `partition repo check` names it while it is missing.

**Put it into no issue template.** A template sets its labels for anyone who opens an issue. GitHub names the author as the one who set them, so an author without write access accepts nothing, but one with write access accepts the issue without having decided to.

- **What is recorded.** The reader, which lists the open issues and the closed collecting issues with the label, and the webhook record each setting of the label once, as [`accepted.labeled`](events.md#items-pull-requests-and-repositories): who set it, whether they may write, and the hash of title and text with the times of their last change, from one GraphQL query. A failed read records nothing and says nothing; it is tried again.
- **What accepts.** The label was set by a person, not by an app or a bot, with the permission `write` or `admin`, and neither the title nor the text was changed since, or in the same second, as GitHub gives times in whole seconds.
- **When.** The [routine](flow.md#the-reaction-loop) `accept` of the dispatcher works the label as soon as its setting is recorded, beside the deliveries.
- **What follows.** A [release](#a-mark-of-the-app) in the name of that person: the record, the accept label and the ready mark. Right before the write title and text are compared once more. An issue with the label `interactive` gets the mark and no accept label. No skip label is taken off; a comment names those that keep the issue from starting. An issue that has the accept label and a mark for its text already gets nothing new.
- **When it accepts nothing,** a comment says why: who set it, no write access, a changed title or text, a closed issue, a label set before it was switched on or named, or a label GitHub names no event of, as after a rename of the label. For the last, the source waits a minute for the event; then set the label again. On a pull request the label does nothing.
- **On a [collecting issue](#the-collecting-issue)** it accepts not that issue but releases all versions shown there, [as the line `/release all` does](flow.md#releasing-the-issues-of-a-run). The same people may set it; a change of the text of the collecting issue, which the dispatcher writes, does not count. What is not released is named in the comment of the release.
- **Once.** One setting leads to one release, one mark and at most one comment, which begins with `<!-- partition: accepted label <id> -->`, also after a stop in between. The label comes off last. A label a person takes off before it is worked accepts nothing. Set again, it accepts the text of that time.
- **Switched off.** With `--accept-by-label=false` the label is one like any other: partition accepts nothing by it, leaves it on the issue and writes no comment. A label that was set before the switch was turned on, before its name was chosen or before the repository was added, or in the same second, accepts nothing afterwards either: it was not meant as a request then. It is taken off with a comment; set it again to accept the issue. A repository that is switched off as a whole accepts nothing by the label until it is switched on, and then the labels set in the meantime count. A [pause](queue.md#pause) does not hold it back: the issue is accepted and its sessions wait.

## The refine label

With `--refine-issues` on for a repository, the label `partition:refine` (or that of `--refine-label`) collects the open issues of a [refine run](flow.md#refine-runs). Setting it starts nothing, unless the repository has [`--refine-on-label`](flow.md#runs-that-start-by-themselves): then the reader and the webhook record each setting of the label, and the dispatcher starts a run 10 minutes after the last one. Such a run, and one at the time of `--refine-at`, reads the issues with the app. `partition refine start` lists the open issues with the label with the login of the person who runs it, `GH_TOKEN` or that of `gh`, as `issue ready` does, and reads the issues named with `--issue` one by one. Starting a run writes nothing to GitHub. The label comes off when the dispatcher [writes the issue](flow.md#writing-clear-versions) or a person releases it.

## The collecting issue

Once all tasks of a [refine run](flow.md#refine-runs) have ended and at least one issue [waits for a person](flow.md#refine-runs) (an open question, or a version the settings do not let the dispatcher write), the dispatcher writes one issue for the run with the app (Issues: write). It lists the issues that wait then, and no others; without one there is no collecting issue. It is titled `Refinement run <n>: <m> issues`, with the label `partition:refinement` only.

- **Never delivered.** It gets no ready mark, and an issue with the label `partition:refinement` is never accepted, also when a person sets the accept label; one that was accepted before is withdrawn. A refine run does not take it, and the accept and the refine label cannot be given that name.
- **Body.** A table with each listed issue: verdict, size, version, number of open questions and what happened meanwhile (`closed`, `text changed`, `gone`, `being written`, `written`, `released`, `not written` with the reason, `written, not finished` with the reason); the questions, numbered through the run, each with its issue, its options and the recommendation; and [how to answer](#answers) and to release, with the accepted label while it is on. A failed task is not in it; only a collecting issue written [before only waiting issues were listed](flow.md#refine-runs) has a row for it and names its reason.
- **Written anew.** While the run is open, until no listed issue waits any more and the dispatcher writes the table a last time and closes the issue as completed, the dispatcher reads its issues and the collecting issue again every 5 minutes and writes the whole body when what it says has changed, and once when the run was discarded, also when it was discarded after the issue was created and before all of it was written; then it records `refine.closed` and looks at the run no more. It never reads the body but for its first line: what a person adds to it is lost.
- **Comments.** Each issue with a new text (`changed` or `questions`) has a comment with the version, the title, the blockers, the issues that change the same files, what changes against the issue as it is at the time of writing, as a diff, and the complete text in a folded block. With a proposed split the comment says that the parts are released together, shows the difference of the issue to part 1 and then each part with the version, its title, blockers and complete text. What does not fit into one comment goes on in the next, marked `part 2 of 3`; nothing is cut. Questions that do not fit into the body stand in comments as well; the body keeps room for what its table can grow by, so which questions those are never changes. Each is written once; a session on answers adds comments for its new versions and, when questions do not fit into the body, comments for them as they are then.
- **Texts of sessions** stand in code blocks with a fence that they cannot end, so they mention nobody. Control and invisible characters are shown as `<U+…>`, `<!-- ready:` and `<!-- partition` are written as `<!- -`, and a line that begins with `/release` gets a `·` before it.
- **Releases.** For each [released issue](flow.md#releasing-the-issues-of-a-run) the app writes title and body, adds native blockers with `POST /repos/{repo}/issues/{n}/dependencies/blocked_by` and the database id of the blocker, writes the [release](#a-mark-of-the-app), takes labels off and at last closes the collecting issue as completed. The permission Issues: write covers all of it; a blocker in another repository needs the app installed there too.
- **Releases of a split.** Part 1 is written into the issue. The app reads `GET /repos/{repo}/issues/{n}/parent`, `.../dependencies/blocked_by` and `.../dependencies/blocking`, creates each other part with `POST /repos/{repo}/issues`, links it with `POST /repos/{repo}/issues/{parent}/sub_issues` and the database id of the child, and sets blockers as above, also on the issues the original blocked. The first line of a created issue is `<!-- split-part of=<owner>/<repo>#<n> part=<i> text=<hash> -->`, by which a repeated write finds it, only among the issues of [partition's app](#what-counts-as-a-text-of-partition). A parent or blocked issue in another repository needs the app installed there too. See [splits](flow.md#releasing-the-issues-of-a-run).
- **Once.** The log holds `refine.version` with the SHA-256 of each version and its comments before they are written, `refine.listed` with the number of the issue and those of the issues it lists and `refine.shown` with what its body said last; `refine.answered` holds what a session made of answers, with its versions. The issue and its comments are found again by their first line, only among those of [partition's app](#what-counts-as-a-text-of-partition), so a repeated or stopped write adds nothing. A failed write is tried again after 1 minute, doubling up to 1 hour.

### Answers

The comments of an open collecting issue of a run that is not closed are read at each sweep and at the webhook `issue_comment`; without an ingress for webhooks the reader finds a new one at its next sweep. Each new comment of an author with write access, checked as for [a ready mark](#events) by the association and then the permission `write` or `admin`, is one `refine.commented` with its id, author and text. A comment of anyone else or of an app is none, and since there is one per comment, a later edit changes nothing; a comment that was edited before it was first read is marked as `edited` and releases nothing. What follows is described with [the answers](flow.md#answers-in-the-collecting-issue).

Answers [of the web app](read.md#questions-of-refine-runs) are named in one comment of the app per request, such as `Questions 1 and 3 were answered in the web app.`, without the person and without their text. The comment is no answer, since it is of an app. It is written once: a failed write is tried again after 1 minute, doubling up to 1 hour, its first line keeps a repeated write from adding a second one, and the session does not wait for it. The run does not end before it is written.

## Flaky checks

A check that failed and later passed on the same commit is flaky. The log shows it when the head turns green after it was red: for each check of `failed_checks` one `check.flaky`, once per check and commit, with `repo`, `check`, `url`, `commit`, `pull`, `item` and `failed_at`. It is an event of the repository, not of an item, so it wakes no flow, and no flow decides differently because of it.

**What is not found.** A head turns from red to green only when somebody runs its checks again or a newer run of the same workflow passes: the flow answers a red head with a fix session, which pushes a new one. So partition finds what ran again, not every flaky test, and also a check that passed after an edit of the description. It also finds none when:

- the check passed on another commit, or was cancelled rather than failed;
- the head stayed red because another check still failed;
- the names could not be read when the head was red, or the check is beyond the first 20;
- the head is that of a pull request that was merged or closed before the pass was read;
- the check is a commit status only, or of the base branch.

It names the check, not the flaky test inside it, and runs nothing again by itself.

### The issue

With `--flaky-issues` on for a repository ([configuration.md](configuration.md)), from the second commit within 14 days on the dispatcher keeps one open issue per check: title and text name the check, the commits and the failed runs, and it has the label `bug` and no label that makes it ready. Names of checks are written as code, so none mentions a person or links an issue.

- The body starts with a mark, `<!-- partition:flaky-check sha256=<of the name> -->`. Before it creates one, the dispatcher looks for an open issue of [partition's app](#what-counts-as-a-text-of-partition) with that mark, so also a restart between the write and its record makes no second one. An issue of a person or of another app with the mark does not count.
- While the issue is open, every further case adds a comment, at most one a day; cases that wait for it share one comment. Two commits within 14 days are needed only to create an issue. A commit the issue or its comments name already is not told again.
- After the issue is closed, the next case that is the second within 14 days makes a new one.
- A failed write is tried again after 1 minute, doubling up to 1 hour. Switching the setting on also tells the cases of the last 14 days.

The record of what was told is the event `check.flaky_reported` of the source `dispatcher`. The calls are `GET /repos/{repo}/issues?state=open` and, for an open one, its comments, only when there is a case to tell.

## Dependency alerts

With the same `--dependency-issues` the dispatcher also reads the open [Dependabot alerts](https://docs.github.com/en/code-security/dependabot/dependabot-alerts/about-dependabot-alerts) of the repository, at most once an hour and only while the repository is switched on. An alert is due 7 days after it was created and only when a fixed version exists; until then the update bot has its turn. The due alerts that no issue names get **one** issue, since their fixes change the same lock files. While such an issue is open no second one is written; alerts that come later wait for the next.

The issue has the label `dependencies` and nothing that marks it as ready: a person marks it as ready. It names per package the vulnerable ranges, the first fixed version, the severity, the manifest and the advisories, and has the manifests in its `Touches:` line. Its criteria: the lock file of the `base` has no version in a reported range, the repository's own minimum age of releases is kept, and an override names its reason and when it can go. Alerts describe the default branch only, so the issue asks to look at the `base` first: an alert stays open after its fix is merged there, until the next release. It may stand in a public repository: it names published advisories of packages of a lock file.

- The first line of the body is a mark, `<!-- partition:dependency-alerts numbers=<n>,… -->`, that names the alerts. An alert that an issue of [partition's app](#what-counts-as-a-text-of-partition) names, open or closed, is not told again. The body is never edited, and the issue gets no comment.
- Names, ranges, versions and paths are data: set as code, without control and invisible characters and without a way to open an HTML comment; a name is cut to 200 characters. A path with a space, a comma or a backtick is counted in the `Touches:` line instead of named, and that line names at most 50 files. An advisory is linked only by a well-formed GHSA id.
- A body holds only so many alerts: those that do not fit are counted in it and wait for the next issue.
- A failed read or write is tried again with the next read, an hour later.

The log has the events `dependency.alerts_read`, with `repo` and `at`, before each read, and `dependency.alerts_reported`, with `repo`, `issue` and `alerts`, for what an issue names; both of the source `dispatcher`. The calls are `GET /repos/{repo}/dependabot/alerts?state=open`, and only when an alert is due that the log names no issue for, `GET /repos/{repo}/issues?state=open`, `GET /repos/{repo}/issues?state=all&since=…` and `POST /repos/{repo}/issues`.

## Proposals

A [pattern](flow.md#patterns) of a repository with `--observe-patterns` gives its own proposal, also without `--proposals`; new figures of it are a comment on the open issue, found again by its first line.

With `--proposals` on for a repository ([configuration.md](configuration.md)) the dispatcher writes the [proposals](flow.md#proposals-from-a-report) of an observation and of the findings of a report or a project review as issues of the app, with the label `partition:proposal` and no label that makes them ready; with `--refine-proposals` those of project reviews also get the refine label and `pbi`. Until the [changeover of the repository ends](configuration.md#the-old-names-of-the-labels), proposals with the old label `agent:proposal` are found too, so none is written twice. The first line of the body is a mark, `<!-- partition:proposal entry=… fingerprints=… phase=… -->`. Only an issue of [partition's app](#what-counts-as-a-text-of-partition) with the mark in its first line counts; a text further down can not pose as it. For an issue the log records, the fingerprints and the phase come from the log, so a change of the body, the line too, changes nothing. Only an issue written just before a stop, without a record yet, is found again by that line.

The command [`partition labels rename`](updating.md#the-old-names-of-the-labels) changes the labels with the login of a person, not the App.

The calls are `GET /repos/{repo}/issues?state=all&labels=partition:proposal`, and the same with `agent:proposal` until the changeover ends, `GET /repos/{repo}/issues/{n}` for a proposal whose label was taken off, and `POST /repos/{repo}/issues`. Close a proposal as not planned or as a duplicate to decline it.

With `--breakdown-issues` on, the dispatcher writes the [sub-issues of a breakdown](flow.md#the-sub-issues-of-a-breakdown), with the labels `partition:proposal` and `pbi`. The first line of each is `<!-- partition:breakdown feature=<owner>/<repo>#<n> fingerprint=… -->`, and only one of the app counts. The calls are `GET /repos/{repo}/issues/{n}` for the Feature and each existing blocker, `GET /repos/{repo}/issues?state=all&since=…` to find an issue again, `POST /repos/{repo}/issues`, `GET /repos/{repo}/issues/{n}/parent`, `POST /repos/{repo}/issues/{n}/sub_issues`, and `GET` and `POST /repos/{repo}/issues/{n}/dependencies/blocked_by`.

## Release pull requests

For a [release](flow.md#the-release-pull-request-and-the-approval) the dispatcher creates the branch `partition/release-<n>-<k>` at the commit of a candidate and a pull request from it into the default branch, and never pushes to the branch. It merges it with a merge commit, with the commit of the candidate as `sha`, only after a person approved that commit. A release that changes workflow files is merged by a person. The app does not ask for `workflows`: GitHub may refuse even the branch of such a commit, and then the release names the command for a person. The pull request is closed with a comment that starts with `<!-- partition:release-closed -->` when a newer candidate replaces it or the release is stopped, and the branch is deleted when the release ends. The pull request belongs to no item: its head is no branch of an issue and its base is not the `base` of the repository. A ruleset of the default branch holds for the merge, since the app is no bypass actor; when it refuses, the release asks a person.

## Conflicts of release pull requests

A change that goes straight into the default branch can make a release pull request conflict, which is no item and which partition does not deliver. The reader therefore watches every open pull request from a branch `release/*` of the repository itself into the default branch, whatever follows `release/`, and never one of a fork. It needs no setting: it runs for every repository that is switched on, and a [pause](queue.md#pause) of the repository or the instance holds it back. It only reads, and webhooks do not do it.

`release.conflicting` and `release.clean` belong to the repository, not to an item (the number in the key is that of the pull request), so they wake no flow; the dispatcher starts a [session that resolves the conflict](flow.md#a-conflicting-release-pull-request). Both have `repo`, `pull`, `branch`, `head`, `base_branch` (the default branch) and `base` (its head), the heads GitHub answered for. A conflict is recorded once per pull request and pair of heads, a clean state once after a conflict, and nothing before the first conflict. The last of the two events of a pull request says its state; one that is closed or merged is no longer read and gets no event. Should a head go back to a pair that had a conflict before, as after a forced push, that pair is not recorded again. A restart reads each pair again and records nothing twice.

A move of either head leads to a new query. While GitHub answers `UNKNOWN`, as it does right after a move, nothing is recorded and the next read asks again.

Calls per read and repository, on top of the list of open pull requests the reader reads anyway:

| Call | When | Quota |
| :-- | :-- | :-- |
| `GET /repos/{repo}/git/ref/heads/{default branch}`, one | there is an open release pull request | REST, conditional |
| GraphQL `mergeable`, one query per release pull request | either head moved, the answer was unknown, or once after a start | GraphQL |

With unmoved heads and a known answer the ref answers 304 and no query is asked, so it costs no quota.

### The comment on a release pull request

When a release pull request [needs a person](flow.md#a-conflicting-release-pull-request), the dispatcher says so in a comment on it. GitHub writes a comment on a pull request through the path of an issue (`POST /repos/{repo}/issues/{n}/comments`), but answers a token that may write issues only with 403 "Resource not accessible by integration". So this comment has a token of its own that asks for **Pull requests: write** and nothing else. The app has that permission for the merges, so nothing is to be added to it. Every other comment of the app goes to an issue, with the token that writes issues, except the one that says why a [release pull request](#release-pull-requests) of partition is closed, which has the token of the merge.

Before the comment the dispatcher asks whether the pull request is open (`GET /repos/{repo}/pulls/{n}`). How an owed comment ends:

| Case | What happens |
| :-- | :-- |
| written | `release.sync_commented` |
| the pull request is closed or merged | nothing is written: `release.sync_comment_dropped` with the `code` `closed` |
| 403 that is no rate limit, or the installation does not grant the permission | given up: the same event with `forbidden` |
| 404 or 410 | given up: the same event with `not_found` |
| a rate limit, which GitHub answers with 403 or 429, and every other failure | tried again with a growing wait, at most an hour |

A comment that is given up is not tried again, also not after a restart or once the permission is there. The [state](read.md#release-pull-requests-nobody-was-told-about) shows it with what needs a person.

## Faults of releases and repairs

For a [release](flow.md#faults-and-the-loop) the dispatcher writes each fault as an issue of the app with the label `bug` and no label that makes it ready, or as a comment on the open issue that has it. The first line of the body or comment is a mark, `<!-- partition:fault release=<n> fault=<candidate>/<number> -->`. Only a text of [partition's app](#what-counts-as-a-text-of-partition) with the mark in its first line counts.

The faults a [repair session](flow.md#repair-sessions) reports are written the same way, with the mark `<!-- partition:fault item=<n> fault=<position of the event>/<number> -->`. The number 0 is that of the comment on the item that names the faults over the limit.

The calls are `GET /repos/{repo}/issues?state=all&since=…` before a write, `GET /repos/{repo}/issues/{n}` for the known fault issues, `POST /repos/{repo}/issues`, and the comments of an issue (`GET` and `POST`). They use the token that writes issues.

## Requires

A line `Requires:` in the text of an issue names work of another repository, or of the same one, that the issue waits for. It has one of two forms:

```text
Requires: <owner>/<repo>@M<nnn> released
Requires: <owner>/<repo>#<n>
```

| Form | Waits for |
| :-- | :-- |
| `<owner>/<repo>@M<nnn> released` | a closed milestone of that repository whose title starts with that number: `M013`, `M13 Topic` and `M013 (1.2.0)` are the same. `rc` in place of `released` waits for the same |
| `<owner>/<repo>#<n>` | the Feature `#<n>`: closed as completed, and released. It is released when a release holds its last closed PBI or Bug, a sub-issue whose title starts with `[PBI]` or `[Bug]` or that has that label: the version in brackets in the title of its milestone, as `(1.2.0)`, is tagged, `v1.2.0` or `1.2.0`, or the highest tag `v<x.y.z>` holds a merge commit of it, of a pull request that closed it or has `(#<number>)` in its title |

- **How it is read.** One requirement a line, also as a list item; backticks do not matter. A line in a code fence or an HTML comment is not read, and a line of neither form is dropped, so it holds nothing back.
- **The Feature counts too.** The lines of the issue and, when its parent is a Feature (`[Feature]` in the title, or the label), those of the Feature must all be met.
- **What is not found is not met**, such as a repository the app is not installed on.

An issue that is not accepted because of a line is read again with the next read.

A person closes the milestone, or partition does in a repository with `--release-start milestone` once [a release brought its work out](flow.md#the-close-of-a-released-milestone): `PATCH /repos/{repo}/milestones/{n}` with `state: closed`, with the token that may write issues (Issues: write). partition creates and renames no milestone, moves no issue between them and opens none again.

## The ready mark

The accept label alone accepts nothing. The author of an issue in a public repository can edit its text after a person set the label, and the text becomes the task of an agent. The mark records which text a person accepted: after an edit it no longer holds, and an accepted issue is withdrawn.

It is a comment that starts with `<!-- ready: sha256=<64 hex> -->`, the SHA-256 of the body with LF line endings. It holds when the last such comment that counts has the hash of the current body. A comment of an owner, member or collaborator with write access counts, and one of partition's app [with a release record](#a-mark-of-the-app). The title is not hashed.

A person sets it with partition, or sets [the accepted label](#the-accepted-label) on GitHub and has the app write it:

```sh
partition issue ready <owner/repo#n>
```

The command shows the title and the text, asks for a yes (`--yes` skips the question), writes the comment and adds the accept label. Control characters and invisible characters of the text are shown as `\u{…}`. It hashes the text it showed; when the title or the text has changed by then, it writes nothing. It edits its own marker comment when that is the one that counts, else it adds one; after a mark of an app with another hash, it adds one (the command uses no app, so it cannot tell whether that app is partition's, whose mark may count for the dispatcher), or edits its own that is later still. A second run changes nothing. It writes with the login of the person, `GH_TOKEN` or else `gh auth token`, never with the GitHub App, since the mark is the decision of a person; a login without write access is told so before anything is written.

With `PARTITION_DATABASE_URL` the command takes the accept label of the repository from the store ([configuration.md](configuration.md#repositories-and-labels)). Without it, name it with `--label <label>`; `--label` also wins over the store.

```sh
partition issue ready --check <owner/repo#n>
```

This writes nothing and says whether the issue would be accepted, and if not every reason: closed, the accept label, a skip label, the mark, an open blocker, a [`Requires:`](#requires) line. It too needs a login with write access, as GitHub tells only such a login who may write. It exits with 0 when the issue would be accepted. The command has no log: when the answer depends on [a mark of an app](#a-mark-of-the-app), it says that only the dispatcher can judge it, and exits with 1.

Both forms of the command, with and without `--check`, also name what the text of the issue lacks, below the line `A session that delivers code will miss:`:

- a list below a heading `Acceptance criteria`, the one the [test of a release candidate](flow.md#the-test-of-a-candidate) reads;
- a `Touches:` line that names a path;
- a `Tests:` line that says what tests the change;
- a line `Level: low`, `medium` or `high`, the risk.

`Size: S`, `M` or `L` and `Tier: fast`, `standard` or `strong` are voluntary.

These are rules of form ([what partition reads from an issue](issues.md#lines)): a part that stands only in a code fence or an HTML comment counts as missing. They are warnings, not reasons: what is accepted or marked and the exit status stay the same, and without `--check` they are shown before the question, with `--yes` too. An issue for the [report flow](flow.md#the-report-flow) or for a [plan](flow.md#planning-an-issue) needs none of these parts; the command does not know the routes, so it cannot leave them out. They cost no further request.

Both forms also hint, after the line ``` `Touches:` does not cover these paths of the `Tests:` line: ```, at the paths in backticks of a `Tests:` line that no `Touches:` line covers ([why the tests belong into `Touches:`](issues.md#why-the-tests-belong-into-touches)). The hint too refuses nothing and costs no request.

Before it writes the mark, and before its question, `partition issue ready` names the [workflow files](#workflow-files) the `Touches:` line releases, as partition may then merge a change of them. `--check`, which writes no mark, does not.

Another tool may write the mark too: every comment of that form by such a person counts, whoever wrote the program.

### A mark of the app

The dispatcher can mark an issue for a person who released its text ([ADR 0009](adr/0009-what-partition-may-change-about-itself.md)). A [release in a refine run](flow.md#releasing-the-issues-of-a-run) does, an issue a refine run [writes without a person](flow.md#writing-clear-versions) gets no mark, and so does `POST /v1/ready` of the web listener, with which a signed-in person [marks an issue as ready](read.md#hand-an-issue-over) ([ADR 0014](adr/0014-what-a-person-may-do-in-the-web-app.md)); its reason says that the web app was used. [The accepted label](#the-accepted-label) does so too, with the label in its reason. No command releases an issue with the app.

A comment of a bot counts only when all of this holds, else it counts for nothing and an earlier mark still decides:

- the GitHub App of the dispatcher wrote it ([what counts as a text of partition](#what-counts-as-a-text-of-partition): `performed_via_github_app` names its App ID or client ID, or GitHub names no app and the author is the app's bot), so a mark of any other app counts for nothing, whatever its text;
- the log holds a [release record](../GLOSSARY.md#release-record) for this repository, this issue and the hash in the comment.

The repair of a red base is the one release no person makes ([ADR 0017](adr/0017-what-partition-starts-and-merges-without-a-person.md)): with `--red-base-repairs` the dispatcher [writes the issue and releases it](flow.md#the-dispatcher-releases-the-repair), with a release record of its own kind (`kind: red_repair`, `by: partition`). Such a mark counts by the same two rules.

The last mark that counts decides, whether a person's or the app's, and a changed text ends it as for a mark of a person. A record that cannot be read is an error, not a missing one.

The dispatcher first records the release, `issue.released` with the issue, the hash of the body, the person and the reason ([events](events.md#releases-of-issues)), and then writes the accept label, except for an issue with the label `interactive`, and after it the comment, which names the record. So a comment that is there says that both are written. A write that fails or is cut off is done again by the [routine](flow.md#the-reaction-loop) `accept` of the dispatcher, after a wait that doubles from one minute to an hour and starts again with the process. Once a release is written, nothing writes it again: a label a person removes stays off, unless it is removed before the comment is written. An issue that is closed, gone or moved, or whose text changed before the write, gets nothing, and `issue.release_ended` says why.

## Taking a merge back

`partition item revert <owner/repo#n>` ([when and how](items.md#take-a-merge-back)) writes with the login of a person, never with the GitHub App, which therefore needs no new permission. It opens the revert with the GraphQL mutation `revertPullRequest`, whose branch GitHub names `revert-<n>-<branch>`. No such branch and no body of such a pull request delivers an item: the body has no closing keyword, and the references in the reason are broken up. So partition neither reviews nor merges it, and what is merged without a person does not change. When the mutation fails and the base changed files of the pull request since the merge (GitHub compares at most 300), the command names them.

Repair what is small with a new issue; take back a change that is wrong as a whole, or when the base has to be good again at once.

## The base

The reader records when the `base` of a repository turns red or green. Red and green are those of the merge, one function of the checks counted by state ([the code host](#the-code-host)); a head that is neither, as with cancelled or running checks, writes nothing and does not end a red base. A commit merged inside a [merge train](flow.md#merge-train), before its last one, is never green; a failed check still makes it red. Such a commit is known by the dispatcher's record of the train, or by a passed check run `train-step` among the first 100 checks of the commit, with which CI says that it [spared the commit](gate.md#the-merges-of-a-green-train), whoever merged it. The events belong to the repository, not to an item (the number 0 in the key), and only a change of the state is written, so reading again or restarting adds none. `partition report` counts them ([report.md](report.md#report)), and with `--red-base-issues` a red base starts a [task](flow.md#a-red-base-leads-to-a-bug-issue). Webhooks do not read the base.

`base.red` has:

| Field | Meaning |
| :-- | :-- |
| `repo`, `branch`, `commit` | the head of the base when it was seen red |
| `failed_checks` | `name` and `url` of each check run and commit status that failed |
| `last_green` | the last commit known to be green, judged by its own checks |
| `green_unknown` | `true` when none of the last 100 commits is known to be green; `last_green` is absent then |
| `merges` | `commit`, `pull` and `item` of each commit after `last_green` up to `commit`, the oldest first; with `green_unknown` those of the last 24 hours, at most 20 |

The commit that broke the base may be any of `merges`, not only the head: checks of the ones between are often cancelled. The history follows first parents only. A commit pushed without a pull request has no `pull`, and a pull request of no item no `item`; a rebase merge is named once, with its newest commit. `base.green` has `repo`, `branch` and `commit`.

Calls per read and repository:

| Call | When | Quota |
| :-- | :-- | :-- |
| `GET /repos/{repo}/git/ref/heads/{branch}` | every read | REST, conditional |
| `GET /repos/{repo}/commits/{sha}/check-runs?filter=latest`, one per 100 check runs | every read | REST, conditional |
| `GET /repos/{repo}/actions/runs?head_sha={sha}`, the runs of the workflows, one per 100 | every read | REST, conditional |
| `GET /repos/{repo}/commits/{sha}/status`, one per 100 statuses | every read | REST, conditional |
| GraphQL `baseHistory`, one query | only when the base turns red | GraphQL |

An unchanged base answers all four reads with 304, which costs no quota. A token is replaced about every hour, and the first read with the new one may cost again.

## Bug issues

The reader records which issues with the label `bug` (compared without case) name the fault of which item, so that [the report](report.md#report) can count the faults that got through. The accept label and the ready mark play no part. Both events belong to the repository, not to an item: they make no item and wake no flow. Webhooks do not record them.

A bug issue names its cause in a line `Caused by: #<n>`, where `<n>` is the number of the issue that was delivered, not of its pull request. The line is read like `Requires:`, not in a code fence or an HTML comment; it may be a list item and have backticks, and a line that holds anything but one `#<n>` is no such line. Several lines name several causes. Whether `<n>` is a merged item is judged by the report.

`defect.reported` has `repo`, `issue` (the bug issue), `item` (the cause) and `created_at` (when the bug issue was created), once per pair of issue and cause. A bug issue without a cause is reported too, without `item`, so the report can count those. A bug issue counts while it is open or closed as completed. One closed as not planned or as a duplicate, one that loses the label, is deleted or transferred, and a line that is gone give `defect.withdrawn` with the same payload; what comes back is reported again.

Calls per read and repository, with both readers:

| Call | When | Quota |
| :-- | :-- | :-- |
| `GET /repos/{repo}/issues?state=all&labels=bug&sort=created&direction=asc`, one per 100 bug issues, open and closed | every read | REST, conditional |
| `GET /repos/{repo}/issues/{n}`, one per issue | a reported bug issue is no longer in the list; it is read once before it is withdrawn | REST, conditional |

An unchanged list answers with 304, which costs no quota. In the counts it is part of the route `GET /repos/{repo}/issues`.

## The two paths

The reader always runs. Beside it changes can arrive as webhooks, posted or read from the [delivery log](#the-delivery-log).

- **Webhook** `POST /webhooks/github`: the `X-Hub-Signature-256` HMAC is checked first; a wrong or missing one is 401. An item, a pull request and checks are read again from the API. A failed read or append is 500. GitHub does not resend a failed delivery by itself; the reader makes up for it.
- **Reader**: once at start and every interval it lists the open issues with the accept label of each repository and the open pull requests, and with [the plan label](#the-plan-label) on those with that label, with `--breakdown-issues` those with [the breakdown label](#the-breakdown-label), those with [the accepted label](#the-accepted-label), and the closed collecting issues with it, unless it is switched off, reads the issues that have a [priority](queue.md#priority-of-an-issue) and the open blockers of the high ones, at most 100 issues, looks again at accepted items and open pull requests the lists no longer hold, and reads the check suites of each open head, [the conflicts of release pull requests](#conflicts-of-release-pull-requests), [the base](#the-base) and [the bug issues](#bug-issues). After a close by the dispatcher it reads that repository at once, see [the close](#the-close). Every read is conditional (ETag per route and token); a 304 costs no quota and uses the cached answer.
  A **round** reads up to 4 repositories at the same time, each of them once, with one call at a time per repository; a slow or failing one holds up no other. The number is fixed: GitHub asks to avoid many calls at once. A rate limit ends the round: no further repository is begun, those being read stop, and the next round comes at the reset. A repository that is stopped this way is not listed as unreadable. The issues with a priority are read once, after the last repository. A read at once never runs beside a round, so no repository is read twice at the same time. The events of one repository keep their order; those of different repositories can mix. After each round the log has the line `reader round` with how long it took (`took`), how many repositories it read (`repositories`) and how many there are (`of`).
  Beside these rounds it looks after the **handed-over items** on an interval of its own. A person merges their pull requests, and without webhooks a whole round may pass before the merge is found. So at start and every 15 seconds the reader reads the pull request of each item in the step `handover` (`GET /repos/{repo}/pulls/{n}`) and records a merge as `pull_request.merged`, a close without a merge as `pull_request.closed`. A merge by a person is so seen within 15 seconds, however long a round takes. The number of the pull request is that of the state of the item, else of its last `pull_request.*` event; one the log holds as merged or closed is not read, so without a handed-over item with an open pull request nothing is read. The reads are conditional, so one without a change costs no quota. The events and their keys are those of the other paths, so a merge that several of them see is one event. During a rate limit none of these reads is made until its reset.

### The delivery log

With `github.ingress: deliveries` changes arrive within seconds although GitHub cannot reach the dispatcher ([ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md)). GitHub keeps every delivery of the webhook of the app with its payload, also when the URL never answers. The dispatcher reads this log and handles each new delivery as a posted webhook, so the events and their keys are the same.

Set it up in the settings of the app:

1. Under **Webhook**, switch **Active** on and set the URL to `https://192.0.2.1/webhooks`. GitHub posts every payload, those of private repositories too, to this URL. The address is reserved for documentation and leads to nobody; never enter a host that is not yours. A webhook secret is not needed.
2. Under **Permissions & events**, subscribe to the events of the [settings of the app](#settings-of-the-app).
3. In `partition.yaml`:

   ```yaml
   github:
     ingress: deliveries
   ```

How it works:

- Every 10 seconds (`github.deliveries_every`) it asks `GET /app/hook/deliveries` with the token of the app itself. When nothing is new, the answer is a 304. The payload is read, one call each, only for an event and a repository the dispatcher uses. The repository has only its number in the list, so one payload of a repository the dispatcher does not use is read once per start.
- A delivery only says where to look: the issue, the pull request or the checks are read again, so an old delivery changes nothing. One that fails is tried again at each read and holds up no other one. After 10 minutes the dispatcher leaves it to the reader and logs `a delivery is left to the reader`.
- No position is stored. A start begins with a round of the reader and with the deliveries since 2 minutes before it; one that was handled before adds no event. After a gap of more than 1,000 deliveries the older ones are left to the reader too.
- A rate limit of the log holds back only the log, until its reset.
- The reader goes on as before. A change that is in no delivery, such as a check on a pull request of a fork, becomes an event with its next round.
- An empty log is logged once, `the delivery log is empty`: then the webhook of the app is not active or has no events.

The calls are counted as `GET /app/hook/deliveries` and `GET /app/hook/deliveries/{id}` with the token `app:deliveries`; the events are counted as `webhook`. To go back, remove the key.

### The candidates from pinax

With `github.reader: pinax` the item part of the reader takes the candidate issues from the copy of [pinax](https://github.com/GravionLabs/pinax), a tool that keeps a local read copy of GitHub issues, instead of the list of issues with the accept label. pinax 0.13.0 or newer on the `PATH` of the dispatcher is a prerequisite of the role `server`. For each repository the reader runs `pinax refresh --repo <owner/name> --json` and `pinax list --repo <owner/name> --state open --json`, then reads live:

- every listed issue with the accept label of the repository (compared without case), also one the copy shows as blocked, as the [list of issues that wait for a blocker](read.md#issues-that-wait-for-a-blocker) needs its live read; an unchanged one is answered with `304`;
- every standing acceptance, whatever the copy shows.

The copy only rules candidates out: each `item.accepted` and `item.withdrawn` follows a live read of the issue, its mark, its blockers and `Requires:`, as with `rest`. A stale or wrong copy can only delay an acceptance. Webhooks and the pull requests are read as before.

The child gets the read token of the repository in `GH_TOKEN`, never in an argument or a file of partition. Its `XDG_STATE_HOME` and `XDG_CONFIG_HOME` are below `partition/pinax` in the cache directory of the user (`~/.cache` on Linux), so the copy and the accounts of the person on the machine are neither used nor changed. Of the other variables it gets only `PATH`, the home and temporary directories, the certificate and the proxy variables. A call ends after 2 minutes, and its output is bounded.

When `pinax` is missing, exits with an error, takes too long or answers something else, the reader logs `pinax failed, reading with REST` with the reason and reads this repository with REST. Each refresh is logged as `pinax refresh` with `outcome`, `rest_calls` and `graphql_points`; `rest_calls` counts the requests pinax sent, those answered `304` included.

A rate limit answer blocks its quota until the reset: nothing is sent before it, and the reader continues then. Every 10 minutes the dispatcher logs the calls and 304s per route and token, and the new and duplicate events per path.

Once an hour, and when it stops, it also appends the calls since the last such record to the event log: one event `github.calls` of the source `dispatcher`, of no item, with `since` and, per route and token, `calls` and `not_modified`. A token is named as in the log, such as `installation:owner/repo`; the token itself is never recorded. A record without calls is a count of zero. One that cannot be appended goes into the next. [The report](report.md#counted-figures) sums them. The requests of pinax are not among them.

## The handover

`Handover(item, reason)` adds the label `agent:handover` to the issue and one comment with the reason. A label added twice changes nothing, so a retry after a failed comment adds no second label. `Mark(item)` adds the label alone, without a comment. `Resume(item)` removes the label when a person gives the item back, the item ends because its issue is closed or it [waits only for blockers](handover.md#when-the-item-only-waits-for-a-blocker) after its release; one that is gone already is no error.

## The close

With `--close-issues` on for a repository ([configuration.md](configuration.md)) the merge of the pull request of an item closes its issue, whoever merged it and in whatever step the item was. GitHub does that itself only for a merge into the default branch.

The close is asked for at the first event of a merge in the log, `pull_request.merged` or `item.merge_done`, so once, in either order; a merge that was seen before, also before the setting was on, asks nothing. In a handover every pull request of the item counts, in a step before only the one its flow follows. The issue stays open when the pull request was not merged into the base of the item, when the merge came before the issue was accepted for the first time, when the issue was taken back before the merge and not accepted again, and when the merge was taken back. A person who opens the issue again keeps it open.

`Close(item, pull)` reads the issue and leaves it alone when it is closed already, gone or transferred. Else it writes one comment that names the pull request, then closes the issue as completed. The comment starts with the mark `<!-- partition: closed by #<pr> -->`; a repeat after a failed close finds it, among the comments of [partition's app](#what-counts-as-a-text-of-partition), and writes no second one. Both reads are conditional.

After the close the reader reads this repository once, items and pull requests, so an issue that waited only for this one is accepted without waiting for the interval. The reaction loop does not wait for that read. Closes before the read begins share it, and the interval goes on as before. During a rate limit nothing is read; the read after the reset covers it. Several repositories that wait for such a read are read like those of a [round](#the-two-paths). Each such read is logged as `reading at once`, and its calls are in the counts.

### The workflow of partition's own repository

The repository of partition has a second path, a net below this one: [`release-branch.yml`](../.github/workflows/release-branch.yml). `partition dispatch` neither installs nor needs it. On every push to `release/next` it runs the shared action `close-merged-issues` with the `GITHUB_TOKEN` of the run, which may read contents and pull requests and write issues. It creates and changes no pull request.

| | The dispatcher closes | The workflow closes |
| :--- | :--- | :--- |
| Which issues | the issue of the item | every open issue that `Closes`, `Fixes` or `Resolves #<n>` names, in a pull request merged into `release/next` since it left `main` or in a line below the subject of its commits |
| After whose merge | its own, and a person's of the pull request of the item | any, also while the dispatcher is stopped |
| Parents | none | a parent labeled `pbi` or `feature` once all its sub-issues are closed, repeating upwards, never an `epic`; the criteria of the parent are not read |
| Comment | the one above | `` Merged into `release/next` in #<pr>, ships with <milestone>. ``, once, also on an issue that is closed as completed already |
| Milestone | none | a PBI or Bug gets the open milestone with the lowest `M<nnn>` number, in place of another open one; a closed one is kept |

An issue the dispatcher closed stays closed and gets no second comment of the dispatcher, and at most one of the workflow. The workflow also removes the label `merged`. It leaves alone pull requests and issues closed as not planned.

An issue that is reopened while the pull request that names it is merged into `release/next` and not into `main` is closed again by the next push. Take the line out of the body of that pull request; a line in a commit message stays until the branch is merged into `main`.

Runs go one after the other and none is canceled (`queue: max`, at most 100 waiting). It can be started by hand, by default with `dry-run`, which only prints what it would close and which branches it would delete: `gh workflow run release-branch.yml --ref release/next`. GitHub offers that once the file is on `main`.

## The branch of a merged pull request

After the pull request of an item is merged, by the dispatcher or by a person, the dispatcher deletes its branch, unless `--delete-branches=false` is set for the repository ([configuration.md](configuration.md)). Leave GitHub's setting `delete_branch_on_merge` off: it also deletes `release/next` when its release pull request is merged.

`DeleteMergedBranch(repo, pr, base)` reads the pull request and keeps the branch, and says why, when it is:

- in another repository,
- the default branch or the `base` of the repository,
- protected, by a branch protection or a ruleset,
- the base or the head of another open pull request,
- or no longer at the head that was merged.

Else it deletes the ref (`DELETE /repos/{repo}/git/refs/heads/{branch}`) with the token of the merge, so no token gets a new right. GitHub deletes a ref without a condition on its commit, so the ref is read right before. A branch that is gone already counts as done. GitHub restores a deleted branch from the page of its pull request.

### Branches of other pull requests

The dispatcher deletes only the branches of its items. In partition's own repository the job `prune-branches` of [`release-branch.yml`](../.github/workflows/release-branch.yml) deletes the others on every push to `release/next`, with [`scripts/prune-branches.sh --remote`](../scripts/prune-branches.sh) and the `GITHUB_TOKEN` of the run. It deletes a branch when a pull request from it is merged and the branch is still at the merged commit. It keeps `main`, `release/next`, the head and the base of an open pull request, and every branch without a merged pull request. A branch that someone else deleted while the script ran is no failure.

git never deletes a local branch by itself. `scripts/prune-branches.sh` does it in a clone by the same rule, and keeps a branch that a worktree has checked out. `--dry-run` only prints what would go. Each line of the output names the commit, so `git branch <name> <commit>` brings a branch back.

## The code host

`CarriesPictures(repo, pr)` keeps the [branch of the pictures](flow.md#the-branch-of-the-pictures) out of a merge. It reads `GET /repos/{repo}/git/ref/heads/partition/pictures` and ends there without the branch. Else it compares the branch with the head (`GET /repos/{repo}/compare/{sha}...{head}`); a common commit that `compare` of the base does not hold refuses the merge. It then reads the files of the pull request and, when one adds or changes a picture, the tree of the branch.


`PullState(repo, pr)` returns state, head commit, mergeable state, the number of changed files, the check runs and commit statuses of the head and the checks of the base, counted by state, in one GraphQL query, and in the same query the names of the failed checks of the head and of the base: a check that failed, not one that was cancelled, each name once. It fails when the checks of the head are more than 100 or belong to another commit than the head. `PullFacts` turns it into the facts the merge judges: the checks of the head are `success` when there are some and every one has finished with `SUCCESS`, `NEUTRAL` or `SKIPPED`, `failure` as soon as one has finished otherwise, also cancelled, and empty while one runs or none has started.

### Which run of a workflow counts

A workflow can run more than once for one commit, for example on `opened` and again on `edited`. Of the runs of one workflow with the same event and commit only the newest counts, the one with the highest run number. This holds for `checks.completed` and its `failed_checks`, for `checks-green`, for the base and for the commits of a release:

- A newer run that has not ended is waited for. One that ended without passing before it had a check, such as with `startup_failure`, counts as a check with the name of the workflow.
- A newer run whose jobs were all skipped counts too, so give a job that must pass no `if:` that skips it on such an event.
- A run started again keeps its number.
- Two workflows never replace each other, also with jobs of the same name, nor do two events of one workflow, such as `push` and `pull_request`: they can test different code.
- A check of another app and a commit status always count.

The check suites of REST do not name their workflow. So the source also reads `GET /repos/{repo}/actions/runs?head_sha={sha}`, conditionally, when a head has more than one suite of GitHub Actions and one has not passed; `NotStartedChecks` does when the checks come from more than one run. This needs **Actions: read**. With more than 100 runs for a commit the queries leave out none, and of a base with more than 100 checks those beyond still count.

### Jobs GitHub did not start

GitHub ends the check run of a job it never started, for example after a failed payment or at the spending limit of the account, with the conclusion `failure`, like that of a job that ran and failed. Only for a merge that would be refused for a red check, `NotStartedChecks(repo, head)` reads `GET /repos/{repo}/commits/{sha}/check-runs?filter=latest` and, for each check run of GitHub Actions that ended `failure`, at most 20, its job with `GET /repos/{repo}/actions/jobs/{id}`, which has the id of the check run. A job was not started when it ended `failure` without a runner and without steps: a job that was cancelled or skipped, one that ran, and a check of another app are none. The words of GitHub do not decide this; they are read with `GET /repos/{repo}/check-runs/{id}/annotations`, the first annotation of the level `failure` of the first such check that gives one, and only go into the reason. The read token covers this with **Actions: read** and **Checks: read**, which the app has already. A read that fails is logged; without a check found by the reads that worked, the flow decides as for any red check.

### The required checks

For an item of a repository with [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) the merge then asks `RequiredChecks(repo, pr, head)`, unless a check has failed already. It reads the pull request once more with `PullState`, and the names of the required checks with `GET /repos/{repo}/rules/branches/{branch}`, which needs only Metadata: read and lists the rules of the active rulesets. The answer is `failure` as soon as any check has failed, `success` when every required one is there, has ended and passed, and empty otherwise. When the rules cannot be read or require no check, every check counts and the log says so for a failed read. In partition's own repository `light` takes the place of `verify` for a head that has only the [light check](gate.md#the-two-steps), and a head without a check run of either is never `success`. A classic branch protection is not in that list. GitHub refuses a merge its own rules do not allow in any case.

### The checks of the base

The checks of the base are judged by what they show about its code, not by GitHub's combined state, which is `FAILURE` for a cancelled check too:

- `failure` with at least one check that is `FAILURE`, `TIMED_OUT`, `STARTUP_FAILURE`, `ACTION_REQUIRED` or, for a commit status, `ERROR`. A failure counts even when another run of the same name, repeated or in parallel, passed or was cancelled: one run that failed shows a fault, if only a flaky test. Only a run that [a newer one](#which-run-of-a-workflow-counts) replaced does not.
- `success` when at least one is `SUCCESS` or `NEUTRAL` and the others are too or are `SKIPPED`.
- Empty, so unknown, otherwise: a check that is `CANCELLED`, `STALE` or still runs shows nothing, and neither do skipped checks alone.

A run of a workflow of GitHub Actions counts beside its checks (its check suite; those of other apps do not): one that has not ended is a check that still runs, one that was cancelled a cancelled check. A run that waits for its concurrency group, or that a newer one dropped from it, has no checks of its own, and without this a commit whose other workflows passed would be green although its tests never ran.

The counts of the base go beyond 100 checks. The names come from the first 100: of a base with more, no name is read, and `default` then [decides without them](flow.md#the-default-flow).

## Merge train

For a policy with [`merge: train`](flow.md#merge-train) the dispatcher writes the branches of trains. **Contents: write**, which the app has for the merges, covers them, and **Workflows: write** those of a train with a pull request that changes released [workflow files](#workflow-files); **Actions: write** is needed to start a failed run of a train once more and to cancel the runs of a dropped one. Add it under **Permissions** of the app and accept the request on the installation; without it a train with red checks waits, the runs of a dropped train go on to their end, and the log says what is missing. The calls:

- `GET /repos/{repo}/contents/.github/workflows` and each workflow, whether one runs on a push to `partition/train/**`, at most every 10 minutes per base;
- a build: `DELETE` and `POST /repos/{repo}/git/refs` for `partition/train-build/<base>/<number>`, one `POST /repos/{repo}/merges` per head (409 is a conflict), the same two for `partition/train/<base>/<number>`, so CI runs once per train (left out for a [tree that failed twice already](flow.md#merge-train)), `GET /repos/{repo}/git/commits/{sha}` for the tree when the base holds every head already, and the deletion of the first branch, also when the build fails;
- the checks: `GET /repos/{repo}/actions/runs?head_sha=…&branch=…&event=push` at each sweep, and `POST /repos/{repo}/actions/runs/{run}/rerun-failed-jobs`;
- a pull request that is refused because its train was red: `GET /repos/{repo}/actions/runs/{run}/jobs?filter=latest`, once per refusal, for the names of the jobs that failed, each once and at most 20, with **Actions: read**. A cancelled or skipped job did not fail. A read that fails or takes longer than 20 seconds is logged, and the refusal goes on without the names;
- a [dropped train](flow.md#merge-train): `GET /repos/{repo}/actions/runs?branch=…&event=push`, and `POST /repos/{repo}/actions/runs/{run}/cancel` for each run of exactly this branch that has not ended (409, it ended meanwhile, is no failure), tried once per train;
- the end: `GET /repos/{repo}/git/commits/{sha}` for the two trees and `DELETE` of the branch of the train.

Each pass of the loop also reads the head of the base and each pull request of a train.

In partition's own repository, with its [two steps of CI](gate.md#the-two-steps), two more writes:

- `POST /repos/{repo}/statuses/{head}` with `context: verify`, `state: success` and the run of the train as `target_url`, right before the merge of a head that has only the check `light`, with **Commit statuses: write**;
- `POST /repos/{repo}/issues/{pr}/labels` with `partition:full-gate`, which has CI run the whole gate, with the token that may write pull requests: at a handover, without the right above, and with `merge: direct`.

## The merge

`Merge(repo, pr, head, method)` is `PUT /repos/{repo}/pulls/{pr}/merge` with `sha` set to the approved head and `merge_method` from the policy (default `squash`; always `merge` for the [solution of a conflict](flow.md#a-conflicting-release-pull-request)), so GitHub refuses the merge when the head has moved. The reaction loop calls it only right after a `PullFacts` read that found the gates holding ([flow.md](flow.md)). A refusal comes back with GitHub's message, e.g. `HTTP 405: …` or `HTTP 409: Head branch was modified`.

The app is no bypass actor of any ruleset: required checks and reviews hold for its merges as for a person's.

### Workflow files

A workflow runs with the secrets of the repository. So a pull request that changes, adds, deletes or renames a file below `.github/workflows/` is reviewed and checked like any other, but a person merges it, unless a person released the change with the issue. The dispatcher merges it when all of this holds:

- **The accepted text names the files.** Its `Touches:` line has the name of each changed workflow file, or `.github/workflows/` for all of them. A wider name, such as `.github/` or `.`, does not count, and there are no patterns. A renamed file needs both of its names; one outside of `.github/workflows/` may be named by a folder above it.
- **A person released that text**: with a [ready mark](#the-ready-mark), in the web app or in a refine run. The [repair of a red base](flow.md#the-dispatcher-releases-the-repair) partition released by itself does not count, nor does an item accepted before partition kept who released it.
- **It is not the repository of partition**, whose workflow files are its gate and its releases.
- **The app has the permission Workflows: write** ([settings of the app](#settings-of-the-app)).

The review, the checks of the approved head and the [protected paths](flow.md#protected-paths) of the configuration hold as for every merge. Else the merge is refused with the reason `workflow_files`, which names up to ten of the files that are not released, or the missing permission ([what to do](handover.md#workflow_files)). The merge call of such files (`MergeWorkflows`) is that of [every merge](#the-merge) with a token of its own; `MayMergeWorkflows` makes that token before the merge or the train, and drops it after a refused call, so a permission that is taken away is found out. That GitHub merges workflow files with this token has not been tried yet: it is to be tried in a sandbox after the release.

There is one exception more, for the pull request that [resolves the conflict of a release pull request](flow.md#a-conflicting-release-pull-request) and for no pull request of an item: changes that only come over from the default branch do not stop its merge. `SyncNeedsPerson(repo, pr, facts, sync)` asks in this order, and the first that fails leaves the merge to a person:

- `GET /repos/{repo}/pulls/{pr}`: the pull request goes from the branch of the session, in the repository itself, into the release branch (reason `not_the_sync`).
- Two comparisons: its head contains the heads of the release and the default branch of the conflict (reason `not_the_sync`).
- The files of the pull request, as below. Each path below `.github/workflows/` that they name, old and new one of a renamed file, has to have the same blob and mode at the head of the pull request as at the head of the default branch that was merged in, or be absent in both; a symbolic link never counts as the same (reason `workflow_files`). The folder is read with `GET /repos/{repo}/git/trees/{sha}`, three requests per commit; a list GitHub cuts short leaves the merge to a person.

GitHub lets a token without `workflows` bring a workflow file that another branch of the repository has with the same content to a branch with a push; that it does so for a merge through the API too has not been tried against GitHub. A merge it refuses is a failed merge call, which is tried again and then told to a person.

`PullFiles(repo, pr, facts)` reads the same list for the [protected paths](flow.md#protected-paths) and returns every path, a renamed file with both, and which of them the pull request takes away: a removed file and the old name of a renamed one; GitHub does not count the second read while the pages are unchanged. `WorkflowFiles(repo, pr, facts)` reads `GET /repos/{repo}/pulls/{pr}/files` with the read token and returns the workflow files among them, a renamed one with both of its names.

- A renamed file counts with its old and its new path. GraphQL names only the new one, so the files are not a field of the `PullState` query.
- **Cost**: one REST request per 100 changed files, so one for most merges, and only when the read before the merge found nothing else against it. The number of files comes with `PullState` and costs nothing more. The answers hold the patches and are not cached.
- **The commit**: every file that is not removed names the commit the list is of. One of another commit than the head, or a list with another number of files than `PullState` gave, is a failed read. For a pull request that only removes files the number alone is compared, as GitHub names a commit of the base for those. A head pushed after the read is refused by the `sha` of the merge.
- A failed read of any page merges nothing and counts as a failed merge call, which is tried again.
- GitHub lists at most 3000 files. A pull request with more goes to a person at once, without a read.
