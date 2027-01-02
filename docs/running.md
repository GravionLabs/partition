# Running the dispatcher and the workers

From nothing to a running dispatcher with workers, and back. For the short way to a first merged issue on one machine, follow the [quick start](quick-start.md). [commands.md](commands.md) lists every command.

You start everything by hand: nothing of partition starts by itself, also not after a reboot. Once it works, you can [run it as services](services.md#run-as-services).

## Prerequisites

There are two roles: one dispatcher host and any number of worker machines. The dispatcher host can run a worker too.

| Role | System | Tools |
| :-- | :-- | :-- |
| the dispatcher host | Linux | Docker with Compose, the `partition` binary; with a worker on it, also the tools of a worker machine |
| a worker machine | Linux or macOS | the `partition` binary, `git`, `gh` logged in, `claude` logged in |

Reachability:

- Each worker reaches the dispatcher over HTTPS, on the one address and port it listens on (`8443` here).
- The dispatcher reads GitHub itself. GitHub need not reach it: no webhook endpoint or secret, and no open port: it is reader only.

With `github.reader: pinax` ([configuration.md](configuration.md)), the dispatcher also needs `pinax` 0.13.0 or newer on its `PATH`. [pinax](https://github.com/GravionLabs/pinax) keeps a local copy of GitHub issues ([releases](https://github.com/GravionLabs/pinax/releases); check with `pinax --version`). Without it the reader logs a warning and reads with REST.

Install the binary once on each machine, [from a release](#install-from-a-release) or from the repository:

```sh
go build -o partition ./cmd/partition
```

A build needs Go 1.27.5 or newer, which an older Go downloads. A binary built without the web app says on its start page that the app is missing.

Keep your working files (`deploy/.env`, certificate, keys, token files, `partition.yaml`, the worker configurations) outside the repository, or in a directory git ignores. Never commit a token or key file. The commands of this guide run in the directory that holds `deploy/` and these files.

## A demo

One command shows the web app with invented data, without a GitHub App, an identity provider or any account:

```sh
scripts/demo.sh
```

- **Needs** Docker with Compose, Go, Node.js with npm, and Bash.
- **Does** build the web app and the [image](container.md#build-the-image) from the clone, start Postgres, Keycloak, the dispatcher and a proxy, and load data with [`partition demo load`](commands.md#set-up).
- **Prints** `https://localhost:8449`, the user `demo` and its password. It asks for no [second factor](web-setup.md#second-factor), unlike a setup for operation.
- **Warns** in the browser once: the certificate is self-signed. Passwords and certificates are made at the first start and stay in volumes of the demo.

It shows one moment, with items, tasks, workers, releases and figures in their various states, and times relative to its first start. No name in it is real. No session runs, and nothing is read from or written to GitHub.

**The demo is not for operation.** Do not put real data into it: its passwords are printed, and its workers and sessions are invented.

It is the Compose project `partition-demo`, apart from any instance on the machine. Only its proxy publishes a port, on loopback. `PARTITION_DEMO_PORT` sets another one, for a new demo only; set it at every start.

```sh
scripts/demo.sh stop             # keeps the data; scripts/demo.sh starts it again
scripts/demo.sh down --volumes   # removes containers, networks and volumes
```

### Pictures of the web app

`scripts/screenshots.sh` takes pictures from a demo of its own into `docs/images/`, which git ignores. No picture is committed, and a running demo is not touched.

```sh
scripts/screenshots.sh                   # all pages and the diagrams
scripts/screenshots.sh board settings    # these pages only
scripts/screenshots.sh help              # the names of all pictures
```

It needs what the demo needs, Go and Chrome (`PARTITION_CHROME` names another one).

| About | What holds |
| :-- | :-- |
| variants | light and dark, 1280 and 400 pixels, twice the density; `item-flow` narrow shows the timeline, as below 48rem there is no flow diagram |
| names | an unknown one fails before the demo starts; a test checks they cover every route; a new page adds `deploy/page_<name>_test.go` with its picture names and demo check |
| `control-room-empty` | a new instance: the browser empties what the page reads |
| a failure | `docs/images/` stays; the output has open and failed requests (UTC) and 200 log lines per container, without passwords, tokens and queries |
| same times | `en-US` ([regional format](web-app.md#web-app)), UTC, a fixed clock (`PARTITION_DEMO_CLOCK`, [variables](environment.md)); no gate compares pictures |

After a change of `web/` or `internal/demo/`, take the pages whose look changed and look at them.

A release attaches its pictures to itself as `partition-pictures-<version>.tar.gz` with a `.sha256`. If that fails, its run fails or warns, with the release already published. The website publishes the newest such set below `https://gravionlabs.github.io/partition/pictures/`; builds without one use placeholders.

### Review of the web app

`scripts/ui-review.mjs [<page>...]` measures pages of the web app for a review of its look. The pages are those of the pictures.

Run `(cd web && npm ci)` once. Without names it takes all pages; `--list` names them. It needs what the pictures need; Playwright (`playwright-core`, a development dependency in `web/`) drives Chrome. It measures contrast, text size, click targets, cut off text and axe-core findings, light and dark, as operator and admin.

The results go to a new temporary folder, or to `PARTITION_UI_REVIEW_DIR` outside the tree. All pages take about a minute and a half at most. It is no part of the gate or CI. The skill [ui-review](../.agents/skills/ui-review/SKILL.md) says when to run it and what to do with findings.

### Diagrams of the architecture page

Each diagram of [the design](architecture.md) is a file `docs/diagrams/<name>.uml.yaml`; no picture of it is committed. To change one:

1. Edit its file. The `position` of an element places it by hand, where the automatic layout crosses lines or hides labels.
2. Change the numbered messages of a sequence diagram on the page too; a test compares the two.
3. Run `scripts/diagrams.sh` and look at the pictures in `docs/images/`, light and dark.
4. Show them in the pull request. A new diagram needs links to `diagram-<name>-light.png` and `diagram-<name>-dark.png` on the page.

The script needs Node.js 22.17 or newer, `curl`, `tar` and `sha256sum`. It downloads the drawing tool into a temporary folder, checks its SHA-256 and installs nothing. An error of the tool fails the run; a warning does not.

## Not built yet

This is the one place that names what partition does not do yet, with the issue where there is one.

| What | Today | Issue |
| :-- | :-- | :-- |
| The web app reached from outside a private network, and a guide for it | the dispatcher, the sign-in and the web app are set up for a private network; webhooks need no open port, as the [delivery log](github-app.md#the-delivery-log) brings them | [#547](https://github.com/GravionLabs/partition/issues/547) |
| Flows as a subprocess, gates that are scripts | flows and gates are Go in the binary | none |
| Other found faults, and improvements, without a ready mark by a person, within limits | a person marks them as ready, also [proposals](flow.md#proposals-from-a-report) and the [faults of a candidate](flow.md#faults-and-the-loop); partition releases only the [repair of a red base](flow.md#the-dispatcher-releases-the-repair), where that is switched on | none |
| Accepted lessons reach later sessions | a [`learn` task](tasks.md#learn-from-findings) that a person starts, or a [rhythm](configuration.md#rhythms-of-observe-and-learn), proposes rules for findings that come back; an accepted one takes effect as an ordinary issue, and partition gives no accepted lesson to a session itself, so one counts as far as the repository or the harness reads it | [#153](https://github.com/GravionLabs/partition/issues/153) |
| A second coding agent | sessions run with Claude Code only | [#536](https://github.com/GravionLabs/partition/issues/536) |
| Checks of a change beside its review and the checks of the repository | a second session and those checks verify a change; a person can start an [`acceptance` task](tasks.md#try-out-the-merged-result) that tries the merged result | [#527](https://github.com/GravionLabs/partition/issues/527) |
| A check of a waiting issue against the code before it starts | its session finds out while it works | [#247](https://github.com/GravionLabs/partition/issues/247) |
| Binaries signed and notarized for the operating system | a release has a SHA-256 file for each archive and an [attestation](updating.md#the-signature-of-a-release) that `partition update` checks; macOS knows neither | none |
| Use by a second person in operation | one user so far; a second one is shown in tests | [#469](https://github.com/GravionLabs/partition/issues/469), [#544](https://github.com/GravionLabs/partition/issues/544) |

What was decided against is not listed; such decisions are in the ADRs and the closed issues.

## Install from a release

Every push to `main` makes a [release](https://github.com/GravionLabs/partition/releases) with notes, and per platform an archive and its SHA-256 file. A release changes nothing on a machine by itself.

Archives end in `linux-amd64`, `linux-arm64`, `darwin-arm64` (Apple silicon) or `darwin-amd64` (Intel), then `.tar.gz`. An archive holds the binary, `LICENSE` and `README.md`, without [the files of deploy](#the-files-of-deploy). Install the first time [by hand](#by-hand), later with `partition update`.

### With partition update

On a machine that has `partition` from a release, `update` updates that machine. It needs no token.

```sh
partition update --check             # what is installed and what is there
partition update                     # the latest release
partition update --version 0.2.0     # that release, also a pre-release
partition update --back              # the version before
```

It downloads the archive, checks its SHA-256 and [signature](updating.md#the-signature-of-a-release), runs the new binary once with `version`, and then replaces the one you started. The same version again changes nothing.

- The old binary stays as `partition.previous`. `--back` exchanges the two, so a second `--back` returns. A version too old to know `update` goes back with `partition.previous update --back`, given with its path.
- It installs no [withdrawn release](releases.md#withdraw-a-release), also with `--version` and `--force`, and says when the installed one is withdrawn, with the reason.
- Without `--version` it installs nothing older than the installed one.
- On a failed check nothing changes. It replaces no binary in a directory you may not write to, and your own build (`partition dev`) only with `--force`.
- Without `--restart`, running processes keep the old version: see [update with one command](updating.md#update-with-one-command) and [update](updating.md#update), which has the steps by hand.

### By hand

Use this for the first install, or when the binary has no `update`. It installs into `~/.local/bin`, a directory of your `PATH`. Set `platform` for the machine:

```sh
platform=linux-amd64
cd "$(mktemp -d)"
gh release download --repo GravionLabs/partition --pattern "*-$platform.tar.gz*"
sha256sum -c ./*.sha256          # macOS: shasum -a 256 -c ./*.sha256
tar -xzf ./*.tar.gz
mkdir -p ~/.local/bin && install -m 755 partition ~/.local/bin/partition
partition version
```

The check has to print `OK`; do not install an archive that fails it. It shows that the download matches the release, not who built it; [`gh attestation verify`](updating.md#the-signature-of-a-release) checks that. The binaries are not signed or notarized: macOS blocks one downloaded with a browser, not one downloaded with `gh`.

For a certain release, put its version before `--pattern`: `gh release download v0.1.0 …`.

### The files of deploy

The compose files and example configurations are not in the archive. On the dispatcher host and each worker machine, take them from the source of the installed version:

```sh
version=$(partition version | awk '{print $2}')
mkdir -p ~/partition-"$version" && cd ~/partition-"$version"
gh release download --repo GravionLabs/partition "v$version" --archive=tar.gz
tar -xzf ./*.tar.gz --strip-components=1
```

The source archive has no SHA-256 file. Stay in this directory for the commands of this guide. A clone of the repository has these files already.

## 1. Database

On the dispatcher host:

1. Start Postgres. Set `POSTGRES_PASSWORD` in `deploy/.env` before the last command.

   ```sh
   cp deploy/.env.example deploy/.env
   chmod 600 deploy/.env
   docker compose -f deploy/compose.yaml up -d
   ```

2. Set the database URL, with that password, in each terminal that runs a command needing the database. Then migrate:

   ```sh
   export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
   partition db migrate
   ```

Postgres listens on loopback (`127.0.0.1:5432`) only. The compose file has no restart policy; [services](services.md#run-as-services) add one in a file of their own.

Run `partition db migrate` again after every [update](updating.md#update); it applies only what is missing. A dispatcher does not start while migrations are missing, or on a database with unknown migrations that are not [marked compatible](store.md#compatible-migrations) with its version; it names them ([store.md](store.md#migrations-and-the-dispatcher)).

## 2. Certificate

On the dispatcher host:

```sh
partition cert init --host <dispatcher host>
```

`<dispatcher host>` is the name or address the workers use in their `--dispatcher` URL; the certificate is valid for it only. The command writes `dispatcher.crt` and `dispatcher.key` (mode 0600) and prints the fingerprint, `sha256:<64 hex>`.

Keep the fingerprint: each worker pins it in `dispatcher_fingerprint` and trusts no other certificate. A new certificate means a new fingerprint in every worker configuration.

## 3. The user, the repository and the tokens

Run this on the dispatcher host, where the database is. `worker-1` is the worker on the dispatcher host, `worker-2` one on another machine:

```sh
partition user create alice
partition settings repo add acme/shop --base release/next --user alice --by alice
partition user grant alice acme/shop
partition settings repo on acme/shop --by alice
(umask 077; partition token create alice worker-1 > worker-1.token)
(umask 077; partition token create alice worker-2 > worker-2.token)
```

- A repository starts switched off. Switch it on once its user has the grant. [configuration.md](configuration.md#repositories-and-labels) has its keys and labels.
- Once the app is configured ([step 4](#4-configuration)), [check the repository](#check-a-repository) before you switch it on, also any you add later.
- Switch off **Automatically delete head branches** (`delete_branch_on_merge`) in the repository's settings on GitHub ([the check](#check-a-repository) warns).
- With it on, merging a release pull request deletes a base such as `release/next`, and partition cannot read it. An admin's merge does so even against a ruleset.
- A token is shown once; the store keeps only its hash. `umask 077` creates its file at mode 0600.
- Give `worker-2.token` to its machine over a channel you trust, and keep it at mode 0600 there. Never paste a token into a commit, an issue or a log.

### GitHub logins of a user

A [GitHub login](../GLOSSARY.md#github-login) says which user of partition a person on GitHub is.

```sh
partition user link-github alice octocat --by alice     # octocat on GitHub is alice
partition user unlink-github alice octocat --by alice   # and no more
```

The link decides [whom an item belongs to](items.md#whom-an-item-belongs-to). An issue released by the login, with a ready mark or a `/release` line in a refine run, is delivered by the workers of the linked user. That user must be switched on and have a grant for the repository.

Without the link or one of these, the item belongs to the user of the repository. Whether an issue is accepted does not depend on the link.

- A login belongs to at most one user, compared without case and stored in lower case. A second user is refused with the name of the first. A user may have several logins.
- Linking twice, or ending a link that does not exist, changes nothing and says so.
- An unknown user or a text that is no GitHub login is refused. partition does not ask GitHub whether the login exists.
- Each change writes one [event](events.md#the-instance-its-users-and-workers).

It is not the [linked account](../GLOSSARY.md#linked-account) of the identity provider, which signs a person in to the web app.

### Rename a user

```sh
partition user rename alice alicia --by alice
```

Tokens, grants, linked accounts, GitHub logins, settings, repositories, items and waiting jobs move to the new name at once, with dispatcher and workers running. A taken new name, an unknown old one or an unknown `--by` is refused, and nothing changes. The rename is one [event](events.md#the-instance-its-users-and-workers).

Earlier events keep the old name, and partition still knows whom they mean. A later `user create` with the old name makes another user, who inherits nothing.

What is outside the store keeps the old name until you change it. The command names these places:

- **`partition.yaml`**: the `user` of a repository or worker, only in a file that [`partition config import`](updating.md#take-the-settings-over-into-the-store) has not taken over yet.
- **Worker configurations**: no key names a user; a token file's path, or a unit or script that starts a worker, may.
- **Your scripts** with `--user`, `--by` or the `<user>` of a command.

No worker has to be restarted. One started after the rename counts as [another worker](worker.md#what-a-session-leaves-behind): it reports containers of an earlier crashed run and does not remove them.

A version of partition from before this command does not know renames. After [the way back](updating.md#update) to it, `partition settings show` omits the settings of a renamed user's workers until you change each again; they still hold.

### Take a right away

```sh
partition user revoke alice acme/shop --by alice   # no job of alice for this repository any more
partition user disable alice --by alice            # switch alice off
partition user enable alice --by alice             # and on again
```

`--by` names who makes the change. Each change writes one [event](events.md#the-instance-its-users-and-workers); doing it twice changes nothing and says so. An unknown user, or a grant that never was, is an error.

After `revoke`, no job of that user for the repository is handed out; waiting ones name the reason `not_granted`. `partition user grant` gives the grant back. `revoke` does not switch the repository off.

For a switched-off user:

- their workers get no new job, and one that starts is refused as with a revoked token; a running one keeps pulling and gets nothing;
- their read token and linked accounts read and change nothing, their open streams end, and `item take` and `item resume` for them are refused;
- their waiting jobs name the reason `user_disabled`.

`enable` makes the same tokens and accounts work again; a [revoked](updating.md#move-a-worker) token stays revoked. Start again a worker that ended while its user was off.

After `revoke` or `disable`:

- **A session that runs goes on**, as during a [pause](queue.md#pause), until its lease ends. To stop it at once: `partition token revoke <user> <worker>`.
- Checks of an item in flight are still followed and an approved head is merged; to stop merges, [pause](queue.md#pause) the repository.
- Items stay with their user until a new acceptance [gives them another](items.md#whom-an-item-belongs-to); a grant alone does not.
- New issues are still accepted. Those that belong to a switched-off user, as user of the repository, have sessions that wait.

A version of partition from before this change does not know switched-off users: after [the way back](updating.md#update) to it, their workers, tokens and accounts work again. A revoked grant stays revoked.

## 4. Configuration

1. [Create your GitHub App](github-app.md#create-your-app).
2. On the dispatcher host: `cp deploy/partition.example.yaml partition.yaml`.

3. In `partition.yaml`, set the id of your app and its private key file, which must have mode 0600:

   ```yaml
   github:
     app_id: 123456
     app_key_file: ~/.config/partition/app.pem
   ```

4. Check the file with `partition config check partition.yaml`. It runs the checks of the dispatcher without starting it; with `PARTITION_DATABASE_URL` set it also checks the repositories of the store and their users.

   Repositories and labels are in the store, not in the file ([step 3](#3-the-user-the-repository-and-the-tokens)). Leave `github.webhook_secret_file` unset: without it the dispatcher is reader only.

5. On each worker's machine, copy `deploy/worker.example.yaml` to `worker-1.yaml` or `worker-2.yaml` and edit it:

| Key | Value |
| :-- | :-- |
| `name` | the name of its token: `worker-1`, `worker-2` |
| `tags`, `repositories` | as the machine has them |
| `dispatcher_fingerprint` | the fingerprint of step 2 |
| `harnesses[].accounts` | exactly one account name of this machine's `claude` login |
| `inherit` (optional) | variables a session takes over beyond the [default](worker.md#environment-of-a-session), such as `CARGO_HOME` or `GH_TOKEN`; `partition worker --check` prints those held back |

The file holds no secret. `partition worker` checks it on start and refuses an unknown field; [worker.md](worker.md) explains each. Two workers on one machine need `repositories` folders of their own, since each removes leftover worktrees.

By default a worker runs one session at a time with the [built-in models](worker.md#settings-of-the-dispatcher). Slots, shares, time limit, and model and effort of each tier are settings in the store.

A running worker applies them without a restart. Change them on the [page of the worker](web-app-settings.md#the-defaults-and-the-settings-of-a-worker) or with [`partition settings worker`](configuration.md#settings-of-the-workers).

To divide the slots among repositories, set `shares`, and `lend: false` to keep idle slots free ([shares](worker.md#shares)):

```yaml
# worker-2-settings.yaml, for: partition settings worker alice worker-2 worker-2-settings.yaml --by alice
slots: 4
shares:
  - {repo: acme/shop, slots: 2}
  - {repo: acme/website, slots: 2}
lend: true
```

### Merge through a train

If approved pull requests that are green alone turn the base red together, set `merge: train` in a policy ([merge train](flow.md#merge-train)). First, the repository needs CI on a push to `partition/train/**` and the app Actions: write. The way back is `merge: direct`.

### Check a repository

Ask what a repository lacks before its first issue fails. On the dispatcher host, with `PARTITION_DATABASE_URL` set:

```sh
partition repo check --config partition.yaml acme/shop
partition repo check --config partition.yaml --base release/next acme/new   # not in the store yet
```

It changes nothing and answers each line with `yes`, `no` or `unknown`. A line that is not `yes` says why, what to do and where that is documented. `unknown` is a read that failed or could not be made; the other lines are still answered.

It ends with 0 when every required line is `yes`, else with 1; advice never changes that. A repository the store does not hold has no user, so it does not end with 0.

| Required | |
| :-- | :-- |
| the app is installed for the repository | and not suspended |
| each permission the switched-on features need | [settings of the app](github-app.md#settings-of-the-app); the line names the features |
| the base branch exists | |
| the user of the repository exists and has the grant | |
| with a policy of [`merge: train`](flow.md#merge-train): a workflow of the base runs on a push to `partition/train/**` | without a filter of paths; the permissions then include Actions: write |
| with a `release` section: each workflow it names is on the default branch, and the candidate workflow takes what partition sends | of [the candidate workflow](configuration.md#the-candidate-workflow) only what the file shows is read: trigger `workflow_dispatch`, inputs `commit` and `request`, no further required input, `run-name` with `inputs.request` |

| Advice | |
| :-- | :-- |
| the accept label and the labels partition writes exist | those of the switched-on features, and always `partition:proposal`, which learn tasks write; an old label name counts while its [changeover](configuration.md#the-old-names-of-the-labels) has not ended |
| the app has the permission Workflows: write | without it a person merges each pull request that changes a [workflow file](github-app.md#workflow-files), also one the issue names; no line for the repository of partition |
| the head of the base has a check run or commit status | a pull request without any check is never merged ([gates](flow.md#gates)) |
| the base branch is not deleted on merge | `yes` when the base is the default branch or `delete_branch_on_merge` is off; `unknown` when GitHub does not name the setting, as to an app without Contents: write |
| the app may write commit statuses | only for partition's own repository with `merge: train`; without it the whole gate runs on each pull request before it gets on a train ([the two steps](gate.md#the-two-steps)) |
| `AGENTS.md` is at the root of the base and names a gate | a session that runs a gate runs the one it names ([who runs it](flow.md#the-default-flow)); about form only: a line with the word "gate" and a command in backticks, else `unknown` |
| `.agents/config.json` has the gate `AGENTS.md` names | only if the base has the file, a convention not all follow; `yes` when `gate` is a command in backticks on a "gate" line of `AGENTS.md`, or `false` (no gate); `no` without the key or with another command |

The last line is also `unknown` when a file was not read, `.agents/config.json` cannot be parsed, or the base cannot be read.

[github-app.md](github-app.md#check-a-repository) says what the check sends to GitHub. An admin gets the same list with [`GET /v1/github/repository-check`](read.md#check-a-repository) on the web listener.

A repository without `AGENTS.md`, or without a gate in it, gets both in one pull request from [`partition task start onboard`](tasks.md#onboard-a-repository), which lists the labels to create.

## 5. Start the dispatcher

On the dispatcher host, in a terminal of its own, or a pane of [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents:

```sh
partition dispatch --listen <listen address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

- `--listen` takes one address of the host with a port, for example `192.168.1.10:8443`. An address with no host, or one that listens on every interface, is refused.
- The dispatcher opens nothing else. The optional [log viewer](logs.md#logs-seq) has two ports of its own, the optional [sign-in](web-setup.md#sign-in-keycloak) one.
- It reads GitHub at start and every `github.reconcile` (default 5 minutes; `--reconcile` overrides it). The [delivery log](github-app.md#the-delivery-log) of the app brings changes within seconds.
- Stop it with Ctrl-C.

## 6. Start the workers

On each worker machine, and on the dispatcher host for `worker-1`, with its token and configuration file, each in its own terminal or pane:

```sh
partition worker --dispatcher https://dispatcher.example:8443 --token-file worker-1.token --config worker-1.yaml
partition worker --dispatcher https://dispatcher.example:8443 --token-file worker-2.token --config worker-2.yaml
```

Use the name or address of your certificate for `dispatcher.example`. The worker checks the certificate against `dispatcher_fingerprint` and sends only its token. It refuses to start or connect if its token file is not mode 0600 or the fingerprint does not match.

A session pushes and opens pull requests with the `gh` login of its own machine. See [worker.md](worker.md).

## Operating systems

First get a run by hand working. partition installs no service; you switch on example files of `deploy/` ([ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)).

### Linux: systemd services

Database, sign-in, dispatcher and workers can run as services of your account, and come back after a crash or restart. See [run as services](services.md#run-as-services). Never make them system units or run them as root.

### macOS: LaunchAgent

A worker can run as a LaunchAgent of your account ([run a worker as a service on macOS](services.md#run-a-worker-as-a-service-on-macos)). It needs a small app built from `deploy/macos/`, which macOS asks for the Local Network permission. Never make it a LaunchDaemon or run it as root.

### `no route to host` on macOS

The worker logs `register failed, tried again` with `connect: no route to host`, but `nc -vz <dispatcher host> 8443` on the same machine connects. Then macOS blocks the worker, not the network: it checks the Local Network permission of the app the worker was started from. Apple's own tools such as `nc` and `curl` are not blocked.

1. Allow that app in System Settings → Privacy & Security → Local Network, then start the worker again.
2. If it stays blocked, also with the permission on, start the worker from Apple's Terminal.app, which needs no permission.

A service has no terminal to take the permission from: launchd has to start the worker [through the app of `deploy/macos/`](services.md#run-a-worker-as-a-service-on-macos).

## An example: a server at home and a laptop

This is one way of several, not a requirement. Any number of worker machines works, and the dispatcher host need not run a worker.

| Machine | Role | Runs |
| :-- | :-- | :-- |
| `server`, Linux, in a home LAN | dispatcher host | database, dispatcher, `worker-1` |
| `laptop`, a Mac in the same LAN | worker machine | `worker-2` |

On `server`, do steps 1 to 5, with its LAN name as `<dispatcher host>` and its LAN address to listen on, and start `worker-1`. Copy `worker-2.token` to `laptop`, write `worker-2.yaml` there and start that worker.

Later, `server` can run [services](services.md#run-as-services) of systemd and `laptop` a [LaunchAgent](services.md#run-a-worker-as-a-service-on-macos). Nothing is reachable from outside the LAN. Host names stay out of the repository.

## Operate

Each subject of a running instance has a page of its own, and a feature documents itself there:

| Page | What it holds |
| :-- | :-- |
| [When an item is handed to you](handover.md) | what to do with it |
| [Updating and moving](updating.md) | back up the database, update, the way back, move a worker |
| [Your part with items](items.md) | accept an issue, findings, take over, give back, take a merge back |
| [The queue](queue.md) | pause, priority, slots, items in work, daily cost limit |
| [Watching the instance](watching.md) | state, health, coding agent, idle instance, notifications |
| [Services and terminals](services.md) | run as services, a machine that slept, a closed terminal, tmux |
| [A worker under an account of its own](worker-account.md) | the worker account, the session app, the ruleset, and the way back |
| [The dispatcher with Docker Compose](container.md) | get or build the image, run it, update it |
| [The log viewer](logs.md) | Seq: certificate, start, log lines, searches |
| [Releases and candidates](releases.md) | start, approve and withdraw a release, try a candidate |
| [Set up the web app](web-setup.md) | certificates for browsers, sign-in, web listener |
| [The web app](web-app.md) | what holds on every page, first steps |
| [Control room, board and workers](web-app-control-room.md) | the first page, the board, the workers, the tasks |
| [Items and the intake](web-app-items.md) | the page of an item, all items, the intake |
| [Dashboard and releases](web-app-dashboard.md) | the figures of a period, the releases |
| [Settings and flows](web-app-settings.md) | what each page of the settings changes |
| [Tasks](tasks.md) | sessions that deliver no issue |
| [Refinement and project reviews](refinement.md) | have issues refined and a project reviewed |
| [The report](report.md) | figures of a period |
| [The gate of this repository](gate.md) | checks of a change to partition itself |

## Stop

Stop what [runs as services](services.md#run-as-services) as described there. What you started by hand:

1. Ctrl-C in each worker terminal. Running sessions get their `grace` time (default 10 minutes), then are stopped and reported.
2. Ctrl-C in the dispatcher terminal.
3. Keycloak, if it runs: `docker compose -f deploy/compose.keycloak.yaml stop`.
4. The database: `docker compose -f deploy/compose.yaml stop`. The data stays.
5. The log viewer, if it runs: `docker compose -f deploy/compose.logs.yaml stop`.

No ingress runs. If you open one by hand, stop it here too.

## Remove

Only when you no longer need the setup.

1. Remove the [log viewer](logs.md#stop-and-removal) and [Keycloak](web-setup.md#stop-and-removal-of-keycloak) first, while `deploy/.env` still exists.
2. Revoke the tokens and remove the database. A revoked token stops at once; its worker cannot pull jobs again.

   ```sh
   partition token revoke alice worker-1
   partition token revoke alice worker-2
   partition token revoke-read alice
   docker compose -f deploy/compose.yaml down              # containers only, the data stays
   docker compose -f deploy/compose.yaml down --volumes    # also the database volume: all events are lost
   ```

3. On each machine, remove the workers' worktrees, `partition-<job>-<lease>` under `worktree_dir` of each clone (`git worktree list`). A worker keeps a worktree with commits no remote has. `partition worker kept list --config worker-1.yaml` shows these with their [kept branches](worker.md#kept-branches); decide about each, then `partition worker kept remove`.
4. [Remove the CA](web-setup.md#remove-the-ca) of the browsers from each device that installed it, and delete `ca.key` and the server keys.
5. Delete the token files, `dispatcher.key`, `deploy/.env`, `partition.yaml` and the worker configurations once they hold nothing you need.
