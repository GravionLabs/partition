# Commands

Every command of the `partition` binary, with [its flags](#flags). `partition help` prints them with their arguments. What the words mean is in the [glossary](../GLOSSARY.md), such as [version](../GLOSSARY.md#version) of partition and [release](../GLOSSARY.md#release) of software.

`db`, `user`, `token`, `item`, `release`, `task`, `pause`, `unpause`, `priority`, `redbase`, `slots`, `settings`, `labels`, `repo check`, `replay check`, `replay start`, `replay show`, `replay stop`, `config import`, `report`, `demo` and `dispatch` use the database of `PARTITION_DATABASE_URL` (`release withdraw` does not), and `config check` uses it for the repositories of the store and their users when it is set; `issue ready` reads the labels there; they run on `server`. `dispatch` and `worker` also [send their log lines](logs.md#send-the-log-lines) to the viewer with `--logs-url`, `--logs-key-file` and `--logs-fingerprint`.

The [image of the dispatcher](container.md#the-dispatcher-in-a-container) has this binary as its entry point, so a command follows the name of the service: `docker compose -f deploy/compose.dispatcher.yaml run --rm dispatcher db migrate`. `update` and `restart` are for the binary, not the container; `worker` runs on its machine; `db backup` needs a shell and the tools of your command, which the image does not have; `issue ready`, `labels rename`, `item revert` and `release withdraw` need the `gh` login of a person, which the image does not have.

## The programs that run

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition dispatch` | run the dispatcher until SIGINT or SIGTERM: serve the workers, read GitHub, run the flows and merge | [start](running.md#5-start-the-dispatcher-on-server) |
| `partition worker` | run the jobs of the dispatcher as sessions on this machine | [worker](worker.md) |
| `partition worker kept list` | list the worktrees and branches that workers kept on this machine | [kept branches](worker.md#kept-branches) |
| `partition worker kept remove` | ask, then remove kept worktrees with their branches, one by name or all older than a duration | [kept branches](worker.md#kept-branches) |
| `partition restart` | have a worker or the dispatcher go on as the installed binary; a worker takes new jobs with it at once and ends its sessions as before | [worker](worker.md#exchange-for-the-installed-binary), [dispatcher](updating.md#exchange-the-running-dispatcher) |

## Set up

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition db migrate` | create or update the tables of the store | [database](running.md#1-database-on-server) |
| `partition db pending` | name the migrations the database is missing or this version does not know | [store](store.md#migrations-and-the-dispatcher) |
| `partition db backup [--config <file>]` | run `backup.command` of `partition.yaml` and record the run | [running](updating.md#back-up-the-database) |
| `partition user create` | add a user | [users and tokens](running.md#3-the-user-the-repository-and-the-tokens) |
| `partition user grant` | let the workers of a user take jobs of a repository | [users and tokens](running.md#3-the-user-the-repository-and-the-tokens) |
| `partition user link` | link an account of the identity provider to a user for the web app | [web app](configuration.md#web-app) |
| `partition user unlink` | end that link | [web app](configuration.md#web-app) |
| `partition user link-github` | link a GitHub login to a user | [GitHub logins](running.md#github-logins-of-a-user) |
| `partition user unlink-github` | end that link | [GitHub logins](running.md#github-logins-of-a-user) |
| `partition user revoke` | take the grant of a repository away from a user | [take a right away](running.md#take-a-right-away) |
| `partition user disable` | switch a user off: no new job, nothing read or changed as them | [take a right away](running.md#take-a-right-away) |
| `partition user enable` | switch a user on again | [take a right away](running.md#take-a-right-away) |
| `partition user rename` | give a user another name; what is theirs stays theirs | [rename a user](running.md#rename-a-user) |
| `partition token create` | print a new token of a worker once; it replaces the token of a worker of that name | [move a worker](updating.md#move-a-worker) |
| `partition token revoke` | stop the token of a worker | [remove](running.md#remove) |
| `partition token create-read` | print a new read token of a user once | [read token](read.md#read-token) |
| `partition token revoke-read` | stop the read token of a user | [read token](read.md#read-token) |
| `partition notify test` | send one message to the address of `notify.url_file` | [configuration.md](configuration.md#notifications) |
| `partition demo load` | fill an empty database with the invented data of the demo; it refuses one that holds any event, item or user, with `--once` it leaves one that holds the demo; for the demo only, never for operation | [demo](running.md#a-demo) |
| `partition config check` | check a `partition.yaml` as `dispatch` does, without starting; for `worker.yaml` it is `partition worker --check` | [checks](configuration.md#checks) |
| `partition repo check` | list what a repository lacks to be delivered; it reads GitHub with the app and the database, and changes nothing | [check a repository](running.md#check-a-repository) |
| `partition replay check` | say whether a [replay set](replay.md) can be delivered again; it reads the database and GitHub with the app, and writes nothing | [replay](replay.md#check-a-set) |
| `partition replay start` | deliver a [replay set](replay.md) again under a configuration, with a cost limit | [replay](replay.md#start-a-run) |
| `partition replay show` | list the replay runs, or print how one stands: set, state, cost, clean-up and the outcome of each issue | [replay](replay.md#show-the-runs) |
| `partition replay stop` | end a running replay run | [replay](replay.md#stop-a-run) |
| `partition config import` | write the settings of a `partition.yaml` that moved into the store, all or none, without changing the file | [take the settings over](updating.md#take-the-settings-over-into-the-store) |
| `partition settings show` | print the settings of the store, with who changed each and when, and every limit of a flow with its value and `default` or who set it | [settings in the store](configuration.md#settings-in-the-store) |
| `partition settings cost-limit` | set or end the cost limit of a day, without a restart | [daily cost limit](configuration.md#daily-cost-limit) |
| `partition settings targets` | show, set or clear the targets of four figures of the report | [targets](report.md#targets) |
| `partition settings schedule` | show, set from a file or clear the schedule of the slots of a worker, without a restart | [schedule of the slots](configuration.md#schedule-of-the-slots) |
| `partition settings worker` | show, set from a file, take over from its `worker.yaml` or clear the settings of one worker | [settings of the workers](configuration.md#settings-of-the-workers) |
| `partition settings worker-defaults` | show, set from a file or clear the defaults of all workers | [settings of the workers](configuration.md#settings-of-the-workers) |
| `partition settings flow` | show or change the limits of a policy of flows, without a restart | [limits of a flow](configuration.md#limits-of-a-flow) |
| `partition settings task` | show or change the tier, budget and cost limits of a kind of task, without a restart | [tasks](configuration.md#tasks) |
| `partition settings backup` | show or change the time of the backup of the day and when the last one is too old, without a restart | [backup](configuration.md#backup) |
| `partition settings labels` | print or set the accept and skip labels of the instance | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo add` | add a repository, switched off | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo set` | change the keys of a repository, such as `--dependency-issues` for [issues of dependency alerts](github-app.md#dependency-alerts) | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo on` | switch a repository on; its user needs the grant | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo off` | switch a repository off: no new item and no new task but `onboard`, items in work go on | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo remove` | take a repository that is switched off and has nothing in work out of the store; its history stays | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo show` | print the repositories of the store | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition cert init` | make the self-signed certificate of the dispatcher and print the fingerprint workers pin; `--keep` leaves a pair that is there | [certificate](running.md#2-certificate-on-server) |
| `partition cert ca` | make a CA for browsers, limited to one host name or IP address | [certificates for browsers](web-setup.md#certificates-for-browsers) |
| `partition cert server` | make or renew a certificate signed by that CA | [renew](web-setup.md#renew) |

## Work with items

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition issue ready` | show an issue and set its ready mark and accept label with your own `gh` login, or with `--check` say whether it would be accepted | [mark an issue as ready](items.md#mark-an-issue-as-ready) |
| `partition labels rename` | change the labels of a repository over to `partition:<action>` with your own `gh` login, go back with `--back`, or end the changeover with `--end`. Documents outside partition that name `agent:auto`, such as a decision record of another repository, are corrected by a person first | [the old names of the labels](updating.md#the-old-names-of-the-labels) |
| `partition item take` | stop the delivery of an item in work and hand it over to you | [take an item over](items.md#take-an-item-over) |
| `partition item resume` | give a handed-over item back to its flow | [give an item back](items.md#give-a-handed-over-item-back) |
| `partition item revert` | open the pull request that takes the merge of an item back and put its issue back to a person | [take a merge back](items.md#take-a-merge-back) |
| `partition item show` | print the step of an item and the findings of its reviews | [findings of an item](items.md#see-the-findings-of-an-item) |
| `partition pause` | start nothing new and merge nothing, or with `--new-items` only start no new item, in the instance or one repository; running sessions end | [pause](queue.md#pause) |
| `partition unpause` | end that pause | [pause](queue.md#pause) |
| `partition priority` | set the priority of an issue to high, normal or low, or list those that are not normal | [priority of an issue](queue.md#priority-of-an-issue) |
| `partition redbase` | name the issue that repairs the red base of its repository; it is refused when the base is not red | [the repair of a red base](queue.md#the-repair-of-a-red-base) |
| `partition slots` | let a running worker use fewer of its slots, or show maximum, limit and use | [limit the slots of a worker](queue.md#limit-the-slots-of-a-worker) |
| `partition release start` | start a release of a repository with a `release` section, or name the one that runs | [releases](releases.md#releases) |
| `partition release status` | show step, commit and items of the release and what it waits for, what holds each open milestone with a Feature, and why a done one is still open after a release | [releases](releases.md#releases) |
| `partition release approve` | approve the candidate that waits, so partition merges it into the default branch | [releases](releases.md#releases) |
| `partition release continue` | let a release that asks a person go on | [releases](releases.md#releases) |
| `partition release redeploy` | run a failed deployment of a release again | [releases](releases.md#deployment) |
| `partition release stop` | end the running release as stopped | [releases](releases.md#releases) |
| `partition release withdraw` | mark a release as faulty, make the version before the latest again and open an issue for the correction, with your own `gh` login | [withdraw a release](releases.md#withdraw-a-release) |
| `partition task start` | start a task, a session that delivers no issue; `learn` proposes rules for findings that come back, `refine` returns a new text of one issue, `project-review` reviews a repository as a project, `breakdown` proposes the issues of a Feature, `onboard` opens a pull request with what a repository lacks | [start a task](tasks.md#start-a-task), [learn from findings](tasks.md#learn-from-findings), [review a project](tasks.md#review-a-project), [refine an issue](tasks.md#refine-an-issue), [onboard a repository](tasks.md#onboard-a-repository) |
| `partition task show` | print the report of an ended task | [observe a period](tasks.md#observe-a-period), [review a project](tasks.md#review-a-project) |
| `partition task dismiss` | dismiss a failed task, so that it no longer waits for a person | [failed tasks](flow.md#failed-tasks) |
| `partition refine start` | start a refine run: one `refine` task for each open PBI or bug with the refine label, or for the named issues | [refine several issues](tasks.md#refine-several-issues) |
| `partition refine show` | print the open refine run with the state of each issue, whether it was written or why not, and when the next run starts or why none does | [refine several issues](tasks.md#refine-several-issues) |
| `partition refine discard` | discard the open refine run of a repository | [refine several issues](tasks.md#refine-several-issues) |
| `partition health` | ask a dispatcher whether it works and end with 0, or with 1 and the failing parts; it needs no token | [health](watching.md#health) |
| `partition status` | print what needs a person, what runs, what waits and which workers live | [read the state](watching.md#read-the-state) |
| `partition mcp` | speak MCP over stdio, so a coding agent reads the state, one item and the figures of a period | [ask from a coding agent](watching.md#ask-from-a-coding-agent) |
| `partition report` | print time, sessions, outcome, cost and review findings of the items of a period | [report](report.md#report) |

## The binary

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition version` | print the version | [install](running.md#install-from-a-release) |
| `partition help` | print the usage | [running](running.md) |
| `partition update` | install a release in the place of the binary, refuse one without a valid [signature](updating.md#the-signature-of-a-release), compare with `--check`, with `--restart` exchange the running processes and go back from a bad version, with `--workers` have the workers of every machine follow, which the web app starts too, [for the workers](web-app-control-room.md#update-the-workers) and, where it is allowed, [for the dispatcher as well](web-app-control-room.md#update-partition), or with `--back` return to the one before | [partition update](running.md#with-partition-update), [one command](updating.md#update-with-one-command), [every machine](updating.md#update-every-machine-with-one-command) |

## Flags

The flags of each command that has some. A flag with a value stands with it; a switch has none. `-h` behind a command prints its flags. What a command takes beside its flags is in `partition help`.

### `partition db backup`

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | `partition.yaml` with [`backup.command`](configuration.md#backup); default `partition.yaml` of the current directory |

### `partition dispatch`

| Flag | Meaning |
| :-- | :-- |
| `--listen <host:port>` | the LAN address the workers and webhooks reach; required, an address of every interface is refused |
| `--config <file>` | `partition.yaml` ([configuration](configuration.md)); required |
| `--cert <file>` | the TLS certificate in PEM; required |
| `--key <file>` | the key of the certificate in PEM; required |
| `--reconcile <interval>` | the interval of the GitHub reader, instead of `github.reconcile` |
| `--web-listen <host:port>` | the LAN address of the [web app](configuration.md#web-app); the three `--web-` flags go together |
| `--web-cert <file>` | the TLS certificate of the web app in PEM |
| `--web-key <file>` | the key of `--web-cert` in PEM |
| `--pid-file <file>` | write the process id here, for `partition restart` |
| `--logs-url <url>` | the https URL of the ingestion of the log viewer; the three `--logs-` flags go together ([send the log lines](logs.md#send-the-log-lines)) |
| `--logs-key-file <file>` | the file with the API key of the log viewer, mode 0600 |
| `--logs-fingerprint <sha256:...>` | the fingerprint of the certificate of the log viewer |

### `partition worker`

| Flag | Meaning |
| :-- | :-- |
| `--dispatcher <url>` | the https URL of the dispatcher; required |
| `--token-file <file>` | the file with the worker token, mode 0600; required |
| `--config <file>` | [`worker.yaml`](worker.md#configuration); required |
| `--pid-file <file>` | write the process id here, for `partition restart` |
| `--check` | [only check](worker.md#check-the-files) the flags and the files they name, print the names of the variables that [`inherit` of `worker.yaml`](worker.md#environment-of-a-session) and the default hold back from sessions, report the [preconditions of fenced sessions](worker.md#preconditions-of-fenced-sessions), and end |
| `--strict` | with `--check`, end with status 1 when a precondition does not hold or is unknown |
| `--dispatcher-dir <dir>` | the directory of the dispatcher on this machine, for the [preconditions](worker.md#preconditions-of-fenced-sessions) |
| `--logs-url <url>` | the https URL of the ingestion of the log viewer; the three `--logs-` flags go together ([send the log lines](logs.md#send-the-log-lines)) |
| `--logs-key-file <file>` | the file with the API key of the log viewer, mode 0600 |
| `--logs-fingerprint <sha256:...>` | the fingerprint of the certificate of the log viewer |

### `partition worker kept list`

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | [`worker.yaml`](worker.md#configuration); required |
| `--json` | print one JSON object |

### `partition worker kept remove`

It takes one `<job>-<lease>` or `--older-than`.

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | [`worker.yaml`](worker.md#configuration); required |
| `--older-than <duration>` | remove all whose last commit is older, such as `720h` |
| `--yes` | do not ask |

### `partition restart`

| Flag | Meaning |
| :-- | :-- |
| `--pid-file <file>` | the pid file of the worker or dispatcher; required |

### `partition update`

| Flag | Meaning |
| :-- | :-- |
| `--version <v>` | install this release, also a pre-release, not the latest one |
| `--check` | only say what is installed and what is there |
| `--back` | exchange this binary and the one before |
| `--force` | replace a build of its own without a version |
| `--allow-unsigned` | install a release from before the first signed one, `v0.17.0`, without a [check of who built it](updating.md#the-signature-of-a-release); a later release is checked all the same |
| `--restart` | then exchange the processes of the pid files that follow, in that order |
| `--workers` | with `--version` and with `--restart` and the pid file of the dispatcher: the dispatcher then asks the workers that allow it for the version, [one after the other](updating.md#update-every-machine-with-one-command); needs `PARTITION_DATABASE_URL` |
| `--limit <duration>` | with `--restart`, how long a process may take to come up; default `3m` |

The [signature](updating.md#the-signature-of-a-release) it checks proves that `release.yml` on `main` of the repository of partition built the archive, not that the code is good: a change of that workflow on `main` is signed too.

### `partition token create-read`

| Flag | Meaning |
| :-- | :-- |
| `--all` | the token reads what belongs to every user |

### `partition notify test`

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | `partition.yaml`; required |

### `partition demo load`

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | the `partition.yaml` of the demo; required |
| `--account-file <file>` | a file with the `sub` of the account to link to the user of the demo |
| `--since-midnight <duration>` | how long ago the day of the demo began; what is finished lies within it; default `24h` |
| `--once` | leave a database that holds the demo already as it is |

### `partition repo check`

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | [`partition.yaml`](configuration.md) with the GitHub App; required |
| `--base <branch>` | the base branch to check, needed for a repository the store does not hold yet; for one it holds it replaces the stored base |

### `partition replay check`

It takes the file of a [replay set](replay.md).

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | [`partition.yaml`](configuration.md) with the GitHub App; without it `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE` name the app |

### `partition replay start`

It takes the file of a [replay set](replay.md). All flags are required.

| Flag | Meaning |
| :-- | :-- |
| `--config <file>` | the partition.yaml with the flows, models and prompts of the run; its `github` section or `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE` name the app |
| `--name <run>` | the name of the run, not used before |
| `--cost-limit <usd>` | above 0 and at most 10; see [the limit](replay.md#one-session-at-a-time-up-to-the-limit) |
| `--by <user>` | who starts the run and releases the texts |

### `partition replay show`

It takes the name of a run, or nothing to list the runs. It has no flags.

### `partition replay stop`

It takes the name of a [replay run](replay.md#stop-a-run).

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who stops the run; required |

### `partition user revoke`, `partition user disable`, `partition user enable`, `partition user link-github`, `partition user unlink-github`, `partition user rename`

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who makes the change; required |

### `partition config import`

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who makes the change; required |

### `partition settings cost-limit`

| Flag | Meaning |
| :-- | :-- |
| `--time-zone <zone>` | the IANA time zone of the day, default `UTC` |
| `--clear` | remove the limit |
| `--by <user>` | the user who makes the change; required |

### `partition settings targets`

| Flag | Meaning |
| :-- | :-- |
| `--clear` | remove the target of the figure |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings schedule`

| Flag | Meaning |
| :-- | :-- |
| `--clear` | remove the schedule |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings worker`

| Flag | Meaning |
| :-- | :-- |
| `--clear` | remove the settings |
| `--from <worker.yaml>` | [take the values](updating.md#take-the-settings-of-a-worker-over) of this file over that the store does not have |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings worker-defaults`

| Flag | Meaning |
| :-- | :-- |
| `--clear` | remove the settings |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings flow`

Without a flag that changes something it prints every key of the policy with its value and `default` or who set it.

| Flag | Meaning |
| :-- | :-- |
| `--budget <n>` | worker sessions an item may use, 1 to 1000 |
| `--conflict-budget <n>` | sessions an item may use to solve conflicts with the base, 1 to 1000 |
| `--checks-timeout-minutes <n>` | the wait for the checks of an approved head, 1 to 10080 |
| `--base-timeout-minutes <n>` | the wait for a red base to turn green, 1 to 10080 |
| `--wait-limit-hours <n>` | the longest wait for a cause that ends by itself, 1 to 168 |
| `--repeat-review <changes>` | the review after a fix looks at the findings and what changed since |
| `--tier <role>=<tier>` | the tier of a role; may be given several times |
| `--default <key,...>` | set keys back to their default, such as `budget,roles.review.tier` |
| `--config <file>` | `partition.yaml`, to refuse also what the flow of the policy does not know |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings task`

Without a flag that changes something it prints every key of the kind with its value and `default` or who set it.

| Flag | Meaning |
| :-- | :-- |
| `--tier <tier>` | the tier of the sessions |
| `--budget <n>` | the sessions of a task that count, 1 to 1000 |
| `--run-cost-usd <usd>` | the known cost of one run past which a start needs `--allow-cost` |
| `--week-cost-usd <usd>` | the same for the runs of 7 days |
| `--default <key,...>` | set keys back to their default, such as `tier,budget` |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings backup`

Without a flag that changes something it prints every key with its value and `default` or who set it, and says when no backup runs.

| Flag | Meaning |
| :-- | :-- |
| `--at <HH:MM>` | the time of day of the backup |
| `--time-zone <zone>` | the IANA time zone of `--at` |
| `--warn-after <duration>` | the age of the last good backup above which the state warns, such as `26h` |
| `--default <key,...>` | take keys out, such as `at,time_zone` |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings labels`

| Flag | Meaning |
| :-- | :-- |
| `--accept <label>` | set the accept label of the instance |
| `--skip <a,b>` | set the skip labels of the instance; empty names none |
| `--inherit <keys>` | take `accept-label` or `skip-labels` from the default again |
| `--by <user>` | the user who makes the change; required for one |

### `partition settings repo add`, `partition settings repo set`

| Flag | Meaning |
| :-- | :-- |
| `--base <branch>` | the branch the work is meant for; required for `add` |
| `--user <name>` | the user of the repository; required for `add` |
| `--item-user releaser\|repository` | whom an item belongs to: who released its issue (default), or the user of the repository ([details](items.md#whom-an-item-belongs-to)) |
| `--accept-label <label>` | the accept label of the repository |
| `--skip-labels <a,b>` | the skip labels of the repository; empty names none |
| `--close-issues` | close the issue after a merge; default `false` |
| `--delete-branches` | delete the branch of a merged pull request of an item; default `true`, `--delete-branches=false` switches it off |
| `--flaky-issues` | create an issue for a flaky check; default `false` |
| `--red-base-issues` | look into a base that turns red; default `false` |
| `--red-base-repairs` | release the repair of a red base without a person; needs `--red-base-issues`; default `false` |
| `--dependency-issues` | write issues for open dependency alerts; default `false` |
| `--sandbox <on\|off>` | mark the repository as a sandbox of [replays](replay.md), or end the mark; default `off` |
| `--proposals` | write proposals as issues; default `false` |
| `--breakdown-issues` | write the issues of a done breakdown as proposed sub-issues of its Feature; default `false` |
| `--breakdown-label <label>` | the label that starts a breakdown, default `partition:breakdown` |
| `--accept-by-label` | a person accepts an issue by setting the [accepted label](github-app.md#the-accepted-label); default `true`, `--accept-by-label=false` switches it off |
| `--accepted-label <label>` | the accepted label, default `partition:accepted` |
| `--observe-patterns` | a pattern of disturbances starts an observation and leads to one proposal; default `false` |
| `--review-proposals-limit <n>` | the most open proposals of project reviews, 1 to 50, default 10 |
| `--open-items-limit <n>` | how many items may be in work before no new one is started, 0 to 100; `0` starts none; default no limit |
| `--refine-proposals` | proposals of project reviews get the refine label and `pbi`; default `false` |
| `--plan-issues` | the plan label starts a planning session; default `false` |
| `--plan-label <label>` | the plan label, default `partition:plan` |
| `--refine-issues` | issues with the refine label are refined together in a run; default `false` |
| `--refine-label <label>` | the refine label, default `partition:refine` |
| `--refine-limit <n>` | the most issues of one refine run, 1 to 50, default 10 |
| `--refine-at <"HH:MM zone">` | the time of day at which a refine run starts by itself, such as `"07:00 Europe/Berlin"`; default none |
| `--refine-on-label` | a refine run starts 10 minutes after the last refine label was set; default `false` |
| `--refine-clears <a,b>` | labels of others that come off an issue a refine run releases or writes; default none, and empty for none |
| `--refine-write` | a refinement without an open question is written into its issue without a person, which accepts nothing; default `true`, `--refine-write=false` switches it off |
| `--refine-split` | so is one that splits the issue, and its parts are created; default `true`, no effect with `--refine-write=false` |
| `--release` | make releases; `--release=false` removes the release section |
| `--candidate-workflow <file>` | the workflow that builds a candidate |
| `--release-workflow <file>` | the workflow followed after the merge of a release |
| `--release-start person\|milestone` | who starts a release: `person` (default), or `milestone` for a [done milestone](flow.md#the-start-by-a-done-milestone) too |
| `--release-check <file>` | the file with the instructions of the check after a release; empty for none |
| `--test` | a session tries the candidate; default `true` |
| `--test-needs <a,b>` | the tags of a worker that tries a candidate |
| `--inherit <keys>` | take `accept-label`, `skip-labels`, `accepted-label`, `plan-label`, `breakdown-label`, `refine-label`, `refine-limit`, `refine-at`, `review-proposals-limit` or `open-items-limit` from the instance or the default again |
| `--old-labels-ended` | the [old label names](configuration.md#the-old-names-of-the-labels) `agent:<action>` no longer count; default `false` |
| `--review-every <weeks>` | the [rhythm of project reviews](configuration.md#rhythm-of-project-reviews): every 1 to 26 weeks; `0` ends it; default none |
| `--review-at <HH:MM>` | the time of day of a review by that rhythm; required with a new one |
| `--review-time-zone <zone>` | the time zone of `--review-at`, such as `Europe/Berlin`; required with a new one |
| `--observe-every <number><d or w>` | the [rhythm of observations](configuration.md#rhythms-of-observe-and-learn): every 1 to 6 days (`1d`) or 1 to 26 weeks (`2w`); `0` ends it; default none |
| `--observe-at <HH:MM>` | the time of day of an observation by that rhythm; required with a new one |
| `--observe-time-zone <zone>` | the time zone of `--observe-at`; required with a new one |
| `--learn-every <number><d or w>` | the [rhythm of learn tasks](configuration.md#rhythms-of-observe-and-learn), written as `--observe-every`; default none |
| `--learn-at <HH:MM>` | the time of day of a learn task by that rhythm; required with a new one |
| `--learn-time-zone <zone>` | the time zone of `--learn-at`; required with a new one |
| `--by <user>` | the user who makes the change; required |

### `partition settings repo on`, `partition settings repo off`, `partition settings repo remove`

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who makes the change; required |

### `partition cert init`

| Flag | Meaning |
| :-- | :-- |
| `--host <name>` | the host name or IP address workers reach `server` at; required |
| `--cert <file>` | where to write the certificate, default `dispatcher.crt` |
| `--key <file>` | where to write the key, mode 0600, default `dispatcher.key` |
| `--keep` | leave a certificate and key that are there as they are |

### `partition cert ca`

| Flag | Meaning |
| :-- | :-- |
| `--host <name>` | the only host name or IP address the CA may sign for; required |
| `--ca-cert <file>` | where to write the certificate of the CA, default `ca.crt` |
| `--ca-key <file>` | where to write the key of the CA, mode 0600, default `ca.key` |

### `partition cert server`

| Flag | Meaning |
| :-- | :-- |
| `--ca-cert <file>` | the certificate of the CA, default `ca.crt` |
| `--ca-key <file>` | the key of the CA, default `ca.key` |
| `--cert <file>` | where to write the certificate, default `server.crt` |
| `--key <file>` | where to write the key, mode 0600, default `server.key` |

### `partition issue ready`

| Flag | Meaning |
| :-- | :-- |
| `--check` | say whether the issue would be accepted and write nothing |
| `--yes` | do not ask |
| `--label <label>` | the accept label; needed without `PARTITION_DATABASE_URL`, default that of the store |

With and without `--check` the command also warns of what the text of the issue lacks: a list of acceptance criteria, a `Touches:` line, a `Tests:` line and a risk level, and hints at paths of the `Tests:` line that `Touches:` does not cover ([rules and output](github-app.md#the-ready-mark)). The warnings change neither what is accepted or marked nor the exit status.

### `partition labels rename`

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who makes the change; required |
| `--yes` | do not ask |
| `--back` | go back to the old names while the changeover has not ended |
| `--end` | end the changeover: the old names no longer count; open issues with an old label are named and stop it |
| `--force` | with `--end`, end it although open issues have an old label |

### `partition item revert`

| Flag | Meaning |
| :-- | :-- |
| `--reason <text>` | why the merge is taken back; required |
| `--yes` | do not ask |

### `partition pause`

| Flag | Meaning |
| :-- | :-- |
| `--repo <owner/repo>` | only this repository, else the instance |
| `--new-items` | only start no new item; items in work go on until they are merged |
| `--reason <text>` | why, shown by `partition status` |

### `partition unpause`

| Flag | Meaning |
| :-- | :-- |
| `--repo <owner/repo>` | only this repository, else the instance |

### `partition slots`

| Flag | Meaning |
| :-- | :-- |
| `--until <time>` | when the limit ends by itself |
| `--clear` | remove the limit |

### `partition release withdraw`

| Flag | Meaning |
| :-- | :-- |
| `--reason <text>` | what is wrong with the release; required |
| `--issue <n>` | the open issue that has the fault already |
| `--yes` | do not ask |

### `partition task start`

`project-review` takes several `<owner/repo>` and starts one task for each ([review a project](tasks.md#review-a-project)); every other kind takes one.

| Flag | Meaning |
| :-- | :-- |
| `--cause <text>` | what the task is for; the same cause starts one task |
| `--needs <tag>` | a tag the worker must have; may be given more than once |
| `--issue <n>` | `refine` and `breakdown` only, and needed there: the number of the issue, of `breakdown` that of an open Feature |
| `--since <commit or time>` | for `acceptance` try what was merged since; for `observe` and `learn` the start of the period, without it [since the last one](tasks.md#observe-a-period) |
| `--allow-cost` | `observe`, `learn`, `onboard`, `project-review` and `breakdown`: start although a cost limit was passed |

### `partition task dismiss`

| Flag | Meaning |
| :-- | :-- |
| `--by <user>` | the user who dismisses it; required |

### `partition refine start`

| Flag | Meaning |
| :-- | :-- |
| `--issue <n>` | take this issue instead of the labeled ones; may be given more than once |

### `partition health`

| Flag | Meaning |
| :-- | :-- |
| `--dispatcher <url>` | the https URL of a listener of the dispatcher; required |
| `--fingerprint <sha256:...>` | the pinned certificate of that listener; this or `--cert` |
| `--cert <file>` | the file with that certificate in PEM, instead of `--fingerprint` |
| `--timeout <d>` | how long to wait for the answer, default 10s |

### `partition status`

| Flag | Meaning |
| :-- | :-- |
| `--dispatcher <url>` | the https URL of the dispatcher; required |
| `--token-file <file>` | the file with the read token, mode 0600; required |
| `--fingerprint <sha256:...>` | the pinned certificate of the dispatcher; required |
| `--repo <owner/repo>` | only the items of this repository |
| `--json` | print the state as the read side answers it |
| `--kept` | print the [kept worktrees](worker.md#kept-branches) of the workers and which are safe to remove, instead of the state; not with `--json` |

### `partition mcp`

| Flag | Meaning |
| :-- | :-- |
| `--dispatcher <url>` | the https URL of the dispatcher; required |
| `--token-file <file>` | the file with the read token, mode 0600; required |
| `--fingerprint <sha256:...>` | the pinned certificate of the dispatcher; required |

### `partition report`

| Flag | Meaning |
| :-- | :-- |
| `--since <time>` | the start of the period; required without `--replay` |
| `--until <time>` | the end of the period, excluded, default now |
| `--compare <time>` | the start of a second period of the same length to compare with |
| `--compare-until <time>` | the end of the second period, excluded |
| `--repo <owner/repo>` | only the items of this repository |
| `--findings` | also list every finding of the reviews |
| `--by <group>` | also the figures [by `flow` version or by role and `model`](report.md#by-flow-version-or-model), or [by the value of a setting](report.md#by-the-value-of-a-setting): `budget`, `conflict_budget`, `checks_timeout_minutes`, `base_timeout_minutes`, `wait_limit_hours`, `repeat_review`, `roles.<role>.tier` or `lean_sessions` |
| `--format <format>` | `markdown` or `json`, default `markdown` |
| `--replay <run>` | an ended [replay run](replay.md) to [compare with another one](report.md#compare-two-replays) |
| `--compare-replay <run>` | the run of the same set to compare it with |

`--replay` and `--compare-replay` go together, and with `--by` and `--format` only.
