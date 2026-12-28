# GitHub as an event source

`partition dispatch` is the only process of partition that reads GitHub for work, package [`internal/github`](../internal/github/). It reads with installation tokens of a GitHub App of your own ([create one](#create-your-app)). Its only writes are the handover of an item, its end, the merge of an approved commit, where configured the close of its issue, the comment of a [report](flow.md#the-report-flow) with the close of its issue, the start of the candidate workflow of a [release](flow.md#releases), the branch, pull request and merge of its candidate the issues and comments of its [faults](flow.md#faults-and-the-loop) and of those of [repair sessions](flow.md#repair-sessions), the issues and comments about [flaky checks](#flaky-checks), [dependency updates](#dependency-updates) and [dependency alerts](#dependency-alerts), the issues of [proposals](#proposals) and the comments on those of [patterns](flow.md#patterns), the removal of [the plan label](#the-plan-label), the [ready mark and accept label of a recorded release](#a-mark-of-the-app) and the comment on a [conflicting release pull request](flow.md#a-conflicting-release-pull-request) ([flow.md](flow.md)). Your own login is never used by it. Terms: [ready mark](../GLOSSARY.md#ready-mark), [accept label](../GLOSSARY.md#accept-label), [proposal](../GLOSSARY.md#proposal). Every label, line and mark in one place, for the author of an issue: [What partition reads from an issue](issues.md).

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
| Repository permissions, read | Metadata, Contents, Issues, Pull requests, Checks, Actions, Commit statuses; Dependabot alerts, for the [issue of dependency alerts](#dependency-alerts); Code scanning alerts, for the [issue of code scanning alerts](#code-scanning-alerts); Secret scanning alerts, for the [notice of secret scanning alerts](#secret-scanning-alerts) |
| Repository permissions, write | Issues, for the handover, the close, the reports, the issues of flaky checks, of red dependency updates, of dependency alerts and of code scanning alerts, the proposals, the sub-issues of a breakdown with their links, and the faults of releases and repair sessions, and the [close of a released milestone](#requires); Contents and Pull requests, for the merges, the [deletion of the branch of a merged pull request](#the-branch-of-a-merged-pull-request) and the release pull request; Pull requests alone, for the [comment on a release pull request](#the-comment-on-a-release-pull-request) whose conflict a person has to resolve; Actions, only with a [`--candidate-workflow`](configuration.md#releases), to start it, or with [`merge: train`](flow.md#merge-train), to start failed runs of a train once more ([Merge train](#merge-train)) |
| Subscribed events | Issues, Issue comment, Pull request, Check suite, Check run |
| Webhook URL | `https://<public host>/webhooks/github`, only once an ingress is open (ADR 0004) |
| Webhook content type | `application/json` |
| Webhook secret | the content of `github.webhook_secret_file` |

The app must be installed on every configured repository and on every repository a `Requires:` line names.

A token is limited to one repository and to read permissions, and is replaced 10 minutes before it expires. The handover and the close use a second token of the repository that may write issues and nothing else, the merge a third that may write contents and pull requests and nothing else, which also [deletes the branch of a merged pull request](#the-branch-of-a-merged-pull-request); a [release](flow.md#the-release-pull-request-and-the-approval) creates and deletes its branch, opens, comments on and closes its pull request and merges it with that third one. The [comment on a release pull request](#the-comment-on-a-release-pull-request) that needs a person uses one that may write pull requests and nothing else. The start of a candidate workflow and, with [`merge: train`](flow.md#merge-train), the second start of the failed runs of a [train](#merge-train) use another that may write Actions and nothing else; no other token gets that right. GitHub would also let its holder cancel, rerun and disable workflows. [`partition repo check`](#check-a-repository) alone mints one that may write contents and nothing else, to read the merge settings; it writes nothing with it.

**Actions: write** is new with releases. Add it under **Permissions** of the app and accept the request on the installation. Until then a release with a `--candidate-workflow` waits in `building`, and `partition release status` says that the app needs the permission Actions: write.

**Dependabot alerts: read** is new with the [issue of dependency alerts](#dependency-alerts). Add it under **Permissions** of the app and accept the request on the installation. Until then, and where Dependabot alerts are disabled for a repository, no such issue is written, the log says once per start what is missing, and everything else goes on.

**Code scanning alerts: read** (`security_events` in the API) is needed for the [issue of code scanning alerts](#code-scanning-alerts). Add it under **Permissions** of the app and accept the request on the installation. Without it the setting is refused. When it is taken away later, no such issue is written, the log says once per start what is missing, and everything else goes on.

**Secret scanning alerts: read** (`secret_scanning_alerts` in the API) is needed for the [secret scanning alerts](#secret-scanning-alerts). Add it under **Permissions** of the app and accept the request on the installation. Without it the setting is refused. When it is taken away later, the alerts are not read, the log says once per start what is missing, and everything else goes on.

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
| `github.reconcile` | the interval of the reader, default 5 minutes; set it lower in reader-only operation. `--reconcile` overrides it |
| `settings labels --accept`, `settings repo set --accept-label` | the accept label of the instance, default `ready`, and of one repository, which overrides it |
| `settings labels --skip`, `settings repo set --skip-labels` | the skip labels of the instance, default `interactive` and `needs-decision`, and of one repository, which replaces them |
| `settings repo set --plan-issues`, `--plan-label` | switch [the plan label](#the-plan-label) on for a repository, and name it, default `partition:plan` |
| `settings repo set --breakdown-issues`, `--breakdown-label` | switch [the breakdown label](#the-breakdown-label) on for a repository, and name it, default `partition:breakdown` |

## Events

Source `github` for both paths, so the same change is one event.

The types, their keys, payloads and when each is written are in the [reference of events](events.md#items-pull-requests-and-repositories).

- **The labels** are compared without case. The accept label is `ready` unless configured; the ready mark is required with any accept label.
- **The ready mark** is required besides the accept label; see [the ready mark](#the-ready-mark).
- **Releaser.** `item.accepted` names who released the text and whom the item [belongs to](items.md#whom-an-item-belongs-to): the author of the [ready mark](#the-ready-mark) that counts, or for a [mark of the app](#a-mark-of-the-app) the `by` of the newest record of a release of the text that did not end. A record still waiting to be written counts before an older mark. A failed read accepts nothing.
- **Required tags** of an item's jobs are its `needs:<tag>` labels, in `required_tags` of `item.accepted`.
- **Labels** of `item.accepted` are all labels of the issue at acceptance, in `labels`; a route with `label` in [configuration.md](configuration.md) matches on them.
- **Kinds of work.** An issue its [kind](issues.md#labels-that-choose-a-kind-of-work) refuses gets no `item.accepted`: two labels of which one is `flow:research` or `flow:review`; `flow:risky`, `flow:research` or `flow:review` without a route; a research or review issue without a `Cost limit: <amount> USD` line that parses. partition comments once per text and reason, with a first line `<!-- partition: refused <hash> -->`, and reads the issue again at the next change. An acceptance that stands for the text is not judged again, and an item that was taken keeps its kind, so only a report is refused for a changed text without the line.
- **Cost limit** is `cost_limit_usd` of `item.accepted`: the amount of the line `Cost limit: <amount> USD`, read like `Requires:`. Absent without a line that parses.
- **Waiting** is `waiting` of `item.accepted`: how many open issues of the same repository wait for the item, directly or through others, each counted once. It orders new items in the queue ([flow.md](flow.md)). It is counted once, right before the acceptance, with conditional reads of `/issues/{n}/dependencies/blocking`: none for an issue that blocks nothing, which the issue itself says, else one per issue on the way that blocks others, at most 20. Beyond that, and when a read fails, it is the number seen until then. It is not counted again, so it may be old: issues closed, opened or linked later do not change it. An event without it stays valid and counts as none.
- **Paths** are `paths` of `item.accepted`: the files of the lines `Touches:` of the issue, separated by commas. The line is read like `Requires:`, not in a code fence or an HTML comment. A leading `./`, backticks and spaces do not matter, a text in brackets after a path is dropped, and an entry with a space in it is no path. The line is a plan, not a promise; it orders new items in the queue ([flow.md](flow.md)). An event without it stays valid and has no overlap with any item.
- **The item of a pull request** is the `#<n>` after the first closing keyword in its body, else that of its branch `<type>/<n>-<slug>`. The keywords are `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves` and `resolved`, without case, and a colon may follow one, as in `Closes #<n>`. A pull request from a fork belongs to no item, as does one from the branch `agent/task-<n>` of a [task](flow.md#tasks), whatever its body says, and so does one whose base branch is not the base its item was accepted with, such as a release pull request into `main`. With a [session app](#the-session-app), a pull request of its bot goes by the branch alone, and one of another bot than it and the app of partition belongs to no item. An item keeps that base when the `base` of its repository changes, so its pull request is still recognized; a number with no accepted item goes by the current `base`. A pull request retargeted to the base gets its item with its next head, or when it is closed or merged.
- **An item** exists in the store only once it has an `item.accepted`; earlier events of it wait until then.
- A blocker added after the acceptance does not withdraw it.
- **A close** is read for every item that is not merged or closed, also after its acceptance was withdrawn: by the webhook `issues` (`closed`), and by the reader, which lists the open issues of the repository once per read and reads those of the items that are not in the list. So the first read after a start finds the issues closed before. A reopened and closed issue gives a new event; without the webhook the reader sees that only when it read the issue as open in between.
- The same text can be accepted again after a withdrawal, for example when the accept label is set again or a closed issue is opened again. The position of the withdrawal in the log makes the key a new one, and both paths find the same position.
- What a withdrawal and a new acceptance do to an item is up to its flow ([flow.md](flow.md)).
- Checks are check suites; a commit status alone gives no `checks.completed`. `PullState` returns both.
- **Only the required checks.** With [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) the `checks.completed` with `success` of the pull request of an item comes once the [required checks](#the-required-checks) have passed and no other has failed, not before and without waiting for the rest. One that fails later gives a `checks.completed` with `failure` besides. The source asks once a check suite has completed and none failed, one GraphQL query each time until the log has the success.
- **The author** of a pull request is in `author` and `author_type` (`Bot` or `User`) of its events. An event without them stays valid.
- **Failed checks** of `checks.completed` with `failure` are in `failed_checks`: `name` and `url` of the check runs of the head that failed, each name once, at most 20. A cancelled one did not fail. The names are read only for a failed head, with `GET /repos/{repo}/commits/{sha}/check-runs?filter=latest`. A read that fails leaves the field out and does not hold the event back. An event without the field stays valid; the key is the same with and without it, so the names are those of the first time the head was seen red.
- **Dependency alerts** give no event of GitHub: the dispatcher reads them itself ([dependency alerts](#dependency-alerts)). For that the app needs the repository permission **Dependabot alerts: read** (read only). For an app that exists, add it under **Permissions** of the app and accept the request on the installation; no subscribed event is needed.

## What counts as a text of partition

partition finds again what it wrote by a mark: its issues and comments, and the removal of [the plan label](#the-plan-label). Anybody can write a mark, another GitHub App too, so a text counts only when the app of the dispatcher wrote it: GitHub names that app in `performed_via_github_app`, by its App ID or client ID. Where GitHub names no app, the login of the app's bot, `<slug>[bot]`, decides; the dispatcher reads the slug with `GET /app`, once per start and only then. A failed read is an error, so nothing is written a second time. A text of another app or bot counts like that of a person without rights, and texts partition wrote with its app before this rule count as before.

Three things are a person's and not the app's (but for the [merge the dispatcher takes back itself](#a-merge-that-is-taken-back)), since `partition` writes them with their login: the [ready mark of `partition issue ready`](#the-ready-mark), the [revert and the comment on its issue](#taking-a-merge-back), and the withdrawal of a release.

## The plan label

With `--plan-issues` on for a repository, the label `partition:plan` (or that of `--plan-label`) on an open issue asks for a [planning task](flow.md#planning-an-issue). It needs no accept label and no ready mark: the issue is not accepted, so it is a task and no item. GitHub lets only people with access to the repository set a label, but an issue template can set one for anyone who opens an issue: do not put the plan label into one. The old name `agent:plan` [counts as the same label](configuration.md#the-old-names-of-the-labels) until the changeover of the repository ends: exchanging one name for the other asks for no second plan, and partition takes off whichever names the issue has.

`plan.requested` is an event of the repository, not of an item, with `repo`, `issue`, `label`, `text_sha256` of title and text and `label_event`. The same text asks once; a changed title or text, and the label set anew, ask again. The label set anew is known by the id of its latest `labeled` event, read with `GET /repos/{repo}/issues/{n}/events`, so it is seen also when the removal was not. The reader lists the open issues with the plan label besides those with the accept label, also with pinax from REST.

Once the task is done, the dispatcher removes the label with `DELETE /repos/{repo}/issues/{n}/labels/{name}`, after it has read the issue once more and found the same title and text. The comment is written by the session, not by the app.

## The breakdown label

With `--breakdown-issues` on for a repository, the label `partition:breakdown` (or that of `--breakdown-label`) on an open Feature asks for its [breakdown](flow.md#starting-a-breakdown-with-a-label). It needs no accept label and no ready mark. Only a person with triage rights on the repository, or more, can set it; an issue template can set one for anyone who opens an issue, so do not put this label into one. partition creates no label: a person creates it once, and `partition repo check` names it while it is missing.

`breakdown.requested` is an event of the repository, not of an item, with `repo`, `issue`, `label` and `label_event`, the id of the latest `labeled` event. One such event is one request, however often the reader and a webhook see it, also after a restart. The reader lists the open issues with the label besides those with the accept label.

At the start the dispatcher reads the issue and its sub-issues with the app. Once the issues are written, it removes the label with `DELETE /repos/{repo}/issues/{n}/labels/{name}`.

## The refine label

With `--refine-issues` on for a repository, the label `partition:refine` (or that of `--refine-label`) collects the open issues of a [refine run](flow.md#refine-runs). Setting it starts nothing, unless the repository has [`--refine-on-label`](flow.md#runs-that-start-by-themselves): then the reader and the webhook record each setting of the label, and the dispatcher starts a run 10 minutes after the last one. Such a run, and one at the time of `--refine-at`, reads the issues with the app. `partition refine start` lists the open issues with the label with the login of the person who runs it, `GH_TOKEN` or that of `gh`, as `issue ready` does, and reads the issues named with `--issue` one by one. No run writes to GitHub, and the label stays.

## The collecting issue

Once all tasks of a [refine run](flow.md#refine-runs) have ended and one gave a result, the dispatcher writes one issue for the run with the app (Issues: write), titled `Refinement run <n>: <m> issues`, with the label `partition:refinement` only.

- **Never delivered.** It gets no ready mark, and an issue with the label `partition:refinement` is never accepted, also when a person sets the accept label; one that was accepted before is withdrawn. A refine run does not take it, and the accept and the refine label cannot be given that name.
- **Body.** A table with each issue of the run: verdict, size, version, number of open questions and what happened meanwhile (`closed`, `text changed`, `gone`); the issues whose task failed, with the reason; the questions, numbered through the run, each with its issue, its options and the recommendation; and [how to answer](#answers) and to release. An issue that was [released](flow.md#releasing-the-issues-of-a-run) says `released` there.
- **Written anew.** While the run is open the dispatcher reads its issues and the collecting issue again every 5 minutes and writes the whole body when what it says has changed, and once when the run was discarded, also when it was discarded after the issue was created and before all of it was written; then it records `refine.closed` and looks at the run no more. It never reads the body but for its first line: what a person adds to it is lost.
- **Comments.** Each issue with a new text (`changed` or `questions`) has a comment with the version, the title, the blockers, the issues that change the same files, what changes against the issue as it is at the time of writing, as a diff, and the complete text in a folded block. With a proposed split the comment says that the parts are released together, shows the difference of the issue to part 1 and then each part with the version, its title, blockers and complete text. What does not fit into one comment goes on in the next, marked `part 2 of 3`; nothing is cut. Questions that do not fit into the body stand in comments as well; the body keeps room for what its table can grow by, so which questions those are never changes. Each is written once; a session on answers adds comments for its new versions and, when questions do not fit into the body, comments for them as they are then.
- **Texts of sessions** stand in code blocks with a fence that they cannot end, so they mention nobody. Control and invisible characters are shown as `<U+…>`, `<!-- ready:` and `<!-- partition` are written as `<!- -`, and a line that begins with `/release` gets a `·` before it.
- **Releases.** For each [released issue](flow.md#releasing-the-issues-of-a-run) the app writes title and body, adds native blockers with `POST /repos/{repo}/issues/{n}/dependencies/blocked_by` and the database id of the blocker, writes the [release](#a-mark-of-the-app), takes labels off and at last closes the collecting issue as completed. The permission Issues: write covers all of it; a blocker in another repository needs the app installed there too.
- **Releases of a split.** Part 1 is written into the issue. The app reads `GET /repos/{repo}/issues/{n}/parent`, `.../dependencies/blocked_by` and `.../dependencies/blocking`, creates each other part with `POST /repos/{repo}/issues`, links it with `POST /repos/{repo}/issues/{parent}/sub_issues` and the database id of the child, and sets blockers as above, also on the issues the original blocked. The first line of a created issue is `<!-- split-part of=<owner>/<repo>#<n> part=<i> text=<hash> -->`, by which a repeated write finds it, only among the issues of [partition's app](#what-counts-as-a-text-of-partition). A parent or blocked issue in another repository needs the app installed there too. See [splits](flow.md#releasing-the-issues-of-a-run).
- **Once.** The log holds `refine.version` with the SHA-256 of each version and its comments before they are written, `refine.listed` with the number of the issue and `refine.shown` with what its body said last; `refine.answered` holds what a session made of answers, with its versions. The issue and its comments are found again by their first line, only among those of [partition's app](#what-counts-as-a-text-of-partition), so a repeated or stopped write adds nothing. A failed write is tried again after 1 minute, doubling up to 1 hour.

### Answers

The comments of an open collecting issue of a run that is not closed are read at each sweep and at the webhook `issue_comment`; without an ingress for webhooks the reader finds a new one at its next sweep. Each new comment of an author with write access, checked as for [a ready mark](#events) by the association and then the permission `write` or `admin`, is one `refine.commented` with its id, author and text. A comment of anyone else or of an app is none, and since there is one per comment, a later edit changes nothing; a comment that was edited before it was first read is marked as `edited` and releases nothing. What follows is described with [the answers](flow.md#answers-in-the-collecting-issue).

## Flaky checks

A check that failed and later passed on the same commit is flaky. The log shows it when the head turns green after it was red: for each check of `failed_checks` one `check.flaky`, once per check and commit, with `repo`, `check`, `url`, `commit`, `pull`, `item` and `failed_at`. It is an event of the repository, not of an item, so it wakes no flow, and no flow decides differently because of it.

**What is not found.** A head turns from red to green only when somebody runs its checks again: the flow answers a red head with a fix session, which pushes a new one. So partition finds what a person or a repair session ran again, not every flaky test. It also finds none when:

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

## Dependency updates

A pull request of a bot that updates dependencies belongs to no item. With `--dependency-issues` on for a repository ([configuration.md](configuration.md)), the dispatcher writes one issue for it when the checks of its head completed with a failure. It counts when its author is a bot, its branch is in the same repository and starts with `renovate/` or `dependabot/`, and its base is the `base` of the repository. A green one gives no issue: a person merges it.

The issue has the label `dependencies` and nothing that marks it as ready: a person reads it and marks it as ready. It names the pull request, its head and the failed checks with their runs, asks for the updates on a branch and pull request of their own, not on the branch of the bot, and has the files of the pull request in a `Touches:` line.

- The title of the pull request, names of checks and files are data: set as code, without control and invisible characters and without a way to open an HTML comment. A title or name is cut to 200 characters and a URL longer than 500 is left out. At most 50 files are named; one with a space, a comma or a backtick is counted instead.
- While the [base](#the-base) is red no issue is written; it follows when the base is green and the head is still red. A repository that is switched off gets no new issue.
- One pull request gets one issue, also after it was closed. The first line of its body is a mark, `<!-- partition:dependency pull=<n> head=<commit> -->`, by which a stop between the write and its record makes no second one; only an issue of [partition's app](#what-counts-as-a-text-of-partition) counts. The body is never edited.
- While the issue is open, a new red head gives a comment, and one comment says when the pull request is merged, closed or green. There is at most one comment a day; news that has to wait is told when the day is over, as it holds then. A closed issue gets none.
- A failed write is tried again after 1 minute, doubling up to 1 hour. Switching the setting on also writes the issues of the updates that are open and red. Switching it off ends the comments too.

A head the log saw before the author was recorded is checked by reading the pull request before the issue is written.

The record of what was told is the event `dependency.reported` of the source `dispatcher`, with `repo`, `pull`, `head`, `issue` and `news`: `due` right before an issue is created, `red`, `green`, `merged` or `closed` for what was told, `none` when there was no issue to tell, and `not_one` for a pull request that is no update of a bot. The calls, only when there is something to tell, are `GET /repos/{repo}/pulls/{n}`, `GET /repos/{repo}/issues?state=all&since=…` and `GET /repos/{repo}/pulls/{n}/files` before an issue, `GET /repos/{repo}/issues/{n}` and its comments before a comment, `POST /repos/{repo}/issues` and `POST` of a comment. The writes use the token that writes issues.

## Dependency alerts

With the same `--dependency-issues` the dispatcher also reads the open [Dependabot alerts](https://docs.github.com/en/code-security/dependabot/dependabot-alerts/about-dependabot-alerts) of the repository, at most once an hour and only while the repository is switched on. An alert is due 7 days after it was created and only when a fixed version exists; until then the update bot has its turn. The due alerts that no issue names get **one** issue, since their fixes change the same lock files. While such an issue is open no second one is written; alerts that come later wait for the next.

The issue has the label `dependencies` and nothing that marks it as ready: a person marks it as ready. It names per package the vulnerable ranges, the first fixed version, the severity, the manifest and the advisories, and has the manifests in its `Touches:` line. Its criteria: the lock file of the `base` has no version in a reported range, the repository's own minimum age of releases is kept, and an override names its reason and when it can go. Alerts describe the default branch only, so the issue asks to look at the `base` first: an alert stays open after its fix is merged there, until the next release. It may stand in a public repository: it names published advisories of packages of a lock file.

- The first line of the body is a mark, `<!-- partition:dependency-alerts numbers=<n>,… -->`, that names the alerts. An alert that an issue of [partition's app](#what-counts-as-a-text-of-partition) names, open or closed, is not told again. The body is never edited, and the issue gets no comment.
- Names, ranges, versions and paths are data, written as those of a [dependency update](#dependency-updates). An advisory is linked only by a well-formed GHSA id.
- A body holds only so many alerts: those that do not fit are counted in it and wait for the next issue.
- A failed read or write is tried again with the next read, an hour later.

The log has the events `dependency.alerts_read`, with `repo` and `at`, before each read, and `dependency.alerts_reported`, with `repo`, `issue` and `alerts`, for what an issue names; both of the source `dispatcher`. The calls are `GET /repos/{repo}/dependabot/alerts?state=open`, and only when an alert is due that the log names no issue for, `GET /repos/{repo}/issues?state=open`, `GET /repos/{repo}/issues?state=all&since=…` and `POST /repos/{repo}/issues`.

## Code scanning alerts

With `--code-scanning-issues` on for a repository ( [configuration.md](configuration.md)) the dispatcher reads the open [code scanning alerts](https://docs.github.com/en/code-security/code-scanning/managing-code-scanning-alerts/about-code-scanning-alerts) of the default branch, at most once an hour and only while the repository is switched on. An alert is due when its severity is at least the configured one (default `high`) and it was created at least the configured number of days ago (default 7). The severity is the security severity of the alert; an alert without one counts as `high` for a rule of severity `error`, `medium` for `warning` and `low` for `note`. The due alerts that no issue counts get **one** issue. While such an issue is open no second one is written; alerts that come later wait for the next.

The issue has the label of the setting (default `security`) and nothing that marks it as ready: a person marks it as ready. A security flaw goes into no public issue, as with a [report](flow.md#the-report-flow):

- Unless GitHub says that the repository is private, the issue holds only the count of the alerts, their severities and a link to the alerts tab: no rule, no file, no line. Without that answer nothing is written.
- In a private repository it also names each alert with its link, rule, file and line, and has the files in a `Touches:` line. The issue stays as it is when the repository is made public later: look at it, and at the others, before that.

The first line of the body is a mark, `<!-- partition:code-scanning batch=<time> -->`, which names no alert; by it an issue written right before a stop is found again. Only an issue of [partition's app](#what-counts-as-a-text-of-partition) counts. The body is never edited, and the issue gets no comment. An alert that an issue counts is not told again, also after the issue was closed or the alert reopened. A failed read or write is tried again with the next read, an hour later. partition neither fixes nor closes an alert.

The log has the events `code_scanning.read`, with `repo` and `at`, before each read, `code_scanning.due`, with `repo`, `batch`, `alerts` and `at`, before an issue is written, and `code_scanning.reported`, with `issue` besides, once it is; all of the source `dispatcher`, with numbers of alerts and nothing that says where one is. The calls per read are `GET /repos/{repo}/code-scanning/alerts?state=open`, conditional, one per page of 100; only when an alert is due that no issue counts, `GET /repos/{repo}/issues?state=open` and, while a batch has no issue on record, `GET /repos/{repo}/issues?state=all&since=…`; and only for an issue to write, `GET /repos/{repo}`, for whether it is private, and `POST /repos/{repo}/issues`. The write uses the token that writes issues. Switching the setting on also calls `GET /repos/{repo}/installation`, for the permission.

## Secret scanning alerts

With `--secret-scanning-alerts` on for a repository (the setting `secret_scanning`, [configuration.md](configuration.md)) the dispatcher reads the open [secret scanning alerts](https://docs.github.com/en/code-security/secret-scanning/introduction/about-secret-scanning) of the repository, at most once an hour and only while the repository is switched on. A security flaw goes to no public place: **no issue is written**, in a public and in a private repository. Instead

- the [notifier](configuration.md#notifications) sends one message when a read finds alerts that the read before did not have, also an alert that was resolved and then reopened. The message names the repository and links its list of alerts, which GitHub shows only to those who may see it. It holds no secret, no type, no place and no number of an alert. Without `notify.url_file` nothing is sent, and an alert found then is not told later,
- the [state](read.md#secret-scanning-alerts) counts the open alerts of the repository.

The alerts are those GitHub lists by default; [generic patterns](https://docs.github.com/en/code-security/secret-scanning/introduction/supported-secret-scanning-patterns), which its API lists only when they are named, are not read. GitHub is asked to leave the secrets out of its answer (`hide_secret=true`), and of what it answers only the numbers of the alerts are kept. A failed read is tried again with the next one, an hour later, and leaves the count as it was; so do a missing permission and secret scanning that is not enabled. partition neither fixes nor closes an alert.

The log has the events `secret_scanning.read`, with `repo` and `at`, before each read, and `secret_scanning.open`, with `repo`, `at`, `alerts` (the numbers of the open ones) and `new`, when they changed; both of the source `dispatcher`. The call is `GET /repos/{repo}/secret-scanning/alerts?state=open`, conditional, one per page of 100. Switching the setting on also calls `GET /repos/{repo}/installation`, for the permission.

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

A person sets it with partition:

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

Another tool may write the mark too: every comment of that form by such a person counts, whoever wrote the program.

### A mark of the app

The dispatcher can mark an issue for a person who released its text ([ADR 0009](adr/0009-what-partition-may-change-about-itself.md)). A [release in a refine run](flow.md#releasing-the-issues-of-a-run) does, and so does `POST /v1/ready` of the web listener, with which a signed-in person [marks an issue as ready](read.md#hand-an-issue-over) ([ADR 0014](adr/0014-what-a-person-may-do-in-the-web-app.md)); its reason says that the web app was used. No command releases an issue with the app.

A comment of a bot counts only when all of this holds, else it counts for nothing and an earlier mark still decides:

- the GitHub App of the dispatcher wrote it ([what counts as a text of partition](#what-counts-as-a-text-of-partition): `performed_via_github_app` names its App ID or client ID, or GitHub names no app and the author is the app's bot), so a mark of any other app counts for nothing, whatever its text;
- the log holds a [release record](../GLOSSARY.md#release-record) for this repository, this issue and the hash in the comment.

The repair of a red base is the one release no person makes ([ADR 0017](adr/0017-what-partition-starts-and-merges-without-a-person.md)): with `--red-base-repairs` the dispatcher [writes the issue and releases it](flow.md#the-dispatcher-releases-the-repair), with a release record of its own kind (`kind: red_repair`, `by: partition`). Such a mark counts by the same two rules.

The last mark that counts decides, whether a person's or the app's, and a changed text ends it as for a mark of a person. A record that cannot be read is an error, not a missing one.

The dispatcher first records the release, `issue.released` with the issue, the hash of the body, the person and the reason ([events](events.md#releases-of-issues)), and then writes the accept label, except for an issue with the label `interactive`, and after it the comment, which names the record. So a comment that is there says that both are written. A write that fails or is cut off is done again by the reaction loop, after a wait that doubles from one minute to an hour and starts again with the process. Once a release is written, nothing writes it again: a label a person removes stays off, unless it is removed before the comment is written. An issue that is closed, gone or moved, or whose text changed before the write, gets nothing, and `issue.release_ended` says why.

## Taking a merge back

`partition item revert <owner/repo#n>` ([when and how](items.md#take-a-merge-back)) writes with the login of a person, never with the GitHub App, which therefore needs no new permission. It opens the revert with the GraphQL mutation `revertPullRequest`, whose branch GitHub names `revert-<n>-<branch>`. No such branch and no body of such a pull request delivers an item: the body has no closing keyword, and the references in the reason are broken up. So partition neither reviews nor merges it, and what is merged without a person does not change. When the mutation fails and the base changed files of the pull request since the merge (GitHub compares at most 300), the command names them.

Repair what is small with a new issue; take back a change that is wrong as a whole, or when the base has to be good again at once.

### A merge that is taken back

With [`--red-base-revert`](flow.md#the-revert-of-a-red-base) the dispatcher takes a merge back itself, with the GitHub App. The app needs **Contents: write** and **Pull requests: write**, which it has for the merges, and no new permission: it opens the revert with `revertPullRequest` and merges it with the same token, as it merges every pull request, so rulesets and required checks hold for it. It reads the checks of the commits of the base as it reads those of its head. A revert it finds again must have been opened by the app: a pull request of anybody else that carries its mark is never merged.

## The base

The reader records when the `base` of a repository turns red or green. Red and green are those of the merge, one function of the checks counted by state ([the code host](#the-code-host)); a head that is neither, as with cancelled or running checks, writes nothing and does not end a red base. The events belong to the repository, not to an item (the number 0 in the key), and only a change of the state is written, so reading again or restarting adds none. `partition report` counts them ([report.md](report.md#report)), and with `--red-base-issues` a red base starts a [task](flow.md#a-red-base-leads-to-a-bug-issue). Webhooks do not read the base.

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
| `GET /repos/{repo}/commits/{sha}/check-suites?app_id=15368`, those of GitHub Actions, one per 100 | every read | REST, conditional |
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

- **Webhook** `POST /webhooks/github`: the `X-Hub-Signature-256` HMAC is checked first; a wrong or missing one is 401. An item and checks are read again from the API, a pull request event is taken from the payload. A failed read or append is 500. GitHub does not resend a failed delivery by itself; the reader makes up for it.
- **Reader**: once at start and every interval it lists the open issues with the accept label of each repository and the open pull requests, and with [the plan label](#the-plan-label) on those with that label, with `--breakdown-issues` those with [the breakdown label](#the-breakdown-label), reads the issues that have a [priority](queue.md#priority-of-an-issue) and the open blockers of the high ones, at most 100 issues, looks again at accepted items and open pull requests the lists no longer hold, and reads the check suites of each open head, [the conflicts of release pull requests](#conflicts-of-release-pull-requests), [the base](#the-base) and [the bug issues](#bug-issues). After a close by the dispatcher it reads that repository at once, see [the close](#the-close). Every read is conditional (ETag per route and token); a 304 costs no quota and uses the cached answer.
  Beside these rounds it looks after the **handed-over items** on an interval of its own. A person merges their pull requests, and without webhooks a whole round may pass before the merge is found. So at start and every 15 seconds the reader reads the pull request of each item in the step `handover` (`GET /repos/{repo}/pulls/{n}`) and records a merge as `pull_request.merged`, a close without a merge as `pull_request.closed`. A merge by a person is so seen within 15 seconds, however long a round takes. The number of the pull request is that of the state of the item, else of its last `pull_request.*` event; one the log holds as merged or closed is not read, so without a handed-over item with an open pull request nothing is read. The reads are conditional, so one without a change costs no quota. The events and their keys are those of the other paths, so a merge that several of them see is one event. During a rate limit none of these reads is made until its reset.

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

`Handover(item, reason)` adds the label `agent:handover` to the issue and one comment with the reason. A label added twice changes nothing, so a retry after a failed comment adds no second label. `Mark(item)` adds the label alone, without a comment. `Resume(item)` removes the label when a person gives the item back, the item ends because its issue is closed or it [waits only for blockers](handover.md#when-the-item-only-waits-for-a-blocker) after its release; one that is gone already is no error. `Mirror` writes nothing: an issue has no status.

## The close

With `--close-issues` on for a repository ([configuration.md](configuration.md)) the merge of the pull request of an item closes its issue, whoever merged it and in whatever step the item was. GitHub does that itself only for a merge into the default branch.

The close is asked for at the first event of a merge in the log, `pull_request.merged` or `item.merge_done`, so once, in either order; a merge that was seen before, also before the setting was on, asks nothing. In a handover every pull request of the item counts, in a step before only the one its flow follows. The issue stays open when the pull request was not merged into the base of the item, when the merge came before the issue was accepted for the first time, when the issue was taken back before the merge and not accepted again, and when the merge was taken back. A person who opens the issue again keeps it open.

`Close(item, pull)` reads the issue and leaves it alone when it is closed already, gone or transferred. Else it writes one comment that names the pull request, then closes the issue as completed. The comment starts with the mark `<!-- partition: closed by #<pr> -->`; a repeat after a failed close finds it, among the comments of [partition's app](#what-counts-as-a-text-of-partition), and writes no second one. Both reads are conditional.

After the close the reader reads this repository once, items and pull requests, so an issue that waited only for this one is accepted without waiting for the interval. The reaction loop does not wait for that read. Closes before the read begins share it, and the interval goes on as before. During a rate limit nothing is read; the read after the reset covers it. Each such read is logged as `reading at once`, and its calls are in the counts.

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

The dispatcher deletes only the branches of its items. In partition's own repository the job `prune-branches` of [`release-branch.yml`](../.github/workflows/release-branch.yml) deletes the others on every push to `release/next`, with [`scripts/prune-branches.sh --remote`](../scripts/prune-branches.sh) and the `GITHUB_TOKEN` of the run. It deletes a branch when a pull request from it is merged and the branch is still at the merged commit. It keeps `main`, `release/next`, the head and the base of an open pull request, and every branch without a merged pull request.

git never deletes a local branch by itself. `scripts/prune-branches.sh` does it in a clone by the same rule, and keeps a branch that a worktree has checked out. `--dry-run` only prints what would go. Each line of the output names the commit, so `git branch <name> <commit>` brings a branch back.

## The code host

`CarriesPictures(repo, pr)` keeps the branch of the [pictures](flow.md#pictures-of-a-change) out of a merge. It reads `GET /repos/{repo}/git/ref/heads/partition/pictures` and ends there without the branch. Else it compares the branch with the head (`GET /repos/{repo}/compare/{sha}...{head}`); a common commit that `compare` of the base does not hold refuses the merge. It then reads the files of the pull request and, when one adds or changes a picture, the tree of the branch.

`MissingPictures(repo, pr)` serves the [pictures of a change](flow.md#pictures-of-a-change): `GET /repos/{repo}/pulls/{n}/files`, held to the head like the read for workflow files, and, only when a named path changed, `GET /repos/{repo}/pulls/{n}` for the description, whose links it holds against the pictures the approval names. More files than GitHub lists count as a change of the paths.

`PullState(repo, pr)` returns state, head commit, mergeable state, the number of changed files, the check runs and commit statuses of the head and the checks of the base, counted by state, in one GraphQL query, and in the same query the names of the failed checks of the head and of the base: a check that failed, not one that was cancelled, each name once. It fails when the checks of the head are more than 100 or belong to another commit than the head. `PullFacts` turns it into the facts the merge judges: the checks of the head are `success` when there are some and every one has finished with `SUCCESS`, `NEUTRAL` or `SKIPPED`, `failure` as soon as one has finished otherwise, also cancelled, and empty while one runs or none has started.

### Jobs GitHub did not start

GitHub ends the check run of a job it never started, for example after a failed payment or at the spending limit of the account, with the conclusion `failure`, like that of a job that ran and failed. Only for a merge that would be refused for a red check, `NotStartedChecks(repo, head)` reads `GET /repos/{repo}/commits/{sha}/check-runs?filter=latest` and, for each check run of GitHub Actions that ended `failure`, at most 20, its job with `GET /repos/{repo}/actions/jobs/{id}`, which has the id of the check run. A job was not started when it ended `failure` without a runner and without steps: a job that was cancelled or skipped, one that ran, and a check of another app are none. The words of GitHub do not decide this; they are read with `GET /repos/{repo}/check-runs/{id}/annotations`, the first annotation of the level `failure` of the first such check that gives one, and only go into the reason. The read token covers this with **Actions: read** and **Checks: read**, which the app has already. A read that fails is logged; without a check found by the reads that worked, the flow decides as for any red check.

### The required checks

For an item of a repository with [`required_checks_only`](configuration.md#merges-that-wait-only-for-the-required-checks) the merge then asks `RequiredChecks(repo, pr, head)`, unless a check has failed already. It reads the pull request once more with `PullState`, and the names of the required checks with `GET /repos/{repo}/rules/branches/{branch}`, which needs only Metadata: read and lists the rules of the active rulesets. The answer is `failure` as soon as any check has failed, `success` when every required one is there, has ended and passed, and empty otherwise. When the rules cannot be read or require no check, every check counts and the log says so for a failed read. A classic branch protection is not in that list. GitHub refuses a merge its own rules do not allow in any case.

### The checks of the base

The checks of the base are judged by what they show about its code, not by GitHub's combined state, which is `FAILURE` for a cancelled check too:

- `failure` with at least one check that is `FAILURE`, `TIMED_OUT`, `STARTUP_FAILURE`, `ACTION_REQUIRED` or, for a commit status, `ERROR`. A failure counts even when another run of the same name, repeated or in parallel, passed or was cancelled: one run that failed shows a fault, if only a flaky test.
- `success` when at least one is `SUCCESS` or `NEUTRAL` and the others are too or are `SKIPPED`.
- Empty, so unknown, otherwise: a check that is `CANCELLED`, `STALE` or still runs shows nothing, and neither do skipped checks alone.

A run of a workflow of GitHub Actions counts beside its checks (its check suite; those of other apps do not): one that has not ended is a check that still runs, one that was cancelled a cancelled check. A run that waits for its concurrency group, or that a newer one dropped from it, has no checks of its own, and without this a commit whose other workflows passed would be green although its tests never ran.

The counts cover all checks of the base, also more than 100. The names come from the first 100: of a base with more, no name is read, and `default` then [decides without them](flow.md#the-default-flow).

## Merge train

For a policy with [`merge: train`](flow.md#merge-train) the dispatcher writes the branches of trains. **Contents: write**, which the app has for the merges, covers them; **Actions: write** is needed to start a failed run of a train once more. Add it under **Permissions** of the app and accept the request on the installation; without it a train with red checks waits, and the log says what is missing. The calls:

- `GET /repos/{repo}/contents/.github/workflows` and each workflow, whether one runs on a push to `partition/train/**`, at most every 10 minutes per base;
- a build: `DELETE` and `POST /repos/{repo}/git/refs` for `partition/train-build/<base>/<number>`, one `POST /repos/{repo}/merges` per head (409 is a conflict), the same two for `partition/train/<base>/<number>`, so CI runs once per train, and the deletion of the first branch, also when the build fails;
- the checks: `GET /repos/{repo}/actions/runs?head_sha=…&branch=…&event=push` at each sweep, and `POST /repos/{repo}/actions/runs/{run}/rerun-failed-jobs`;
- the end: `GET /repos/{repo}/git/commits/{sha}` for the two trees and `DELETE` of the branch of the train.

Each pass of the loop also reads the head of the base and each pull request of a train.

## The merge

`Merge(repo, pr, head, method)` is `PUT /repos/{repo}/pulls/{pr}/merge` with `sha` set to the approved head and `merge_method` from the policy (default `squash`; always `merge` for the [solution of a conflict](flow.md#a-conflicting-release-pull-request)), so GitHub refuses the merge when the head has moved. The reaction loop calls it only right after a `PullFacts` read that found the gates holding ([flow.md](flow.md)). A refusal comes back with GitHub's message, e.g. `HTTP 405: …` or `HTTP 409: Head branch was modified`.

The app is no bypass actor of any ruleset: required checks and reviews hold for its merges as for a person's.

### Workflow files

A pull request that changes, adds, deletes or renames a file below `.github/workflows/` is reviewed and checked like any other, but a person merges it: a workflow runs with the secrets of the repository. The merge token does not ask for `workflows`, so GitHub is expected to refuse such a merge anyway.

There is one exception, for the pull request that [resolves the conflict of a release pull request](flow.md#a-conflicting-release-pull-request) and for no pull request of an item: changes that only come over from the default branch do not stop its merge. `SyncNeedsPerson(repo, pr, facts, sync)` asks in this order, and the first that fails leaves the merge to a person:

- `GET /repos/{repo}/pulls/{pr}`: the pull request goes from the branch of the session, in the repository itself, into the release branch (reason `not_the_sync`).
- Two comparisons: its head contains the heads of the release and the default branch of the conflict (reason `not_the_sync`).
- The files of the pull request, as below. Each path below `.github/workflows/` that they name, old and new one of a renamed file, has to have the same blob and mode at the head of the pull request as at the head of the default branch that was merged in, or be absent in both; a symbolic link never counts as the same (reason `workflow_files`). The folder is read with `GET /repos/{repo}/git/trees/{sha}`, three requests per commit; a list GitHub cuts short leaves the merge to a person.

GitHub lets a token without `workflows` bring a workflow file that another branch of the repository has with the same content to a branch with a push; that it does so for a merge through the API too has not been tried against GitHub. A merge it refuses is a failed merge call, which is tried again and then told to a person.

`PullFiles(repo, pr, facts)` reads the same list for the [protected paths](flow.md#protected-paths) and returns every path, a renamed file with both, and which of them the pull request takes away: a removed file and the old name of a renamed one; GitHub does not count the second read while the pages are unchanged. `NeedsPerson(repo, pr, facts)` reads `GET /repos/{repo}/pulls/{pr}/files` with the read token and gives the reason, which names up to three of the files.

- A renamed file counts with its old and its new path. GraphQL names only the new one, so the files are not a field of the `PullState` query.
- **Cost**: one REST request per 100 changed files, so one for most merges, and only when the read before the merge found nothing else against it. The number of files comes with `PullState` and costs nothing more. The answers hold the patches and are not cached.
- **The commit**: every file that is not removed names the commit the list is of. One of another commit than the head, or a list with another number of files than `PullState` gave, is a failed read. For a pull request that only removes files the number alone is compared, as GitHub names a commit of the base for those. A head pushed after the read is refused by the `sha` of the merge.
- A failed read of any page merges nothing and counts as a failed merge call, which is tried again.
- GitHub lists at most 3000 files. A pull request with more goes to a person at once, without a read.
