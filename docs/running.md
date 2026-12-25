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

The demo shows one moment: items that run, wait, are handed over, blocked or merged, two workers, a release that waits for approval, ended releases and the figures of the day, with times relative to its first start. No name in it is real. Nothing in it moves by itself: no session starts or ends, and nothing is read from or written to GitHub.

**The demo is not for operation.** Do not put real data into it and do not use it as an instance: its certificate is self-signed, its passwords are printed, and its workers and sessions are invented.

It is the Compose project `partition-demo` with its own database and Keycloak, so it does not touch an instance on the same machine. Only the proxy publishes a port, on loopback, and the other services are on a network without a way out. `PARTITION_DEMO_PORT` sets another port; set it at every start.

```sh
scripts/demo.sh stop             # keeps the data; scripts/demo.sh starts it again
scripts/demo.sh down --volumes   # removes containers, networks and volumes
```

A port can be changed only for a new demo: the address of the first start is in its configuration and in Keycloak.

### Pictures of the web app

The pictures in `docs/images/` are taken from the demo, so they show invented names only. The site shows the control room on its start page and two items in [the guide for a handover](handover.md):

```sh
scripts/screenshots.sh
```

It needs what the demo needs and Go and Chrome (`PARTITION_CHROME` names another one). It starts a demo in a project of its own on a free port, signs in, takes the control room, the board, the list of items, the releases, a flow, the workers, the settings, a handed-over item and one a person merged, each light and dark at 1280 pixels and twice the density, the control room, the board, the list of items, the releases, the flow and the workers also at 400, and removes that project again. A demo that already runs is not touched. A page that shows an error fails the run, and `docs/images/` then stays as it was.

Take the pictures again, and commit them, after every change of the web app (`web/`) or of the data of the demo (`internal/demo/`). CI does not compare them.

## Not built yet

This is the one place that names what partition does not do yet, with the issue where there is one.

| What | Today | Issue |
| :-- | :-- | :-- |
| A webhook ingress | the dispatcher takes webhooks, but nothing makes it reachable for GitHub; the guide uses the reader | [#470](https://github.com/GravionLabs/partition/issues/470), [#547](https://github.com/GravionLabs/partition/issues/547) |
| Flows as a subprocess, gates that are scripts | flows and gates are Go in the binary | none |
| Work on found faults, and later improvements, without a ready mark by a person, within limits | a person marks every issue as ready, also [proposals](flow.md#proposals-from-a-report) and the [faults of a candidate](flow.md#faults-and-the-loop) | [#226](https://github.com/GravionLabs/partition/issues/226), [#297](https://github.com/GravionLabs/partition/issues/297) |
| Accepted lessons reach later sessions | a [`learn` task](#learn-from-findings) that a person starts proposes rules for findings that come back; an accepted one takes effect as an ordinary issue, and partition gives no accepted lesson to a session itself, so one counts as far as the repository or the harness reads it | [#153](https://github.com/GravionLabs/partition/issues/153) |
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
| A release that starts by the label `release:candidate` or by a done milestone | a person starts it with `partition release start` | [#398](https://github.com/GravionLabs/partition/issues/398), [#399](https://github.com/GravionLabs/partition/issues/399) |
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

A repository starts switched off and is switched on once its user has the grant; its keys and the labels are in [configuration.md](configuration.md#repositories-and-labels).

The subshell with `umask 077` creates each token file at mode 0600 from the start, so no other user can read it, not even for a moment.

`partition token create` shows each token once; the store keeps only its hash. Run it on `server`, where the database is. Give `laptop.token` to `laptop` over a channel you trust, and keep it at mode 0600 there. Never paste a token into a commit, an issue or a log.

## 4. Configuration

First [create your GitHub App](github-app.md#create-your-app). Then, on `server`, copy the example:

```sh
cp deploy/partition.example.yaml partition.yaml
```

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

## 5. Start the dispatcher on server

In a terminal of its own, or a pane of [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents:

```sh
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

`--listen` takes the LAN address of `server` with a port, for example `192.168.1.10:8443`. The dispatcher refuses an address with no host or one that listens on every interface, so it is reachable on the LAN only. The dispatcher opens nothing else on `server`; the optional [log viewer](#logs-seq-on-server) has its own two ports, and the optional [sign-in](#sign-in-keycloak-on-server) one. The reader reads GitHub once at start and every `github.reconcile` (5 minutes by default; `--reconcile` overrides it). Stop it with Ctrl-C.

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
3. On `server`, [install](#install-from-a-release) the new version and take [its files of `deploy/`](#the-files-of-deploy). Copy `deploy/.env` into the new `deploy/`, and your own files beside `deploy/` into the new directory: `partition.yaml` and the files it names by a relative path, `dispatcher.crt`, `dispatcher.key`, and, if you have them, `worker.yaml`, the token files and the [certificates for browsers](#certificates-for-browsers). `cp -p` keeps the mode 0600 of keys and tokens. Change full paths in these files that still point to the old directory. Steps 4 to 6 run in the new directory. With a binary built from the repository the directory stays the same, and there is nothing to copy. The database volume stays, as long as the folder is still called `deploy`. A running Postgres needs nothing.
4. `partition db migrate`, then `partition config check partition.yaml`.
5. Start the [dispatcher](#5-start-the-dispatcher-on-server).
6. On each worker machine, install the same version and start the [worker](#6-start-the-workers) in the directory that holds its `worker.yaml` and token file. If you take the files of `deploy/` there too, copy these two into the new directory first.

A worker started with `--pid-file` need not be stopped in step 1 when the new version replaces its binary in place and it stays in its directory, and the update needs no other order (see the exceptions): after the dispatcher runs again, install on its machine and run `partition restart --pid-file worker.pid`. It lets its sessions end and goes on in the same terminal ([what you see](worker.md#exchange-for-the-installed-binary)). Such a worker goes on running during step 2, and a session whose heartbeat is not answered for 90 s is stopped: before step 2, [`pause`](#pause) and wait until [`partition status`](#read-the-state) shows no running session, and `unpause` after step 5.

Exceptions:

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

The dispatcher [exchanges itself](#exchange-the-running-dispatcher), with backup and migration; then the worker pulls no more, lets its sessions end and goes on as the new version. Both stay in their terminals, or their services, with their process ids. A service is updated with the same command: give it the pid files its processes were started with.

**A second machine**, after `server`, with its worker started with `--pid-file worker.pid`; name the version `server` got:

```sh
partition update --version 0.2.0 --restart worker.pid
```

**While it waits** it says for what, such as `waiting for 2 sessions to end`. Ctrl-C ends the command and nothing else: the sessions go on, the new binary stays installed, a process already asked still goes on as it when it is ready, and the command lists which process has which version. Run it again to go on; processes that have the version are left alone.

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

A worker gives a session up after 90 s without an answered heartbeat, and it sends one every 30 s, one that is not answered again after 5 s. A time without service below a minute costs no session; a backup that comes near its 60 s can. The dispatcher does not take its time limits from your database, so try how long the command takes. Workers of a version before this one send the next heartbeat only after 30 s and may give a session up after 30 s without service.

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

An admin does the same in the [web app](#add-and-remove-workers).

`token create` with the name of an existing worker replaces its token. The running worker is refused at its next request: it drops its sessions without reporting them, and ends.

### A machine that slept or was restarted

- **A laptop slept** for more than two minutes: its leases ended, and the dispatcher queued those sessions again; a session that counts against a budget counts again. When the machine wakes, the worker learns that its lease is lost, stops the session, sends nothing and goes on pulling. It needs no restart. See [the lease](worker.md#lease).
- **A worker machine was restarted:** nothing of partition runs. Start the worker again ([step 6](#6-start-the-workers)); it cleans up the worktrees left over.
- **`server` was restarted,** without [services](#run-as-services): start the database, the dispatcher and its worker again (steps [1](#1-database-on-server), [5](#5-start-the-dispatcher-on-server) and [6](#6-start-the-workers)), with `PARTITION_DATABASE_URL` set as before, and Keycloak and Seq if you use them. The event log lets the dispatcher resume where it stopped. Workers elsewhere keep trying and need no restart.

### A closed terminal

- **Of a worker:** the worker gets SIGHUP and takes no new job, but closing the terminal can end the running sessions at once. With any shell, the signal can arrive twice, and the worker takes the second one like a second Ctrl-C, without the `grace` time. What is stopped is reported as `cancelled`. To let running sessions finish, press Ctrl-C and wait for `Stopped.` before you close the terminal.
- **Of the dispatcher:** it ends at once, without finishing open requests. Workers keep trying; a session whose heartbeat is not answered for 90 s is stopped. Start the dispatcher again.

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

For the [web app](#web-app), add `-f deploy/compose.dispatcher.web.yaml` after the first file in `compose()` above; `partition.yaml` needs its `web` section. The compose file expects `web.crt` and `web.key` in the directory. Make them for the name of `server` with the [CA for browsers](#certificates-for-browsers), whose key stays outside that directory:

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

The address of the app is `https://<server name>:8446/`. The default port was 8444 before, which the [log viewer](#logs-seq-on-server) has: to keep it where no log viewer runs, set `PARTITION_WEB_PORT=8444`; else change `PARTITION_WEB_URL` and [the realm](#change-the-realm-later) to the new address.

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

With `PARTITION_DATABASE_URL` set the accept label is that of the repository in the store. Without it, name the label: `partition issue ready --label ready <owner/repo#n>`. `--check` instead says whether the issue would be accepted and why not. Neither needs the dispatcher.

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

`<n>` is the number of the issue that was delivered, not of its pull request. The line is not read in a code fence or an HTML comment. The dispatcher reads it with the next interval of its reader, and [the report](#report) counts it. The issue needs no accept label and no ready mark. Remove the line or the label, or close the issue as not planned, and it no longer counts ([what is recorded](github-app.md#bug-issues)).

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
- **Cost:** the known [cost of the day](#daily-cost-limit) against the limit, and the sessions without a known cost. Only with a limit.
- **Releases:** the open [releases](#releases), with their step and what they wait for, marked when that is a person. Only while one is open.
- **Handed over:** the items that need a person, with the reason.
- **Running:** the sessions, with item, role, worker and start.
- **Waiting:** the other open items with their step, since when a session waits for a worker and [why](read.md#why-a-job-waits).
- **Waiting for a blocker:** the [issues that only open blockers hold back](read.md#issues-that-wait-for-a-blocker), with these, the time of the read and the title. They are no items yet.
- **Blockers unknown, repository not read yet:** those repositories. Only while there is one.
- **Tasks:** the [tasks](#start-a-task) that are not done or dropped, with what they do; the done and dropped ones are only counted. Only when there is a task.
- **Workers:** the [version](read.md#versions), or `version unknown`, marked `DIFFERS` when it is not that of the dispatcher, which the first line names; tags, slots used and free, the maximum, a [limit](#limit-the-slots-of-a-worker) by hand or schedule, until when what holds lasts, and the last heartbeat. A worker not seen for more than two minutes is marked `SILENT`. An account at its limit is named.

Each item is followed by the title of its issue, when it is known. Merged items are only counted, and so are those whose issue was [closed or taken back](read.md#what-an-item-is) and answered [reports](flow.md#the-report-flow). `--repo <owner/repo>` limits the items, sessions and blocked issues to one repository; workers and their slots are shown whole. `--json` prints the state as the [read side](read.md#exchanges) answers it. When the dispatcher cannot be reached, the fingerprint is wrong or the token is refused, the command says which and ends with an exit code other than 0.

## Health

`GET /healthz` of the dispatcher says whether it works, not only whether it runs: [what is checked](read.md#health). It needs no token. `partition health` asks it and ends with 0, or with 1 and the failing parts, for example `partition: failing: reader`; also when nothing answers within `--timeout` (10 s). A person or a monitor asks a dispatcher that [runs as a service](#run-as-services), on `server` or from another machine, with the certificate of [step 2](#2-certificate-on-server) or with its fingerprint:

```sh
partition health --dispatcher https://<server name>:8443 --cert /home/<you>/.config/partition/dispatcher.crt
curl --cacert dispatcher.crt https://<server name>:8443/healthz
```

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
| `state` | what needs a person, what runs and what waits, with the reason; blocked issues, pauses and the cost limit; `repo` limits it |
| `workers` | the workers with slots, limits, accounts at their limit, version and last heartbeat |
| `item` | one item (`repo`, `number`) with its step, the findings of its reviews and its events |
| `figures` | the [figures of a period](read.md#figures-of-a-period) (`since`, optionally `until` and `repo`) |

These tools only read and show what the read token may see. A long answer is cut and says in `left_out` what is missing. Titles, reasons and findings are text from GitHub and from sessions: they are returned as data, without control and invisible characters. When the dispatcher does not answer, the fingerprint is wrong or the token is revoked, the tool returns an error that says which, and the server goes on. After a new token, put it in the file and start the server again (in Claude Code with `/mcp`).

### Sign in at the command line

A person signs in once in the browser, and `partition mcp --write` then acts with their roles, as the [web app](#web-app) does. It needs the web app and [Keycloak](#sign-in-keycloak-on-server), an account [linked to a user](configuration.md#web-app), [`web.cli_client_id`](configuration.md#web-app) in `partition.yaml`, and `ca.crt` of [`partition cert ca`](#certificates-for-browsers) on your machine:

```sh
partition login --web https://<server name>:8446 --ca-file /home/<you>/.config/partition/ca.crt
```

It prints an address and a code. Open the address on any device with the CA installed, sign in and enter the code. The refresh token is kept in `partition/login.json` of your configuration directory (`~/.config` on Linux, `~/Library/Application Support` on macOS), or where `--login-file` names, with mode 0600; a file with another mode is refused. Access tokens stay in memory. Several servers of yours may use the file at once.

The sign-in asks for the scope `offline_access`, so it does not end with the session of your browser. It lasts as long as the identity provider keeps such a session: in Keycloak 30 days without use. `partition logout` ends it at the provider and removes the file; when the provider cannot be reached, the file is kept, so that you can run it again. When a sign-in has ended, the tools say so: run `partition login` again.

**A realm that exists** is not imported again, so add the client `partition-cli` by hand, once, as an [administrator](#first-administrator) with `kc` as there:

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
| `pause`, `unpause` | the pause of a repository (`repo`), or without it of the instance; `pause` takes a `reason` | `partition-admin`; a repository of yours also `partition-operator` |
| `set_slots` | the limit of the slots of a worker (`user`, `worker`, `slots`, optionally `until`); `slots` null removes it | `partition-operator` for your workers, with `partition-admin` too for every worker |
| `give_back` | a handed-over item (`repo`, `number`) goes back to partition | as for [Hand over to poimen](#hand-over-to-poimen) |
| `set_cost_limit` | the cost limit of a day (`usd`, optionally `time_zone`); `usd` null ends it | `partition-admin` |
| `set_schedule` | the schedule of a worker (`user`, `worker`, `time_zone`, `schedule`); `schedule` null removes it | `partition-operator` for your workers, `partition-admin` for every worker |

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

## Notifications

With [`notify.url_file`](configuration.md#notifications) the dispatcher sends a short message when an item needs a person, so nobody has to watch GitHub or `partition status`. It is off by default. On `server`:

```sh
mkdir -p ~/.config/partition
(umask 077; cat > ~/.config/partition/notify.url)   # paste the https address, then Ctrl-D
partition notify test --config partition.yaml
```

The message leaves the machine: it names the repository and the number of the item, release pull request or collecting issue, a reason code, the link to the issue and for `refinement` the number of open questions, or for `many` only a count. What each code means is in [configuration.md](configuration.md#notifications).

- A [conflicting release pull request](flow.md#a-conflicting-release-pull-request) that no session takes on, or whose solution partition does not merge, is told once each, with the reason `release_conflict`.
- A [collecting issue](github-app.md#the-collecting-issue) of a refine run is told once, when it was first written, with the reason `refinement`: the number and link are those of the collecting issue, and the message names the number of open questions.
- A handover is told once; a second handover of the same item is a new message. Handovers older than an hour, for example from before the section was added, are not told.
- A worker is silent when it was not seen for 10 minutes while it holds a lease or a job waits for it. It is told once, and once when it is back. A worker you stopped is told too, as soon as a job waits for it. In the first 10 minutes after a start of the dispatcher no worker counts as silent.
- At most 10 messages go out in 10 minutes. What is beyond that becomes one `many` message with the number of cases; further cases then wait until the 10 minutes are over. `partition status` shows them all.
- A message that fails is tried again, after 10 s and then after growing waits of at most 5 minutes. After an hour it is dropped, with a `message dropped after an hour` line in the log of the dispatcher.
- A restart repeats no message. Only a stop between a delivery and its record can send that one twice.

The notifier runs beside the reaction loop: a receiver that is slow or down holds up no item. A delivery is given 10 seconds.

## Web app

The dispatcher can serve the web app on a listener of its own, beside the one of the workers, which keeps its certificate. The app shows the [control room](#the-control-room), a [board](#the-board), a [list of all items](#all-items), the [releases](#the-releases), the [flows](#the-flows), the [workers](#the-workers), the [dashboard](#the-dashboard) and the [page of an item](#the-page-of-an-item) from the [read side for a signed-in person](read.md#a-signed-in-person), which the listener serves. It needs an identity provider, the [`web` section](configuration.md#web-app) of `partition.yaml` and a certificate of the [CA for browsers](#certificates-for-browsers). Make the certificate where `ca.crt` and `ca.key` are, then start the dispatcher with the web flags:

```sh
partition cert server --cert web.crt --key web.key
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key \
  --web-listen <server LAN address>:8446 --web-cert web.crt --web-key web.key
```

`--web-listen`, `--web-cert` and `--web-key` go together; without them nothing new listens. As `--listen`, `--web-listen` refuses an address with no host or one of every interface. No exchange of workers and no read token exists on this listener, and nothing of the app on the other one. `GET /v1/me` says who is signed in; a new account answers 403 with its `sub`, which `partition user link <user> <sub>` [links to a user](configuration.md#web-app). The log names the reason a token was refused, never the token. The web app has port 8446, here and in the compose file: 8444 is that of the [log viewer](#logs-seq-on-server), 8445 that of [Keycloak](#sign-in-keycloak-on-server).

For the Keycloak of `deploy/`, with `ca.crt` of `partition cert ca` beside `partition.yaml`:

```yaml
web:
  issuer: https://<server name>:8445/realms/partition
  audience: partition-dispatcher
  client_id: partition-web
  cli_client_id: partition-cli
  keys_url: https://<server name>:8445/realms/partition/protocol/openid-connect/certs
  ca_file: ca.crt
  roles_claim: realm_access.roles
  admin_role: partition-admin
  operator_role: partition-operator
```

A signed-in person reads the [state, the event stream, the findings and the events of an item](read.md#a-signed-in-person) here: their own, and with the role `partition-admin` those of every user. Beside the [pause, slot limit and give-back](read.md#pause-slots-and-giving-back), which the app offers as [Pause and unpause in the web app](#pause-and-unpause-in-the-web-app), on the [page of a worker](#settings) and as [Give back to partition](#give-back-to-partition), there are two more writes: the roles may also [read and change settings](read.md#read-and-change-settings), in the app on [Settings](#settings), and [take an item over](read.md#take-an-item-over). A take-over needs the role `partition-operator`, for the person's own items, and `partition-admin` too for the items of other users; `partition-admin` alone takes nothing over. In the app this is [Hand over to poimen](#hand-over-to-poimen). The log line of each request names the user. A person may have 8 event streams open; a ninth is refused with 429.

### Open the app

On a device with the [CA installed](#install-the-ca-on-a-device), open `https://<server name>:8446/`, the address of `--web-listen`, which `PARTITION_WEB_URL` of [Keycloak](#sign-in-keycloak-on-server) has to name. Sign in with your [account](#first-account); the account needs a [link to a user](configuration.md#web-app). After the sign-in you are at the address you asked for.

### The status bar

Every page has the status bar of the app at its foot. It says whether what you see is current:

- **Live**: the app follows the stream of the dispatcher.
- **Reconnecting**: a stream ended and the next one is being opened.
- **Connection lost, state from …**: the dispatcher does not answer. The age says up to when the shown state is known to be current. The bar turns red, and the content of the page is framed and begins with **Old data: the connection is lost.** until the stream is back. The app tries again by itself.

Beside it stand the slots in use of all slots of the workers you see, silent ones included, and the version of the dispatcher. While a base is [red](read.md#red-bases), the bar says **The base of owner/repo is red**, or for more than one their number, as **2 bases are red**; pointing at it names each repository and branch. It goes when the base is green again. A worker that [runs another version](read.md#versions) than the dispatcher is named in a warning; pointing at it shows its version. On a narrow window the bar takes two lines.

### The control room

The start page shows, in this order: [what needs you](#what-needs-you), what runs (role, worker, since when), what waits and why ([in the order it starts](#the-order-under-waiting)), and the workers with their slots, tags, last heartbeat and accounts at a limit. Beside the lists, under **Today**, are the [figures](read.md#figures-of-a-period) of the current day of your browser: items merged, handovers, the three [times](#the-times-of-a-delivery), **Accepted to merged**, **Waited for start** and **Start to merged**, and the known cost, with the number of sessions it is known for. Items merged by hand have a line of their own when there are any. A figure without data says `missing`, not 0. Where the cost limit counts its day in another time zone than that of your browser, a line under **Today** names both. They are read every minute while the page is visible, and the line below them says from when they are. With a [limit for the cost of a day](configuration.md#daily-cost-limit), **Cost of the day** stands above **Today**: what the day cost so far against the limit, with a bar, **Below the limit**, **Near the limit** or **Limit reached**, and how many sessions of the day have no known cost. It counts all repositories and the day of the time zone of the limit, so the repository filter does not narrow it, and it can differ from the cost under **Today**. Without a limit there is no bar: the cost of the day is the known cost under **Today**. A worker not seen for two minutes is marked as silent. A row of what runs or waits opens the [page of the item](#the-page-of-an-item); an issue that is blocked is no item yet and opens on GitHub in a new tab. The heading of each of the three lists closes and opens it; its number stays, and the browser keeps the choice. On a wide window the workers and the figures stay in view while the lists scroll.

The repository filter is part of the address (`?repo=<owner/repo>`), so it survives a reload and can be kept as a bookmark. The navigation keeps it from page to page. In the control room it narrows the lists and the figures, not the workers and not the rows of the instance under **Needs you**. An event shows within seconds without a reload; what is no event, such as a heartbeat or the reason a job waits, shows with the next read of the state, every 15 s while the page is visible or [notifications](#notifications-of-the-browser) are on.

An item whose merge waits for a red base says **Waits for the red base of owner/repo.**, in **Waiting** here and on the [board](#the-board). Once the base is green, the reason and the row and the text in the status bar go by themselves: at once for a token of everything, which gets the event, else with the next read of the state.

#### The order under Waiting

**Place 1**, **Place 2** and so on say in which order waiting jobs start when slots get free. A [place](read.md#places-of-the-waiting-jobs) is counted among the jobs of one user that a free slot is all they wait for, in the order a worker that could take every one of them would take them. It is no promise and no estimate of a time: it holds while nothing else starts, ends or arrives, a worker without the tags of place 1 takes a later one, and a change of a priority or of the work in progress changes it. **Waiting** lists the jobs with a place first, by place, and of the same place of several users the oldest first. Everything else follows, [high first and low last](#priority-in-the-web-app), jobs by age before the issues that wait for a blocker. A job that waits for another reason has no place. Places can have gaps, as for a job of a [task](read.md#tasks), which is not listed, or with the repository filter. A dispatcher of an older version of partition sends no places, and then the whole list has that second order.

#### What needs you

**Needs you** holds everything that waits for a person. Each row names its kind, the reason and, where the state has one, its age, and opens the place that helps:

| Kind | Listed | The row opens |
| :-- | :-- | :-- |
| **Handover** | an item in `handover`, unless its issue was [closed or taken back](read.md#what-an-item-is) | the [page of the item](#the-page-of-an-item) |
| **Release** | an open [release](#releases) that only a person brings on (`needs_person`), with what it waits for | on GitHub the pull requests while it waits for the approval, the issues while it waits for fault issues, else its run or candidate, or the repository |
| **Red base** | a repository whose base branch is [red](read.md#red-bases), with the branch, the commit and, as its age, since when | on GitHub the first failed check, else the commit |
| **Failed task** | a task that ended as `failed`, with the reason and the command that prints its report; it stays in the list, as the state keeps it | the repository on GitHub, as a task has no page |
| **Silent worker** | a worker not seen for two minutes while a job waits that it could take: of its user, with tags it has, and held back by neither a pause, the cost limit nor a missing grant. The age is that of its last heartbeat | the [page of the worker](#settings) |
| **Cost limit** | the [daily cost limit](#daily-cost-limit) is reached | [Settings](#settings), **Cost limit** |
| **Refused setting** | a worker refused [settings of the store](worker.md#settings-of-the-dispatcher), with each key and reason | the [page of the worker](#settings) |

Handovers come first and the other kinds follow in the order of the table; within a kind the oldest comes first where the state has a time, which it has for handovers and silent workers only. The repository filter narrows handovers, releases and failed tasks; the other rows belong to the instance and are always shown. The number of rows stands before the title of the browser tab, as `(2) Control room`, on every page. When nothing waits, the list says **Nothing needs you.**

#### Notifications of the browser

**Notify me in this browser**, at the head of the control room, is off at first. Switching it on asks for the permission of the browser, and the browser keeps the choice; another browser or device has its own.

While it is on and the tab is in the background, a new row under **Needs you** shows one notification with its kind, what it is about and the reason. This holds for every kind above, whatever the repository filter shows. Rows that were there when the page loaded are not notified, a row is notified once, and a row that left and came back counts as new. Several open tabs show one notification for a row. A click brings the tab forward and shows the control room at the row: its list is unfolded and a repository filter that hides the row is dropped. A row that is gone by then leaves you in the control room. A form with changes that you do not leave stays.

With the switch on, a hidden tab reads the state every 15 s as a visible one does. A browser slows the timers of a hidden tab, so a notification can come later than that, after a minute or more. It needs an open tab: the [notifier of the dispatcher](#notifications) tells you without one, for the [reasons it sends for](configuration.md#notifications).

When the browser blocks the permission, or you close its question, the page says so and what to do. It says so too for a browser that cannot show notifications from a page, such as Chrome on Android, and the switch stays off.

#### The times of a delivery

Both pages show three medians of the items partition merged ([figures of a period](read.md#figures-of-a-period)):

- **Accepted to merged**: from when partition accepted an issue to its merge.
- **Waited for start**: from that acceptance to the start of the first session for the item. Marking many issues as ready at once makes this longer, not the delivery.
- **Start to merged**: from the start of that session to the merge.

Time behind a blocker is before the acceptance and in none of them. For one item the last two add up to the first; medians do not add up. An item merged without a session of partition counts in the first only. **What the times count**, below the figures, says this on the page and opens by keyboard and touch. With a dispatcher that does not send the two parts yet, the pages show **Accepted to merged** alone.

### The dashboard

**Dashboard** in the navigation shows how deliveries develop over the last 7 or 30 days of your browser, today included and counted up to now, for all repositories or one. Period and repository are part of the address (`/dashboard?days=30&repo=<owner/repo>`), so a link and a reload show the same; without `days` it is 7.

At the top stand items merged by partition, handovers, the three [times](#the-times-of-a-delivery) and the known cost ([figures of a period](read.md#figures-of-a-period)), each with the change against the 7 or 30 days before. Where one of the two periods has no data for a figure, the page says so instead of a change. A period of which nothing is known, no merge, handover or session, shows `No data`.

The charts show per day of your time zone ([trends](read.md#trends-of-a-period)): items merged and handed over, the known cost in USD, working against waiting time in hours, and per worker the share of its slots in use in percent. Below each chart, **Values of …** opens the same numbers as a table. The table **Per repository** names the figures of each repository, the three times among them; a column heading sorts by it, and a row sets the repository filter. **All repositories** in the filter goes back.

The cost is a lower bound, and the page says for how many sessions it is known. The share of slots in use is an estimate: it is worked out with the slots of each worker's last registration, not those of the day. With a repository selected it counts the sessions of that repository only.

A period in which nothing happened says so, and so does one in which partition did not run: something happened or waited, but no session ran. With a repository selected both texts speak of that repository only, as partition may have run sessions for others. When the figures cannot be read, the page says so; what was read before stays, with its age. They are read every minute while the page is visible.

### All items

**Items** in the navigation (`/items`) is a table of every item you may see, the merged and closed ones included: number, title, repository, user, step, priority, sessions used and pull request. An item without a title says `No title`; one that nobody has to act on says below its step why, such as **Closed or taken back**. A row opens the [page of the item](#the-page-of-an-item), and going back shows the list as it was. The pull request opens on GitHub in a new tab.

**Search** finds by number, with or without `#`, also by its first digits, and by words of the title: every word has to fit. **Step**, **User** and **Priority** filter the list, and **Mine** leaves the items of your user. A click on a column heading sorts by it, a second one turns the order, and a third returns to the order of the list: by repository, the newest number first. The table shows 50 rows at a time.

Search, filters, sorting and the page of rows are part of the address (`/items?q=login&step=merged&sort=sessions&dir=desc`), so they survive a reload and can be kept as a bookmark. The repository filter is that of the other pages; nothing else of this address is carried to another page. In a narrow window each row is a block, and the column headings, which sort, stand above the rows.

![The list of items of the demo: the search, the filters for step, user and priority and the box Mine above a table with number, title, repository, user, step, priority, sessions and pull request.](images/items-light.png)

The same list [in the dark theme](images/items-dark.png), and at 400 px [light](images/items-narrow-light.png) and [dark](images/items-narrow-dark.png).

### The releases

**Releases** in the navigation (`/releases`) shows the [releases](#releases) of every repository that has a [`release` section](configuration.md#repositories-and-labels), and of every repository the state has a release of. Those whose release needs you come first. You see the repositories whose releases you may see; the repository filter narrows the page to one. The page follows the stream, and reads which repositories have the section every minute.

For each repository it shows the open release, or **Open release: none**:

- its step, with **Needs you** where only a person brings it on;
- what it waits for, in the words of the dispatcher, with its addresses as links;
- the candidate and the run, as links to GitHub;
- its items, each a link to the [page of the item](#the-page-of-an-item);
- where it needs a person, **What you can do**: each command that [applies now](read.md#releases), with user, repository and candidate filled in, and a button that copies it. Run it on `server`. With a dispatcher of an older version, which names no command, only its sentence is shown.

Below it, **Last ended release** has when it ended and how: **Released**, **Stopped**, **Failed** or **Nothing new**, and, except for **Nothing new**, why. A released one shows as **Version** what its release run published, which can differ from the version of the candidate. Where that is not known, and for every other end, it shows the version of its candidate as **Candidate** (without one the commit). The page shows and links only: it starts, approves and stops nothing.

![The releases of the demo: a repository whose release waits for approval, with its candidate, items and the commands to copy, and below it its last released one; and a repository without an open release, whose last one failed.](images/releases-light.png)

The same page [in the dark theme](images/releases-dark.png), and at 400 px [light](images/releases-narrow-light.png) and [dark](images/releases-narrow-dark.png).

### The flows

**Flows** in the navigation (`/flows`) lists the [flows](flow.md) the dispatcher has, from [`GET /v1/flows`](read.md#flows-and-routes), in three groups: the flows that deliver issues, the task flows and the flow of a release, each with what it is for. A dispatcher that is newer than the app may have a flow the app has no description of; it is listed under **Other flows**.

A flow opens at `/flows/<name>` in its latest version; `/flows/<name>/<version>` is one version, and both addresses can be linked to. **Version** chooses another. The page shows:

- the diagram of the version: the steps of the normal way and those a policy may switch off, which are marked **optional**, with their ways; **Draw all disturbances** adds every other step and way;
- the steps as text, with their kind and roles, and **A policy may switch it off** where that is so, and the transitions with their causes, the disturbances folded away under **Disturbances**;
- the [routes](configuration.md#repositories-and-labels) that lead to the flow, of the repositories you may see: repository or label, policy, the version new items start on, the steps switched off and the additional gates. No route leads to a task flow or to the flow of a release.

The pages show only. Flows are changed in [`partition.yaml`](configuration.md), and the pages say so and link to its documentation.

![The flow default of the demo: its diagram with the optional steps marked, its steps and transitions as text, and the routes to it.](images/flows-light.png)

### The page of an item

`https://<server name>:8446/items/<owner>/<repo>/<number>` tells what happened to one item, also a merged one. The address can be kept and shared; who may not see the item is told the same as for one that does not exist.

The page shows the title, the step, the pull request, the sessions used of the budget, the flow and its version, and links to the issue and the pull request. For the flow `default` the count says that reviews are not counted, as they are no part of the [budget](flow.md). Below it is the way of the item. On a page at least 768 px wide (48rem) it is a diagram of the [flow](flow.md) in the version of the item, drawn from what [`GET /v1/flows`](read.md#flows-and-routes) says about it:

- It shows the steps and ways of the normal way. What is a disturbance, such as a step back from the merge to `fix`, a repair or a handover, is drawn only when the item met it; the switch **Show all disturbances** draws every step and way of the version.
- Each step is **open**, **current**, **done**, **skipped** or **failed**, told in words and by a symbol. Skipped is what a merged item did not go through, and an optional step the item went past, such as a review that is switched off. Failed is a step the item left, whose last session failed or was lost, or whose merge was refused or failed. The ways the item took are marked too.
- A step the item was in more than once says how often.
- It follows live events. Once you zoomed or moved it, a step that is added does not move your view; **Fit** (or the key `0`) shows the whole flow again, and follows it from then on. The wheel, a double click beside the steps, `+` and `-` zoom, dragging and the arrow keys move.
- Choosing a step, by click, Enter or space, marks its sessions in the timeline and brings the newest into view; **Clear** takes the marks away.

On a narrower page, and for a flow the dispatcher does not describe (as one of an older release does not), a bar stands there instead, with the current step marked: for the flow `default` its main path (implement, review, fix, merge), for another flow or a step off that path the steps the item went through. A step of the bar is filled only when the item was there or is there now; a merged item shows the others as `not needed`, or `merge` as `by a person`. Diagram and bar appear once the whole history is read. For an item in `handover` the reason stands above the diagram, and in place of the bar, with how long ago it was handed over. When a person merged the item after a handover, the page says so.

The texts of the event log are shown in another way, here and in the [control room](#the-control-room): the code of a refused merge in plain words, such as "only a person may merge a change to workflow files" for `workflow_files` (a code the app does not know stays as it is recorded), and what stands between backticks as code. They stay text; HTML in them is not read.

Once the whole history is read, the page shows the item in short, above the steps:

- **Known cost**: the sum of the costs the sessions name, a lower bound, and for how many of the ended sessions it is known. Without any it says `unknown`, not 0.
- **Time worked** and **Time waited**: of the time partition had the item, from its acceptance to its merge, handover or end, and again from when it got it back, the part with a session and the part without. Both grow while partition has it.
- **Sessions**: how many, and how many per role, running ones among them.
- **Review rounds**: the reviews that ended with a verdict.

The timeline stands under a heading per day, the newest first. Each entry shows the time of day in your time zone and how long ago that was; a screen reader reads the exact time. Its main entries are the sessions, one each, with role, worker, duration, result, cost, turns, per model its tokens in and out, the summary, the tool calls and the findings of a review with path and line. Tokens in are those the harness counts as input, without those read from or written to its cache. An ended session whose cost is not known says `cost unknown`; turns and models are left out when the worker reported none. A running session says since how long it runs, renewed every 5 s. Its outcome is a tag: `Succeeded`, `Failed`, `Lost` (its lease), `Stopped` (cancelled, also because its job was dropped), or for a review that ended `Approved` or `Changes asked for`; a running one is tagged `Running`. A running session grows without a reload. The text and the tool calls of a session are not here; they are in the [log viewer](#logs-seq-on-server).

What happened outside a session, such as a merge or a handover, has entries of its own. Step changes, requests and their outcomes, closes and the like that belong to one transition, each within a minute of the one before and with no session between, are one entry, named by the most telling of them; an opened pull request, new commits and finished checks stay entries of their own; a refused merge is one entry with the request, the refusal, the step change and the handover. Its **details** hold each of these events. A handover ends a transition, and a merge by a person, an acceptance, a give-back and a take-over begin one. Bookkeeping of the dispatcher, such as timers, claims and finished writes, is not shown, and neither is the withdrawal that GitHub's close of a merged item records. An event of a type the app does not know is shown by its name.

Every entry, and every event in its details, has a **Link** with its address (`#job-<n>` or `#event-<position>`); opening such an address shows the entry and opens its details. What arrives live does not close open details.

The end-to-end test of these pages (`internal/dispatcher/browser_test.go`) runs with [`scripts/verify.sh`](#the-gate) when the change reaches it and Docker, Node.js and Chrome are there, and is skipped otherwise.

The app keeps the tokens in memory only, never in the storage of the browser, and renews them by itself. A reload asks Keycloak again and shows no form while its session lasts. It reads the state, follows the event stream and, while the page is visible or [notifications](#notifications-of-the-browser) are on, reads the state again every 15 s. **Sign out** is in the top bar, beside your name; it also ends the session at Keycloak.

The texts of the app are US English. Dates, times and numbers follow the language of your browser, with the 12 or 24 hours it has, and are shown in your time zone. Amounts are US dollars, with the sign your language uses for them; a form still takes an amount written with a point.

### Pause and unpause in the web app

While something is [paused](#pause), every page of the app has a banner for each pause above its content: **the instance** or the repository, the reason, who paused and since when, in the time of your browser. The banner appears and goes without a reload, within 15 s, is announced to a screen reader and names the pause in words beside its color and icon. The repository filter hides none. Everyone who sees a pause sees its banner: that of the instance every person, that of a repository its user and `partition-admin`.

With the role `partition-admin` or `partition-operator` every page also has the button **Pause**. It asks for the **Scope** and a **Reason**, both needed: `partition-admin` may choose the instance and every repository, `partition-operator` their own repositories. What is paused already is not offered; the repository of the filter is chosen beforehand. **Unpause** on a banner, there only when you may lift that pause, asks first, and says when the instance stays paused after the unpause of a repository.

Each sends [one request](read.md#pause-and-unpause), and nothing is sent again by itself. The app says what became of it, a refusal as a sentence, one it does not know with its code. When no answer comes within 30 s it says that the outcome is not known, and reads the state anew.

### Open in poimen

An item in `handover` has the link **Open in poimen** on its [page](#the-page-of-an-item) and in its row under **Needs you** of the [control room](#the-control-room). An item in another step, one marked [`inactive`](read.md#what-an-item-is) and one of a repository that is not on GitHub as `owner/name` have none. The link is `poimen://task?repo=<owner/name>&issue=<n>&pr=<n>`, `pr` only when the item has a pull request. It sends nothing to the dispatcher and changes nothing there.

[poimen](https://github.com/GravionLabs/poimen) shows the item and why it was handed over, and [asks before it does anything](https://github.com/GravionLabs/poimen/blob/main/site/guide/github.md#opening-an-item-from-a-link). It needs:

- poimen installed on the computer of the browser, from the macOS app, a Windows installer, the `.deb` or the `.rpm`; the AppImage does not register the link;
- a clone of the repository on that computer, where poimen expects it.

A browser does not say when no program opens a link: if nothing happens, poimen is not installed or did not register it.

### Hand over to poimen

The [page](#the-page-of-an-item) of an item in work has the button **Hand over to poimen**. It is there when the flow of the item knows the take-over and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. An item that is new, handed over, merged, closed, `inactive` or an answered [report](flow.md#the-report-flow) has none, and the lists have no button.

It asks first and names the item: the running session is stopped, changes it had not committed are lost, and partition goes on only when the item is [given back](#give-a-handed-over-item-back), with [Give back to partition](#give-back-to-partition) or on the command line. For a flow whose handover is final the dialog says so. **Cancel**, which has the focus, and Escape send nothing.

**Hand over** [takes the item over](read.md#take-an-item-over), and the button is locked until the answer. The page then shows the item in `handover` with [Open in poimen](#open-in-poimen), which you click; nothing opens by itself. Wait 30 seconds before you work on the branch, since the session may still end.

A refusal, for example because a merge has begun, is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

### Give back to partition

A handed-over item has the button **Give back to partition** on its [page](#the-page-of-an-item) and in its row under **Needs you**. It is the web form of [`partition item resume`](#give-a-handed-over-item-back). It is there when the item can be given back (its flow goes on after a handover, and it is not `inactive`) and your roles allow it: `partition-operator` for your own items, `partition-admin` too for those of other users. Do [what the reason asks for](handover.md) first.

It asks first and says what happens next: a review of the pull request, which merges it when the review approves, or a new implementation when there is no open one, each with a new budget. **Cancel**, which has the focus, and Escape send nothing. **Give back** sends [one request](read.md#pause-slots-and-giving-back), and the button is locked until the answer. The item leaves **Needs you** once the dispatcher has followed, without a reload.

A refusal is shown as a sentence, and the app reads the state anew. A sign-in that ended is renewed and the request sent once more. When no answer comes within 30 s, or the connection breaks, the app sends nothing again by itself: look at the state it then shows.

### Priority in the web app

The [page of an item](#the-page-of-an-item) has the choice **High**, **Normal**, **Low** of the [priority](#priority-of-an-issue) of its issue, and an issue that waits for a blocker has it in its row under **Waiting** of the [control room](#the-control-room). `partition-admin` changes every issue, `partition-operator` those of their own repositories ([rights](read.md#priority-of-an-issue)); who may not, sees the value. A merged, closed or `inactive` item and an answered [report](flow.md#the-report-flow) show their value only.

The control shows the value of the dispatcher, not what you pressed: it changes when the dispatcher has taken the change, and the line below says what became of it. So it also says a refusal, that no answer came within 30 s (nothing is sent again by itself), and that someone else changed the value. An issue raised by another one says by which; set to low, it still counts as high.

The control room and the [board](#the-board) mark such an issue with **High priority** or **Low priority** in words. In **Waiting** of the board, and among what has no [place](#the-order-under-waiting) in **Waiting** of the control room, high issues come first and low ones last; within a level the order is as described for each. **Running** and **Needs you** are not reordered. The keyboard focus stays on the control when its row moves.

### Settings

**Settings** in the navigation opens a settings view: a search field and a tree of pages on the left, one page on the right. **General** has the pages **Cost limit**, **Repositories** and **Labels**; **Workers** has the page **All workers**, for `partition-admin` the page **Add a worker**, and one page, `user / name`, for each worker you may see. Without that role the group is missing when there is no worker. The search finds a page by the name of the worker. The address names the page, such as `/settings/cost-limit` or `/settings/workers/alice/laptop/schedule`, so a link, the back button and a reload lead to it; an address that names no page shows the first one. In a window of 640 px or less the view is one column: first the list of pages, then the page, with **All settings** back to the list.

The page of the [cost limit of the day](configuration.md#daily-cost-limit) shows what is in force and who changed it last and when; a setting that was never set says so.

The page of a worker says how many sessions may run there, from when and until when. **Slots** shows the maximum, what the worker may use now, what is in use, and whether the maximum, the schedule or a [limit set by hand](#limit-the-slots-of-a-worker) decides, with its end. **Heartbeat** gives the last one, and marks a worker **silent** that was not heard for two minutes. A limit set by hand holds beside the schedule: while both hold, the number set by hand applies, also where the schedule names more. To set one, give a number from 0 to the maximum and, if it is to end by itself, a date and time in the time of your browser; **Remove limit** takes it away. The app asks before it sends, and running sessions go on. **Now and next** says in words what applies and what comes next; where the schedule and the time of the next change do not tell the number, it says only that another may apply. Below are the [schedule](configuration.md#schedule-of-the-slots) with the days, from, to and slots of each entry, and who changed it last and when. A worker without a schedule shows that its maximum counts, and **Add entry**.

What your roles allow has a form, the rest is read-only and says which role is missing ([rights](read.md#read-and-change-settings)): `partition-admin` changes the cost limit and every schedule, `partition-operator` the schedules of their own workers (the [settings of workers](#all-workers-and-the-settings-of-a-worker) likewise), and without a role you change nothing. The [limit by hand](read.md#limit-the-slots-of-a-worker) has other rights: `partition-operator` sets it for their own workers, with `partition-admin` too for every worker, and `partition-admin` alone for none. Who is no admin reads the cost limit that holds, without who changed it.

The limit is an amount in USD written with a point, such as `12.50`, and the time zone of the day. A schedule is its time zone and a table of entries, each with days, from, to (`HH:MM`, `to` also `24:00`) and slots; **Add entry** and **Remove** change their number. **Remove limit** and **Remove schedule** take the setting away. A new setting starts with the time zone of your browser. Where a schedule has another time zone than your browser, what comes next names both.

Before anything is sent the app shows the current and the new value and asks, for a limit too. A value the dispatcher refuses is said at its field, and your input stays. What you typed and did not send is gone when you go to another page; the dialogs of the repositories ask first. When you leave a page while a change is on its way, the page says what became of it when you come back to it, as long as you stayed in the settings. When someone else changed the setting meanwhile, nothing is changed: the app shows their value and name and asks again. A limit by hand has no such check: the last one counts. When no answer comes within 30 s, the app sends nothing again by itself and reads anew.

#### All workers and the settings of a worker

The page **All workers** has a table of the workers with version, slots, state (**idle**, the number of sessions in use, or **silent**) and last heartbeat. Below it `partition-admin` sets the [defaults for all workers](configuration.md#settings-of-the-workers); anyone else is told that only an admin is shown and changes them.

The page of a worker has, under **Settings**, the path of the clones, the worktree directory, the maximum of the slots, the shares (one per line, `owner/repo` and its slots), lending, the time limit and the grace time, and, not to be changed, the bound `max_slots` of its machine. Each says whether it is a value of its own or the default, and **Use the default** puts an own value back; on **All workers** the button is **Remove the default**. An empty field is not set: emptying one and saving does the same. The defaults are shown to `partition-admin` only, so an operator reads just **Default**. `partition-admin` changes every worker and the defaults, `partition-operator` their own workers.

As long as they differ, what the worker applies stands beside what is set: the number of slots it registered, **Not applied yet** while it holds an earlier revision of the settings, and the reason when it [refused](worker.md#settings-of-the-dispatcher) a value; a refused number of slots stands there with the registered one. While the worker holds an earlier revision, the reason is named as that of earlier settings. The dispatcher is not told the applied value of the other keys, so none is shown. A worker that does not say it follows settings is named as such.

Before anything is saved the app shows the current and the new value and asks. Before a path changes it says that new sessions use the new one and that clones, worktrees and kept branches at the old one are neither moved nor deleted. Before a default changes it names, key by key, the workers it holds for. A value the dispatcher refuses is said at its field, and a change by someone else is shown before you confirm again, as in the other forms. Both pages name the keys that stay in [`worker.yaml`](worker.md#configuration).

#### Add and remove workers

Only `partition-admin` sees and does this, for the workers of every user ([read.md](read.md#add-and-remove-workers)). It does what [`token create` and `token revoke`](store.md) do on `server`, and more for a removal. partition starts and stops no process: you start the worker on its machine.

- **Add worker**, on the page **Add a worker**, asks for the user, who has to exist, and the name. The app shows the token **once**, with the command that puts it into a file at mode 0600, a `worker.yaml` to begin with that has the fingerprint of the dispatcher, and the command that starts the worker. **Done** closes it; the token is kept nowhere in the browser.
- **New token**, on the page of a worker, asks first: the running worker ends at its next request and does not report its sessions. Use it also when the answer with a token was lost.
- **Remove worker**, on the same page, asks first. It revokes the token and takes the worker out of the lists, with its schedule and limit; history and figures stay. A worker with a running session is not removed, and the app names the sessions.

#### Repositories

The page **Repositories** lists those you may see in one table: name, switched on or off, base, user, the labels that are not those of the instance, and what is switched on. The name sorts the table, and the field below it filters by name. In a window of 640 px or less each repository is a block of its own. [Rights](read.md#read-and-change-settings) are those above, and only `partition-admin` adds a repository and changes its base and user. Settings that stay in the file, such as routes, flows and who marks the issues of faults as ready, are not offered ([configuration](configuration.md#settings-in-the-store)).

A row opens the dialog of its repository, by a click, Enter or Space, and closing it puts the focus back on the row. The dialog has an address, such as `/settings/repositories/alice/shop/settings`, so a link and a reload open it. It has the sections **State** with the switch, **Branch and user**, **Labels** (accept, skip and plan label), **Switched on for it** and **Release**. Each section after **State** has its own button and saves its fields together; what you typed in another section stays. When you close a dialog with something typed that is not saved, by its button, Escape, the back button or a link away from the settings, the app asks before it discards it. When a change is still on its way as you close the dialog, the dialog says what became of it when you open it again.

Only `partition-admin` is offered adding and removing.

To add repositories from the web app:

1. On the page **Repositories**, press **Add repositories**. The dialog lists the [repositories your GitHub App can reach](read.md#repositories-the-github-app-can-reach): **Search by name** narrows the list, and you choose one or several. Those partition has are marked `added already` and cannot be chosen; archived ones are marked `archived`. **Read the list again** asks GitHub anew, for example after you installed the app on another repository. A repository that is not listed, or every one when the list cannot be read (the dialog says why), is chosen by writing `owner/name` and pressing **Choose this name**.
2. Give the user whose workers take the jobs, once for all chosen ones; that user has to exist ([step 3](#3-the-user-the-repository-and-the-tokens)). The base branch of each starts with its default branch and can be changed. For a typed name that is not listed, write it.
3. Press **Add the chosen** and confirm. They are added one after the other, and the dialog says what became of each beside its name: added, or why not. A refusal does not stop the others, and what was not added stays chosen. Closing the dialog meanwhile does not stop them either; open it again to see the result.
4. Every added repository starts switched off. On `server`, give the user the grant: `partition user grant <user> <owner/repo>`. For a repository on GitHub, [install your app](github-app.md#create-your-app) on it.
5. In its dialog, change labels, switches and release, and switch it on.

To remove one, open its dialog and press **Remove** at its end. The app says what goes, its [settings](configuration.md#repositories-and-labels), and what stays, such as the repository on GitHub, the events, merged items and figures and the grants, and asks. The dispatcher refuses while the repository is switched on or has an issue, a task or a release in work, and the dialog shows what is still open.

Before a change of user or base, and before switching on or off, the app says what follows and asks. When someone else changed another key meanwhile, your change keeps theirs.

The page **Labels** has the two [labels of the instance](configuration.md#settings-in-the-store): the accept label and the skip labels. Only `partition-admin` sees their values and changes them; anyone else is told so. Each shows what is in force and who changed it last, and is set to the default (`ready`; `interactive` and `needs-decision`) or to labels you write, several separated by commas; **No skip label** skips nothing, which is not the default. Before another accept label is saved, the app says that open issues without it are not accepted any more, and names the repositories with an accept label of their own, which stay as they are. The page also lists, read-only, the labels whose name is fixed (the plan label is the default of a repository) with what each is for. Whatever the accept label is, an issue also needs the [ready mark](#mark-an-issue-as-ready).

### The board

**Board** in the navigation shows the open items by step, in two swimlanes across all columns: **Running** above, the items of which a session holds a lease, and **Waiting** below, every other open item, also one in `checks`, `merge` or `handover`. A lane has its name and the number of its cards, which stay in view while the board scrolls sideways; a lane without a card says so. A cell without a card is a thin line.

There is one column per step that has an item, whose header has the name of the step and both numbers, such as `implement`, `4 running, 13 waiting`. The order comes from the [flows](read.md#flows-and-routes) and versions the items on the board follow; steps of kind `person`, such as `handover`, come last. Several flows are merged: they are taken by name, the latest version first, and a step the earlier ones do not name stands after the step before it in its own flow, before the first step they share if there is none, and at the end if they share none. A step no flow names gets a column before those for a person. As long as the app has no answer of `GET /v1/flows`, the order is `new`, `implement`, `checks`, `review`, `fix`, `repair`, `merge`, then every other step by name, and `handover`.

**Group by** replaces the two lanes with one per **Repository** or per **User**, each with its name as a heading; in a cell the running cards stand above the waiting ones. The choice is in the address (`?group=repo`, `?group=user`).

Below 640 px the board is one list per step, the running cards above the waiting ones, and nothing scrolls sideways; grouped, the lists of each group follow its heading.

A card has number and title, and the repository when more than one is shown and the board is not grouped by it; it opens the [page of the item](#the-page-of-an-item), and the small icon beside it opens the issue on GitHub in a new tab. A running card names its worker and when the session started. A waiting card says [why its job waits](read.md#why-a-job-waits) and since when it is queued; without a job it says what its step waits for, such as the checks, the merge or a person.

In **Running** the first started card is on top, in **Waiting** the one that waits longest, with [high priorities above and low ones below](#priority-in-the-web-app) in each column. The state does not say since when an item without a job waits, so such cards follow those with a job, by repository and number. Merged items get no card, only their count, which as **Merged items** links to the [list of them](#all-items), and so do answered [reports](flow.md#the-report-flow), items whose issue was [closed or taken back](read.md#what-an-item-is) or whose repository is no longer configured. The repository filter narrows cards and all numbers. From 640 px on, many columns scroll sideways inside the board.

### The workers

**Workers** in the navigation shows one card per worker, side by side across the page, one below the other in a narrow window. A card has:

- **one tag** for the health of the worker. The first that applies counts: **Silent** (not heard for two minutes), **At its limit** (an account of it is), **Other version** ([than the dispatcher](read.md#versions)), else **Live**.
- its user, tags, last heartbeat and version; a worker that names no version has **Version unknown**, and a version that differs from that of the dispatcher is said to, whatever the tag is.
- its slots as a bar, filled when in use, outlined when free and dashed when held back, with the three numbers. A [limit](#limit-the-slots-of-a-worker) is named with who decides it, the schedule or a limit set by hand, and until when.
- each account at its limit, with the time it is free again.
- its sessions (issue, role, since when; a session opens the [page of its item](#the-page-of-an-item), the small icon after it the issue on GitHub in a new tab) and the [tasks](flow.md#tasks) that run on it (number, repository, kind, since when).
- each setting it [refused](worker.md#settings-of-the-dispatcher), with the reason.
- **Settings of** the worker, a link to its [page in the settings](#settings), for who may read them: `partition-admin` for every worker, anyone else for their own.

The repository filter narrows the sessions and tasks only; slots stay whole, and the card says how many of them are used outside the filter.

### What the views mean

| View | Means | What helps |
| :-- | :-- | :-- |
| Sign in | you are not signed in | **Sign in** |
| Your session ended | the session at Keycloak is over, or was ended there | **Sign in again** |
| Your account is not linked | the account sees nothing yet; the view shows its id | a person on `server` runs `partition user link <user> <id>`, then **Try again** |
| Nothing here yet | the instance shows you no worker and no item | start a worker, or mark an issue as ready; it appears by itself |
| The dispatcher cannot be reached | no state could be read, or the sign-in does not answer | check that dispatcher and Keycloak run; the app tries again by itself, or **Try now** |

**Connection lost** in the [status bar](#the-status-bar) means that the stream to the dispatcher broke. What you see may be old. The app tries again, with growing waits up to 30 s, and resumes after the last event it got; the mark disappears by itself.

**Not up to date** in the top bar means that the stream is there, but the last read of the state failed, so parts of what you see may be old. The app reads the state again every 15 s while the page is visible; the words disappear with the next read that succeeds.

## Certificates for browsers

A browser cannot pin a fingerprint as a worker does. For the web listener and Keycloak on `server`, partition makes a small CA that each device installs once. Today that serves the [sign-in](#sign-in-keycloak-on-server) on Keycloak's account page, the [web app](#web-app) and the [read side to a signed-in person](read.md#a-signed-in-person); a setup with workers only needs no CA. The certificate of [step 2](#2-certificate-on-server) and the pins of the workers stay as they are.

**Whoever has `ca.key` can pose as `server` on every device that installed the CA.** It stays on `server`, at mode 0600, outside the repository. Never copy it to a device, a commit or an issue.

### Make

On `server`, outside the repository:

```sh
partition cert ca --host <server name>
partition cert server --cert web.crt --key web.key    # the web listener
```

`<server name>` is the one host name or IP address that browsers will use. The CA is limited to it by name constraints and holds for five years; with a host name, that includes the names below it (`x.<server name>`). `cert ca` writes `ca.crt` and `ca.key` and prints the fingerprint of the CA. `cert server` writes a certificate and key for the same name, signed by the CA, valid for a year and never longer than the CA: `server.crt` and `server.key`, or the files of `--cert` and `--key`. The web listener has `web.crt` and `web.key`, as `compose.dispatcher.web.yaml` expects them. Both keys have mode 0600, and neither command overwrites a file. `--ca-cert`, `--ca-key`, `--cert` and `--key` name other files, for example a second certificate for Keycloak:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

### Install the CA on a device

Copy `ca.crt`, never `ca.key`, to the device and compare its fingerprint with the one `cert ca` printed:

```sh
openssl x509 -in ca.crt -noout -fingerprint -sha256
```

`openssl` prints it in upper case with colons and without `sha256:`.

- **macOS** (Safari, Chrome): `security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db ca.crt`
- **Linux, Chrome and Chromium** (needs `certutil`, in `libnss3-tools` or `nss-tools`):

  ```sh
  mkdir -p ~/.pki/nssdb
  certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n partition-ca -i ca.crt
  ```

- **Linux, `curl` and other programs** (Debian, Ubuntu): `sudo cp ca.crt /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates`
- **Firefox** (macOS and Linux): Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import, then trust it for websites.

Restart the browser afterwards.

### Renew

Before the year ends, on `server`, move the old pair aside and make a new one; do the same for each further pair:

```sh
mv web.crt web.crt.old && mv web.key web.key.old
partition cert server --cert web.crt --key web.key
```

Then restart what serves the certificate. The CA is the same, so no device has to be touched. `openssl x509 -in web.crt -noout -enddate` shows when a certificate ends.

The CA itself ends after five years (`openssl x509 -in ca.crt -noout -enddate`). Then, or for another name, remove it from each device, make a new CA and certificates, and install the CA again.

### Remove the CA

On each device, the way it was installed:

- **macOS:**

  ```sh
  security remove-trusted-cert ca.crt
  security delete-certificate -c "partition CA <server name>" ~/Library/Keychains/login.keychain-db
  ```

- **Linux, Chrome and Chromium:** `certutil -d sql:$HOME/.pki/nssdb -D -n partition-ca`
- **Linux, system store:** `sudo rm /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates --fresh`
- **Firefox:** in the same list of authorities, select `partition CA <server name>` and delete it.

On `server`, delete `ca.key`, the server keys and the certificates. If `ca.key` may have leaked, remove the CA from every device at once: no revocation exists.

## Sign-in: Keycloak on server

[Keycloak](https://www.keycloak.org/documentation) is the identity provider of the web app. It runs on `server` beside the store, with the realm `partition` from `deploy/keycloak/realm-partition.json`, in the home LAN only. Dispatcher and workers do not need it: with Keycloak stopped they run as before.

Only the sign-in is reachable: a proxy takes HTTPS and passes `/realms/`, `/resources/` and `/.well-known/`, without the realm `master`. Keycloak publishes no port, no administration console is served, and you administer with `kcadm.sh` inside the container.

### Start

The store of [step 1](#1-database-on-server) has to run. Make the CA and a certificate for Keycloak as under [Certificates for browsers](#certificates-for-browsers), outside the repository:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

Set these in `deploy/.env` (mode 0600, made in step 1). `openssl rand -hex 24` makes a password; use a different one for each.

| Variable | Value |
| :-- | :-- |
| `KEYCLOAK_BIND_ADDRESS` | the private IPv4 address of `server` in the home LAN; any other, also `0.0.0.0`, is refused |
| `KEYCLOAK_HOSTNAME` | the name of `server` that browsers use, the one the CA is limited to |
| `KEYCLOAK_CERT_FILE` | the full path of `keycloak.crt` |
| `KEYCLOAK_KEY_FILE` | the full path of `keycloak.key` |
| `KEYCLOAK_DB_PASSWORD` | the password of the database user `keycloak` |
| `KEYCLOAK_ADMIN_PASSWORD` | the password of the first administrator |
| `PARTITION_WEB_URL` | the address of the web app, `https://<server name>:<port>`, without a path; the sign-in returns there and nowhere else |

Optional are `KEYCLOAK_PORT` (8445), `KEYCLOAK_ADMIN_USER` (`partition-bootstrap-admin`) and `PARTITION_NETWORK`, the network of the project of `compose.yaml` (`deploy_default`; `docker network ls` shows it).

```sh
docker compose -f deploy/compose.keycloak.yaml up -d
docker compose -f deploy/compose.keycloak.yaml logs check keycloak-db keycloak    # when something is wrong
```

Every start first makes the database `keycloak` and its user in the store, if they are missing. That user cannot connect to the database `partition`, and no other user can connect without being granted it. The first start takes about a minute. Then this answers with the issuer `https://<server name>:8445/realms/partition`:

```sh
curl --cacert ca.crt https://<server name>:8445/realms/partition/.well-known/openid-configuration
```

### First administrator

The user of `deploy/.env` is made once, for an empty database. Replace it with a named one. `kcadm.sh` asks for each password, so none goes into the shell history:

```sh
kc() { docker compose -f deploy/compose.keycloak.yaml exec keycloak /opt/keycloak/bin/kcadm.sh "$@"; }
kc config credentials --server http://localhost:8080 --realm master --user partition-bootstrap-admin
kc create users -r master -s username=<admin name> -s enabled=true
kc set-password -r master --username <admin name>
kc add-roles -r master --uusername <admin name> --rolename admin
kc config credentials --server http://localhost:8080 --realm master --user <admin name>
kc get users -r master -q username=partition-bootstrap-admin -q exact=true --fields id
kc delete users/<id of that answer> -r master
```

`KEYCLOAK_ADMIN_PASSWORD` stays in `deploy/.env`, since Compose asks for it; it opens nothing after the user is deleted.

### First account

As the administrator, with `kc` as above. The password is temporary: the person sets their own at the first sign-in, at least 12 characters.

```sh
kc create users -r partition -s username=alice -s enabled=true \
  -s email=alice@example.com -s firstName=Alice -s lastName=Example
kc set-password -r partition --username alice --temporary
kc add-roles -r partition --uusername alice --rolename partition-operator
```

`partition-operator` may [take an item over](read.md#take-an-item-over); `partition-admin` sees the items of all users. An account without a role sees its own items and workers. Five wrong passwords lock an account for a while, longer each time.

The account page is `https://<server name>:8445/realms/partition/account/`; a person on a device with the [CA](#install-the-ca-on-a-device) signs in there.

End the session of `kcadm.sh` when you are done:

```sh
docker compose -f deploy/compose.keycloak.yaml exec keycloak rm -f /opt/keycloak/.keycloak/kcadm.config
```

### Further identity providers

People can sign in with the account of their organization: with Microsoft Entra ID, with another OpenID Connect provider, or with both beside the accounts of Keycloak. The provider is an identity provider of the realm: Keycloak goes on issuing the token, so dispatcher and app stay as they are. Without the settings below the realm is as before and the sign-in page has no further button.

**Register partition at the provider** as a confidential web application with the authorization code flow and this redirect address, `<alias>` being `entra` or `oidc`:

```text
https://<server name>:8445/realms/partition/broker/<alias>/endpoint
```

In Entra ID this is an app registration for accounts of your organization only, with a client secret, and under **Token configuration** the groups claim for the ID token. Choose "Groups assigned to the application": above 200 groups Entra ID leaves them out.

**Put the settings in `deploy/.env`** (mode 0600, outside the repository). Leave the set of a provider you do not use empty.

| Entra ID | Another provider | Value |
| :-- | :-- | :-- |
| `ENTRA_TENANT_ID` | `OIDC_ISSUER` | the id of your tenant (a GUID; `common` is refused), or the issuer address, `https` only, exactly as its discovery document names it |
| `ENTRA_CLIENT_ID` | `OIDC_CLIENT_ID` | the client id of the registration |
| `ENTRA_CLIENT_SECRET` | `OIDC_CLIENT_SECRET` | its secret; in single quotes if it has a `$` |
| `ENTRA_ADMIN_GROUP` | `OIDC_ADMIN_GROUP` | optional: the group that gives `partition-admin`, in Entra ID its object id |
| `ENTRA_OPERATOR_GROUP` | `OIDC_OPERATOR_GROUP` | optional: the group that gives `partition-operator` |
| | `OIDC_CLIENT_AUTH_METHOD` | optional: how the secret is sent to the token address, `client_secret_basic` (the default) or `client_secret_post` if the provider or the registration accepts only that; Entra ID always gets `client_secret_post` |
| | `OIDC_GROUPS_CLAIM` | optional: the claim that lists the groups (`groups`) |
| | `OIDC_SCOPES` | optional: what is asked for (`openid profile email`), with a scope for groups if the provider needs one |
| | `OIDC_NAME` | optional: the name on the button (`Organization`) |

**Apply them**, with Keycloak running, as an [administrator](#first-administrator). This works for a new realm and for one in use:

```sh
docker compose -f deploy/compose.keycloak.yaml run --rm provider <admin name>
```

It asks for the password of the administrator. It refuses incomplete settings, adds or updates the providers, and reads each discovery document, so Keycloak must reach the provider. Running it again changes nothing; accounts, links and sessions stay. Run it again after a change of a setting, for example a renewed secret. Besides the providers it puts into the realm:

- the flow `partition first broker login`: the first sign-in through a provider makes a new account. If an account with the same email or user name exists, the sign-in is refused; accounts are never joined by email. To let such a person in, change or remove one of the two accounts, or [link them by hand](#link-an-account-of-a-provider).
- the role `partition-provider-account` and the flow `partition browser`: an account that signs in through a provider has the role and cannot sign in with a password of Keycloak, even if one is set. So nobody keeps a way in after they left the organization. This also holds for a local account whose owner links it to a provider on the account page.

#### Groups and roles

A named group gives its role at each sign-in through the provider, and who is no longer in it loses the role at the next one. A role of such a group given by hand to an account of the provider is taken away the same way. Without a named group nobody gets a role by signing in, and you give roles with `kc add-roles` as for [any account](#first-account). If you empty a group setting and run the step again, the role goes at each person's next sign-in.

Keycloak asks the provider only at a sign-in. A session lasts up to 10 hours, so a change at the provider can take that long. To end it at once, end the sessions of the account: `kc create users/<id>/logout -r partition`.

#### Link an account of a provider

A sign-in makes an account of the realm, and no user of partition and no link: until a person on `server` [links it](configuration.md#web-app), it sees nothing. **After the first sign-in**, the app shows the id to link.

**Before the first sign-in** works if you know the `sub` the provider will send. Make the account, join it with the provider and link its id:

```sh
kc create users -r partition -s username=<name> -s enabled=true \
  -s email=<email> -s firstName=<first> -s lastName=<last>
kc get users -r partition -q username=<name> -q exact=true --fields id
kc create users/<id>/federated-identity/<alias> -r partition -s userId=<sub> -s userName=<name>
kc add-roles -r partition --uusername <name> --rolename partition-provider-account
partition user link <user> <id>
```

The `sub` of Entra ID differs for every application and the portal does not show it, so link those people after their first sign-in.

#### Switch a provider off

Empty its settings in `deploy/.env`, so the step does not switch it on again, then disable it and end all sessions:

```sh
kc update identity-provider/instances/<alias> -r partition -s enabled=false
kc create logout-all -r partition
```

The button is gone and its accounts cannot sign in. The accounts and their links stay; `enabled=true` brings them back. `kc delete identity-provider/instances/<alias> -r partition` removes the provider for good; delete its accounts too with `kc delete users/<id>`.

#### What only a real tenant can show

The sign-in is tested against a stand-in, the realm `entra-stub` of `deploy/standin/`, which is Keycloak itself. It starts a Keycloak of its own on `127.0.0.1:18480`, is no part of `scripts/verify.sh`, and is never started with the setup for operation:

```sh
PARTITION_STANDIN=1 go test -count=1 -v -run StandIn ./deploy
```

Check these once with your tenant: the redirect address and the consent screen; that the groups claim arrives with object ids; what happens without an `email` claim (Keycloak asks the person for the missing details); conditional access and multi-factor sign-in; and that someone removed from a group loses the role.

### Backup and restore

The database holds the accounts, their password hashes and the signing keys of the realm. Keep a backup at mode 0600, outside the repository:

```sh
(umask 077; docker compose -f deploy/compose.yaml exec -T postgres \
  pg_dump -U partition --format=custom keycloak > keycloak.dump)
```

To restore, also onto a new store:

```sh
docker compose -f deploy/compose.keycloak.yaml stop
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition --if-exists keycloak
docker compose -f deploy/compose.keycloak.yaml up keycloak-db     # the empty database and its user
docker compose -f deploy/compose.yaml exec -T postgres \
  pg_restore -U partition --dbname=keycloak --no-owner --role=keycloak --exit-on-error < keycloak.dump
docker compose -f deploy/compose.keycloak.yaml up -d
```

### Update

Make a backup, read the [upgrading guide](https://www.keycloak.org/docs/latest/upgrading/), then change the image version in `deploy/compose.keycloak.yaml` (or take the repository's) and run `up -d` again. Keycloak migrates its database at the start; going back needs the backup.

After a [renewed certificate](#renew), or a changed `deploy/keycloak/nginx.conf`:

```sh
docker compose -f deploy/compose.keycloak.yaml restart proxy
```

### Change the realm later

The realm file is imported only while the realm does not exist. [Further identity providers](#further-identity-providers) have a step of their own. A change of the file, or of `PARTITION_WEB_URL`, changes nothing by itself. Make the change with `kc`, for example a new address of the web app:

```sh
kc get clients -r partition -q clientId=partition-web --fields id
kc update clients/<id of that answer> -r partition \
  -s 'redirectUris=["https://<server name>:<port>/"]' -s 'webOrigins=["https://<server name>:<port>"]'
```

Or import the file anew. **This removes every account of the realm**; new accounts also have new ids.

```sh
kc delete realms/partition
docker compose -f deploy/compose.keycloak.yaml up -d --force-recreate keycloak
```

A new `KEYCLOAK_DB_PASSWORD` in `deploy/.env` does not change the database user. Set the same one there with `docker compose -f deploy/compose.yaml exec postgres psql -U partition -c '\password keycloak'`, then run `up -d`.

### Stop and removal of Keycloak

```sh
docker compose -f deploy/compose.keycloak.yaml stop    # accounts stay
docker compose -f deploy/compose.keycloak.yaml down    # containers only, the database stays
```

To remove it for good, after `down` and while the store runs; all accounts are lost:

```sh
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition keycloak
docker compose -f deploy/compose.yaml exec -T postgres dropuser -U partition keycloak
```

Compose needs the values of `deploy/.env` for `stop` and `down`, so delete that file afterwards, with `keycloak.crt` and `keycloak.key`. Run `down` before you run `down` on the store, whose network Keycloak uses. After a reboot Keycloak stays stopped until you start it again, unless you added the [restart policies](#run-as-services).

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

The command is refused, with the reason, when a merge of the item was asked for, also one a pause holds back, since a merge is not stopped; for an item of another user, one that is handed over, merged or closed, a task or a release, and an item that started before `default` v7 or is on the flow `draft`. A second call says that the item is taken over already. An item that was given back, or whose issue was accepted again, while the dispatcher has not taken that yet, is refused too: ask again once it is in work. To give it back, [`partition item resume`](#give-a-handed-over-item-back).

A signed-in person can do the same through the web listener, with the role `partition-operator` ([the call and the roles](read.md#take-an-item-over)); the event then says `"via":"web"`.

## Give a handed-over item back

An item with the label `agent:handover` waits for a person ([handover](../GLOSSARY.md#handover); the web app says **Needs you**). [When an item is handed to you](handover.md) says how to read why, what to do for each reason and the other ways out. To [give it back](../GLOSSARY.md#give-back) to partition, on `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition item resume <user> <owner/repo#n>
```

The running dispatcher goes on with a review of the current head and merges it when the review approves, with a new budget. Without an open pull request it starts again with an implement session. Items that started before `default` v3 cannot be given back, nor can items of the flow `draft`, whose handover is final. An item whose issue was taken back is not given back but accepted again: with `default` v4 it then starts anew by itself. The command is also refused for an item that is not handed over, is merged, still has a session running, or whose repository the user has no grant for.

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

The issue is built again only after you marked it as ready again (`partition issue ready`). The item then starts anew, with new budgets. Its branch is `agent/<n>-delivery` again: when GitHub did not delete that branch with the merge, delete it before you mark the issue as ready, else the session starts from the old commits.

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

While paused:

- no job is given out, and no merge is asked for or done: an approved item waits;
- running sessions end as usual, with their heartbeats and results;
- events and new issues come in, and their sessions wait in the queue;
- [the conflicts of release pull requests](github-app.md#conflicts-of-release-pull-requests) are not read; they are recorded after the pause, and no [session that resolves one](flow.md#a-conflicting-release-pull-request) is started;
- no timer of a flow fires. A timer that was due fires after the pause;
- the paused time does not count against a wait of a flow, for checks or for a red base: its end moves by the length of the pause, so no wait ends in a handover because of it.

A merge call that was already on its way to GitHub when the pause began still ends.

A pause lasts until its `unpause`, also over a restart of the dispatcher. [`partition status`](#read-the-state) shows it with its reason, since when and who asked, and a waiting job names `paused` as its reason. The web app [shows it on every page, and sets and lifts it](#pause-and-unpause-in-the-web-app). A second `pause` or `unpause` changes nothing; a new reason needs `unpause` first. The instance and each repository have their own pause: `partition unpause` without `--repo` ends the one of the instance only, and names the repositories that stay paused.

## Priority of an issue

An issue that cannot wait is given the priority high, one that can is given low, while partition runs. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition priority owner/repo#12 high
partition priority owner/repo#12 normal
partition priority
```

The [web app](#priority-in-the-web-app) sets it too. It counts from the next claim on, without a restart, for an item, for an issue that waits for a blocker and for one that is not accepted yet; the command says which of the last two it is. It changes the order only: no running session is stopped, and tags, slots, limits, pauses and the cost limit hold as before.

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
- `--until <time>`, a later time in the forms [`report`](#report) takes, ends the limit by itself. A new number replaces the limit, with its end or without one.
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

## Start a task

A [task](flow.md#tasks) is a session that delivers no issue. On `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition task start answer acme/website
partition task start answer acme/website --cause 4f2a9c1
```

The running dispatcher goes on with it, and a worker of the repository's user takes it like any session. The same `--cause` starts one task; without one, the task of that kind and repository that has not ended is returned instead of a second one (of [`refine`](#refine-an-issue) the task of the same issue). A task of a repository that the [store does not hold](configuration.md#repositories-and-labels) ends as `failed`. [`partition status`](#read-the-state) lists the tasks, and the answer of `answer` is the summary of its `job.result`.

`--needs <tag>` names a tag the worker must have, such as `browser`, as the label `needs:<tag>` does for an issue; give it once per tag. When no worker of a user of the repository has all of them, the command says that the task waits.

### Observe a period

```sh
partition task start observe acme/website --since 2026-12-16
partition task show 'acme/website#task-12'
```

An [`observe`](flow.md#observing-a-period) task looks at the time from `--since` to now and returns a report of at most 3 entries. The session writes nothing to GitHub. With `--proposals` on for the repository the dispatcher writes each entry as an [issue that is not marked as ready](flow.md#proposals-from-a-report): read it, then mark it ready or close it (as not planned to decline it). With 10 open proposals of the repository, those of project reviews not counted, no observation starts, and the command says so. The same setting makes each confirmed finding of a [report](flow.md#findings-of-a-report) such an issue; over the limit of 10 the least severe are left out. `task show` prints the report of an ended task, with the refused entries (and that of a [`project-review`](#review-a-project) or a [`refine`](#refine-an-issue) task); for another kind it prints the verdict and findings.

One such task runs per repository at a time and one in 24 hours; a second start says when the next is possible. After a run that cost more than 5 USD, or while the runs of 7 days cost more than 20 USD ([settings](configuration.md#tasks)), a start needs `--allow-cost`. A worker of an earlier version ends the session as `failed` with the reason that it does not know the result schema; such a run counts for the day, so [update the workers](#with-partition-update) first.

### Learn from findings

```sh
partition task start learn acme/website
partition task start learn acme/website --since 2026-12-01
partition task show 'acme/website#task-13'
```

A [`learn`](flow.md#learning-from-findings) task reads the review findings since `--since` and proposes rules for those that come back. Without `--since` the period starts where the last `learn` task of the repository that ended `done` started, else 7 days ago. The session changes nothing. The dispatcher writes at most 5 proposals as [issues that are not marked as ready](flow.md#learning-from-findings): read each, then mark it ready or close it (as not planned to decline it). Putting an accepted one into effect is an ordinary issue. A worker of an earlier version ends the session as `failed`, so [update the workers](#with-partition-update) first.

### Refine an issue

```sh
partition task start refine acme/website --issue 12
partition task show 'acme/website#task-15'
```

A [`refine`](flow.md#refining-an-issue) task compares issue 12 with the code of the base and returns the verdict `fine`, `changed` or `questions` with a title, a complete body, blockers, size and, when needed, a split and questions. It writes nothing to GitHub: take over what you want by hand. `task show` prints the whole result. Without `--cause` a second start for the same issue returns the task that has not ended; another issue gets a task of its own. [Update the workers](#with-partition-update) first: one of an earlier version ends the session as `failed`.

### Refine several issues

```sh
partition settings repo set acme/website --refine-issues --by alice
partition refine start acme/website
partition refine start acme/website --issue 12 --issue 14
partition refine show acme/website
partition refine discard acme/website
```

`refine start` begins a [refine run](flow.md#refine-runs) with the open PBIs and bugs that have the label `partition:refine`, or with the named issues, and prints what it took and what it left out, with the reason. It needs `PARTITION_DATABASE_URL` and your GitHub login (`GH_TOKEN` or `gh auth login`); the running dispatcher starts the tasks. `refine show` prints the open run with the state of each issue, and when the next run [starts by itself](flow.md#runs-that-start-by-themselves) or why none does; `partition task show` prints the result of one task. When all tasks have ended, the dispatcher writes the results and questions into one [collecting issue](github-app.md#the-collecting-issue), and `refine show` names it. Answer its questions in a comment there, in your own words; a session [works the answers in](flow.md#answers-in-the-collecting-issue) about 2 minutes after your last one. `refine discard` ends the run, so that a new one can start.

### Review a project

```sh
partition task start project-review acme/website
partition task start project-review acme/website acme/shop
partition task show 'acme/website#task-14'
```

A [`project-review`](flow.md#reviewing-a-project) task reviews the repository as a project: its state, gaps, improvements and what comparable projects offer. A second session checks the findings. The command reads the open issues and those closed as not planned, so it needs a login to GitHub as [`issue ready`](commands.md#partition-issue-ready) does. The sessions change nothing and write nothing to GitHub. `task show` prints the report; a finding marked as a security flaw is printed there and nowhere else but in the log, so treat the output as you would the flaw. With `--proposals` on for the repository each confirmed finding of a review that ended `done` also becomes a [proposed issue](flow.md#findings-of-a-project-review). [Update the workers](#with-partition-update) first: one of an earlier version ends the session as `failed`.

The command takes several repositories and starts one task for each, naming it. A repository that is refused is named with the reason and does not stop the others; the exit code is then 1. `--cause`, `--needs` and `--allow-cost` hold for each of them.

One review runs per repository at a time. After a run that cost more than 25 USD, or while the runs of 7 days cost more than 100 USD in a repository, a start there needs `--allow-cost` ([settings](configuration.md#tasks)). A dropped task is no run.

#### Review on a rhythm

Instead of by hand, the dispatcher starts the review of a repository [every few weeks](configuration.md#rhythm-of-project-reviews), for [the reasons and limits](flow.md#reviews-on-a-rhythm) of a start. `partition settings repo show` says for each when the next one is due, in the time zone of the rhythm, and why none starts; the dialog of the repository in the web app says the same. A time in the past means that it is due and held back.

```text
acme/website: on {…}
  project-review every 4 weeks: next due 2027-01-22 02:00 CET; none starts: the instance is paused
```

### Try out the merged result

Items are checked one by one. An `acceptance` task builds the head of the base and uses the product as a user would:

```sh
partition task start acceptance acme/website --needs browser
partition task start acceptance acme/website --since 4f2a9c1
partition task start acceptance acme/website --since 2026-12-22T08:00
```

The session is given the items merged since a point, by partition or by hand, with their numbers and titles; merges that were [taken back](#take-a-merge-back) are left out. `--since` names that point:

| `--since` | Items merged |
| :-- | :-- |
| a time: a day or a minute in UTC, or RFC 3339 | at or after it |
| a commit, at least 7 characters of its id | after it was committed; the command reads it from GitHub with your `gh` login (or `GH_TOKEN`) |
| not given | since the last `acceptance` task of the repository that ended as `done` was started, else in the last 7 days |

How the product is built and started belongs to its repository: the session reads the `AGENTS.md` there, and uses a local, throwaway setup only. The session runs on the machine of the worker with its login, so it is that login that writes.

What it writes:

- per fault one issue with the label `bug` and neither a ready mark nor the accept label, with the steps, what was expected, what happened, the commit and, when it is known, [`Caused by: #<item>`](#name-the-cause-of-a-bug); a fault that has an open issue gets a comment there;
- the summary of its `job.result`: for each item and for the main path works, does not work or could not be tried, and why.

It changes no code, pushes nothing and sets no other label. What it started is stopped with it, as for every session. As with every kind, the same `--cause` starts one task, and without one an unfinished `acceptance` task of the repository is returned: its items are those it was started with.

## The gate

The checks of this repository are one script, for a person, a session and CI:

```sh
scripts/verify.sh --changed     # what your change reaches; run it before a commit
scripts/verify.sh               # everything, with PARTITION_TEST_FULL=1
```

`--changed` takes the difference to the merge base with `origin/release/next`, or to a commit you name after it, uncommitted files included, and prints what it runs, what it leaves out and why. `go vet` and `gofmt` always cover the whole repository. A changed Go package is tested with every package that depends on it; [`scripts/changed-paths.json`](../scripts/changed-paths.json) holds the rules for what Go does not see, such as `web/`, `deploy/` and documents, each with its reason. In doubt everything runs.

In CI a pull request into `release/next` and a push to it run what they reach, with the selection and its rules taken from the base commit. Everything runs for a pull request into `main`, for a [release](#releases) and for a [candidate](#a-release-candidate). The check is named `verify` in every case.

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
- **`status`** shows the step, the commit, the items, the candidate (its version, or the commit without `--candidate-workflow`), the link (the run while it builds, then the pre-release or the run that holds the artifact) and what the release waits for, or why the last one ended. A release in `building` that waits for a start names what failed, such as the missing right Actions: write. A run that fails, takes longer than 60 minutes or succeeds without a candidate ends the release as `failed`, with the link. A release in `testing` names the task that tries the candidate; the summary then says what was tried. A release in `asking` says why it asks. A release in `fixing` waits for the fault issues it names: read each, then mark it as ready (`partition issue ready`), merge a fix yourself, or close it without a merge to set the fault aside for this release; a handed-over one is marked. When all are merged or closed the next candidate is built by itself. A release in `preparing` makes the branch and the pull request into the default branch and waits for its checks; `status` shows the link. One in `approval` waits for you, with the items, what was tried, what could not be and the faults set aside. One in `merging` has asked for the merge. One in `releasing` is merged and follows the run of the workflow of `--release-workflow`; `status` shows that run, and after a success the version and link. When the run fails, does not appear within 10 minutes or does not finish within 60, the release asks you, with the failed job and its link: run it again on GitHub (partition follows by itself), or end the release with `stop`. partition starts and cancels no run.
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

On `server`, with `PARTITION_DATABASE_URL` set. It only reads, so it can run at any time:

```sh
partition report --since 2026-12-22 --until 2026-12-22T18:00 --repo acme/website
```

A time is a day or a minute in UTC, or RFC 3339 with an offset. Without `--until` the period ends now, without `--repo` it has every repository. The default is Markdown for a finding of the [research log](research-log/); `--format json` gives the data.

- **Red bases.** A table names each repository whose base was red in the period: how often, also a red that began before it, how long, and whether it is red at the end. The time runs from when the reader saw it turn red to when it saw it green ([github-app.md](github-app.md#the-base)). No table means no base was seen red; in JSON it is `bases`.
- **Flaky checks.** A table names each check that failed and later passed on the same commit in the period, with its repository, the number of commits and the fix sessions of the period that started for the item while such a head was red: work for a head that later passed unchanged. In JSON it is `flaky_checks`. No table means none was seen, not that no check is flaky: only a check that somebody ran again shows it ([github-app.md](github-app.md#flaky-checks)).
- **Faults that got through.** Of the items merged in the period, by partition or by hand: the faults per merged item, the share of items with a fault and the median time from merge to the creation of the bug issue. A fault is one bug issue that [names](#name-the-cause-of-a-bug) one such item; it counts whenever the bug issue was created, also after the period, so **later periods can still get faults and a young period looks better than it is**. Bug issues created in the period without a cause, or with a number that is no merged item of the repository (*unknown*), are listed apart. Only what somebody wrote down is found. In JSON it is `defects`.
- **Review findings.** A table names per [kind](protocol.md#kind-of-a-finding) what the reviews that ended in the period found: the findings, the repeated ones, the items with one, the findings per merged item and links to the 3 items with the most. A finding is *repeated*, and not counted as new, when the review of the item before it, also one before the period, had one with the same path and kind; without a path or with the kind `unknown` it is always new. Per merged item counts the new findings in the period of the items merged in it, divided by their number, as review rounds do. A finding without a kind, such as one of a review before [kinds](protocol.md#kind-of-a-finding) were asked for, is `unknown`. No table means no finding. In JSON it is `findings.kinds`.
- **`--findings`** adds every finding of the period: item, pull request, commit, kind, whether it is repeated, path and text; in JSON `findings.list`. The text is what the session wrote.
- **Releases.** A table names each release that was open in the period: its step at the end of the period, the version, the number of items, candidates and faults found (the fault issues of its tests) and, once released, the time from the request to the release. Items, candidates, faults and version are those of the release when the report is made. In JSON it is `releases`.
- **Tasks.** A table of their own names per kind the sessions, their cost, lease losses and stopped sessions, and the tasks done, failed, dropped and open at the end; in JSON it is `tasks`. The items and totals count no task; the figures per worker do.
- **Times.** Accepted to merged is the whole time, also when the item was accepted before the period. It is split at the start of the first session after that acceptance: *waited for start* before it, *from start to merged* after it (`waited_for_start_seconds` and `start_to_merged_seconds` of an item, and their medians in the totals). The two add up for each item, their medians do not. An item merged by hand or without such a session has neither. Time behind a blocker is before the acceptance and in none of the three. Working is the time with a session, waiting the time without one; both are cut to the period, and the time with a person is in neither.
- **Parts.** Where the time from accepted to merged went, for each item partition merged in the period that had a session after its acceptance; an item merged by hand or without one has no parts and counts in none of the figures below. No two parts overlap, and for an item they add up to its accepted to merged (`parts` of an item, `null` without):

  | Part | What it is | Field of `parts` of an item | `part` in the totals |
  | :-- | :-- | :-- | :-- |
  | Waiting for the first session | From the acceptance to the start of the first session: the same as *waited for start*. Whatever else happened in this time is in it. | `waited_for_first_session_seconds` | `waited_for_first_session` |
  | Sessions, per role | The sessions from their lease to their result, their lost lease or their cancelling. | `session_seconds`, by role | `session`, with `role` |
  | Waiting for a worker, per role | After the first session started: from when a job of the role was asked for until a worker took it, or until it was dropped. | `waited_for_worker_seconds`, by role | `waited_for_worker`, with `role` |
  | Handed over to a person | After the first session started, the time with a person and without a session, also with a job that waits. | `handed_over_seconds` | `handed_over` |
  | Without a job or session | The rest, such as the wait for the checks and the merge. | `no_job_seconds` | `no_job` |

  The totals have `items_with_parts`, the number of these items, and in `parts` for each part `mean_seconds` and `median_seconds` over them and `share`, between 0 and 1, of the part in the sum of all parts. An item without a part counts with 0 in it. The roles listed are implement, review and fix, and every other role with time in a part. `session_minutes_per_merged_item` is the minutes of these sessions divided by `items_with_parts`, and `session_minutes_per_merged_item_by_role` the same by role. Without such an item the three are `null`. In Markdown one table lists the parts, and the figures have the session minutes.
- **Command time.** Per role, how long the shell commands of the sessions ran ([protocol.md](protocol.md#result)): the mean command time per session, the mean duration of the same sessions and the share of the command time in it. It is of the ended sessions of issues that started in the period, and of those only of the ones that reported the figure; the number of the others, such as sessions that were lost or ran on a worker of an older version, is named and they are never counted as 0. Without one that reported it, the means and the share are unknown. In JSON it is `command_time`, one entry per role with `role`, `sessions` (that reported it), `sessions_without_command_time`, `mean_duration_seconds`, `mean_command_seconds` and `command_share`, between 0 and 1. In Markdown a table lists the roles; no table means no such session ended.
- **Sessions** count in the period they started in. A review round is a review that ended with a verdict. A conflict is one the dispatcher found before a review or at a merge. Conflicts per merged item are those in the period of the items merged in it, divided by their number (`conflicts_per_merged_item`).
- **Repair sessions** are part of the sessions, and their cost is part of the cost. One gave the item back when the item went on after it instead of going to a person.
- **Merged by hand** is an item partition did not merge itself, also one that was handed over before.
- **Closed** is a handed-over item whose issue was closed; its handovers count as before. A merge a person made of its pull request counts as merged by hand, whether it came before or after the close.
- **Workers.** Busy is the time of all sessions together, active the time from the first to the last. Busy by active is the average number of sessions at a time. The slots are those of the last registration, not those of the period.
- **Cost** is what the harness reported. A session that was stopped or lost, or ran before the worker reported it, is counted as unknown, never as free, so the sum is a lower bound.
- **Double takes** are two leases of one item at the same time. The store rules them out; the report checks it.

### By flow version or model

`--by flow` and `--by model` add the figures of groups to the report; all other figures stay. A group counts no task.

```sh
partition report --since 2026-12-15 --by model
```

**`--by flow`** has one row per flow and version. The flow of an item is the one it is on when the report is made; an item of which none is stored is of the flow `unknown`. The items of a group are those in work in the period, without the ones merged before it.

- **Review rounds per item** and **handover rate** are of all these items: the review rounds in the period, and the share of items handed over in it, divided by their number.
- **Faults after the merge** are the [faults](#name-the-cause-of-a-bug) of the items merged in the period, also of a merge taken back since; per merged item they are divided by these merges.
- **Cost per merged item** is that of the sessions of the period of the merged items, divided by their number, with the number of sessions it is known for.

**`--by model`** has one row per role and model, with the tiers of the jobs. It counts the ended sessions of issues that started in the period; a running one has not reported what it used.

- A session that used two models counts for each with its own tokens and cost, and with its whole duration.
- A session that reported no model is of the model `unknown`.
- **Cost, tokens and duration** are sums of what is known. The sessions missing in a sum are named, never counted as 0; for tokens each of the four counts names its own, as a session can know one and not another (a stopped one has no output tokens).
- **Approved at the first round** is, for reviews, of the reviews that were the first of their item to give a verdict, the share that approved.

In JSON the report has `groups`, with `by` (`flow` or `model`) and the list `flows` or `models`:

| List | Fields of an entry |
| :-- | :-- |
| `flows` | `flow`, `version`, `items`, `merged_items`, `review_rounds_per_item`, `handover_rate`, `faults_after_merge`, `faults_per_merged_item`, `cost_usd_per_merged_item`, `cost_per_merged_item_coverage` (`known_sessions`, `sessions`) |
| `models` | `role`, `model`, `tiers`, `sessions`, `cost_usd`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens`, `duration_seconds`, `sessions_without_cost`, `sessions_without_input_tokens`, `sessions_without_output_tokens`, `sessions_without_cache_read_tokens`, `sessions_without_cache_write_tokens`, `sessions_without_duration`, `first_round_approval_share`; for reviews also `first_round_reviews` and `first_round_approvals` |

Shares are between 0 and 1. A figure that is not known is `null`.

With `--compare`, each period has its own `groups` (absent for a period without data), and `group_differences` has `by` and `flows` or `models`: one entry per group of either period, with `flow` and `version` or `role` and `model`, and after less before of `items`, `merged_items`, `review_rounds_per_item`, `handover_rate`, `faults_after_merge`, `faults_per_merged_item` and `cost_usd_per_merged_item`, or of `sessions`, `cost_usd`, the four token counts, `duration_seconds` and `first_round_approval_share`. A group that a known period lacks has 0 items or sessions there, and its other figures are unknown. In Markdown a table lists each group with its figures before, after and the difference.

### Compare two periods

`--compare <start>` adds a second period and shows both beside each other, with the difference. It is as long as the first one; `--compare-until <end>` gives it another length. Periods must not overlap; one may end where the other starts. `--repo` and `--format` work as above.

Before and after an update: you updated `server` and the workers on 2026-12-15 at 08:00 UTC, and a week has passed.

```sh
partition report --since 2026-12-15T08:00 --until 2026-12-22T08:00 --compare 2026-12-08T08:00
```

The earlier period is shown as *Before*, the later one as *After*, whichever option named it, and the difference is after less before.

- **Per merged item.** Periods differ in size and in work, so compare the figures per merged item. They are of the items merged in the period, by partition or by hand: the sessions and review rounds in the period of those items, their conflicts and cost, and the handovers, lost leases and faults of the period, each divided by their number. The median time from accepted to merged, and those waited for start and from start to merged, are of the items partition merged.
- **Parts and session minutes.** One table shows mean, median and share of every [part](#report) for both periods with the difference, that of the shares in points; another the session minutes per merged item with parts, in all and by role. A role that a known period lacks has 0 there. A period without an item with parts is unknown. In JSON they are `parts`, `session_minutes_per_merged_item` and `session_minutes_per_merged_item_by_role` of each period and of `difference`.
- **Command time** is shown per role for both periods with the difference, that of the share in points. A role that a known period lacks has 0 sessions there, and its means and share are unknown. In JSON it is `command_time` of each period and of `difference`.
- **Handovers** are listed by their reason, with the number in each period.
- **Review findings** are shown per kind for both periods, with the difference of the findings per merged item, so that one sees whether a kind became rarer. A kind not found in a known period is 0 there. In JSON it is `findings` of each period and `finding_differences`; with `--findings` the list of each period is `finding_list`.
- **Cost** says for how many of the ended sessions it is known; the sum is a lower bound.
- **Unknown** is a figure without data in a period, never 0: all of them when the period has no event and no session, those per merged item when nothing was merged. The difference is then unknown too (`null` in JSON).
- With fewer than 10 merged items in a period the report says that the figures say little (`says_little`). It does not judge whether a difference is chance.
- Faults can still be added to a period later, so the *After* period looks better than it is.

### Counted figures

A figure without data in the period is shown as `missing` (`null` in JSON), never as 0.

| Figure | How to read it | JSON field |
| :-- | :-- | :-- |
| Events by source and type | Every event of the period. With `--repo`, those of its items and of the repository itself. | `events` |
| Refused results of lost leases | Results that came after their lease had expired. A result resent after it was taken is not one. It is missing only when the period has no event at all. | `refused_results_of_lost_leases` |
| From a GitHub event as read to the lease | Median and maximum over the sessions started in the period that an event of GitHub caused, directly or through a read of the pull request, a merge or a claim. It begins when the event was read, not when GitHub changed: the interval of the reader is not in it. It has the time in the queue. A session that follows from the result of another one or from a timer is not counted, nor is one whose job was made before this was recorded. | `github_event_to_lease` |
| Calls of the dispatcher | Per route and token, with those answered `304`. Always of all repositories. The dispatcher records them once an hour and when it stops, so the time they cover, which the report names, can begin before the period and end after it, and lacks what a killed dispatcher had not recorded. | `dispatcher_calls` |
| Quota per window | The greatest `used` that workers read before each `reset` of `core` and `graphql`: everything the login used, also what is not of partition, and always of all repositories. Windows are not added up over workers, as all machines share the login. A window of 2,500 or more is marked (`high`). One marked *seen in part* (`partial`) reaches out of the period or was not read in its last 6 minutes, so more may have been used. No session, no reading: then partition uses nothing of the quota. A reading that saw nothing used opens no window. | `quota` |

The quota readings of a worker and the calls of a dispatcher are in the report only once both run a version that records them.

## Stop

What [runs as services](#run-as-services) is stopped as described there. What you started by hand:

1. Ctrl-C in each worker terminal. Running sessions get their `grace` time (10 minutes by default), then they are stopped and reported.
2. Ctrl-C in the dispatcher terminal.
3. Keycloak, if it runs: `docker compose -f deploy/compose.keycloak.yaml stop`.
4. The database: `docker compose -f deploy/compose.yaml stop`. The data stays.
5. The log viewer, if it runs: `docker compose -f deploy/compose.logs.yaml stop`.

No ingress runs, so there is nothing else to stop. Once an ingress is opened by hand, its stop is part of this list.

## Remove

Only when you no longer need the running setup. Remove the [log viewer](#stop-and-removal) and [Keycloak](#stop-and-removal-of-keycloak) first, while `deploy/.env` still exists.

```sh
partition token revoke alice server
partition token revoke alice laptop
partition token revoke-read alice
docker compose -f deploy/compose.yaml down              # containers only, the data stays
docker compose -f deploy/compose.yaml down --volumes    # also the database volume: all events are lost
```

Then, on each machine:

- remove the worktrees the workers made, `partition-<job>-<lease>` under `worktree_dir` of each clone (`git worktree list` in the clone shows them). A worktree that holds commits no remote has is kept by the worker; `partition worker kept list --config worker.yaml` shows these with their [kept branches](worker.md#kept-branches), and `partition worker kept remove` removes them once you have decided about each one;
- remove the [CA of the browsers](#remove-the-ca) from each device that installed it, and delete `ca.key` and the server keys;
- delete the token files, `dispatcher.key`, `deploy/.env`, `partition.yaml` and `worker.yaml` once they hold nothing you need.

Revoking a token stops it at once; the worker holding it cannot pull jobs again.
