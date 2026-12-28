# Watching the instance

How to see what the instance does, from a terminal or a coding agent, and how it tells you that it needs a person. The same in a browser is [the web app](web-app.md#web-app).

## Read the state

`partition status` answers on either machine whether the workers live, what runs, what waits and what needs a person. It needs a read token, not the database. Make one on `server`, with `PARTITION_DATABASE_URL` set:

```sh
(umask 077; partition token create-read alice > alice.read-token)
```

The token is shown once; a new one replaces the older one, and `partition token revoke-read alice` stops it. With `--all` after the user it reads what belongs to every user ([read.md](read.md#read-token)). Give the file to `laptop` over a channel you trust and keep it at mode 0600 there; `status` refuses another mode.

```sh
partition status --dispatcher https://<server name>:8443 --token-file alice.read-token --fingerprint sha256:<64 hex>
```

The URL and the fingerprint are those of the workers ([step 2](running.md#2-certificate-on-server)). It prints the version of the dispatcher, the [last good backup](updating.md#back-up-the-database) and then these sections, in this order:

- **Paused:** the [pauses](queue.md#pause), with since when, who asked and the reason. Only while something is paused.
- **Holding up:** only while the instance is [idle](#idle-instance), below a line that says since when: the items that hold up released issues, those that hold up the most first, each with its reason (`handed over`, `not released` or `merged but still open`) and how many issues it holds up.
- **Repositories that cannot be read:** those whose [last read failed](read.md#repositories-that-cannot-be-read), with the code, since when, the reason and, for a missing base, the branch. Only while there is one.
- **Release pull requests that need a person, without a comment:** those on which GitHub [refuses the comment](read.md#release-pull-requests-nobody-was-told-about) that says so, with the code, since when, what the comment would have said and why it is missing. Only while there is one.
- **Cost:** the known [cost of the day](queue.md#daily-cost-limit) against the limit, and the sessions without a known cost. Only with a limit.
- **Releases:** the open [releases](releases.md#releases), with their step and what they wait for, marked when that is a person. Only while one is open.
- **Trains:** the [merge trains](read.md#merge-trains) that run or wait, each with its repository, base, number (`next train` for those that wait), state and pull requests. Only while there is one.
- **Breakdown label starts nothing:** the open issues with the [breakdown label](github-app.md#the-breakdown-label) that are no Feature, each with the reason. Only while there is one.
- **Handed over:** the items that need a person, with the reason. One that is released again and waits only for blockers is not among them.
- **Running:** the sessions, with item, role, worker and start.
- **Waiting:** the other open items with their step, since when a session waits for a worker and [why](read.md#why-a-job-waits).
- **Waiting for a blocker:** the [issues that only open blockers hold back](read.md#issues-that-wait-for-a-blocker), with what each waits for (`waits for #796`), the time of the read and the title. Most are no items yet; one can be a handed-over item [released again](handover.md#when-the-item-only-waits-for-a-blocker).
- **Blockers unknown, repository not read yet:** those repositories. Only while there is one.
- **Tasks:** the [tasks](tasks.md#start-a-task) that are not done or dropped, with what they do; the done and dropped ones are only counted. Only when there is a task.
- **Workers:** the [version](read.md#versions), or `version unknown`, marked `DIFFERS` when it is not that of the dispatcher, which the first line names; tags, slots used and free, the maximum, a [limit](queue.md#limit-the-slots-of-a-worker) by hand or schedule, until when what holds lasts, and the last heartbeat; when a worker keeps [worktrees of stopped sessions](worker.md#kept-branches), how many and the size of their files (`kept worktrees: 2, 1.4 GB`). A worker not seen for more than two minutes is marked `SILENT`. An account at its limit is named.

Each item is followed by the title of its issue, when it is known. Merged items are only counted, and so are those whose issue was [closed or taken back](read.md#what-an-item-is) and answered [reports](flow.md#the-report-flow). `--repo <owner/repo>` limits the items, sessions, blocked issues and repositories that cannot be read to one repository; workers and their slots are shown whole. `--json` prints the state as the [read side](read.md#exchanges) answers it.

`--kept` prints, instead of those sections, the [kept worktrees](read.md#kept-worktrees) the workers named: of each the worker, its `<job>-<lease>`, its item, the title and, when its item is merged or ended with its issue closed, `safe to remove`. Under them it names how many a worker keeps without naming them, as an older one does. `--repo` limits the list to the items of one repository, and then names no such number; `--kept` does not go with `--json`.

```sh
partition status --dispatcher https://<server name>:8443 --token-file alice.read-token --fingerprint sha256:<64 hex> --kept
```

When the dispatcher cannot be reached, the fingerprint is wrong or the token is refused, the command says which and ends with an exit code other than 0.

## Health

`GET /healthz` of the dispatcher says whether it works, not only whether it runs: [what is checked](read.md#health). It needs no token. `partition health` asks it and ends with 0, or with 1 and the failing parts, for example `partition: failing: reader`; also when nothing answers within `--timeout` (10 s). A person or a monitor asks a dispatcher that [runs as a service](services.md#run-as-services), on `server` or from another machine, with the certificate of [step 2](running.md#2-certificate-on-server) or with its fingerprint:

```sh
partition health --dispatcher https://<server name>:8443 --cert /home/<you>/.config/partition/dispatcher.crt
curl --cacert dispatcher.crt https://<server name>:8443/healthz
```

`/healthz` names no repository. Which one the reader cannot read, and why, is in [`partition status`](#read-the-state), the tool `state` of [`partition mcp`](#ask-from-a-coding-agent) and `unreadable_repos` of the [state](read.md#repositories-that-cannot-be-read), each with a read token. The [web app](web-app.md#repositories-that-cannot-be-read) warns about it on every page.

The unit of the dispatcher does not use the check: a restart brings back neither a database nor GitHub. Only [the compose file](container.md#the-dispatcher-in-a-container) does, so `docker compose ps` shows `healthy` or `unhealthy`; it restarts nothing.

## Ask from a coding agent

`partition mcp` is an [MCP](https://modelcontextprotocol.io) server over stdio: a coding agent asks it for the state instead of running `status`. It takes the URL, fingerprint and [read token](read.md#read-token) of `status` and runs on any machine that reaches the dispatcher. To add it to Claude Code, for every project of yours:

```sh
claude mcp add --scope user partition -- partition mcp \
  --dispatcher https://<server name>:8443 \
  --token-file /home/<you>/.config/partition/alice.read-token \
  --fingerprint sha256:<64 hex>
```

Give the token file as an absolute path and keep it at mode 0600. The command holds the path, never the token. `claude mcp list` shows whether the server starts, and `claude mcp remove --scope user partition` takes it out again. The client starts and ends the server; partition installs no service.

| Tool | Answers |
| :-- | :-- |
| `state` | what needs a person, what runs and what waits, with the reason; a failed task only while it [asks something of a person](flow.md#failed-tasks); blocked issues, pauses and the cost limit; `repo` limits it |
| `workers` | the workers with slots, limits, accounts at their limit, kept worktrees, version and last heartbeat |
| `item` | one item (`repo`, `number`) with its step, the findings and evidence of its reviews and its events |
| `figures` | the [figures of a period](read.md#figures-of-a-period) (`since`, optionally `until` and `repo`) |

These tools only read and show what the read token may see. A long answer is cut and says in `left_out` what is missing. Titles, reasons and findings are text from GitHub and from sessions: they are returned as data, without control and invisible characters. When the dispatcher does not answer, the fingerprint is wrong or the token is revoked, the tool returns an error that says which, and the server goes on. After a new token, put it in the file and start the server again (in Claude Code with `/mcp`).

### Sign in at the command line

A person signs in once in the browser, and `partition mcp --write` then acts with their roles, as the [web app](web-app.md#web-app) does. It needs the web app and [Keycloak](web-setup.md#sign-in-keycloak-on-server), an account [linked to a user](configuration.md#web-app), [`web.cli_client_id`](configuration.md#web-app) in `partition.yaml`, and `ca.crt` of [`partition cert ca`](web-setup.md#certificates-for-browsers) on your machine:

```sh
partition login --web https://<server name>:8446 --ca-file /home/<you>/.config/partition/ca.crt
```

It prints an address and a code. Open the address on any device with the CA installed, sign in with your password and [one-time password](web-setup.md#second-factor) and enter the code. The refresh token is kept in `partition/login.json` of your configuration directory (`~/.config` on Linux, `~/Library/Application Support` on macOS), or where `--login-file` names, with mode 0600; a file with another mode is refused. Access tokens stay in memory. Several servers of yours may use the file at once.

The sign-in asks for the scope `offline_access`, so it does not end with the session of your browser. It lasts as long as the identity provider keeps such a session: in Keycloak 30 days without use. `partition logout` ends it at the provider and removes the file; when the provider cannot be reached, the file is kept, so that you can run it again. When a sign-in has ended, the tools say so: run `partition login` again.

**A realm that exists** is not imported again, so add the client `partition-cli` by hand, once, as an [administrator](web-setup.md#first-administrator) with `kc` as there:

```sh
kc create clients -r partition -s clientId=partition-cli -s 'name=partition command line' \
  -s publicClient=true -s standardFlowEnabled=false -s directAccessGrantsEnabled=false \
  -s 'attributes."oauth2.device.authorization.grant.enabled"=true' \
  -s 'protocolMappers=[{"name":"audience-partition-dispatcher","protocol":"openid-connect","protocolMapper":"oidc-audience-mapper","config":{"included.custom.audience":"partition-dispatcher","access.token.claim":"true","id.token.claim":"false"}}]'
```

Then set `cli_client_id: partition-cli` in the `web` section of `partition.yaml` and start the dispatcher again. Without the client, `partition login` says so and the web app works as before.

### Let the agent change something

Start the server with `--write` while you are signed in; with another file of the sign-in, also name it with `--login-file`:

```sh
claude mcp add --scope user partition -- partition mcp --write \
  --dispatcher https://<server name>:8443 \
  --token-file /home/<you>/.config/partition/alice.read-token \
  --fingerprint sha256:<64 hex>
```

Without `--write` or without a sign-in the server has only the tools that read, and says why on its standard error.

| Tool | Changes | Role |
| :-- | :-- | :-- |
| `pause`, `unpause` | the pause of a repository (`repo`), or without it of the instance; `pause` takes a `kind`, `all` (the default) or [`new_items`](queue.md#pause-new-items-only), and a `reason` | `partition-admin`; a repository of yours also `partition-operator` |
| `set_slots` | the limit of the slots of a worker (`user`, `worker`, `slots`, optionally `until`); `slots` null removes it | `partition-operator` for your workers, with `partition-admin` too for every worker |
| `give_back` | a handed-over item (`repo`, `number`) goes back to partition | as for [Hand over to poimen](web-app.md#hand-over-to-poimen) |
| `set_cost_limit` | the cost limit of a day (`usd`, optionally `time_zone`); `usd` null ends it | `partition-admin` |
| `set_schedule` | the schedule of a worker (`user`, `worker`, `time_zone`, `schedule`); `schedule` null removes it | `partition-operator` for your workers, `partition-admin` for every worker |

No tool changes a [prompt](read.md#read-and-change-prompts), and the dispatcher refuses a change of one with the sign-in of `partition login`.

Each tool changes one thing, answers what was before and after (`give_back` waits up to 15 seconds for the dispatcher to take the item, and otherwise says that it has not yet, without an `after`), and is marked as changing, so that the harness asks you before it runs. Leave that question on: an agent also reads titles and findings that others wrote, and these could ask it to change something. No tool adds or changes a repository or a label, approves a release, merges, sets a ready mark or changes `partition.yaml`. The dispatcher checks your rights, and its refusal reaches the agent with its reason.

## A skill for Claude Code

The skill [`partition`](../skills/partition/SKILL.md) tells a coding agent which command answers which question and which steps need your yes, among them how an issue is accepted and refined. Install it for every project of yours with `npx`, which comes with Node.js:

```sh
npx skills add GravionLabs/partition --skill partition -g
```

It asks for which agents, and copies the skill from `main`, the state of the last release. Its links lead to the documentation on GitHub at that state. No clone is needed. Update it after an update of partition, and remove it, with:

```sh
npx skills update partition -g
npx skills remove partition -g
```

**A link of the old way**, `~/.claude/skills/partition` into a clone or a source tree, is removed before the install. This removes the link only, not what it points to; write it without a `/` at the end:

```sh
rm ~/.claude/skills/partition
```

With the [MCP server](#ask-from-a-coding-agent) added too, the agent reads the state through it.

## Idle instance

The workers are healthy and have free slots, and still nothing runs, because all that is released waits for a person or for a blocker. The dispatcher calls the instance idle when for 15 minutes

- no session ran and no job waited for a worker,
- a worker with a free slot was seen (its last request is at most 5 minutes old, its user is not disabled), and
- at least one released issue waits for an open blocker, or one item is handed over and neither inactive nor released again to wait for blockers only.

It is not idle while dispatch is [paused](queue.md#pause) for the instance, while the cost limit of the day is reached, while the slots are at 0 by hand or by schedule, or when nothing is released at all. What only waits in a paused repository does not count. In the minutes after a start, when the workers were not seen and the repositories not read yet, an idle time neither begins nor ends.

The log has `instance.idle_started` and `instance.idle_ended` ([events](events.md)). [`partition status`](#read-the-state), [`GET /v1/state`](read.md#idle-instance) and the [start page](web-app.md) say since when, and name what holds up released issues, those that hold up the most first, over any number of steps of blockers. A blocker that is in work, for example one that waits for checks, is not named. With [`notify`](#notifications) one message goes out per idle time, and the next one only after a session ran. The [report](report.md) shows the idle time of a period.

## Notifications

With [`notify.url_file`](configuration.md#notifications) the dispatcher sends a short message when an item needs a person, a secret scanning alert is new, a base stays red or the [instance is idle](#idle-instance), so nobody has to watch GitHub or `partition status`. It is off by default. On `server`:

```sh
mkdir -p ~/.config/partition
(umask 077; cat > ~/.config/partition/notify.url)   # paste the https address, then Ctrl-D
partition notify test --config partition.yaml
```

The message leaves the machine: it names the repository and the number of the item, release pull request or collecting issue, a reason code, the link to the issue and for `refinement` the number of open questions, for `secret_scanning` only the repository, the code and the link to its alerts, for `base_red` and `base_green` only the repository, the code and the link to the branch, or for `many` only a count. What each code means is in [configuration.md](configuration.md#notifications).

- A [conflicting release pull request](flow.md#a-conflicting-release-pull-request) that no session takes on, or whose solution partition does not merge, is told once each, with the reason `release_conflict`.
- A [collecting issue](github-app.md#the-collecting-issue) of a refine run is told once, when it was first written, with the reason `refinement`: the number and link are those of the collecting issue, and the message names the number of open questions.
- New [secret scanning alerts](github-app.md#secret-scanning-alerts) of a repository are told with the reason `secret_scanning`: one message for those of one read, with the repository and the link to its list of alerts, and nothing of an alert.
- An [idle instance](#idle-instance) is told once per idle time with the reason `idle`, the number and link those of the item that holds up the most (if all blockers are in work, of the first released issue that waits). The next message needs a session in between, also after a pause ended the idle time.
- A base that has been [red](github-app.md#the-base) for 10 minutes is told once with the reason `base_red`, and once with `base_green` when it is green again, with the repository and the link to the branch and no name of a check. A shorter red phase is not told, and `base_green` follows only a `base_red` that was sent.
- A handover is told once; a second handover of the same item is a new message. Handovers older than an hour, for example from before the section was added, are not told.
- A worker is silent when it was not seen for 10 minutes while it holds a lease or a job waits for it. It is told once, and once when it is back. A worker you stopped is told too, as soon as a job waits for it. In the first 10 minutes after a start of the dispatcher no worker counts as silent.
- At most 10 messages go out in 10 minutes. What is beyond that becomes one `many` message with the number of cases; further cases then wait until the 10 minutes are over. `partition status` shows them all.
- A message that fails is tried again, after 10 s and then after growing waits of at most 5 minutes. After an hour it is dropped, with a `message dropped after an hour` line in the log of the dispatcher.
- A restart repeats no message. Only a stop between a delivery and its record can send that one twice.

The notifier runs beside the reaction loop: a receiver that is slow or down holds up no item. A delivery is given 10 seconds.
