# Running the dispatcher and the workers

For the short way to a first merged issue on one machine, follow the [quick start](quick-start.md). This guide takes you from nothing to a running dispatcher on `server` with one worker on `server` and one on `laptop`, and back to nothing. It starts everything by hand, in terminals: nothing of partition starts by itself, and after a reboot nothing runs until you start it again. Each subject of a running instance, such as updating or the queue, has [a page of its own](#operate). Once that works, you can have it [run as services](services.md#run-as-services) of your account on `server`; partition installs none. Machines are named by role; the host names stay out of the repository.

**Operation in this guide: reader only.** The dispatcher stays in a home LAN, and nothing lets GitHub reach it. It reads GitHub on its own interval and turns changes into events. No webhook endpoint is served, no port is reachable from outside the LAN, and no webhook secret is needed. Once it runs, the [delivery log](github-app.md#the-delivery-log) of the app brings changes within seconds, still without an open port.

## Prerequisites

| Where | What |
| :-- | :-- |
| `server` (Linux) | Docker with Compose, the `partition` binary, `git`, `gh` logged in, `claude` logged in |
| `laptop` | the `partition` binary, `git`, `gh` logged in, `claude` logged in |

Only with `github.reader: pinax` ([configuration.md](configuration.md)), `server` also needs `pinax` 0.13.0 or newer on the `PATH` of the dispatcher; [pinax](https://github.com/GravionLabs/pinax) keeps a local read copy of GitHub issues ([releases](https://github.com/GravionLabs/pinax/releases); check with `pinax --version`). Without it the reader logs a warning and reads with REST.

Install the binary once on each machine, [from a release](#install-from-a-release) or built from the repository (Go 1.27.5 or newer, which an older Go downloads; a binary built without the web app says on its start page that the app is missing):

```sh
go build -o partition ./cmd/partition
```

Keep the working files of this guide (`deploy/.env`, certificate, keys, token files, `partition.yaml`, `worker.yaml`) outside the repository, or in a directory git ignores. The token and key files are never committed. The commands of this guide run in the directory that holds `deploy/` and these files. [commands.md](commands.md) lists every command.

## A demo

One command shows the web app with invented data, without a GitHub App, an identity provider or any account:

```sh
scripts/demo.sh
```

It needs Docker with Compose, Go and Node.js with npm, and Bash. It builds the web app and the image from the clone ([build the image](container.md#build-the-image)), starts Postgres, Keycloak, the dispatcher and a proxy, brings the data in with [`partition demo load`](commands.md#set-up) and prints the address `https://localhost:8449`, the user `demo` and its password; the demo, unlike a setup for operation, asks for no [second factor](web-setup.md#second-factor). Passwords and certificates are made at the first start and stay in volumes of the demo. The browser warns once, because the certificate is self-signed.

The demo shows one moment: items that run, wait, are handed over, blocked or merged, a running, a finished and a failed task, two workers, a release that waits for approval, ended releases, an intake with a proposal and an issue without a ready mark, open issues to hand over, and the figures of the day, with times relative to its first start. No name in it is real. Nothing in it moves by itself: no session starts or ends, and nothing is read from or written to GitHub.

**The demo is not for operation.** Do not put real data into it and do not use it as an instance: its certificate is self-signed, its passwords are printed, and its workers and sessions are invented.

It is the Compose project `partition-demo` with its own database and Keycloak, so it does not touch an instance on the same machine. Only the proxy publishes a port, on loopback, and the other services are on a network without a way out. `PARTITION_DEMO_PORT` sets another port; set it at every start.

```sh
scripts/demo.sh stop             # keeps the data; scripts/demo.sh starts it again
scripts/demo.sh down --volumes   # removes containers, networks and volumes
```

A port can be changed only for a new demo: the address of the first start is in its configuration and in Keycloak.

### Pictures of the web app

No picture of the web app is committed. `scripts/screenshots.sh` takes them from the demo, so they show invented names only, into `docs/images/`, which git ignores; without a page name it also draws [the diagrams](#diagrams-of-the-architecture-page). A release takes all of them from the released commit, and a job after it attaches them to the published release as `partition-pictures-<version>.tar.gz` with its `.sha256`; a release whose pictures could not be taken stays without them, with a warning in its run. The website publishes those of the newest published release that has the archive, below `https://gravionlabs.github.io/partition/pictures/`; it is published again once a release has its pictures (when that or attaching them fails, the release run fails, with the release already published), and the documents link there: the control room on its start page, two items in [the guide for a handover](handover.md) and pages in [the web app](web-app.md). A build of the website for a pull request, before any release has the archive, and `npm run build` in `site/` use placeholders for pictures that are not there.

```sh
scripts/screenshots.sh                   # all pages and the diagrams
scripts/screenshots.sh board settings    # these pages only
```

A page of the web app has a file of its own, `deploy/page_<name>_test.go`, with the names of its pictures and the check of the demo test; a new page adds such a file and changes no list. `scripts/screenshots.sh help` names all pictures, as every name that is none does; together they cover every route of the web app, which a test checks. Each is taken light and dark, at 1280 and at 400 pixels, at twice the density. Below 48rem an item has no flow diagram, so the narrow pictures of `item-flow` show its timeline. With names, the script takes each named page and writes no other file; a name that is no page fails before the demo starts, with the list of the names.

It needs what the demo needs and Go and Chrome (`PARTITION_CHROME` names another one). It starts a demo in a project of its own on a free port, signs in, takes the pages and removes that project again. `control-room-empty` is the control room of an instance that is new: the demo is filled, so the browser empties what that page reads. A demo that already runs is not touched. A page that shows an error fails the run, and `docs/images/` then stays as it was. The error of a page or of a wait names the open and the failed requests of the browser, with their times in UTC. A run that fails also prints, before it removes its demo, the last 200 lines of the log of each container, with passwords, tokens and queries removed, and ends with what failed once more.

The locale is `en-US`, so every picture has the [regional format](web-app.md#web-app) of the United States, the time zone UTC and the clock of the demo and of its pages is fixed (`PARTITION_DEMO_CLOCK`, [variables](environment.md)), so two runs show the same times. No gate compares pictures.

After a change of the web app (`web/`) or of the data of the demo (`internal/demo/`), name the pages whose look the change altered, look at their pictures and show them in the pull request, but commit none: push them to the branch `partition/pictures` of the repository and link them by the name of that branch, as `https://github.com/GravionLabs/partition/blob/partition/pictures/<issue>/<file>.png?raw=true` ([steps](../.agents/skills/web-page/SKILL.md)).

### Review of the web app

`scripts/ui-review.mjs [<page>...]` measures the pages of the web app for a review of its look. The pages are those of `scripts/screenshots.sh`; `--list` names them.

```sh
(cd web && npm ci)                       # once
scripts/ui-review.mjs                    # all pages
scripts/ui-review.mjs board settings     # these pages only
```

It starts a demo of its own, as for the pictures, and removes it at the end. Each page is taken light and dark, at 1440 and 400 pixels, as an operator and then as an admin, also with its dialogs open (`scripts/ui-review/dialogs.mjs`). The pictures and `measurements.json` go to a new folder below the temporary folder, or to `PARTITION_UI_REVIEW_DIR`, which must be outside the tree. The measurements are the contrast of text and of the borders of controls, the size of text after zoom, click targets, cut off text, entries outside their bar or the window, and what axe-core finds. With all pages the views take about a minute and a half at most after the demo is up. It is no part of the gate or of CI. When to run it and what to do with the findings is in the skill [ui-review](../.agents/skills/ui-review/SKILL.md).

It needs what the pictures need, and Playwright (`playwright-core`, a development dependency in `web/`) drives the Chrome of the machine.

### Diagrams of the architecture page

Each diagram of [the design](architecture.md) is a file `docs/diagrams/<name>.uml.yaml`, and no picture of it is committed. To change one, edit its file: the `position` of an element places it by hand, where the automatic layout crosses lines or hides labels. The messages of a sequence diagram are also listed, numbered, on the page, and a test compares the two. Then draw the diagrams and look at the pictures, light and dark:

```sh
scripts/diagrams.sh                      # into docs/images/
```

It needs Node.js 22.17 or newer, `curl`, `tar` and `sha256sum`, downloads the drawing tool into a temporary folder, checks its SHA-256 and installs nothing. A diagram the tool reports an error for fails the run; a warning does not. Show the pictures in the pull request as those of the web app are shown. A release draws them with the pictures of the web app, and the website publishes them as `diagram-<name>-light.png` and `diagram-<name>-dark.png`; a new diagram needs both links on the page.

## Not built yet

This is the one place that names what partition does not do yet, with the issue where there is one.

| What | Today | Issue |
| :-- | :-- | :-- |
| The web app reached from outside the home network, and a guide for it | the dispatcher, the sign-in and the web app are set up for the home network; webhooks need no open port, as the [delivery log](github-app.md#the-delivery-log) brings them | [#547](https://github.com/GravionLabs/partition/issues/547) |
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

It downloads the archive of this system, checks it against its SHA-256 file and its [signature](updating.md#the-signature-of-a-release), unpacks it, runs the new binary once with `version` and only then puts it in the place of the one you started. The one before stays beside it as `partition.previous`; `--back` exchanges the two, so a second `--back` returns. If the version installed is too old to know `update`, run `partition.previous update --back` with its path. The same version again changes nothing.

`update` reads the mark of a [withdrawn release](releases.md#withdraw-a-release): it installs none, also with `--version` and `--force`, and says so, with the reason, when the installed version is withdrawn. Without `--version` it installs no version older than the installed one; `--back` or `--version` do that.

On any failed check nothing is changed. It does not replace a binary in a directory you may not write to, nor a build of your own (`partition dev`) unless you add `--force`.

Without `--restart` it restarts nothing: running processes keep the old version. [Update with one command](updating.md#update-with-one-command) installs and exchanges them; [update](updating.md#update) has the order and the steps by hand.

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

The check has to print `OK`; do not install an archive that fails it. It shows that the download is complete and matches the release, not who built it; [`gh attestation verify`](updating.md#the-signature-of-a-release) checks that. The binaries are not signed or notarized: macOS blocks one downloaded with a browser, not one downloaded with `gh` as above.

A version in front of `--pattern` installs that release, for example `gh release download v0.1.0 …`. To update a running setup, see [update](updating.md#update).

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

The compose file has no restart policy ([services](services.md#run-as-services) add one in a file of their own) and binds Postgres to loopback (`127.0.0.1:5432`) only. Every command below that needs the database reads its URL from `PARTITION_DATABASE_URL`; set it in the terminal that runs the command, with the password you chose:

```sh
export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
partition db migrate
```

Run `partition db migrate` again after every [update](updating.md#update) of `partition`; it applies only what is missing. A dispatcher does not start while migrations are missing, or on a database with migrations it does not know and that are not [marked compatible](store.md#compatible-migrations) with its version; it names them ([store.md](store.md#migrations-and-the-dispatcher)).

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

### GitHub logins of a user

A [GitHub login](../GLOSSARY.md#github-login) says which user of partition a person on GitHub is. The link decides [whom an item belongs to](items.md#whom-an-item-belongs-to): an issue released by a ready mark of the login, or by its `/release` line in a refine run, is delivered by the workers of the linked user, while that user is switched on and has a grant for the repository. Without a link, or without one of these, the item belongs to the user of the repository. Whether an issue is accepted does not depend on the link.

```sh
partition user link-github alice octocat --by alice     # octocat on GitHub is alice
partition user unlink-github alice octocat --by alice   # and no more
```

A login belongs to at most one user, compared without case, and is stored in lower case; a second user for it is refused with the name of the first. A user may have several logins. Linking twice, and ending a link the user does not have, change nothing and say so. An unknown user and a text that is no GitHub login are refused; partition does not ask GitHub whether the login exists. Each change writes one [event](events.md#the-instance-its-users-and-workers).

It is not the [linked account](../GLOSSARY.md#linked-account) of the identity provider, which signs a person in to the web app.

### Rename a user

```sh
partition user rename alice alicia --by alice
```

The tokens, grants, linked accounts, GitHub logins, settings, repositories, items and waiting jobs of the user stay theirs under the new name, at once and with the dispatcher and the workers running. A new name that a user has already, an old one that no user has and an unknown `--by` are refused, and nothing is changed. The rename is one [event](events.md#the-instance-its-users-and-workers).

Events of before keep the old name, and partition still knows whom they mean. Somebody who gets the old name later, by `user create`, is another user and inherits nothing of it.

What is outside the store keeps the old name until you change it. The command names these places:

- **`partition.yaml`**: the `user` of a repository or a worker, only in a file that [`partition config import`](updating.md#take-the-settings-over-into-the-store) has not taken over yet.
- **Worker configurations**: no key of `worker.yaml` names a user; the path of a token file, a unit or a script that starts a worker may.
- **Your own scripts** with `--user`, `--by` or the `<user>` of a command.

No worker has to be restarted. One that starts anew after the rename counts as [another worker](worker.md#what-a-session-leaves-behind) for the containers a crashed run of before left: it reports them and does not remove them.

A version of partition from before this command does not know renames: after [the way back](updating.md#update) to it, the settings of a renamed user's workers are missing from `partition settings show` until each is changed again. They still hold.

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

`enable` makes the same tokens and accounts work again; a token that was [revoked](updating.md#move-a-worker) by itself stays revoked. A worker that ended while its user was off is started again.

After either command, **a session that runs goes on** as during a [pause](queue.md#pause): its heartbeats, events and result are taken until its lease ends. To stop one at once, use `partition token revoke <user> <worker>`.

What needs no session goes on too: the checks of an item in flight are followed and an approved head is merged; to stop merges, [pause](queue.md#pause) the repository. Items stay with their user until a new acceptance [gives them another](items.md#whom-an-item-belongs-to): a grant alone does not. New issues are still accepted; those that belong to the switched-off user, as the user of the repository, have sessions that wait.

A version of partition from before this change does not know that a user is switched off: after [the way back](updating.md#update) to it, the user's workers, tokens and accounts work again. A revoked grant stays revoked.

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
- `tags`, `repositories`: as the machine has them;
- `dispatcher_fingerprint`: the fingerprint of step 2;
- `harnesses[].accounts`: exactly one account name of this machine's `claude` login.
- `inherit` (optional): the variables a session takes over beyond the [default](worker.md#environment-of-a-session), such as `CARGO_HOME` or `GH_TOKEN`; `partition worker --check` prints those held back.

Without more, a worker runs one session at a time, with the [built-in models](worker.md#settings-of-the-dispatcher). Slots, shares, the time limit and the model and effort of each tier are settings in the store: change them on the [page of the worker](web-app-settings.md#all-workers-and-the-settings-of-a-worker) or on `server` with [`partition settings worker`](configuration.md#settings-of-the-workers). A running worker applies them without a restart.

To divide the slots of a worker among repositories, set `shares` and, to keep idle slots free, `lend: false` ([worker.md](worker.md#shares)):

```yaml
# laptop.yaml, for: partition settings worker alice laptop laptop.yaml --by alice
slots: 4
shares:
  - {repo: acme/shop, slots: 2}
  - {repo: acme/website, slots: 2}
lend: true
```

Two workers on one machine need `repositories` folders of their own, since each removes leftover worktrees.

The file holds no secret; it is checked with `partition worker` on start, and an unknown field is refused. See [worker.md](worker.md) for each field.

### Merge through a train

Where approved pull requests that are green alone turn the base red together, a policy can set `merge: train`; the repository needs CI on a push to `partition/train/**` first and the app Actions: write ([merge train](flow.md#merge-train)). The way back is `merge: direct`.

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
| with a policy of [`merge: train`](flow.md#merge-train): a workflow of the base runs on a push to `partition/train/**` | without a filter of paths; the permissions then include Actions: write |
| with a `release` section: each workflow it names is on the default branch, and the candidate workflow takes what partition sends | of [the candidate workflow](configuration.md#the-candidate-workflow) only what the file shows is read: the trigger `workflow_dispatch`, the inputs `commit` and `request`, no further required input, and `run-name` with `inputs.request` |

| Advice | |
| :-- | :-- |
| the accept label and the labels partition writes exist | those of the switched-on features, and `partition:proposal` always, since learn tasks write it; the old name of a label counts while its [changeover](configuration.md#the-old-names-of-the-labels) has not ended |
| the app has the permission Workflows: write | without it a person merges each pull request that changes a [workflow file](github-app.md#workflow-files), also one the issue names; no line for the repository of partition |
| the head of the base has a check run or commit status | a pull request without any check is never merged ([gates](flow.md#gates)) |
| the base branch is not deleted on merge | `yes` when the base is the default branch or the repository does not delete head branches on merge (`delete_branch_on_merge`), `unknown` when GitHub does not name the setting, as to an app without Contents: write |
| the app may write commit statuses | only for partition's own repository with `merge: train`; without it the whole gate runs on each pull request before it gets on a train ([the two steps](gate.md#the-two-steps)) |
| `AGENTS.md` is at the root of the base and names a gate | a session that runs a gate runs the one that file names ([who runs it](flow.md#the-default-flow)). The check is about form: a line with the word "gate" and a command in backticks; without such a line the answer is `unknown` |
| `.agents/config.json` has the gate `AGENTS.md` names | only for a repository whose base has that file, a convention that not every repository follows. `yes` when its `gate` is a command that a line of `AGENTS.md` with the word "gate" has in backticks, or `false`, which decides that there is none; `no` without the key or with another command; `unknown` when a file was not read or `.agents/config.json` cannot be parsed, and when the base cannot be read, since it cannot be told then whether the file is there |

What it sends to GitHub is in [github-app.md](github-app.md#check-a-repository). An admin gets the same list on the web listener with [`GET /v1/github/repository-check`](read.md#check-a-repository).

A repository without `AGENTS.md` or without a gate in it gets both in one pull request from [`partition task start onboard`](tasks.md#onboard-a-repository); it lists the labels to create.

## 5. Start the dispatcher on server

In a terminal of its own, or a pane of [poimen](https://github.com/GravionLabs/poimen), a desktop app that runs terminals and coding agents:

```sh
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

`--listen` takes the LAN address of `server` with a port, for example `192.168.1.10:8443`. The dispatcher refuses an address with no host or one that listens on every interface, so it is reachable on the LAN only. The dispatcher opens nothing else on `server`; the optional [log viewer](logs.md#logs-seq-on-server) has its own two ports, and the optional [sign-in](web-setup.md#sign-in-keycloak-on-server) one. The reader reads GitHub once at start and every `github.reconcile` (5 minutes by default; `--reconcile` overrides it). Stop it with Ctrl-C.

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

A service has no terminal to take the permission from: launchd has to start the worker [through the app of `deploy/macos/`](services.md#run-a-worker-as-a-service-on-macos), which macOS asks for.

The permission can be on and the connection still be blocked; then step 2 helps.

## Operate

Each subject of a running instance has a page of its own, and a feature documents itself there:

| Page | What it holds |
| :-- | :-- |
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

What [runs as services](services.md#run-as-services) is stopped as described there. What you started by hand:

1. Ctrl-C in each worker terminal. Running sessions get their `grace` time (10 minutes by default), then they are stopped and reported.
2. Ctrl-C in the dispatcher terminal.
3. Keycloak, if it runs: `docker compose -f deploy/compose.keycloak.yaml stop`.
4. The database: `docker compose -f deploy/compose.yaml stop`. The data stays.
5. The log viewer, if it runs: `docker compose -f deploy/compose.logs.yaml stop`.

No ingress runs, so there is nothing else to stop. Once an ingress is opened by hand, its stop is part of this list.

## Remove

Only when you no longer need the running setup. Remove the [log viewer](logs.md#stop-and-removal) and [Keycloak](web-setup.md#stop-and-removal-of-keycloak) first, while `deploy/.env` still exists.

```sh
partition token revoke alice server
partition token revoke alice laptop
partition token revoke-read alice
docker compose -f deploy/compose.yaml down              # containers only, the data stays
docker compose -f deploy/compose.yaml down --volumes    # also the database volume: all events are lost
```

Then, on each machine:

- remove the worktrees the workers made, `partition-<job>-<lease>` under `worktree_dir` of each clone (`git worktree list` in the clone shows them). A worktree that holds commits no remote has is kept by the worker; `partition worker kept list --config worker.yaml` shows these with their [kept branches](worker.md#kept-branches), and `partition worker kept remove` removes them once you have decided about each one;
- remove the [CA of the browsers](web-setup.md#remove-the-ca) from each device that installed it, and delete `ca.key` and the server keys;
- delete the token files, `dispatcher.key`, `deploy/.env`, `partition.yaml` and `worker.yaml` once they hold nothing you need.

Revoking a token stops it at once; the worker holding it cannot pull jobs again.
