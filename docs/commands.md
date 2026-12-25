# Commands

Every command of the `partition` binary. `partition help` prints them with their arguments. What the words mean is in the [glossary](../GLOSSARY.md), such as [version](../GLOSSARY.md#version) of partition and [release](../GLOSSARY.md#release) of software.

`db`, `user`, `token`, `item`, `release`, `task`, `pause`, `unpause`, `priority`, `slots`, `settings`, `config import`, `report`, `demo` and `dispatch` use the database of `PARTITION_DATABASE_URL` (`release withdraw` does not), and `config check` uses it for the repositories of the store and their users when it is set; `issue ready` reads the labels there; they run on `server`. `dispatch` and `worker` also [send their log lines](running.md#send-the-log-lines) to the viewer with `--logs-url`, `--logs-key-file` and `--logs-fingerprint`.

The [image of the dispatcher](running.md#the-dispatcher-in-a-container) has this binary as its entry point, so a command follows the name of the service: `docker compose -f deploy/compose.dispatcher.yaml run --rm dispatcher db migrate`. `update` and `restart` are for the binary, not the container; `worker` runs on its machine; `issue ready`, `item revert` and `release withdraw` need the `gh` login of a person, which the image does not have.

## The programs that run

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition dispatch` | run the dispatcher until SIGINT or SIGTERM: serve the workers, read GitHub, run the flows and merge | [start](running.md#5-start-the-dispatcher-on-server) |
| `partition worker` | run the jobs of the dispatcher as sessions on this machine | [worker](worker.md) |
| `partition restart` | have a worker or the dispatcher go on as the installed binary, a worker once its sessions ended | [worker](worker.md#exchange-for-the-installed-binary), [dispatcher](running.md#exchange-the-running-dispatcher) |

## Set up

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition db migrate` | create or update the tables of the store | [database](running.md#1-database-on-server) |
| `partition db pending` | name the migrations the database is missing or this version does not know | [store](store.md#migrations-and-the-dispatcher) |
| `partition user create` | add a user | [users and tokens](running.md#3-the-user-the-repository-and-the-tokens) |
| `partition user grant` | let the workers of a user take jobs of a repository | [users and tokens](running.md#3-the-user-the-repository-and-the-tokens) |
| `partition user link` | link an account of the identity provider to a user for the web app | [web app](configuration.md#web-app) |
| `partition user unlink` | end that link | [web app](configuration.md#web-app) |
| `partition token create` | print a new token of a worker once; it replaces the token of a worker of that name | [move a worker](running.md#move-a-worker) |
| `partition token revoke` | stop the token of a worker | [remove](running.md#remove) |
| `partition token create-read` | print a new read token of a user once | [read token](read.md#read-token) |
| `partition token revoke-read` | stop the read token of a user | [read token](read.md#read-token) |
| `partition notify test` | send one message to the address of `notify.url_file` | [configuration.md](configuration.md#notifications) |
| `partition demo load` | fill an empty database with the invented data of the demo; it refuses one that holds any event, item or user, with `--once` it leaves one that holds the demo; for the demo only, never for operation | [demo](running.md#a-demo) |
| `partition config check` | check a `partition.yaml` as `dispatch` does, without starting | [checks](configuration.md#checks) |
| `partition config import` | write the settings of a `partition.yaml` that moved into the store, all or none, without changing the file | [take the settings over](running.md#take-the-settings-over-into-the-store) |
| `partition settings show` | print the settings of the store, with who changed each and when | [settings in the store](configuration.md#settings-in-the-store) |
| `partition settings cost-limit` | set or end the cost limit of a day, without a restart | [daily cost limit](configuration.md#daily-cost-limit) |
| `partition settings schedule` | show, set from a file or clear the schedule of the slots of a worker, without a restart | [schedule of the slots](configuration.md#schedule-of-the-slots) |
| `partition settings worker` | show, set from a file or clear the settings of one worker | [settings of the workers](configuration.md#settings-of-the-workers) |
| `partition settings worker-defaults` | show, set from a file or clear the defaults of all workers | [settings of the workers](configuration.md#settings-of-the-workers) |
| `partition settings labels` | print or set the accept and skip labels of the instance | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo add` | add a repository, switched off | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo set` | change the keys of a repository, such as `--dependency-issues` for [issues of red dependency updates](github-app.md#dependency-updates) and [of dependency alerts](github-app.md#dependency-alerts) | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo on` | switch a repository on; its user needs the grant | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo off` | switch a repository off: no new item and no new task, items in work go on | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo remove` | take a repository that is switched off and has nothing in work out of the store; its history stays | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition settings repo show` | print the repositories of the store | [repositories and labels](configuration.md#repositories-and-labels) |
| `partition cert init` | make the self-signed certificate of the dispatcher and print the fingerprint workers pin; `--keep` leaves a pair that is there | [certificate](running.md#2-certificate-on-server) |
| `partition cert ca` | make a CA for browsers, limited to one host name or IP address | [certificates for browsers](running.md#certificates-for-browsers) |
| `partition cert server` | make or renew a certificate signed by that CA | [renew](running.md#renew) |

## Work with items

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition issue ready` | show an issue and set its ready mark and accept label with your own `gh` login, or with `--check` say whether it would be accepted | [mark an issue as ready](running.md#mark-an-issue-as-ready) |
| `partition item take` | stop the delivery of an item in work and hand it over to you | [take an item over](running.md#take-an-item-over) |
| `partition item resume` | give a handed-over item back to its flow | [give an item back](running.md#give-a-handed-over-item-back) |
| `partition item revert` | open the pull request that takes the merge of an item back and put its issue back to a person | [take a merge back](running.md#take-a-merge-back) |
| `partition item show` | print the step of an item and the findings of its reviews | [findings of an item](running.md#see-the-findings-of-an-item) |
| `partition pause` | start nothing new and merge nothing, in the instance or one repository; running sessions end | [pause](running.md#pause) |
| `partition unpause` | end that pause | [pause](running.md#pause) |
| `partition priority` | set the priority of an issue to high, normal or low, or list those that are not normal | [priority of an issue](running.md#priority-of-an-issue) |
| `partition slots` | let a running worker use fewer of its slots, or show maximum, limit and use | [limit the slots of a worker](running.md#limit-the-slots-of-a-worker) |
| `partition release start` | start a release of a repository with a `release` section, or name the one that runs | [releases](running.md#releases) |
| `partition release status` | show step, commit and items of the release and what it waits for | [releases](running.md#releases) |
| `partition release approve` | approve the candidate that waits, so partition merges it into the default branch | [releases](running.md#releases) |
| `partition release continue` | let a release that asks a person go on | [releases](running.md#releases) |
| `partition release stop` | end the running release as stopped | [releases](running.md#releases) |
| `partition release withdraw` | mark a release as faulty, make the version before the latest again and open an issue for the correction, with your own `gh` login | [withdraw a release](running.md#withdraw-a-release) |
| `partition task start` | start a task, a session that delivers no issue; `learn` proposes rules for findings that come back | [start a task](running.md#start-a-task), [learn from findings](running.md#learn-from-findings) |
| `partition task show` | print the report of an ended task | [observe a period](running.md#observe-a-period) |
| `partition status` | print what needs a person, what runs, what waits and which workers live | [read the state](running.md#read-the-state) |
| `partition mcp` | speak MCP over stdio, so a coding agent reads the state, one item and the figures of a period; with `--write` and a sign-in it also pauses and unpauses, limits the slots of a worker, gives an item back and sets the cost limit and schedules | [ask from a coding agent](running.md#ask-from-a-coding-agent), [changes](running.md#let-the-agent-change-something) |
| `partition login` | sign a person in at the identity provider with a code in the browser and keep the refresh token in a file with mode 0600 | [sign in](running.md#sign-in-at-the-command-line) |
| `partition logout` | end that sign-in at the provider and remove its file | [sign in](running.md#sign-in-at-the-command-line) |
| `partition report` | print time, sessions, outcome, cost and review findings of the items of a period | [report](running.md#report) |

## The binary

| Command | Purpose | Details |
| :-- | :-- | :-- |
| `partition version` | print the version | [install](running.md#install-from-a-release) |
| `partition help` | print the usage | [running](running.md) |
| `partition update` | install a release in the place of the binary, compare with `--check`, with `--restart` exchange the running processes and go back from a bad version, or with `--back` return to the one before | [partition update](running.md#with-partition-update), [one command](running.md#update-with-one-command) |
