# Running the dispatcher and the workers

This guide takes you from nothing to a running dispatcher on `server` with one worker on `server` and one on `laptop`, and back to nothing. It starts everything by hand, in terminals: nothing of partition starts by itself, and after a reboot nothing runs until you start it again. Once that works, you can have it [run as services](#run-as-services) of your account on `server`; partition installs none. Machines are named by role; the host names stay out of the repository.

**Operation in this guide: reader only.** The dispatcher stays in a home LAN, and nothing [lets GitHub reach it](#not-built-yet). It reads GitHub on its own interval and turns changes into events. No webhook endpoint is served, no port is reachable from outside the LAN, and no webhook secret is needed.

## Prerequisites

| Where | What |
| :-- | :-- |
| `server` (Linux) | Docker with Compose, the `partition` binary, `git`, `gh` logged in, `claude` logged in |
| `laptop` | the `partition` binary, `git`, `gh` logged in, `claude` logged in |

Only with `github.reader: pinax` ([configuration.md](configuration.md)), `server` also needs `pinax` 0.13.0 or newer on the `PATH` of the dispatcher; [pinax](https://github.com/GravionLabs/pinax) keeps a local read copy of GitHub issues ([releases](https://github.com/GravionLabs/pinax/releases); check with `pinax --version`). Without it the reader logs a warning and reads with REST.

Install the binary once on each machine, [from a release](#install-from-a-release) or built from the repository (Go 1.26 or newer; a binary built without the web app says on its start page that the app is missing):

```sh
go build -o partition ./cmd/partition
```

Keep the working files of this guide (`deploy/.env`, certificate, keys, token files, `partition.yaml`, `worker.yaml`) outside the repository, or in a directory git ignores. The token and key files are never committed. The commands of this guide run in the directory that holds `deploy/` and these files. [commands.md](commands.md) lists every command.

## A demo

One command shows the web app with invented data, without a GitHub App, an identity provider or any account:

```sh
scripts/demo.sh
```

It needs Docker with Compose, Go and Node.js with npm, and Bash. It builds the web app and the image from the clone ([build the image](#build-the-image)), starts Postgres, Keycloak, the dispatcher and a proxy, brings the data in with [`partition demo load`](commands.md#set-up) and prints the address `https://localhost:8449`, the user `demo` and its password. Passwords and certificates are made at the first start and stay in volumes of the demo. The browser warns once, because the certificate is self-signed.

The demo shows one moment: items that run, wait, are handed over, blocked or merged, a running, a finished and a failed task, two workers, a release that waits for approval, ended releases, an intake with a proposal and an issue without a ready mark, open issues to hand over, and the figures of the day, with times relative to its first start. No name in it is real. Nothing in it moves by itself: no session starts or ends, and nothing is read from or written to GitHub.

**The demo is not for operation.** Do not put real data into it and do not use it as an instance: its certificate is self-signed, its passwords are printed, and its workers and sessions are invented.

It is the Compose project `partition-demo` with its own database and Keycloak, so it does not touch an instance on the same machine. Only the proxy publishes a port, on loopback, and the other services are on a network without a way out. `PARTITION_DEMO_PORT` sets another port; set it at every start.

```sh
scripts/demo.sh stop             # keeps the data; scripts/demo.sh starts it again
scripts/demo.sh down --volumes   # removes containers, networks and volumes
```

A port can be changed only for a new demo: the address of the first start is in its configuration and in Keycloak.

### Pictures of the web app

No picture of the web app is committed. `scripts/screenshots.sh` takes them from the demo, so they show invented names only, into `docs/images/`, which git ignores. A release takes all of them from the released commit and attaches them as `partition-pictures-<version>.tar.gz` with its `.sha256`; a release whose pictures could not be taken is published without them, with a warning in its run. The website publishes those of the newest published release that has the archive, below `https://gravionlabs.github.io/partition/pictures/`, is deployed again after a release (a failure of that deployment fails the release run, with the release already published), and the documents link there: the control room on its start page, two items in [the guide for a handover](handover.md) and pages in [the web app](web-app.md). A build of the website for a pull request, before any release has the archive, and `npm run build` in `site/` use placeholders for pictures that are not there.

```sh
scripts/screenshots.sh                   # all pages
scripts/screenshots.sh board settings    # these pages only
```

The pages are `control-room`, `control-room-empty`, `first-steps`, `board`, `items`, `releases`, `intake`, `intake-open`, `intake-handover`, `flow-list`, `flows`, `workers`, `tasks`, `dashboard`, `settings`, `settings-workers`, `settings-worker`, `item-handed-over`, `item-flow` and `item-merged-by-person`; together they cover every route of the web app, which a test checks. Each is taken light and dark, at 1280 and at 400 pixels, at twice the density. Below 48rem an item has no flow diagram, so the narrow pictures of `item-flow` show its timeline. With names, the script takes each named page and writes no other file; a name that is no page fails before the demo starts, with the list of the names.

It needs what the demo needs and Go and Chrome (`PARTITION_CHROME` names another one). It starts a demo in a project of its own on a free port, signs in, takes the pages and removes that project again. `control-room-empty` is the control room of an instance that is new: the demo is filled, so the browser empties what that page reads. A demo that already runs is not touched. A page that shows an error fails the run, and `docs/images/` then stays as it was.

The locale is `en-US`, so every picture has the [regional format](web-app.md#web-app) of the United States, the time zone UTC and the clock of the demo and of its pages is fixed (`PARTITION_DEMO_CLOCK`, [variables](environment.md)), so two runs show the same times. No gate compares pictures.

After a change of the web app (`web/`) or of the data of the demo (`internal/demo/`), name the pages whose look the change altered, look at their pictures and show them in the pull request, but commit none: push them to the branch `partition/pictures` of the repository and link them by the name of that branch, as `https://github.com/GravionLabs/partition/blob/partition/pictures/<issue>/<file>.png?raw=true` ([steps](../.agents/skills/web-page/SKILL.md)).

## Not built yet

This is the one place that names what partition does not do yet, with the issue where there is one.

| What | Today | Issue |
| :-- | :-- | :-- |
| A webhook ingress | the dispatcher takes webhooks, but nothing makes it reachable for GitHub; the guide uses the reader | [#470](https://github.com/GravionLabs/partition/issues/470), [#547](https://github.com/GravionLabs/partition/issues/547) |
| Flows as a subprocess, gates that are scripts | flows and gates are Go in the binary | none |
| Work on found faults, and later improvements, without a ready mark by a person, within limits | a person marks every issue as ready, also [proposals](flow.md#proposals-from-a-report) and the [faults of a candidate](flow.md#faults-and-the-loop) | [#226](https://github.com/GravionLabs/partition/issues/226), [#297](https://github.com/GravionLabs/partition/issues/297) |
| Accepted lessons reach later sessions | a [`learn` task](tasks.md#learn-from-findings) that a person starts, or a [rhythm](configuration.md#rhythms-of-observe-and-learn), proposes rules for findings that come back; an accepted one takes effect as an ordinary issue, and partition gives no accepted lesson to a session itself, so one counts as far as the repository or the harness reads it | [#153](https://github.com/GravionLabs/partition/issues/153) |
| Sorting what users and a running product report | a person reads new issues; signals from operation do not reach the tracker | [#533](https://github.com/GravionLabs/partition/issues/533), [#535](https://github.com/GravionLabs/partition/issues/535) |
| Breaking an idea down into ready issues | a planning task proposes a better text for one written issue | [#510](https://github.com/GravionLabs/partition/issues/510) |
| A second coding agent | sessions run with Claude Code only | [#536](https://github.com/GravionLabs/partition/issues/536) |
| Checks of a change beside its review and the checks of the repository | a second session and those checks verify a change | [#527](https://github.com/GravionLabs/partition/issues/527) |
| A check that pull requests which are green alone are green together | a red base is repaired after the merge | [#240](https://github.com/GravionLabs/partition/issues/240) |
| A check of what a release published | a release ends with a green release run | [#540](https://github.com/GravionLabs/partition/issues/540) |
| Deployment to an environment | the workflows of a repository publish, deploying is outside partition | [#541](https://github.com/GravionLabs/partition/issues/541) |
| A second review of a risky change, by another model | every pull request gets one review at a time | [#143](https://github.com/GravionLabs/partition/issues/143) |
| A person approves the merge of a risky change | an approved commit with green checks is merged; only the flow `draft` leaves the merge of a pull request to a person | [#384](https://github.com/GravionLabs/partition/issues/384) |
| Named kinds of work with labels of their own | the labels `flow:research` and `flow:review`, where a route names them | [#380](https://github.com/GravionLabs/partition/issues/380) |
| A change of documentation only, held to documentation and reviewed cheaper | it takes the way of a change of code | [#382](https://github.com/GravionLabs/partition/issues/382) |
| A release that starts by the label `release:candidate` | a person starts it with `partition release start`, or a [done milestone](flow.md#the-start-by-a-done-milestone) does | [#398](https://github.com/GravionLabs/partition/issues/398) |
| A check of a waiting issue against the code before it starts | its session finds out while it works | [#247](https://github.com/GravionLabs/partition/issues/247) |
| A published image of the dispatcher | [you build it](#build-the-image) from the archive of a release | [#291](https://github.com/GravionLabs/partition/issues/291) |
| The worker as a service on macOS | on `laptop` you start it in a terminal | [#360](https://github.com/GravionLabs/partition/issues/360) |
| Signed and notarized binaries | a release has a SHA-256 file for each archive | none |
| Use by a second person in operation | one user so far; a second one is shown in tests | [#469](https://github.com/GravionLabs/partition/issues/469), [#544](https://github.com/GravionLabs/partition/issues/544) |
| Measured figures of a working day: the GitHub quota per hour and a lease loss | not measured in operation | [#40](https://github.com/GravionLabs/partition/issues/40) |
| A caching proxy | parked until a measurement asks for it | [#51](https://github.com/GravionLabs/partition/issues/51) |

## Install from a release

Every push to `main` makes a [release](https://github.com/GravionLabs/partition/releases) with notes, an archive per platform and a SHA-256 file for each. A release changes nothing on a machine by itself. An archive holds the binary, `LICENSE` and `README.md`; the files of `deploy/` come from the [source of the same version](#the-files-of-deploy):

| Machine | Archive ends in |
| :-- | :-- |
| Linux, x86-64 | `linux-amd64.tar.gz` |
| Linux, ARM | `linux-arm64.tar.gz` |
| macOS, Apple silicon | `darwin-arm64.tar.gz` |
| macOS, Intel | `darwin-amd64.tar.gz` |

### With partition update

On a machine that has `partition` from a release, `update` does it for that machine. It needs no token.

```sh
partition update --check             # what is installed and what is there
partition update                     # the latest release
partition update --version 0.2.0     # that release, also a pre-release
partition update --back              # the version before
```

It downloads the archive of this system, checks it against its SHA-256 file, unpacks it, runs the new binary once with `version` and only then puts it in the place of the one you started. The one before stays beside it as `partition.previous`; `--back` exchanges the two, so a second `--back` returns. If the version installed is too old to know `update`, run `partition.previous update --back` with its path. The same version again changes nothing.

`update` reads the mark of a [withdrawn release](#withdraw-a-release): it installs none, also with `--version` and `--force`, and says so, with the reason, when the installed version is withdrawn. Without `--version` it installs no version older than the installed one; `--back` or `--version` do that.

On any failed check nothing is changed. It does not replace a binary in a directory you may not write to, nor a build of your own (`partition dev`) unless you add `--force`.

Without `--restart` it restarts nothing: running processes keep the old version. [Update with one command](#update-with-one-command) installs and exchanges them; [update](#update) has the order and the steps by hand.

### By hand

Use this for the first install, or when the binary has no `update`. Download the latest one into a new, empty directory, check it, and install the binary into a directory of your `PATH`, here `~/.local/bin`. Set `platform` for the machine:

```sh
platform=linux-amd64
cd "$(mktemp -d)"
gh release download --repo GravionLabs/partition --pattern "*-$platform.tar.gz*"
sha256sum -c ./*.sha256          # macOS: shasum -a 256 -c ./*.sha256
tar -xzf ./*.tar.gz
mkdir -p ~/.local/bin && install -m 755 partition ~/.local/bin/partition
partition version
```

The check has to print `OK`; do not install an archive that fails it. It shows that the download is complete and matches the release, not who built it. The binaries are not signed or notarized: macOS blocks one downloaded with a browser, not one downloaded with `gh` as above.

A version in front of `--pattern` installs that release, for example `gh release download v0.1.0 …`. To update a running setup, see [update](#update).

### A release candidate

A candidate is one commit of `release/next`, built like a release before it is one: a pre-release with the tag `candidate/<version>`, such as `candidate/0.3.0-rc017`, and the same archives. The version is that of the next release with the number of commits since the last one. It is never the latest release, so `partition update` does not install it. [`candidate.yml`](../.github/workflows/candidate.yml) builds it, started by a [release](#releases) or by a person in a clone of the repository:

```sh
gh workflow run candidate.yml --ref release/next -f commit=<full commit id> -f request=<a name for the run>
```

GitHub starts it only once the file is on `main`. The last 5 candidates stay; older ones are removed with their tags.

The [releases](https://github.com/GravionLabs/partition/releases) list the candidates as pre-releases. To install one, name its tag in the download of the steps [by hand](#by-hand); `--version` of `partition update` does not find it:

```sh
gh release download --repo GravionLabs/partition candidate/0.3.0-rc017 --pattern "*-$platform.tar.gz*"
```

A candidate of a commit that changes workflow files against `main` has no pre-release. Its files are the artifact `candidate-<version>` of the run, for as long as GitHub keeps artifacts. In a clone:

```sh
gh run download <run id> --name candidate-0.3.0-rc017
```

For the [files of `deploy/`](#the-files-of-deploy) take the source of the commit, `candidate/<version>` in place of `v$version`.

**Back to a release:** `partition update` installs the latest one, `partition update --version 0.2.0` that one. A candidate can hold migrations like a release: back up before it, and see [the way back](#the-way-back) for the database.

### The files of deploy

The compose files and the example configurations are not in the archive. Take them from the source of the version you installed, on `server` and on each worker machine:

```sh
version=$(partition version | awk '{print $2}')
mkdir -p ~/partition-"$version" && cd ~/partition-"$version"
gh release download --repo GravionLabs/partition "v$version" --archive=tar.gz
tar -xzf ./*.tar.gz --strip-components=1
```

The source archive has no SHA-256 file. Stay in this directory for the commands of this guide. A binary built from the repository has these files beside it already.

## 1. Database on server

```sh
cp deploy/.env.example deploy/.env    # then set POSTGRES_PASSWORD in it
chmod 600 deploy/.env
docker compose -f deploy/compose.yaml up -d
```

The compose file has no restart policy ([services](#run-as-services) add one in a file of their own) and binds Postgres to loopback (`127.0.0.1:5432`) only. Every command below that needs the database reads its URL from `PARTITION_DATABASE_URL`; set it in the terminal that runs the command, with the password you chose:

```sh
export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
partition db migrate
```

Run `partition db migrate` again after every [update](#update) of `partition`; it applies only what is missing. A dispatcher does not start while migrations are missing, or on a database with migrations it does not know and that are not [marked compatible](store.md#compatible-migrations) with its version; it names them ([store.md](store.md#migrations-and-the-dispatcher)).

## 2. Certificate on server

```sh
partition cert init --host <server name>
```

`<server name>` is the name or LAN address that the workers use in their `--dispatcher` URL; the certificate is valid for that name only. The command writes `dispatcher.crt` and `dispatcher.key` (mode 0600) and prints the fingerprint, `sha256:<64 hex>`. Keep the fingerprint: each worker pins it in `dispatcher_fingerprint`, and no other certificate is trusted. A new certificate means a new fingerprint and an update of every worker configuration.

## 3. The user, the repository and the tokens

```sh
partition user create alice
partition settings repo add acme/shop --base release/next --user alice --by alice
partition user grant alice acme/shop
partition settings repo on acme/shop --by alice
(umask 077; partition token create alice server > server.token)
(umask 077; partition token create alice laptop > laptop.token)
```

A repository starts switched off and is switched on once its user has the grant; its keys and the labels are in [configuration.md](configuration.md#repositories-and-labels). Once the app is configured ([step 4](#4-configuration)), [check the repository](#check-a-repository) before you switch it on, or any repository you add later.

Look at **Automatically delete head branches** in the settings of the repository on GitHub (`delete_branch_on_merge`). With it on, a base that is not the default branch, such as `release/next`, is deleted when its release pull request is merged, also against a ruleset when an admin merges, and partition cannot read it then. Switch it off; [the check](#check-a-repository) warns about it.

The subshell with `umask 077` creates each token file at mode 0600 from the start, so no other user can read it, not even for a moment.

`partition token create` shows each token once; the store keeps only its hash. Run it on `server`, where the database is. Give `laptop.token` to `laptop` over a channel you trust, and keep it at mode 0600 there. Never paste a token into a commit, an issue or a log.

### Take a right away

```sh
partition user revoke alice acme/shop --by alice   # no job of alice for this repository any more
partition user disable alice --by alice            # switch alice off
partition user enable alice --by alice             # and on again
```

`--by` names the user who makes the change. Each change writes one [event](events.md#the-instance-its-users-and-workers); doing it a second time changes nothing and says so. An unknown user, or a grant that never was, is an error.

After `revoke` no job of that user for the repository is handed out; the waiting ones name the reason `not_granted`. `partition user grant` gives the grant back. `revoke` does not switch the repository off.

A switched-off user:

- their workers get no new job, and one that starts is refused as with a revoked token. A worker that runs already stays and pulls without getting a job;
- their read token and their linked accounts read and change nothing, open streams of theirs end, and `item take` and `item resume` for them are refused;
- their waiting jobs name the reason `user_disabled`.

`enable` makes the same tokens and accounts work again; a token that was [revoked](#move-a-worker) by itself stays revoked. A worker that ended while its user was off is started again.

After either command, **a session that runs goes on** as during a [pause](#pause): its heartbeats, events and result are taken until its lease ends. To stop one at once, use `partition token revoke <user> <worker>`.

What needs no session goes on too: the checks of an item in flight are followed and an approved head is merged; to stop merges, [pause](#pause) the repository. Items stay with their user: another user with a grant does not take them over. New issues of the repository are still accepted for the user its setting names, and their sessions wait.

A version of partition from before this change does not know that a user is switched off: after [the way back](#update) to it, the user's workers, tokens and accounts work again. A revoked grant stays revoked.

## 4. Configuration

First [create your GitHub App](github-app.md#create-your-app). Then, on `server`, copy the example:

```sh
cp deploy/partition.example.yaml partition.yaml
```

The policy of the example has `pictures: [web/]` ([pictures of a change](flow.md#pictures-of-a-change)): its implement, review and fix jobs wait for a worker with the tag `browser`. Give that tag to a machine that has a browser, or remove the key.

In `partition.yaml`, set the id of your app and the file with its private key, which must have mode 0600:

```yaml
github:
  app_id: 123456
  app_key_file: ~/.config/partition/app.pem
```

The repositories and labels are not in the file but in the store ([step 3](#3-the-user-the-repository-and-the-tokens)). Then check the file:

```sh
partition config check partition.yaml
```

`config check` runs the checks of the dispatcher without starting it; with `PARTITION_DATABASE_URL` set it also checks the repositories of the store and their users. Leave `github.webhook_secret_file` unset: without it the dispatcher is reader only.

Each worker needs its own `worker.yaml`, copied from `deploy/worker.example.yaml` on its machine and edited:

- `name`: the role, `server` or `laptop`;
- `slots`, `tags`, `repositories`: as the machine has them;
- `dispatcher_fingerprint`: the fingerprint of step 2;
- `harnesses[].accounts`: exactly one account name of this machine's `claude` login.
- `inherit` (optional): the variables a session takes over beyond the [default](worker.md#environment-of-a-session), such as `CARGO_HOME` or `GH_TOKEN`; `partition worker --check` prints those held back.
- `max_slots`, `root` (both optional): the bounds of this machine for the [settings of the store](worker.md#settings-of-the-dispatcher). Without `root` no path of the store is taken.

Slots, shares, time limits and paths can also be set on `server` with [`partition settings worker`](configuration.md#settings-of-the-workers); a running worker applies them without a restart, and its file holds for the rest.

To divide the slots of a worker among repositories, add `shares` and, to keep idle slots free, `lend: false` ([worker.md](worker.md#shares)); the dispatcher has to be new enough to know them ([update](#update)):

```yaml
slots: 4
shares:
  - {repo: acme/shop, slots: 2}
  - {repo: acme/website, slots: 2}
lend: true
```

Two workers on one machine need `repositories` folders of their own, since each removes leftover worktrees.

The file holds no secret; it is checked with `partition worker` on start, and an unknown field is refused. See [worker.md](worker.md) for each field.

### Check a repository

Before the first issue of a repository fails, ask what it lacks. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition repo check --config partition.yaml acme/shop
partition repo check --config partition.yaml --base release/next acme/new   # not in the store yet
```

It reads and changes nothing, and lists each line with `yes`, `no` or `unknown`; a line that is not `yes` says why, what to do and where that is documented. `unknown` is a read that failed or could not be made; the other lines are still answered. It ends with 0 when every required line is `yes` and with 1 otherwise; advice never changes that. A repository the store does not hold has no user, so it does not end with 0.

| Required | |
| :-- | :-- |
| the app is installed for the repository | and not suspended |
| each permission the switched-on features need | [settings of the app](github-app.md#settings-of-the-app); the line names the features |
| the base branch exists | |
| the user of the repository exists and has the grant | |
| with a `release` section: each workflow it names is on the default branch, and the candidate workflow takes what partition sends | of [the candidate workflow](configuration.md#the-candidate-workflow) only what the file shows is read: the trigger `workflow_dispatch`, the inputs `commit` and `request`, no further required input, and `run-name` with `inputs.request` |

| Advice | |
| :-- | :-- |
| the accept label and the labels partition writes exist | those of the switched-on features, and `partition:proposal` always, since learn tasks write it; the old name of a label counts while its [changeover](configuration.md#the-old-names-of-the-labels) has not ended |
| the head of the base has a check run or commit status | a pull request without any check is never merged ([gates](flow.md#gates)) |
| the base branch is not deleted on merge | `yes` when the base is the default branch or the repository does not delete head branches on merge (`delete_branch_on_merge`), `unknown` when GitHub does not name the setting, as to an app without Contents: write |
| `AGENTS.md` is at the root of the base and names a gate | a session is told to run the gate that file names. The check is about form: a line with the word "gate" and a command in backticks; without such a line the answer is `unknown` |

What it sends to GitHub is in [github-app.md](github-app.md#check-a-repository). An admin gets the same list on the web listener with [`GET /v1/github/repository-check`](read.md#check-a-repository).

A repository without `AGENTS.md` or without a gate in it gets both in one pull request from [`partition task start onboard`](tasks.md#onboard-a-repository); it lists the labels to create.

## 5. Start the dispatcher on server

In a terminal of its own, or a pane of [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents:

```sh
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

`--listen` takes the LAN address of `server` with a port, for example `192.168.1.10:8443`. The dispatcher refuses an address with no host or one that listens on every interface, so it is reachable on the LAN only. The dispatcher opens nothing else on `server`; the optional [log viewer](#logs-seq-on-server) has its own two ports, and the optional [sign-in](web-app.md#sign-in-keycloak-on-server) one. The reader reads GitHub once at start and every `github.reconcile` (5 minutes by default; `--reconcile` overrides it). Stop it with Ctrl-C.

## 6. Start the workers

On `server`, in its own terminal or pane:

```sh
partition worker --dispatcher https://<server name>:8443 --token-file server.token --config worker.yaml
```

On `laptop`, with the file copied there, in its own terminal or pane:

```sh
partition worker --dispatcher https://<server name>:8443 --token-file laptop.token --config worker.yaml
```

The worker checks the dispatcher's certificate against `dispatcher_fingerprint` and sends only its token. A worker whose token file is not mode 0600, or whose fingerprint does not match, refuses to start or to connect. The session pushes and opens pull requests with the `gh` login of its own machine. See [worker.md](worker.md).

### `no route to host` on laptop

If the worker logs `register failed, tried again` with `connect: no route to host`, but `nc -vz <server name> 8443` on `laptop` connects, macOS blocks the worker, not the network. macOS checks the Local Network permission of the app the worker was started from; Apple's own tools such as `nc` and `curl` are not blocked.

1. Allow that app in System Settings → Privacy & Security → Local Network, then start the worker again.
2. If it stays blocked, start the worker from Apple's Terminal.app, which needs no such permission.

The permission can be on and the connection still be blocked; then step 2 helps.

## Operate

### Back up the database

partition has no backup format of its own: [`backup.command`](configuration.md#backup) of `partition.yaml` says how a backup is made. Run it by hand on `server`, with the database URL the dispatcher has:

```sh
export PARTITION_DATABASE_URL=…      # as for db migrate
partition db backup                  # reads partition.yaml of this directory
partition db backup --config /path/to/partition.yaml
```

The command runs in the directory of `partition.yaml`, writes to your terminal and ends with its exit status; the dispatcher goes on serving meanwhile. It cannot ask you for anything, such as a password. After 1 hour, or with Ctrl-C, its processes are killed and the run counts as failed. Without `backup.command` `db backup` says so and fails; it fails too when the run cannot be recorded in the database.

`partition status` shows when the last good backup ended, or `none recorded`, and warns when it is older than [`backup.warn_after`](configuration.md#backup). The backup before a migration of an [exchange](#exchange-the-running-dispatcher) counts too. partition starts no backup on a time of its own.

### Update

With processes started with `--pid-file`, [one command](#update-with-one-command) updates a machine. A running dispatcher can also [exchange itself](#exchange-the-running-dispatcher) instead of steps 2, 4 and 5.

**Update the dispatcher first, then the workers.** A new dispatcher takes the messages of older workers; an older dispatcher ignores what it does not know, for example the [shares](worker.md#shares) of a worker. After an update, [`partition status`](#read-the-state) shows the version of the dispatcher and of each worker, and which workers differ. This is the one rule for the order; other pages link here.

1. Ctrl-C in each worker terminal, and wait until it says `Stopped.`, so running sessions report to the dispatcher that gave them out.
2. Ctrl-C in the dispatcher terminal.
3. On `server`, [install](#install-from-a-release) the new version and take [its files of `deploy/`](#the-files-of-deploy). Copy `deploy/.env` into the new `deploy/`, and your own files beside `deploy/` into the new directory: `partition.yaml` and the files it names by a relative path, `dispatcher.crt`, `dispatcher.key`, and, if you have them, `worker.yaml`, the token files and the [certificates for browsers](web-app.md#certificates-for-browsers). `cp -p` keeps the mode 0600 of keys and tokens. Change full paths in these files that still point to the old directory. Steps 4 to 6 run in the new directory. With a binary built from the repository the directory stays the same, and there is nothing to copy. The database volume stays, as long as the folder is still called `deploy`. A running Postgres needs nothing.
4. `partition db migrate`, then `partition config check partition.yaml`.
5. Start the [dispatcher](#5-start-the-dispatcher-on-server).
6. On each worker machine, install the same version and start the [worker](#6-start-the-workers) in the directory that holds its `worker.yaml` and token file. If you take the files of `deploy/` there too, copy these two into the new directory first.

A worker started with `--pid-file` need not be stopped in step 1 when the new version replaces its binary in place and it stays in its directory, and the update needs no other order (see the exceptions): after the dispatcher runs again, install on its machine and run `partition restart --pid-file worker.pid`. The new version takes new jobs at once, the old process ends its sessions and goes on in the same terminal ([what you see](worker.md#exchange-for-the-installed-binary)). Such a worker goes on running during step 2, and a session whose heartbeat is not answered for 15 minutes, for a worker of 0.10.0 or before 90 s, is stopped: before step 2, [`pause`](#pause) and wait until [`partition status`](#read-the-state) shows no running session, and `unpause` after step 5.

Exceptions:

- **From 0.10.0 or before.** A worker of such a version waits for its sessions once more, and its free slots stay empty until the last one ended. From the next update on, the new version [takes new jobs at once](worker.md#exchange-for-the-installed-binary).
- **From a version without `inherit`.** After the update a session no longer gets the whole environment of the worker, only a [default list](worker.md#environment-of-a-session), so a build or a login that needs another variable fails until you name it in `inherit` of `worker.yaml`. After you installed the new version, run `partition worker --check` with the arguments of the worker to see what is held back. An older worker refuses the key, so it cannot be started with it: add it once the new version is installed. A worker reads the file only at its start or exchange, so after a change of a running new worker, run `partition restart --pid-file worker.pid` or stop and start it. Remove the key before you go back.
- **From a version without the kind of an item (before migration `0008`).** The dispatcher must be stopped (step 2) and the database dumped before step 4. An older binary does not run on the new schema, so the dump is the only way back. Dump while Postgres runs, from the directory of `deploy/`, into a file with mode 0600 outside the repository:

  ```sh
  (umask 077 && docker compose --file deploy/compose.yaml exec -T postgres \
    pg_dump -U partition --format=custom partition > partition.dump)
  ```

- **From a dispatcher before `default` v6, the workers first.** Update and start the workers while the old dispatcher runs, then update the dispatcher. An old worker does not tell its session the shape of the evidence that v6 asks a review for, which can cost a second review or a handover ([flow.md](flow.md#evidence-of-a-review)). Do not go back to an older dispatcher while items are on v6 or later.
- **From a version that found the GitHub App by itself.** Older versions read the app from a default file or from environment variables under older names. Neither is read any more, and the dispatcher does not start without an app named in one of three ways: `github.app_id` and `github.app_key_file`, `github.app_config` naming a JSON file with them, or the variables `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE`, which come before the file ([configuration.md](configuration.md#keys)). Set one of these before step 4; a key file that others can read is refused, so `chmod 600` it.

### Update with one command

`partition update --restart <pid file>...` installs the release and then has the processes of the pid files go on as it, one after the other in the order of the arguments. It asks the next one only when the pid file of the one before names the new version. **The default order is the dispatcher first, then the workers**, as under [update](#update); where the notes of a release or an exception there ask for another one, give the files in that order.

It needs, on each machine:

- `partition` installed [from a release](#with-partition-update), and every process started from that binary with `--pid-file`;
- on `server`, [`backup.command`](configuration.md#backup) in `partition.yaml`, for a release with migrations.

It acts on the processes of the machine it runs on only. A process of a version that cannot do this yet (no `<pid file>.state` beside its pid file) is exchanged too, but the command knows less about it: it cannot show what it waits for or see a refusal (its terminal does), applies no limit, and, when the process ends, puts nothing back. The command itself is that of the installed binary: to get `--restart` the first time, run `partition update` alone, then `partition update --restart …`.

A process is one of two kinds, and the command treats each in its own way:

- **Started by hand** in a terminal: without `PARTITION_SERVICE` in its environment.
- **Of a service:** its unit or property list sets `PARTITION_SERVICE`, `systemd:<unit>` (such as `systemd:partition-worker.service`) or `launchd:<label>`. `dispatch` and `worker` refuse another value at the start, and a worker does not hand it on to its sessions. Nothing is guessed: a service without the variable counts as started by hand, and the command would start a second process beside the one of the manager.

**`server`**, with its dispatcher and its worker, each in its own terminal, started as in steps [5](#5-start-the-dispatcher-on-server) and [6](#6-start-the-workers) with one flag more:

```sh
partition dispatch … --pid-file dispatcher.pid        # terminal of the dispatcher
partition worker … --pid-file worker.pid              # terminal of the worker
```

In a third terminal, in the same directory:

```sh
partition update --check                                        # what is installed and what is there
partition update --restart dispatcher.pid worker.pid            # or with --version 0.2.0
partition status --dispatcher https://<server name>:8443 …      # all have the new version
```

The dispatcher [exchanges itself](#exchange-the-running-dispatcher), with backup and migration; then the new version of the worker takes new jobs at once, on its free slots, while the old process lets its sessions end and then goes on as the new version ([how](worker.md#exchange-for-the-installed-binary)). A worker of 0.10.0 or before waits for its sessions once more, without pulling, at the update to the first version with this. Both stay in their terminals, or their services, with their process ids. A service is updated with the same command: give it the pid files its processes were started with.

**A second machine**, after `server`, with its worker started with `--pid-file worker.pid`; name the version `server` got:

```sh
partition update --version 0.2.0 --restart worker.pid
```

**While it waits** it says for what, such as `waiting for 2 sessions to end; partition 0.11.0 takes new jobs meanwhile`; the number is that of the old process. Ctrl-C ends the command and nothing else: the sessions go on, the new binary stays installed, a process already asked still goes on as it when it is ready, and the command lists which process has which version. Run it again to go on; processes that have the version are left alone.

**Going back.** `--limit` (3 minutes by default) is the time a process has to come up once it left the old version; waiting for sessions does not count.

| What happens | What the command does |
| :-- | :-- |
| The checks of a process refuse the new version, or its backup or migration fails | the process goes on as before; the version before is put back; nothing after it is asked |
| A process started by hand ends, or does not come up within the limit | it is stopped if it still runs, the version before is put back and the process is started on it, with its arguments and directory, **in the terminal of the command**, which it takes over |
| A process of a service does not come up within the limit, also when it ended and its manager started it again | the service is stopped through its manager, the version before is put back and the manager starts it; the command starts no process itself. A start of the manager that comes up with the new version within the limit counts as up |
| The manager cannot stop the service | nothing is put back or started; the command names the steps by hand |
| The same after a migration ran that the version before runs on ([marked compatible](store.md#compatible-migrations) with it) | as in the two rows above; no backup is restored, the database stays migrated |
| The same after another migration, whichever process fails | nothing is put back or started; a service that did not come up is stopped, so that its manager starts nothing either; it names the migrations, the backup command and the steps of [the way back](#the-way-back) |

The commands of the managers, which the command runs and names when it cannot:

| | stop | start |
| :-- | :-- | :-- |
| systemd | `systemctl --user stop <unit>` | `systemctl --user reset-failed <unit>`, then `systemctl --user start <unit>` |
| launchd | `launchctl bootout gui/<uid>/<label>` | `launchctl bootstrap gui/<uid> ~/Library/LaunchAgents/<label>.plist` |

Processes exchanged before the one that failed keep the new version until you ask them with `partition restart`; the command names them. It never starts a process that did not run when it was called, and a pid file without a running process is refused before anything is installed. On Linux the process is started with the environment it had; on macOS with that of the command, so set there what the process needs.

The [files of `deploy/`](#the-files-of-deploy) stay as they are: the command replaces the binary only. When a release changes them, or for an exception under [update](#update), take the steps there.

### Exchange the running dispatcher

Start the dispatcher with `--pid-file`, as a worker, and name a command that backs up the database in `partition.yaml` ([configuration.md](configuration.md#backup)):

```yaml
backup:
  command: umask 077 && docker compose --file deploy/compose.yaml exec -T postgres pg_dump -U partition --format=custom partition > partition-before-update.dump
```

```sh
partition dispatch … --pid-file dispatcher.pid     # step 5, one flag more
partition update                                   # or install by hand
partition restart --pid-file dispatcher.pid        # in another terminal
```

The pid file is written once the listeners are open. The new version must replace the file the dispatcher was started from, and it runs in the same directory with the same flags, `partition.yaml` and environment. Then:

1. **Checks, while it goes on serving.** It runs the installed binary with `version`, `config check` with its own `partition.yaml` and `db pending`, which names the missing migrations. When a check fails, when the database has migrations the installed binary does not know and that are not [marked compatible](store.md#compatible-migrations) with it, or when migrations are missing and `partition.yaml` had no `backup.command` at the start, it says why and nothing changes.
2. **It stops serving.** Workers keep their sessions and try again.
3. **Only with missing migrations:** it runs `backup.command`, at most 60 s, [recorded](#back-up-the-database) as a backup by hand is, and then `db migrate` of the installed binary, which has to end within 75 s after the stop, and has 10 s in any case. When the command or the migration fails, or the backup cannot be recorded, nothing is migrated, and it serves again as the old version on the old schema.
4. **It replaces itself** with the installed binary (`exec`); process id and terminal stay. The log says `serving again` with the time `without_service`, also when it goes on as the old version.

A worker gives a session up after 15 minutes without an answered heartbeat, and it sends one every 30 s, one that is not answered again after 5 s; after the start the dispatcher [spares the leases](protocol.md#leases-and-outages), so an exchange costs no session. A worker of 0.10.0 or before gives a session up after 90 s: for it a time without service below a minute costs no session, a backup that comes near its 60 s can. The dispatcher does not take its time limits from your database, so try how long the command takes. Workers of a version before this one send the next heartbeat only after 30 s and may give a session up after 30 s without service.

The command has to fail when the backup fails, and it writes the file itself: its output is dropped. In a pipe, `/bin/sh` takes the status of the last command only. Each exchange with migrations runs it again, so write a new file or keep the one before (`partition-$(date +%F-%H%M).dump`).

#### The way back

When every migration since the old version is [marked compatible](store.md#compatible-migrations) with it, which an update that skipped a release usually is not, it runs on the new schema: `partition update --back` and a restart are all, and nothing is lost. With `PARTITION_DATABASE_URL` set, as on `server`, `update --back` asks the kept binary first, and changes nothing when it cannot run on the database; it names the migrations and `backup.command`, read from `partition.yaml` of the current directory. Without the variable, as on a worker machine, it goes back unchecked and says so. A kept version from before `db pending` cannot be asked: unset the variable after the database is restored.

Otherwise the old binary does not run any more, and does not start on a schema with migrations it does not know. Stop the dispatcher, restore the dump of before the migration, which loses what happened since, and put the old binary back (`partition update --back`):

```sh
docker compose --file deploy/compose.yaml exec -T postgres \
  pg_restore -U partition --dbname=partition --clean --if-exists --single-transaction < partition-before-update.dump
```

`--clean` drops what the dump holds before it creates it. A migration may have added objects the dump does not know; then drop and create the database first (`dropdb`, `createdb` in the same container) and restore without `--clean`.

### Move a worker

To another terminal or pane of the same machine: Ctrl-C, wait for `Stopped.`, start the same command there.

To another machine: stop the worker, install the same version there with its files of `deploy/`, copy `worker.yaml` and adjust `name`, `tags`, `repositories` and `accounts`, then make a token for it on `server` and stop the old one:

```sh
(umask 077; partition token create alice desktop > desktop.token)
partition token revoke alice laptop
```

Commits a session had not pushed stay on the old machine, on [kept branches](worker.md#kept-branches). Do not run two workers with one token: the dispatcher takes them for one.

An admin does the same in the [web app](web-app.md#add-and-remove-workers).

`token create` with the name of an existing worker replaces its token. The running worker is refused at its next request: it drops its sessions without reporting them, and ends.

### A machine that slept or was restarted

A lease ends 2 minutes after the last heartbeat, but only while the dispatcher runs: after a start it spares the leases that were live when it last ran for 5 minutes, and a worker keeps a session for 15 minutes while its heartbeats get no answer ([leases and outages](protocol.md#leases-and-outages)). So an outage of the dispatcher, of at most 15 minutes, ends no session of a worker that runs on.

- **A laptop slept** for more than two minutes while the dispatcher ran: its leases ended, and the dispatcher queued those sessions again; a session that counts against a budget counts again. When the machine wakes, the worker learns that its lease is lost, stops the session, sends nothing and goes on pulling. It needs no restart. See [the lease](worker.md#lease).
- **A worker machine was restarted:** nothing of partition runs. Start the worker again ([step 6](#6-start-the-workers)); it cleans up the worktrees left over.
- **`server` was restarted,** without [services](#run-as-services): start the database, the dispatcher and its worker again (steps [1](#1-database-on-server), [5](#5-start-the-dispatcher-on-server) and [6](#6-start-the-workers)), with `PARTITION_DATABASE_URL` set as before, and Keycloak and Seq if you use them. The event log lets the dispatcher resume where it stopped. Workers elsewhere keep trying and need no restart; their sessions go on when the dispatcher is back within 15 minutes. A session of the worker on `server` ended with the machine: its lease expires 5 minutes after the start.

### A closed terminal

- **Of a worker:** the worker gets SIGHUP and takes no new job, but closing the terminal can end the running sessions at once. With any shell, the signal can arrive twice, and the worker takes the second one like a second Ctrl-C, without the `grace` time. What is stopped is reported as `cancelled`. To let running sessions finish, press Ctrl-C and wait for `Stopped.` before you close the terminal.
- **Of the dispatcher:** it ends at once, without finishing open requests. Workers keep trying; a session whose heartbeat is not answered for 15 minutes is stopped. Start the dispatcher again.

### tmux and poimen

To keep a worker or the dispatcher running after its window closes, run it in [tmux](https://github.com/tmux/tmux/wiki), which you start by hand; it is no service and does not survive a reboot (for that, [run as services](#run-as-services)):

```sh
tmux new-session -s partition
partition worker --dispatcher https://<server name>:8443 --token-file laptop.token --config worker.yaml
```

Detach with Ctrl-b d, return with `tmux attach -t partition`. Closing the pane itself, or `tmux kill-session`, is a [closed terminal](#a-closed-terminal).

A pane of [poimen](https://github.com/GravionLabs/poimen) works like a terminal: start the same command in it, and closing the pane closes the terminal. On macOS a worker in a tmux or poimen pane needs the Local Network permission like any other; if it is blocked, see [`no route to host`](#no-route-to-host-on-laptop).

## Logs: Seq on server

[Seq](https://datalust.co/docs) is the log viewer. The dispatcher and the workers [send their log lines](#send-the-log-lines) to it when asked to, and run the same without it. The free Individual license covers [one person](https://datalust.co/pricing) who uses the web interface; do not share the login.

The UI is on port 8444 and the ingestion on port 45341, both over TLS, on one private IPv4 address of `server`. Plain HTTP is not published.

### Certificate

On `server`, outside the repository. `<server name>` is the name that browsers and workers will use:

```sh
mkdir -p ~/partition-seq && cd ~/partition-seq
(umask 077; openssl req -x509 -newkey rsa:2048 -nodes -days 825 \
  -keyout seq.key -out seq.crt -subj "/CN=<server name>" \
  -addext "subjectAltName=DNS:<server name>,IP:<server LAN address>" \
  -addext "basicConstraints=critical,CA:FALSE" \
  -addext "extendedKeyUsage=serverAuth")
openssl x509 -in seq.crt -noout -fingerprint -sha256
```

Keep the fingerprint. The certificate is self-signed, so each machine that opens the UI has to trust it once. Copy `seq.crt`, never `seq.key`, to that machine, compare the fingerprint, then:

- **macOS** (Safari, Chrome): `security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db seq.crt`
- **Linux** (Chrome, Chromium; needs `certutil`): `certutil -d sql:$HOME/.pki/nssdb -A -t P,, -n partition-seq -i seq.crt`
- **Firefox:** open the UI, compare the fingerprint the warning shows, and accept the exception.

`curl` needs no trust store: `curl --cacert seq.crt https://<server name>:8444/`. After 825 days, or for another name, make a new certificate the same way, trust it again and restart Seq.

### Start

Read the [license terms](https://datalust.co/doc/eula-current.pdf) first. Then make the hash of an admin password that you choose; the password goes neither into the shell history nor into a file:

```sh
(printf 'Password: '; read -rs password; echo
 printf '%s' "$password" | docker run --rm -i -e ACCEPT_EULA=Y datalust/seq:2026.2.17959 config hash)
```

Set these in `deploy/.env` (mode 0600, made in step 1):

| Variable | Value |
| :-- | :-- |
| `SEQ_BIND_ADDRESS` | the private IPv4 address of `server` in the home LAN; any other, also `0.0.0.0`, is refused |
| `SEQ_ACCEPT_EULA` | `Y`, when you accept the license terms |
| `SEQ_ADMIN_PASSWORD_HASH` | the hash, in single quotes |
| `SEQ_CERT_FILE` | the full path of `seq.crt` |
| `SEQ_KEY_FILE` | the full path of `seq.key` |

```sh
docker compose -f deploy/compose.logs.yaml up -d
docker compose -f deploy/compose.logs.yaml logs seq    # when something is wrong
```

Compose refuses to start while one of the values is missing.

### First login

Open `https://<server name>:8444/` and log in as `admin` with the password. The hash counts only for the first start of an empty volume; change the password later in the UI.

Then set how long logs are kept: **Data → Storage → Add retention policy**, choose all events, delete them after **14 days**, and save. That policy is stored in the volume, and it is the one place where the 14 days are set. Until it exists Seq deletes nothing.

### An API key that may only ingest

Ingestion without a key is refused. In the UI: **Data → Ingestion → Add API key**, title `partition`, permission **Ingest** and no other. Seq shows the token once. Store it in a file of mode 0600 outside the repository, on each machine that will send:

```sh
(umask 077; read -rs key && printf '%s\n' "$key" > seq.key.txt)
```

To try it from `server`, in the directory of `seq.crt`; the event then shows in the UI:

```sh
printf 'X-Seq-ApiKey: %s\n' "$(cat seq.key.txt)" |
  curl --cacert seq.crt -H @- -H 'Content-Type: application/vnd.serilog.clef' \
    --data-binary "{\"@t\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"@m\":\"hello\"}" \
    https://<server name>:45341/ingest/clef
```

### Send the log lines

`partition dispatch` and `partition worker` take three flags. They go together; without them nothing is sent.

| Flag | Value |
| :-- | :-- |
| `--logs-url` | the ingestion, `https://<server name>:45341` |
| `--logs-key-file` | the file with the API key, mode 0600, or the command refuses to start |
| `--logs-fingerprint` | the fingerprint of `seq.crt`, as `sha256:<64 hex>` |

The fingerprint in that form, in the directory of `seq.crt`:

```sh
openssl x509 -in seq.crt -noout -fingerprint -sha256 | cut -d= -f2 | tr -d : | tr A-F a-f | sed 's/^/sha256:/'
```

Add the flags to the command of step 5 or 6, for example:

```sh
partition worker --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml \
  --logs-url https://<server name>:45341 --logs-key-file seq.key.txt --logs-fingerprint sha256:<64 hex>
```

Only the certificate with that fingerprint is trusted, so `seq.crt` need not be copied to a machine that only sends, and after a new certificate every command needs the new value. No flag turns the check off.

The terminal shows what it shows without the flags. The lines go out in batches from a bounded buffer. A viewer that is slow, down or refuses never holds up a request, a lease or a session: lines are dropped, and once a minute the terminal says how many, with the last cause (`log lines not sent to the viewer`). At a stop the command sends what is left for at most 5 seconds. Tokens, keys and `Authorization` headers are removed from every line. A worker with these flags also sends the [course of its sessions](worker.md#the-course-of-a-session), filtered, unless `worker.yaml` says `session_logs: off`.

### The events of the log

With the flags, the dispatcher also sends every event of the log, after it is stored, so that the events of an item stand between its log lines. Each has `position`, `source`, `type`, `key`, `item` where it has one, the time of the event and a readable line such as `step changed: review → fix`. Of the payload only fields named per type are sent, under `data`: for example the reason of a handover, the findings of a review and the outcome, duration and cost of a session. An event of a type that is not named is sent without its payload. Findings and reasons can quote code of a private repository, so keep the viewer as private as the repository.

The dispatcher remembers the last event the viewer took and goes on after it, also after a restart, but with events of the last 24 hours only. An event may be there twice; `position` tells the copies apart. While the viewer is down, the dispatcher asks again after a growing wait of at most a minute, and nothing else waits for it. The viewer is a copy for reading and may have gaps; the log in Postgres stays the authority ([store.md](store.md)). Run `partition db migrate` after the update that brought this.

### Search for one item

Every line has `service` (`dispatcher` or `worker`) and, where it applies, `worker`, `repo`, `item`, `job`, `lease` and `role`, with the same names in both. `item` is always `<owner/repo>#<n>`. In the search field of the UI:

```text
item = 'acme/shop#147'
```

shows the lines of the dispatcher and of every worker about that item, and its events. Add `and service = 'worker'` for one side, or search `job = 'job-17'` for one session.

### Saved searches

Run each in the search field and keep it as a [signal](https://datalust.co/docs/signals): press **add to signal** in the filter bar and give it the title here. They search the [events of the log](#the-events-of-the-log).

| Title | Search |
| :-- | :-- |
| One item | `item = 'acme/shop#147'` |
| Handovers of today | `type = 'tracker.write' and data.kind = 'handover' and @Timestamp >= DatePart(now(), 'date', 0h)` |
| Failed sessions | `(type = 'job.result' and data.outcome = 'failed') or type = 'job.lease_lost'` |
| Red base | `type = 'base.red' or type = 'base.green'` |

"Today" starts at 00:00 UTC. A red base that was followed by `base.green` for the same `repo` is over.

### Stop and removal

```sh
docker compose -f deploy/compose.logs.yaml stop              # the logs stay
docker compose -f deploy/compose.logs.yaml down              # containers only, the volume stays
docker compose -f deploy/compose.logs.yaml down --volumes    # also the volume: logs, login, keys and policy are lost
```

Compose needs the values of `deploy/.env` for these too, so delete that file afterwards. After removal also delete `~/partition-seq` and the key files, and take the trust for `seq.crt` back on each machine. After a reboot Seq stays stopped until you start it again.

## The dispatcher in a container

The dispatcher and its Postgres can run with Docker Compose from an image, in place of steps 1 and 5 and the binary on `server`. The image holds the binary with the web app, the root certificates and the time zones, and runs as a user without root rights. It holds no configuration, secret or certificate, no shell, no `git`, `gh`, `pinax` or `pg_dump`.

**A worker runs on its machine, not in the image:** it needs the logins of a person and the tools of each repository. **`partition update` and `partition restart` are for the binary**; a container is updated with a [new image](#update-the-image). So leave `backup.command` out of `partition.yaml`, unless you run [`db backup`](#back-up-the-database) with a binary on a machine and that file, or want [`backup.warn_after`](configuration.md#backup), which stands beside it; the image has no shell to run it, keep `github.reader` at `rest`, and run `issue ready`, `item revert` and `release withdraw`, which use your `gh` login, with a binary on a machine.

### Build the image

[`scripts/build-image.sh`](../scripts/build-image.sh) puts the binary of a [release](#install-from-a-release) into the image, for the platform of the Docker daemon (`linux/amd64` or `linux/arm64`); it compiles nothing. In the [source of that version](#the-files-of-deploy):

```sh
version=<version>    # such as 0.3.0
arch=$(docker version --format '{{.Server.Arch}}')
gh release download --repo GravionLabs/partition "v$version" --dir dist --pattern "*-linux-$arch.tar.gz*"
scripts/build-image.sh "$version" dist    # the image partition:<version>
docker run --rm "partition:$version" version
```

For a build of your own, build the web app in `web/` (`npm ci && npm run build`), then take the archive from `PARTITION_RELEASE_PLATFORMS=linux/$arch scripts/release-archives.sh "$version" dist`.

### Run it

Put `partition.yaml` ([step 4](#4-configuration)) and the files it names into one directory outside the repository. It is mounted read-only at `/etc/partition`, so name the files by that path, for example `app_key_file: /etc/partition/app.pem`. The certificate of [step 2](#2-certificate-on-server) goes there too:

```sh
dir=~/.config/partition/container
mkdir -p "$dir"
docker run --rm --user "$(id -u):$(id -g)" --volume "$dir:/etc/partition" "partition:$version" \
  cert init --host <server name> --cert /etc/partition/dispatcher.crt --key /etc/partition/dispatcher.key
```

Then set in `deploy/.env` (mode 0600):

| Variable | Value |
| :-- | :-- |
| `POSTGRES_PASSWORD` | the password of the database; letters and digits only, as it stands in a URL (`openssl rand -hex 24`) |
| `PARTITION_IMAGE` | `partition:<version>` |
| `PARTITION_UID`, `PARTITION_GID` | `id -u` and `id -g` of the owner of the files: the key files have mode 0600. Never 0 |
| `PARTITION_CONFIG_DIR` | the absolute path of the directory |
| `PARTITION_BIND_ADDRESS` | the LAN address of `server`; without it the ports are bound to loopback only |
| `PARTITION_PORT`, `PARTITION_WEB_PORT` | optional, by default 8443 and 8446 |

The database is one of its own, in the Compose project `partition-dispatcher`, not the one of [step 1](#1-database-on-server), and it publishes no port. Migrate it, make the user and the tokens as in [step 3](#3-the-user-the-repository-and-the-tokens), check the configuration and start:

```sh
compose() { docker compose -f deploy/compose.dispatcher.yaml "$@"; }
compose run --rm dispatcher db migrate
compose run --rm dispatcher user create alice
compose run --rm dispatcher settings repo add acme/shop --base release/next --user alice --by alice
compose run --rm dispatcher user grant alice acme/shop
compose run --rm dispatcher settings repo on acme/shop --by alice
(umask 077; compose run --rm -T dispatcher token create alice server > server.token)
compose run --rm dispatcher config check /etc/partition/partition.yaml
compose up -d
compose logs -f dispatcher
```

The compose file checks the [health](#health) of the dispatcher every 10 s with `partition health` in the container, as the image has no shell; `compose ps` shows the result.

The [workers](#6-start-the-workers) connect to `https://<server name>:8443` as to the binary. To [read the state](#read-the-state) from the container, put a read token into the directory:

```sh
(umask 077; compose run --rm -T dispatcher token create-read alice > "$dir/read.token")
compose exec dispatcher partition status --dispatcher https://dispatcher:8443 \
  --token-file /etc/partition/read.token --fingerprint <fingerprint>
```

For the [web app](web-app.md#web-app), add `-f deploy/compose.dispatcher.web.yaml` after the first file in `compose()` above; `partition.yaml` needs its `web` section. The compose file expects `web.crt` and `web.key` in the directory. Make them for the name of `server` with the [CA for browsers](web-app.md#certificates-for-browsers), whose key stays outside that directory:

```sh
partition cert server --cert "$dir/web.crt" --key "$dir/web.key"    # where ca.crt and ca.key are
```

Without a binary on `server`, the image makes both, with a directory of its own for the CA:

```sh
ca=~/.config/partition/ca
mkdir -p "$ca"
cert() { docker run --rm --user "$(id -u):$(id -g)" --volume "$ca:/ca" --volume "$dir:/etc/partition" "partition:$version" cert "$@"; }
cert ca --host <server name> --ca-cert /ca/ca.crt --ca-key /ca/ca.key
cert server --ca-cert /ca/ca.crt --ca-key /ca/ca.key --cert /etc/partition/web.crt --key /etc/partition/web.key
```

The address of the app is `https://<server name>:8446/`. The default port was 8444 before, which the [log viewer](#logs-seq-on-server) has: to keep it where no log viewer runs, set `PARTITION_WEB_PORT=8444`; else change `PARTITION_WEB_URL` and [the realm](web-app.md#change-the-realm-later) to the new address.

`compose stop` stops both; `docker stop` ends the dispatcher cleanly. There is no restart policy: after a reboot, start it again. `compose down` keeps the database, `down --volumes` deletes it.

### Update the image

Build the image of the new version as above, back up the database, then set `PARTITION_IMAGE` and exchange the container. Update the dispatcher before the workers, as with the binary.

```sh
(umask 077; compose exec -T postgres pg_dump -U partition --format=custom partition > partition.dump)
# set PARTITION_IMAGE=partition:<new version> in deploy/.env
compose stop dispatcher
compose run --rm dispatcher db migrate
compose up -d dispatcher
```

For the way back after a migration see [the way back](#the-way-back).

## Try a candidate

Before you install a new version, [`scripts/try-candidate.sh`](../scripts/try-candidate.sh) runs it in an instance of its own, beside the one in operation, has it deliver three issues of a test repository and says whether that worked. Run it from the source of the candidate:

```sh
go build -o /tmp/candidate/partition ./cmd/partition
export PARTITION_GITHUB_APP_ID=<app id> PARTITION_GITHUB_APP_KEY_FILE=<key file>
scripts/try-candidate.sh /tmp/candidate/partition
```

It needs Docker with Compose, `jq`, `git`, `gh` and `claude` logged in, and the [app](github-app.md#create-your-app) installed on the test repository, whose name is at the top of the script. Its workflow has to run on pull requests into any base. The sessions use your `claude` login and cost what they cost.

**A run costs money and writes to GitHub.** `--minutes` (60) and `--usd` (10) lower when it ends; neither can be raised. Once the known cost reaches the limit, no new session starts and the run ends. Running sessions are then stopped, so the cost can go beyond the limit, and a session without a known cost counts nothing. The script says both figures at the end.

The instance has a throwaway database, a dispatcher on a port of loopback, a certificate, a token, clones and a worker name of its own, all in a temporary directory. It reads no file of the instance in operation and refuses to start while `PARTITION_DATABASE_URL` is set. It also refuses while the test repository has open issues with the label `agent:debug`, as two runs would take each other's work. An instance in operation that reads the test repository must use another accept label and another base.

First it makes a database with the last release, which it downloads, and migrates it with the candidate. `--dump <file>` restores a [dump](#exchange-the-running-dispatcher) instead (custom format or plain SQL). After the migration every row of the restored database is removed, so the candidate acts on no item of operation: a dump tries the migration and the schema, not your data.

The three issues and what is expected of each:

| Issue | Expected |
| :-- | :-- |
| one line to change | merged after one review |
| the same in another file; the review prompt of the run asks for a line that the issue does not name | sent back by the review, then merged |
| the same in a third file; once its pull request is open, the script changes that line on the base | a conflict, solved by a session, then merged |

The script exits with 0 only when all three were merged so. `--local` does what needs neither GitHub nor a session: start, migration of an empty database or of `--dump`, registration of the worker and cleaning up. `--settings <dir>` writes the configuration of a run into a directory and starts nothing.

What it writes to the test repository:

| Who | Writes |
| :-- | :-- |
| the script, with your `gh` login (or `GH_TOKEN`) | the branch `candidate-test/<run>` with three files in `candidate/`, the label `agent:debug` if it is missing, three issues with that label and their [ready marks](#mark-an-issue-as-ready), one commit on that branch for the conflict |
| the sessions, with the `gh` login of this machine | the branches `agent/<n>-delivery`, commits and pull requests |
| the candidate's dispatcher, with the app | the merges, the close of the issues and, when it hands an item over, label and comment |

At the end, also after a failure or Ctrl-C, it stops its processes, removes its database and directory, closes its open issues and pull requests and deletes its branches. Merged pull requests, closed issues and the label stay. What it could not remove it names. A script that is killed (`kill -9`) removes nothing: look for the compose project `partition-candidate-<run>`, the directory `partition-candidate.*` and the processes started from it.

## Mark an issue as ready

The dispatcher takes an issue only with the accept label of its repository and a ready mark for its current text ([why and how](github-app.md#the-ready-mark)). On a machine with your `gh` login, read the issue and accept it:

```sh
partition issue ready <owner/repo#n>
```

With `PARTITION_DATABASE_URL` set the accept label is that of the repository in the store. Without it, name the label: `partition issue ready --label ready <owner/repo#n>`. `--check` instead says whether the issue would be accepted and why not, and names the open blockers with repository and number. Both also [warn](github-app.md#the-ready-mark) of what the text lacks for a session that delivers code, such as acceptance criteria; a warning refuses nothing. Neither needs the dispatcher.

## The old names of the labels

The labels `agent:auto`, `agent:plan` and `agent:proposal` are now `partition:auto`, `partition:plan` and `partition:proposal`. An update changes nothing: in each repository [both names count](configuration.md#the-old-names-of-the-labels) until a person ends its changeover.

Change over one repository after the other, on `server`, with `PARTITION_DATABASE_URL` set and your own `gh` login, which needs write access to the repository:

1. Correct the documents outside partition that name `agent:auto`, such as a decision record or a prompt of another repository, and whatever else reads the old names. A person does this first; the command changes no document.
2. Change the repository over:

   ```sh
   partition labels rename <owner/repo> --by <user>
   ```

   It shows what it will do and does it after a yes, or with `--yes`. A label that has only the old name is renamed on GitHub, so every issue has the new name at once. Where both labels exist, each issue with the old one gets the new one too, also a closed one, and is named. A new label of which neither name exists is created. The accept label and the plan label of the repository are set to the new names when they had an old one, also an accept label that came from the instance, whose own setting stays. No label is deleted, and no issue is withdrawn or accepted again.
3. If the command was interrupted, run it again. It does what is left, and after a finished run it says that there is nothing to change.
4. Where both labels existed, delete the old one on GitHub after step 2: each of its issues has the new one by then.
5. End the changeover, after which only the new names count in the repository:

   ```sh
   partition labels rename --end <owner/repo> --by <user>
   ```

   It names the open issues that still have an old label and stops, also for one that has the new one too; take the old label off them, or run step 2 again for those that lack the new one. With `--force` it ends it anyway, and an issue that has only an old accept label is then withdrawn. It asks like step 2.
6. Once every repository is changed over, set the accept label of the instance with `partition settings labels --accept partition:auto --by <user>` if it had the old name. `partition settings repo set <owner/repo> --inherit accept-label --by <user>` lets a repository take it from the instance again.

The way back, while the changeover of the repository has not ended:

```sh
partition labels rename --back <owner/repo> --by <user>
```

It renames the labels to the old names, or where both exist gives the issues with the new one the old one too, and sets the accept label and the plan label of the repository back. It creates and deletes no label. partition goes on writing the new names, so a new label can appear again; it counts all the same. After the end, `partition settings repo set <owner/repo> --old-labels-ended=false --by <user>` lets the old names count again, and `--back` works then. An issue that was withdrawn at the end is accepted again once one of the names of its accept label counts.

## Name the cause of a bug

In an issue with the label `bug`, write on a line of its own which delivered issue brought the fault in:

```
Caused by: #<n>
```

`<n>` is the number of the issue that was delivered, not of its pull request. The line is not read in a code fence or an HTML comment. The dispatcher reads it with the next interval of its reader, and [the report](report.md#report) counts it. The issue needs no accept label and no ready mark. Remove the line or the label, or close the issue as not planned, and it no longer counts ([what is recorded](github-app.md#bug-issues)).

## Read the state

`partition status` answers on either machine whether the workers live, what runs, what waits and what needs a person. It needs a read token, not the database. Make one on `server`, with `PARTITION_DATABASE_URL` set:

```sh
(umask 077; partition token create-read alice > alice.read-token)
```

The token is shown once; a new one replaces the older one, and `partition token revoke-read alice` stops it. With `--all` after the user it reads what belongs to every user ([read.md](read.md#read-token)). Give the file to `laptop` over a channel you trust and keep it at mode 0600 there; `status` refuses another mode.

```sh
partition status --dispatcher https://<server name>:8443 --token-file alice.read-token --fingerprint sha256:<64 hex>
```

The URL and the fingerprint are those of the workers (step 2). It prints the version of the dispatcher, the [last good backup](#back-up-the-database) and then these sections, in this order:

- **Paused:** the [pauses](#pause), with since when, who asked and the reason. Only while something is paused.
- **Holding up:** only while the instance is [idle](#idle-instance), below a line that says since when: the items that hold up released issues, those that hold up the most first, each with its reason (`handed over`, `not released` or `merged but still open`) and how many issues it holds up.
- **Repositories that cannot be read:** those whose [last read failed](read.md#repositories-that-cannot-be-read), with the code, since when, the reason and, for a missing base, the branch. Only while there is one.
- **Cost:** the known [cost of the day](#daily-cost-limit) against the limit, and the sessions without a known cost. Only with a limit.
- **Releases:** the open [releases](#releases), with their step and what they wait for, marked when that is a person. Only while one is open.
- **Handed over:** the items that need a person, with the reason. One that is released again and waits only for blockers is not among them.
- **Running:** the sessions, with item, role, worker and start.
- **Waiting:** the other open items with their step, since when a session waits for a worker and [why](read.md#why-a-job-waits).
- **Waiting for a blocker:** the [issues that only open blockers hold back](read.md#issues-that-wait-for-a-blocker), with what each waits for (`waits for #796`), the time of the read and the title. Most are no items yet; one can be a handed-over item [released again](handover.md#when-the-item-only-waits-for-a-blocker).
- **Blockers unknown, repository not read yet:** those repositories. Only while there is one.
- **Tasks:** the [tasks](tasks.md#start-a-task) that are not done or dropped, with what they do; the done and dropped ones are only counted. Only when there is a task.
- **Workers:** the [version](read.md#versions), or `version unknown`, marked `DIFFERS` when it is not that of the dispatcher, which the first line names; tags, slots used and free, the maximum, a [limit](#limit-the-slots-of-a-worker) by hand or schedule, until when what holds lasts, and the last heartbeat; when a worker keeps [worktrees of stopped sessions](worker.md#kept-branches), how many and the size of their files (`kept worktrees: 2, 1.4 GB`). A worker not seen for more than two minutes is marked `SILENT`. An account at its limit is named.

Each item is followed by the title of its issue, when it is known. Merged items are only counted, and so are those whose issue was [closed or taken back](read.md#what-an-item-is) and answered [reports](flow.md#the-report-flow). `--repo <owner/repo>` limits the items, sessions, blocked issues and repositories that cannot be read to one repository; workers and their slots are shown whole. `--json` prints the state as the [read side](read.md#exchanges) answers it.

`--kept` prints, instead of those sections, the [kept worktrees](read.md#kept-worktrees) the workers named: of each the worker, its `<job>-<lease>`, its item, the title and, when its item is merged or ended with its issue closed, `safe to remove`. Under them it names how many a worker keeps without naming them, as an older one does. `--repo` limits the list to the items of one repository, and then names no such number; `--kept` does not go with `--json`.

```sh
partition status --dispatcher https://<server name>:8443 --token-file alice.read-token --fingerprint sha256:<64 hex> --kept
```

When the dispatcher cannot be reached, the fingerprint is wrong or the token is refused, the command says which and ends with an exit code other than 0.

## Health

`GET /healthz` of the dispatcher says whether it works, not only whether it runs: [what is checked](read.md#health). It needs no token. `partition health` asks it and ends with 0, or with 1 and the failing parts, for example `partition: failing: reader`; also when nothing answers within `--timeout` (10 s). A person or a monitor asks a dispatcher that [runs as a service](#run-as-services), on `server` or from another machine, with the certificate of [step 2](#2-certificate-on-server) or with its fingerprint:

```sh
partition health --dispatcher https://<server name>:8443 --cert /home/<you>/.config/partition/dispatcher.crt
curl --cacert dispatcher.crt https://<server name>:8443/healthz
```

`/healthz` names no repository. Which one the reader cannot read, and why, is in [`partition status`](#read-the-state), the tool `state` of [`partition mcp`](#ask-from-a-coding-agent) and `unreadable_repos` of the [state](read.md#repositories-that-cannot-be-read), each with a read token. The [web app](web-app.md#repositories-that-cannot-be-read) warns about it on every page.

The unit of the dispatcher does not use the check: a restart brings back neither a database nor GitHub. Only [the compose file](#the-dispatcher-in-a-container) does, so `docker compose ps` shows `healthy` or `unhealthy`; it restarts nothing.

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

A person signs in once in the browser, and `partition mcp --write` then acts with their roles, as the [web app](web-app.md#web-app) does. It needs the web app and [Keycloak](web-app.md#sign-in-keycloak-on-server), an account [linked to a user](configuration.md#web-app), [`web.cli_client_id`](configuration.md#web-app) in `partition.yaml`, and `ca.crt` of [`partition cert ca`](web-app.md#certificates-for-browsers) on your machine:

```sh
partition login --web https://<server name>:8446 --ca-file /home/<you>/.config/partition/ca.crt
```

It prints an address and a code. Open the address on any device with the CA installed, sign in and enter the code. The refresh token is kept in `partition/login.json` of your configuration directory (`~/.config` on Linux, `~/Library/Application Support` on macOS), or where `--login-file` names, with mode 0600; a file with another mode is refused. Access tokens stay in memory. Several servers of yours may use the file at once.

The sign-in asks for the scope `offline_access`, so it does not end with the session of your browser. It lasts as long as the identity provider keeps such a session: in Keycloak 30 days without use. `partition logout` ends it at the provider and removes the file; when the provider cannot be reached, the file is kept, so that you can run it again. When a sign-in has ended, the tools say so: run `partition login` again.

**A realm that exists** is not imported again, so add the client `partition-cli` by hand, once, as an [administrator](web-app.md#first-administrator) with `kc` as there:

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
| `pause`, `unpause` | the pause of a repository (`repo`), or without it of the instance; `pause` takes a `kind`, `all` (the default) or [`new_items`](#pause-new-items-only), and a `reason` | `partition-admin`; a repository of yours also `partition-operator` |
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

It is not idle while dispatch is [paused](#pause) for the instance, while the cost limit of the day is reached, while the slots are at 0 by hand or by schedule, or when nothing is released at all. What only waits in a paused repository does not count. In the minutes after a start, when the workers were not seen and the repositories not read yet, an idle time neither begins nor ends.

The log has `instance.idle_started` and `instance.idle_ended` ([events](events.md)). [`partition status`](#read-the-state), [`GET /v1/state`](read.md#idle-instance) and the [start page](web-app.md) say since when, and name what holds up released issues, those that hold up the most first, over any number of steps of blockers. A blocker that is in work, for example one that waits for checks, is not named. With [`notify`](#notifications) one message goes out per idle time, and the next one only after a session ran. The [report](report.md) shows the idle time of a period.

## Notifications

With [`notify.url_file`](configuration.md#notifications) the dispatcher sends a short message when an item needs a person, a secret scanning alert is new or the [instance is idle](#idle-instance), so nobody has to watch GitHub or `partition status`. It is off by default. On `server`:

```sh
mkdir -p ~/.config/partition
(umask 077; cat > ~/.config/partition/notify.url)   # paste the https address, then Ctrl-D
partition notify test --config partition.yaml
```

The message leaves the machine: it names the repository and the number of the item, release pull request or collecting issue, a reason code, the link to the issue and for `refinement` the number of open questions, for `secret_scanning` only the repository, the code and the link to its alerts, or for `many` only a count. What each code means is in [configuration.md](configuration.md#notifications).

- A [conflicting release pull request](flow.md#a-conflicting-release-pull-request) that no session takes on, or whose solution partition does not merge, is told once each, with the reason `release_conflict`.
- A [collecting issue](github-app.md#the-collecting-issue) of a refine run is told once, when it was first written, with the reason `refinement`: the number and link are those of the collecting issue, and the message names the number of open questions.
- New [secret scanning alerts](github-app.md#secret-scanning-alerts) of a repository are told with the reason `secret_scanning`: one message for those of one read, with the repository and the link to its list of alerts, and nothing of an alert.
- An [idle instance](#idle-instance) is told once per idle time with the reason `idle`, the number and link those of the item that holds up the most (if all blockers are in work, of the first released issue that waits). The next message needs a session in between, also after a pause ended the idle time.
- A handover is told once; a second handover of the same item is a new message. Handovers older than an hour, for example from before the section was added, are not told.
- A worker is silent when it was not seen for 10 minutes while it holds a lease or a job waits for it. It is told once, and once when it is back. A worker you stopped is told too, as soon as a job waits for it. In the first 10 minutes after a start of the dispatcher no worker counts as silent.
- At most 10 messages go out in 10 minutes. What is beyond that becomes one `many` message with the number of cases; further cases then wait until the 10 minutes are over. `partition status` shows them all.
- A message that fails is tried again, after 10 s and then after growing waits of at most 5 minutes. After an hour it is dropped, with a `message dropped after an hour` line in the log of the dispatcher.
- A restart repeats no message. Only a stop between a delivery and its record can send that one twice.

The notifier runs beside the reaction loop: a receiver that is slow or down holds up no item. A delivery is given 10 seconds.

## Web app

This section is on the page [The web app](web-app.md#web-app).

Its page **Dashboard** (`/dashboard`) has, below the figures of the period, two sections with the figures of [`partition report`](report.md#report) for the same period and repository: [the dashboard](web-app.md#the-dashboard).

- **Quality:** reviews passed at the first try, review rounds per item, new findings per merged item by kind, faults after the merge per merged item, reverted merges and the cost per merged item, with the number of sessions it is known for.
- **Disturbances:** the handover rate with its three most frequent reasons, conflicts, repair sessions, stopped sessions, lease losses, the time a base was red and flaky checks.

Each figure says what it counts and whether it is better or worse than in the period of the same length before. A figure without data says `No data`, never 0.

Its page **Intake** (`/intake`) lists, per repository, the open proposals and the issues with the accept label that are not accepted, each with the reason and a link to GitHub, and the other open issues of a chosen repository, filtered by text and label. Where a ready mark is what is missing, it names [`partition issue ready`](#mark-an-issue-as-ready) to copy: [the intake](web-app.md#the-intake).

**Hand over to partition** stands at each of these open issues, and beside the command of an entry. It reads the issue from GitHub and shows title and text, with control and invisible characters written as `\u{…}`, before it asks:

- **Mark as ready** releases the text shown, as [`partition issue ready`](#mark-an-issue-as-ready) does; the dispatcher writes the accept label and the mark with the GitHub App. The page then says whether the mark is written or still to be written, and what holds the issue back: a skip label, an open blocker or a `Requires:` line. When the title or text changed meanwhile, nothing is handed over and the new text is shown.
- **Refine** adds the refine label and releases nothing. It is there only for a repository with the [refinement](flow.md#refine-runs) switched on, and says when the next run may take the issue: by command, at a time of day or 10 minutes after the last label.

The buttons are there for `partition-admin`, and for `partition-operator` in the repositories of their own user ([who may hand an issue over](read.md#hand-an-issue-over)). The demo has such issues, but no GitHub App, so it hands none over.

### Open the logs of an item

With [`web.log_viewer_url`](configuration.md#web-app), the address of the pages of the [log viewer](#logs-seq-on-server) (`https://<server name>:8444`, not that of `--logs-url`), the page of an item has **Open logs** for the item and for each session in its timeline. Each opens the viewer in a new tab with the [search for that item or session](#search-for-one-item): `item = 'acme/shop#147'` or `job = 'job-17'`. The viewer asks for its own login: the sign-in of the web app does not reach it. Without the key there is no link. A search finds what the viewer holds, which needs the [log lines sent to it](#send-the-log-lines).

### Help in the web app

- **Your name in the top bar** is a button. It opens a panel with your name, the user of partition your account is linked to, each of your roles with a line on what it may do, the [**Regional format**](web-app.md#web-app) of dates, times, numbers and amounts, and **Sign out**. Without a role it says that you only see what is yours. Until the dispatcher has answered who you are, the panel has the name, the regional format and **Sign out**. Enter and Space open it with the focus on your name, and Escape closes it and gives the focus back to the button.
- **A document the app names** is a link to its page of the documentation, which opens in a new tab.
- **What can I do?** of a handover, under **Needs you** and on the page of the item, opens the section of [the guide](handover.md#reasons-by-code) for its code. A handover without a code, such as one recorded before there were codes, leads to the top of the guide.
- **Help** in the navigation has two entries: **Documentation** opens the documentation in a new tab, and **First steps** opens the [checklist](#first-steps).

The documentation is the public site. [`web.docs_url`](configuration.md#web-app) points the links elsewhere, such as for an instance without internet access, and an empty value switches them off: then the names stay as text, and **What can I do?** and **Documentation** are not there.

### First steps

While the instance shows you no item, the control room is a checklist of the steps to the first delivery; [what needs you](web-app.md#what-needs-you) stands above it when there is a row. It goes with the first item, without a reload, and **First steps** under **Help** in the navigation (`/first-steps`) opens it again. Each step is **Done**, **Not done** or **The app cannot see this**, each with an icon, and the first one that is not done is highlighted; a step the app cannot see is never done and does not hold the highlight. Each links to the page of the settings or the section of this guide that completes it, and says who can do it when your role does not.

| Step | Done when |
| :-- | :-- |
| A worker was seen | the state has a time at which one of your workers was seen |
| A repository is added and switched on | one of the repositories you are shown is on |
| Its user may work on it | never: the app cannot see the grant; the step names [the command](#take-a-right-away) |
| The GitHub App reaches it | the app lists a repository that is on, or, while none is, one that is added; only an admin is shown this, and an instance without a GitHub App says so |
| The accept label exists | never: the app has the name of the label, not whether GitHub has it |
| An issue is ready | there is an item, or an issue that waits for a blocker |

The list of the GitHub App is asked for once, when the checklist opens.

## Certificates for browsers

This section is on the page [The web app](web-app.md#certificates-for-browsers).

## Sign-in: Keycloak on server

This section is on the page [The web app](web-app.md#sign-in-keycloak-on-server).

## See the findings of an item

`partition item show <owner/repo#n>` prints the step of an item and the findings of its reviews, the oldest first. Each finding has its [kind](protocol.md#kind-of-a-finding) in brackets, when the review named one, and its place. Set `PARTITION_DATABASE_URL` as for the other `item` commands.

```text
acme/shop#42 of kind default: fix

Review job-16 of commit 0123456789abcdef0123456789abcdef01234567: changes
- [wrong-behavior] basket.go:27: The total ignores the discount.
```

## Take an item over

To [take over](../GLOSSARY.md#take-over) an [item](../GLOSSARY.md#item), that is to go on with it yourself while partition works on it, on `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition item take <user> <owner/repo#n>
```

It ends the lease of the item, cancels its job, waiting or running, and the item is handed over with the reason `taken over by <user>`: it gets the label `agent:handover` and the comment as every handover does. From the command on partition starts no session of the item and merges nothing of it. A session that runs may go on for up to 30 s, until its worker's next heartbeat, and then stops: **changes it had not committed are lost**, and its result is refused. What it pushed stays, with the branch and the pull request.

The command is refused, with the reason, when a merge of the item was asked for, also one a pause holds back, since a merge is not stopped; for a user who is [switched off](#take-a-right-away) or has no grant for the repository, for an item of another user, one that is handed over, merged or closed, a task or a release, and an item that started before `default` v7 or is on the flow `draft`. A second call says that the item is taken over already. An item that was given back, or whose issue was accepted again, while the dispatcher has not taken that yet, is refused too: ask again once it is in work. To give it back, [`partition item resume`](#give-a-handed-over-item-back).

A signed-in person can do the same through the web listener, with the role `partition-operator` ([the call and the roles](read.md#take-an-item-over)); the event then says `"via":"web"`.

## Give a handed-over item back

An item with the label `agent:handover` waits for a person ([handover](../GLOSSARY.md#handover); the web app says **Needs you**). One that only [waits for a blocker](handover.md#when-the-item-only-waits-for-a-blocker) has no label and waits for nobody. [When an item is handed to you](handover.md) says how to read why, what to do for each reason and the other ways out. The web app shows a handover as one short sentence, with the recorded reason behind **more** ([a handover in the web app](web-app.md#a-handover-in-the-web-app)); `partition status` and the comment on the issue show the recorded reason.

To [give it back](../GLOSSARY.md#give-back) to partition, on `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition item resume <user> <owner/repo#n>
```

The running dispatcher goes on with a review of the current head and merges it when the review approves, with a new budget. Without an open pull request it starts again with an implement session. Items that started before `default` v3 cannot be given back, nor can items of the flow `draft`, whose handover is final. An item whose issue was taken back is not given back but accepted again: with `default` v4 it then starts anew by itself. The command is also refused for an item that is not handed over, is merged, still has a session running, whose repository the user has no grant for, or whose user is [switched off](#take-a-right-away).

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
- the pull request was merged before partition deleted branches, or the item did not end as `merged`, as one handed over on `default` v1 or v2.

The report counts such an item as taken back, not as merged.

## Take the settings over into the store

A release that moves a setting from `partition.yaml` into the [store](configuration.md#settings-in-the-store) needs this once, on `server`, with `PARTITION_DATABASE_URL` set. The settings moved so far are `repos`, `github.accept_label`, `github.skip_labels`, `daily_cost_limit` and `workers`; a file without these keys needs only step 1. A key imported by an earlier release is deleted from the file already. The user of `--by` must exist, and each user of a repository needs its grant (`partition user grant`), since an imported repository is switched on.

1. Keep a copy of `partition.yaml`, back up the database, install the new version and run `partition db migrate`. The running dispatcher goes on with what it read at start.
2. Run `partition config import partition.yaml --by <user>`. It writes the settings that moved, as events of that user, all of them or none, and names the keys to delete. It does not change the file. It is refused for a setting the store holds already: then the store's value holds; compare it with `partition settings show`.
3. Check with `partition settings show`, delete the named keys and run `partition restart --pid-file <file>`. The dispatcher prints the limit when it serves again; `partition status` shows what holds for each worker.

Do not delete a key before its import: the file would be accepted and the dispatcher would run without the setting. An exchange with a file that still has the key is refused and changes nothing.

The way back to the version before needs the kept copy of the file: put it back, then install the version before (`partition update --back`, then `partition restart --pid-file <file>`). The changes of these settings made in the store since the import are lost to that version; add them to the file by hand.

## Run as services

On `server` (Linux), database, sign-in, dispatcher and workers can run as services of your account: they come back after a crash and after a restart of the machine ([ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). partition installs nothing: you copy the example files of `deploy/` and switch them on. Never make them system units and never run them as root. macOS has no guide for this.

**Work then goes on, and costs money, when nobody watches.** A closed terminal no longer stops it. To stop new sessions, [pause](#pause), and set a [daily cost limit](#daily-cost-limit) before you switch on; both hold over a restart.

Do a first run [by hand](#1-database-on-server) before: the files, tokens and logins have to work.

### The files

The units expect:

| Path | What |
| :-- | :-- |
| `~/.local/bin/partition` | the binary ([install](#by-hand)) |
| `~/partition/` | the directory of this guide: `partition.yaml`, certificate, keys, `deploy/`, and per worker `<name>.yaml` and `<name>.token` |
| `~/.config/partition/service.env` | **the one place of the `PATH`** of the services, with `gh` and the harness; the addresses of dispatcher and workers and their further flags |
| `~/.config/partition/database.env` | `PARTITION_DATABASE_URL`, mode 0600 |

Another place for one of them means editing the units. With the files of [a release](#the-files-of-deploy), in `~/partition`:

```sh
mkdir -p ~/.config/partition ~/.config/systemd/user
cp deploy/service.env.example ~/.config/partition/service.env     # then fill in, with full paths
(umask 077 && cp deploy/database.env.example ~/.config/partition/database.env)
chmod 600 ~/.config/partition/database.env                        # then set the password of deploy/.env
cp deploy/partition-dispatcher.service deploy/partition-worker@.service ~/.config/systemd/user/
```

`command -v gh claude git` in your terminal shows which directories the `PATH` needs. No unit holds a secret. The services use your logins of `gh` and the harness; a login that only a desktop session can unlock does not work after a restart without one. Web app and log viewer are further flags of the dispatcher, in `PARTITION_DISPATCH_FLAGS`, such as `--web-listen 192.168.1.10:8446 --web-cert web.crt --web-key web.key`.

`service.env` has these variables; [the example](../deploy/service.env.example) says more about each:

| Variable | Value |
| :-- | :-- |
| `PATH` | where the services find `git`, `gh`, the harness and what the sessions build with |
| `PARTITION_LISTEN` | the LAN address of `server` with a port, for `--listen` of the dispatcher |
| `PARTITION_DISPATCH_FLAGS` | further flags of the dispatcher; may be empty |
| `PARTITION_DISPATCHER_URL` | the URL of the dispatcher, for the workers |
| `PARTITION_WORKER_FLAGS` | further flags of the workers; may be empty |

The name behind the `@` of a worker unit is the name of its files: `partition-worker@server` reads `server.yaml` and `server.token`. For a second worker on the machine, make a token and a configuration of its own, with its own `repositories` folder, and enable it under its name.

### Switch on

Stop the processes you started by hand first (Ctrl-C). Then the database and, if you use it, Keycloak, each with its file of restart policies:

```sh
docker compose -f deploy/compose.yaml -f deploy/compose.restart.yaml up -d
docker compose -f deploy/compose.keycloak.yaml -f deploy/compose.keycloak.restart.yaml up -d
```

Name both files in every later `up` too: one without the second file takes the policy away. `stop` stays a stop. Docker itself has to start with the machine (`systemctl is-enabled docker`). Then the units, and lingering, so that they start without a login:

```sh
systemctl --user daemon-reload
systemctl --user enable --now partition-dispatcher.service partition-worker@server.service
loginctl enable-linger
partition status --dispatcher https://<server name>:8443 …
```

`loginctl enable-linger` may ask for the password of an administrator.

### How they behave

- **A failure restarts**, 10 seconds later. The dispatcher does not wait for the database: it fails and is started again until the database is there, for at least 5 minutes. After 35 starts within 15 minutes a unit stays down. `systemctl --user status` shows the reason in its `Status:` line, such as a database that refuses the connection or `the dispatcher refused the worker: revoked_token`: after each failed run the unit puts the last line partition wrote there. The journal has the lines before it; if your account cannot read the journal, the line stays empty. Once the reason is gone, start the unit again:

  ```sh
  journalctl --user -u partition-dispatcher.service -n 30    # what led to it
  systemctl --user reset-failed partition-dispatcher.service
  systemctl --user start partition-dispatcher.service
  ```

  A worker whose token was revoked ends and is tried again up to that limit; it does not recover.
- **A stop by you stays a stop** until you start the unit, or, when it is enabled, until the next restart of the machine.
- **A stop waits for sessions.** `systemctl --user stop 'partition-worker@*'` sends SIGTERM to the worker alone, which lets its sessions end within `grace` (10 minutes), and the command waits as long. systemd kills after 12 minutes (`TimeoutStopSec`): when you raise `grace`, in the file or in the [settings of the store](worker.md#settings-of-the-dispatcher), raise it too.
- **A restart of the machine** does not wait that long for your user manager: systemd limits the stop of the whole user. Stop the workers yourself before you restart.
- **Updates stay with you.** [`partition update --restart`](#update-with-one-command) takes the pid files of the units, `$XDG_RUNTIME_DIR/partition-dispatcher/dispatcher.pid` and `$XDG_RUNTIME_DIR/partition-worker-server/worker.pid`, and leaves the start of a process to systemd. When a release changes the units, copy them again and run `systemctl --user daemon-reload`.

### Read the log

```sh
systemctl --user status partition-dispatcher.service 'partition-worker@*'
journalctl --user -u partition-dispatcher.service -u 'partition-worker@*' --since today -f
```

If `journalctl --user` shows nothing, your account may need to be in the group `systemd-journal`.

### Back to a terminal

```sh
systemctl --user disable --now partition-dispatcher.service partition-worker@server.service
docker compose -f deploy/compose.yaml up -d                    # without the file of restart policies
docker compose -f deploy/compose.keycloak.yaml up -d
loginctl disable-linger                                        # only if nothing else of yours needs it
rm ~/.config/systemd/user/partition-dispatcher.service ~/.config/systemd/user/partition-worker@.service
systemctl --user daemon-reload
```

Then [start by hand](#5-start-the-dispatcher-on-server) as before. `up -d` without the file takes the restart policy away again.

## Daily cost limit

The [daily cost limit](configuration.md#daily-cost-limit), a setting of the store, stops new sessions once the known cost of the day has reached it. It stops them as a [pause](#pause) does, with another reason, and nothing else: running sessions end, so the cost of a day can go beyond the limit, approved items are still merged and timers of flows go on. No job is given out, of issues and tasks, of any repository. The next day goes on by itself, and so does a higher limit or none, set with `partition settings cost-limit`, without a restart.

The dispatcher logs one line at 80 % of the limit and one at the limit, per day, again after a change of the limit and after a restart. At its start it also prints the limit, or that none is set. [`partition status`](#read-the-state) shows the day, the known cost and the limit, and a waiting job names `daily_cost_limit` as its reason. A session that ended without a known cost counts nothing; the lines and `status` give their number and name their items.

With a subscription the cost is what the harness names, a figure and not a bill.

## Pause

Before an update, or while something is wrong, stop new work without ending what runs. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition pause --reason "update of the machines"
partition unpause
```

Both take `--repo <owner/repo>` for one repository. A pause of a repository that is granted to no user is refused, so a mistyped name does not look like a pause.

While everything is paused (for new items only, [see below](#pause-new-items-only)):

- no job is given out, and no merge is asked for or done: an approved item waits;
- running sessions end as usual, with their heartbeats and results;
- events and new issues come in, and their sessions wait in the queue;
- [the conflicts of release pull requests](github-app.md#conflicts-of-release-pull-requests) are not read; they are recorded after the pause, and no [session that resolves one](flow.md#a-conflicting-release-pull-request) is started;
- no task starts on a rhythm ([reviews](flow.md#reviews-on-a-rhythm), [observations and learn tasks](flow.md#observe-and-learn-on-a-rhythm)); it stays due;
- no timer of a flow fires. A timer that was due fires after the pause;
- the paused time does not count against a wait of a flow, for checks or for a red base: its end moves by the length of the pause, so no wait ends in a handover because of it.

A merge call that was already on its way to GitHub when the pause began still ends.

A pause lasts until its `unpause`, also over a restart of the dispatcher. [`partition status`](#read-the-state) shows it with its kind, its reason, since when and who asked, and a waiting job names `paused` as its reason. The web app [shows it on every page, and sets and lifts it](web-app.md#pause-and-unpause-in-the-web-app). A second `pause` or `unpause` changes nothing, except that a pause of everything replaces one of [new items](#pause-new-items-only); a new reason needs `unpause` first. The instance and each repository have their own pause: `partition unpause` without `--repo` ends the one of the instance only, and names the repositories that stay paused.

### Pause new items only

To let the work in hand be finished without starting more, pause the new items:

```sh
partition pause --new-items --reason "too many open pull requests"
partition pause --new-items --repo acme/website
```

No issue gets its first session; a waiting one names `paused` as its reason. What was started goes on until it is merged: reviews, fixes, conflicts, merges and timers, also an item a person gives back. Tasks, rhythms and releases go on too. The [limit of the items in work](#limit-the-items-in-work) of a repository stays as it is and holds again after the pause.

`partition unpause` ends this pause as every other. To go from a pause of everything to one of new items, end it first.

## Priority of an issue

An issue that cannot wait is given the priority high, one that can is given low, while partition runs. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition priority owner/repo#12 high
partition priority owner/repo#12 normal
partition priority
```

The [web app](web-app.md#priority-in-the-web-app) sets it too. It counts from the next claim on, without a restart, for an item, for an issue that waits for a blocker and for one that is not accepted yet; the command says which of the last two it is. It changes the order only: no running session is stopped, and tags, slots, limits, pauses and the cost limit hold as before.

A worker takes waiting jobs in this order:

1. fixes, repairs and reviews, whatever the priority of their issue: what has begun is finished first;
2. implement sessions of high issues, also before those that wait for more than an hour;
3. implement sessions of normal issues, and tasks, in [the order without priorities](flow.md);
4. implement sessions of low issues, after tasks, however long they wait.

Within one priority that order holds too.

**Blockers.** The open blockers of a high issue count as high, over any number of steps and also in another repository of the same user, for as long as the issue is open and high. A blocker set to low by hand counts as high too, and the list names the issue that raises it. A blocker that nobody marked as ready (no accept label, ready mark or met `Requires:` line) is not worked on, whatever its priority; the command and the list name it. The dispatcher knows the blockers from its reads of GitHub: those of an issue that waits for a blocker at once, those behind an issue that is not accepted or not marked as ready from its next read on, at most 100 issues per read.

A priority ends when the item is merged or the issue is closed; an issue opened again starts as normal. The dispatcher sees the close of an issue that is no item at its next read or webhook. Each change, also such an end, is the event `priority.changed`. The priority of an issue in a repository that is granted to no user is refused. Tasks and releases have none.

## Limit the slots of a worker

To have a running worker do less, for example while someone works on its machine, lower how many of its slots it uses. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition slots alice laptop 1
partition slots alice laptop 0 --until 2026-12-23T18:00:00+01:00
partition slots alice laptop             # maximum, limit and use
partition slots alice laptop --clear
```

The number goes from 0 to the maximum, which is the `slots` the worker registered: those of [`worker.yaml`](worker.md#configuration) or of the [settings in the store](worker.md#settings-of-the-dispatcher), never above `max_slots` of the file, so whoever owns the machine says what it can bear. More than the maximum and a worker that is unknown or revoked are refused.

- It holds from the next pull of the worker, without a restart of worker or dispatcher, and also after a restart of both.
- Running sessions go on. No new job is given out until fewer run than allowed.
- With 0 the worker gets none. It stays registered and goes on pulling, so it is not silent.
- `--until <time>`, a later time in the forms [`report`](report.md#report) takes, ends the limit by itself. A new number replaces the limit, with its end or without one.
- A limit stays with the worker. When it registers with fewer slots than the limit, its slots count.

For times that repeat, give the worker a [schedule](configuration.md#schedule-of-the-slots) on `server`, for example one slot by day and all at night:

```sh
partition settings schedule alice laptop laptop.yaml --by alice
```

```yaml
# laptop.yaml
time_zone: Europe/Berlin
schedule:
  # One slot by day, all at night and on the weekend.
  - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
```

A number set by hand comes before the schedule until it ends or is cleared; then the schedule counts again. `partition slots` knows only the number set by hand.

[`partition status`](#read-the-state) and the [read side](read.md#slot-limits) show use, what holds now, why (maximum, schedule or by hand), until when, and the maximum. A job that waits only because of a limit names [`slot_limit`](read.md#why-a-job-waits) as its reason.

## Limit the items in work

To let the work on a repository drain for a while, [pause its new items](#pause-new-items-only). To keep the number of its open items small all the time, give it a limit:

```sh
partition settings repo set acme/website --open-items-limit 5 --by alice
partition settings repo set acme/website --open-items-limit 0 --by alice         # start nothing new
partition settings repo set acme/website --inherit open-items-limit --by alice   # no limit again
```

The web app has it on the page of the repository, under Labels, as "Items in work".

- With as many items in work as the limit, no new issue is started. Reviews, fixes, conflicts, merges and tasks go on.
- An item is in work from its first session until it is merged, handed over or taken back. One that was started goes on, also above a limit that was lowered, and one a person gives back.
- It holds from the next pull of a worker, without a restart.
- A job that waits for it names [`open_items_limit`](read.md#why-a-job-waits) as its reason.

Many open pull requests change the same files, and each merge can bring the others into conflict; fewer at a time mean fewer sessions that only solve conflicts.

## Start a task

This section is on the page [Tasks](tasks.md#start-a-task). The guide [Refinement and project reviews](refinement.md) explains how to have issues refined and a project reviewed.

The dispatcher also starts three kinds by itself, on a rhythm a person set per repository with `partition settings repo set`, within the limits of the kind and of the [day](#daily-cost-limit) and not while [paused](#pause): a [project review](configuration.md#rhythm-of-project-reviews) every few weeks, and an [observation and a `learn` task](configuration.md#rhythms-of-observe-and-learn) every few days or weeks. `partition settings repo show` says when each is due and why none starts.

## The gate

The checks of this repository are one script, for a person, a session and CI:

```sh
scripts/verify.sh --changed --local   # the gate of a session: what your change touches
scripts/verify.sh --changed           # everything your change reaches, as CI runs it
scripts/verify.sh                     # everything, with PARTITION_TEST_FULL=1
```

All of them run the Go tests with the race detector (`go test -race`), which needs cgo (`CGO_ENABLED=1`) and a C compiler on every machine that runs the gate, also one whose worker runs sessions of this repository. With the race detector the gate takes much longer: a package may take 30 minutes, `deploy`, which waits for [its turn](#heavy-tests-take-turns), 60, and the job `verify` of CI 45.

### Heavy tests take turns

The heavy tests of `deploy` start containers and a browser and load a machine for minutes, so on one machine only one of them runs at a time, whatever session or clone started it:

- the demo test, `TestDemoStartsAndSignsIn`, with the pictures it has `screenshots.sh` take,
- the image test, `TestTheImageRunsTheDispatcherWithCompose`,
- [`scripts/screenshots.sh`](#pictures-of-the-web-app), also when a person runs it.

The others wait and say for whom: the test or script, its process and its directory. A test gives up with that name before the time limit of `go test` would end it (15 minutes before for the demo test, 5 for the image test, at most half of what is left); the script waits until it is its turn. All other tests run beside them. The turn is a lock of the kernel on `/tmp/partition-deploy.lock`, so it is free again when its holder ends or dies; the file stays and need not be removed.

`--changed` takes the difference to the merge base with `origin/release/next`, or to a commit you name after it, uncommitted files included, and prints what it runs, what it leaves out and why. `go vet` and `gofmt` always cover the whole repository. A changed Go package is tested with every package that depends on it; [`scripts/changed-paths.json`](../scripts/changed-paths.json) holds the rules for what Go does not see, such as `web/`, `deploy/` and documents, each with its reason. In doubt everything runs.

A session runs `--changed --local`, the gate [`.agents/config.json`](../.agents/config.json) names. It takes the same difference and leaves what a change only reaches indirectly to the checks of the pull request:

| A package or test that | With `--local` |
| :--- | :--- |
| is reached only through the web app embedded in `internal/web` | runs only its tests that use the app or a browser, listed under `apps` in `changed-paths.json`; a package without such a test does not run |
| is `deploy` or `scripts`, reached only because its tests start the binary | does not run; it runs when a file of its own, one a rule names for it, or a package it imports changed |
| is reached only by `*.spec.ts` files or `web/src/testing/` | does not run; lint and tests of `web/` run, and the Go tests a rule names for these files |

A changed Go file still tests its package and every package that depends on it, and in doubt everything runs. The output names what is left to the checks and why. A test of `scripts/select` fails when a test uses the app or a browser and `apps` does not name it. CI does not use `--local`, so nothing is merged without the full selection; what only it finds shows as a red check on the pull request. To go back, name `scripts/verify.sh --changed` as the gate.

In CI a pull request into `release/next` and a push to it run what they reach, with the selection and its rules taken from the base commit. Everything runs for a pull request into `main`, for a [release](#releases) and for a [candidate](#a-release-candidate). The check is named `verify` in every case.

### What stopped test runs left behind

A test run that is killed, or that `go test` stops for its time limit, does not run its cleanup, and the containers of its Compose projects stay running. Before a test of `deploy` starts its stack, and before `scripts/verify.sh` starts its database, the containers, volumes and networks of those projects are removed:

- only Compose projects named `partition-*test-<pid>`, also with more after the process id, such as `partition-test-4711` of the gate or `partition-demo-test-4711-<number>` of the demo test,
- and only when no process with that id runs.

Every other project stays, `partition-demo`, `partition-keycloak` and the projects of `screenshots.sh`, `try-candidate.sh` and `check-previous.sh` among them. The process is looked for where the cleanup runs: do not let test runs of several machines, or of containers with process ids of their own, share one Docker daemon, or one removes what another is using. Each project that is removed is named on standard error, and so is a removal that fails; neither fails the tests.

## Releases

A [release](flow.md#releases) takes one commit of the base of a repository with a [`release` section](configuration.md#releases). Built so far: it takes the commit, names its items, has the [candidate workflow](configuration.md#the-candidate-workflow) build it, has a session [try it](flow.md#the-test-of-a-candidate), writes its faults as [issues](flow.md#faults-and-the-loop), opens the [release pull request](flow.md#the-release-pull-request-and-the-approval) and, once you approved it, merges it into the default branch and [follows the release run](flow.md#the-release-run).

On `server`, with `PARTITION_DATABASE_URL` set and the dispatcher running:

```sh
partition release start acme/website
partition release status acme/website
partition release approve <user> acme/website 1.4.0
partition release continue acme/website
partition release stop acme/website
```

- **`start`** starts a release, or names the one that runs: one per repository at a time. It is refused for a repository without a [`release` section](configuration.md#releases) in the store. A running dispatcher takes a new one within seconds; no restart is needed.
- **A done milestone** starts a release in a repository set with `partition settings repo set <owner/repo> --release-start milestone --by <user>`; `--release-start person`, the default, switches that off. The rule is in [flow.md](flow.md#the-start-by-a-done-milestone). It needs your approval like every other.
- **`status`** also names, with or without that setting, each open milestone that holds a Feature and the issues that hold it (open, handed over, with an open pull request, or with one merged into another branch than the base), and one that could not be read. It shows what the dispatcher read last; it reads every 5 minutes. A release a milestone started shows it as `cause`, and before the approval the issues of it that are not in the candidate.
- **`status`** shows the step, the commit, the items, the candidate (its version, or the commit without `--candidate-workflow`), the link (the run while it builds, then the pre-release or the run that holds the artifact) and what the release waits for, or why the last one ended. A release in `building` that waits for a start names what failed, such as the missing right Actions: write. A run that fails, takes longer than 60 minutes or succeeds without a candidate ends the release as `failed`, with the link. A release in `testing` names the task that tries the candidate; the summary then says what was tried. A release in `asking` says why it asks. A release in `fixing` waits for the fault issues it names: read each, then mark it as ready (`partition issue ready`), merge a fix yourself, or close it without a merge to set the fault aside for this release; a handed-over one is marked. When all are merged or closed the next candidate is built by itself. A release in `preparing` makes the branch and the pull request into the default branch and waits for its checks; `status` shows the link. One in `approval` waits for you, with the items, what was tried, what could not be and the faults set aside. One in `merging` has asked for the merge. One in `releasing` is merged and follows the run of the workflow of `--release-workflow`; `status` shows that run, and after a success the version and link. When the run fails, does not appear within 10 minutes or does not finish within 60, the release asks you, with the failed job and its link: run it again on GitHub (partition follows by itself), or end the release with `stop`. partition starts and cancels no run.
- **After a release**, with [`--release-check`](configuration.md#releases) set, one task of the kind `release-check` [checks what was published](flow.md#the-check-after-a-release). The release is over and does not wait for it; read what holds with `partition task show`. Each point that does not hold is also [proposed as an issue](flow.md#faults-of-the-check-after-a-release), which a person marks as ready or closes.
- **`approve <user> <owner/repo> <candidate>`** is the one step that lets a release reach the default branch. `<user>` is the user of the repository, `<candidate>` the version `status` shows, or the commit without `--candidate-workflow`. It is refused for any other user or candidate and while no candidate waits. partition then merges with a merge commit, only when the pull request still has the commit of the candidate and the default branch holds nothing the candidate has not; else the approval lapses and the release asks you. Merging the pull request on GitHub approves too; closing it stops the release.
- **`continue`** lets a release in `asking` go on: after a failed test it tests the candidate again; after the 3rd candidate with faults it allows 3 more and waits for their issues (or `approve` it with its faults); after changes of the default branch, once you brought them into the base, it closes the old pull request and takes a newer commit; after a refused merge it checks again and merges with the approval you gave; after red checks or a refused branch it reads again. It is refused in every other step.
- **`stop`** ends the running release as `stopped`, closes its pull request and deletes its branch. It is refused while partition merges; one that was accepted just before wins over the approval, and nothing is merged. After the merge it works only while a failed release run waits for you, and ends the release as `failed`, for good. Until then no other release of the repository starts. The commit of a stopped release can be taken again by the next one. A run that was started goes on; cancel it on GitHub if it should not.

### Withdraw a release

A published release cannot be taken back: who has it keeps it, and a merge is not taken back either, the correction comes with the next release. Withdraw a release when nobody should install it any more: it loses or damages data, does not start, opens a security hole or breaks something its users need. A small fault that can wait for the next release is an ordinary `bug` issue.

With your `gh` login, on any machine; no database is needed, and the release may be one made by hand:

```sh
partition release withdraw --reason "<what is wrong>" acme/website 1.4.0
```

It shows the release, the version that becomes the latest and what it will write, then asks; `--yes` skips the question. On a yes it

1. makes the version before the latest release again: the highest one below that is no draft, pre-release or withdrawn. A withdrawn version that was not the latest leaves the latest as it is. When there is none before, the withdrawn release becomes a pre-release, so that it is not the latest;
2. opens an issue with the label `bug` that names the version, the link and the reason, or comments on the open issue that `--issue <n>` names. It sets no ready mark and no accept label: you mark it as ready;
3. puts the mark `<!-- partition: withdrawn -->` at the start of the text of the release, with a note below it: reason, advice and link to the issue.

It writes with `GH_TOKEN` or else `gh auth token`, never with the GitHub App, and writes nothing without write access or for a draft, a pre-release or a version that does not exist. A second call after one that stopped half way does what is missing and nothing twice; when it names an issue to pass with `--issue`, do that.

It does not remove the release, its files or its tag, does not change installed copies and does not withdraw what the release workflow published elsewhere, such as packages, images and a site: take these back where they are. The event log and the report know nothing of it.

**On a machine that has the version** (partition itself): `partition update --check` says that it is withdrawn and why. Take the release with the correction with `partition update` once there is one. Until then go back with `partition update --back`, or install the version before with `partition update --version <version>`; add `--restart <pid file>...` to the latter to [exchange the running processes](#update-with-one-command). `partition update` alone changes nothing then, as the latest release is older than the installed one. Where the withdrawn version has migrated the database, read [the way back](#the-way-back) first. A version of partition from before this command does not read the mark: it installs what it is asked for.

**To take a withdrawal back**, by hand on GitHub:

1. edit the release and delete everything from `<!-- partition: withdrawn -->` to `<!-- partition: end of the withdrawal -->`, both lines included;
2. if it was made a pre-release, clear "Set as a pre-release"; if it is to be the latest again, select "Set as the latest release";
3. close the issue.

## Report

This section is on the page [The report](report.md#report).

## Stop

What [runs as services](#run-as-services) is stopped as described there. What you started by hand:

1. Ctrl-C in each worker terminal. Running sessions get their `grace` time (10 minutes by default), then they are stopped and reported.
2. Ctrl-C in the dispatcher terminal.
3. Keycloak, if it runs: `docker compose -f deploy/compose.keycloak.yaml stop`.
4. The database: `docker compose -f deploy/compose.yaml stop`. The data stays.
5. The log viewer, if it runs: `docker compose -f deploy/compose.logs.yaml stop`.

No ingress runs, so there is nothing else to stop. Once an ingress is opened by hand, its stop is part of this list.

## Remove

Only when you no longer need the running setup. Remove the [log viewer](#stop-and-removal) and [Keycloak](web-app.md#stop-and-removal-of-keycloak) first, while `deploy/.env` still exists.

```sh
partition token revoke alice server
partition token revoke alice laptop
partition token revoke-read alice
docker compose -f deploy/compose.yaml down              # containers only, the data stays
docker compose -f deploy/compose.yaml down --volumes    # also the database volume: all events are lost
```

Then, on each machine:

- remove the worktrees the workers made, `partition-<job>-<lease>` under `worktree_dir` of each clone (`git worktree list` in the clone shows them). A worktree that holds commits no remote has is kept by the worker; `partition worker kept list --config worker.yaml` shows these with their [kept branches](worker.md#kept-branches), and `partition worker kept remove` removes them once you have decided about each one;
- remove the [CA of the browsers](web-app.md#remove-the-ca) from each device that installed it, and delete `ca.key` and the server keys;
- delete the token files, `dispatcher.key`, `deploy/.env`, `partition.yaml` and `worker.yaml` once they hold nothing you need.

Revoking a token stops it at once; the worker holding it cannot pull jobs again.
