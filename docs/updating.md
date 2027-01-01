# Updating and moving

How a running instance gets a new version, how to go back and how a worker moves. Every command runs where [the guide to run it](running.md) keeps its files. A new installation is in [install from a release](running.md#install-from-a-release).

## Back up the database

How a backup is brought back is on [its own page](restore.md).

partition has no backup format of its own: [`backup.command`](configuration.md#backup) of `partition.yaml` says how a backup is made. Run it by hand on `server`, with the database URL the dispatcher has:

```sh
export PARTITION_DATABASE_URL=…      # as for db migrate
partition db backup                  # reads partition.yaml of this directory
partition db backup --config /path/to/partition.yaml
```

The command runs in the directory of `partition.yaml`, writes to your terminal and ends with its exit status; the dispatcher goes on serving meanwhile. It cannot ask you for anything, such as a password. After 1 hour, or with Ctrl-C, its processes are killed and the run counts as failed. While another backup of the database runs, such as the [one of the day](configuration.md#the-backup-of-the-day), it says so and fails. Without `backup.command` `db backup` says so and fails; it fails too when the run cannot be recorded in the database.

`partition status` shows when the last good backup ended, or `none recorded`, and warns when it is older than [`warn_after`](configuration.md#backup) of the setting `backup`. The backup before a migration of an [exchange](#exchange-the-running-dispatcher) counts too.

With [`at` and `time_zone`](configuration.md#the-backup-of-the-day) of the setting `backup` the dispatcher runs the command once a day by its own clock. Without them partition starts no backup on a time of its own. Old dumps are kept or removed by the command ([example](configuration.md#backup)).

## Update

With processes started with `--pid-file`, [one command](#update-with-one-command) updates a machine. A running dispatcher can also [exchange itself](#exchange-the-running-dispatcher) instead of steps 2, 4 and 5 below.

**Update the dispatcher first, then the workers.** A new dispatcher takes the messages of older workers; an older dispatcher ignores what it does not know, for example the [shares](worker.md#shares) of a worker. After an update, [`partition status`](watching.md#read-the-state) shows the version of the dispatcher and of each worker, and which workers differ. This is the one rule for the order; other pages link here.

1. Ctrl-C in each worker terminal, and wait until it says `Stopped.`, so running sessions report to the dispatcher that gave them out.
2. Ctrl-C in the dispatcher terminal.
3. On `server`, [install](running.md#install-from-a-release) the new version and take [its files of `deploy/`](running.md#the-files-of-deploy). Copy `deploy/.env` into the new `deploy/`, and your own files beside `deploy/` into the new directory: `partition.yaml` and the files it names by a relative path, `dispatcher.crt`, `dispatcher.key`, and, if you have them, `worker.yaml`, the token files and the [certificates for browsers](web-setup.md#certificates-for-browsers). `cp -p` keeps the mode 0600 of keys and tokens. Change full paths in these files that still point to the old directory. Steps 4 to 6 run in the new directory. With a binary built from the repository the directory stays the same, and there is nothing to copy. The database volume stays, as long as the folder is still called `deploy`. A running Postgres needs nothing.
4. `partition db migrate`, then `partition config check partition.yaml`.
5. Start the [dispatcher](running.md#5-start-the-dispatcher-on-server).
6. On each worker machine, install the same version and start the [worker](running.md#6-start-the-workers) in the directory that holds its `worker.yaml` and token file. If you take the files of `deploy/` there too, copy these two into the new directory first.

A worker started with `--pid-file` need not be stopped in step 1 when the new version replaces its binary in place and it stays in its directory, and the update needs no other order (see the exceptions): after the dispatcher runs again, install on its machine and run `partition restart --pid-file worker.pid`. The new version takes new jobs at once, the old process ends its sessions and goes on in the same terminal ([what you see](worker.md#exchange-for-the-installed-binary)). Such a worker goes on running during step 2, and a session whose heartbeat is not answered for 15 minutes, for a worker of 0.10.0 or before 90 s, is stopped: before step 2, [`pause`](queue.md#pause) and wait until [`partition status`](watching.md#read-the-state) shows no running session, and `unpause` after step 5.

Exceptions:

- **From a version without the second factor.** The update changes nothing in the realm of Keycloak that exists. Take the new [files of `deploy/`](running.md#the-files-of-deploy), set `KEYCLOAK_BACKUP_DIR` and [switch it on](web-setup.md#a-realm-that-exists). Every account is then asked to set up a one-time password at its next sign-in. Going back needs the dump the step made, or `kc update realms/partition -s browserFlow=browser`, which asks a second factor only of who set one up; with [further identity providers](web-setup.md#further-identity-providers), use the dump.
- **From 0.10.0 or before.** A worker of such a version waits for its sessions once more, and its free slots stay empty until the last one ended. From the next update on, the new version [takes new jobs at once](worker.md#exchange-for-the-installed-binary).
- **From a version without `inherit`.** After the update a session no longer gets the whole environment of the worker, only a [default list](worker.md#environment-of-a-session), so a build or a login that needs another variable fails until you name it in `inherit` of `worker.yaml`. After you installed the new version, run `partition worker --check` with the arguments of the worker to see what is held back. An older worker refuses the key, so it cannot be started with it: add it once the new version is installed. A worker reads the file only at its start or exchange, so after a change of a running new worker, run `partition restart --pid-file worker.pid` or stop and start it. Remove the key before you go back.
- **From a version whose workers have slots and models in `worker.yaml`.** They moved to the store. An older worker and this dispatcher work together, and a file with the old keys still holds where the store has no value, so nothing has to happen at the update itself. [Take the settings of each worker over](#take-the-settings-of-a-worker-over) before the next release. Two things change without it: a tier for which the file names no model now has the [built-in one](worker.md#settings-of-the-dispatcher), and so an issue with `Tier: fast` runs on Haiku also with a worker whose file has no `fast`. Set them in the store to have it otherwise.
- **From a version without the kind of an item (before migration `0008`).** The dispatcher must be stopped (step 2) and the database dumped before step 4. An older binary does not run on the new schema, so the dump is the only way back. Dump while Postgres runs, from the directory of `deploy/`, into a file with mode 0600 outside the repository:

  ```sh
  (umask 077 && docker compose --file deploy/compose.yaml exec -T postgres \
    pg_dump -U partition --format=custom partition > partition.dump)
  ```

- **From a version that has flow versions this one no longer has.** An open item on such a version is not worked on after the update: [find these items first](#items-on-a-version-that-goes).
- **From a dispatcher whose reviews give no evidence, the workers first.** Update and start the workers while the old dispatcher runs, then update the dispatcher. An old worker does not tell its session the shape of the evidence that a review is asked for, which can cost a second review or a handover ([flow.md](flow.md#evidence-of-a-review)).
- **From a version that found the GitHub App by itself.** Older versions read the app from a default file or from environment variables under older names. Neither is read any more, and the dispatcher does not start without an app named in one of three ways: `github.app_id` and `github.app_key_file`, `github.app_config` naming a JSON file with them, or the variables `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE`, which come before the file ([configuration.md](configuration.md#keys)). Set one of these before step 4; a key file that others can read is refused, so `chmod 600` it.

### Items on a version that goes

partition keeps at most two versions of a flow, so an update can drop the version an open item is on ([what happens to it](flow.md#registry-and-versions)). Of `default` only v20 and v21 are left. Before you update, list the open items on a version that goes:

```sh
docker compose --file deploy/compose.yaml exec -T postgres psql -U partition partition -c "
  SELECT repo, number, flow_name, flow_version, step FROM items
  WHERE kind = 'issue' AND flow_name = 'default' AND flow_version < 20
    AND step NOT IN ('new', 'merged', 'closed')
  ORDER BY repo, number"
```

Let the old version finish them, or close their issues. When `partition.yaml` names one of these versions with [`version`](configuration.md#try-a-version-of-a-flow), take it out.

After the update the dispatcher logs each item that is left. Close its issue, then open and release it again, which starts it anew on the latest version, or go back to the release before.

**To go back**, stop the dispatcher and [put the old version back](#the-way-back). It reads every item on the version it had and goes on with the open ones and the events that came meanwhile; 0.15.0 also has the version of an item that was started anew.

## Update with one command

A worker under [an account of its own](worker-account.md#update-the-worker) has its own binary and is updated in that account.

`partition update --restart <pid file>...` installs the release and then has the processes of the pid files go on as it, one after the other in the order of the arguments. It asks the next one only when the pid file of the one before names the new version. **The default order is the dispatcher first, then the workers**, as under [update](#update); where the notes of a release or an exception there ask for another one, give the files in that order.

It needs, on each machine:

- `partition` installed [from a release](running.md#with-partition-update), and every process started from that binary with `--pid-file`;
- on `server`, [`backup.command`](configuration.md#backup) in `partition.yaml`, for a release with migrations.

It acts on the processes of the machine it runs on only. A process of a version that cannot do this yet (no `<pid file>.state` beside its pid file) is exchanged too, but the command knows less about it: it cannot show what it waits for or see a refusal (its terminal does), applies no limit, and, when the process ends, puts nothing back. The command itself is that of the installed binary: to get `--restart` the first time, run `partition update` alone, then `partition update --restart …`.

A process is one of two kinds, and the command treats each in its own way:

- **Started by hand** in a terminal: without `PARTITION_SERVICE` in its environment.
- **Of a service:** its unit or property list sets `PARTITION_SERVICE`, `systemd:<unit>` (such as `systemd:partition-worker.service`) or `launchd:<label>`. `dispatch` and `worker` refuse another value at the start, and a worker does not hand it on to its sessions. Nothing is guessed: a service without the variable counts as started by hand, and the command would start a second process beside the one of the manager.

**`server`**, with its dispatcher and its worker, each in its own terminal, started as in steps [5](running.md#5-start-the-dispatcher-on-server) and [6](running.md#6-start-the-workers) with one flag more:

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

The [files of `deploy/`](running.md#the-files-of-deploy) stay as they are: the command replaces the binary only. When a release changes them, or for an exception under [update](#update), take the steps there.

### A worker that follows the dispatcher

A worker with `follow_version: true` in its `worker.yaml` installs the version its dispatcher asks for, exchanges itself without ending a session and goes back by itself when that version does not come up ([how](worker.md#follow-the-version-of-the-dispatcher)). It takes newer, signed releases only, never a withdrawn one. To go back to an older one, use `partition update --back` and `partition restart` on its machine. A version it went back from is not installed again by itself.

How to start such an update for every machine is [below](#update-every-machine-with-one-command). An older worker refuses the key, so add it once a version that knows it is installed, and remove it before you go back to one that does not.

### Update every machine with one command

On `server`, with `PARTITION_DATABASE_URL` set as for the dispatcher:

```sh
partition update --version 0.18.0 --workers --restart dispatcher.pid
```

1. It checks first and changes nothing when the release is withdrawn or older than the installed one, when the database cannot be reached or when the process of the pid file does not run.
2. It installs the release and [exchanges the dispatcher](#update-with-one-command), with backup, migration and the way back as above. When that fails, no worker is asked.
3. It stores the version as the [wanted version](../GLOSSARY.md#wanted-version) and ends. The dispatcher goes on by itself: it asks one worker after the other, by user and name, and the next one only when the one before reports the new version. No session ends and no lease passes to another process.

It takes one pid file, that of the dispatcher: a worker is asked by the dispatcher, also the one on `server`, and needs `follow_version: true` and [a binary of its own](worker.md#follow-the-version-of-the-dispatcher). A worker that does not follow is passed over; update it on its machine.

[`partition status`](watching.md#read-the-state) shows the wanted version and each worker that lacks it, with the reason:

| Case | What happens |
| :-- | :-- |
| A worker is switched off | it is passed over, and asked once it registers again, also days later |
| A worker does not take the version or goes back to the one before, also after its turn | the update stops there and gives the reason of the worker |
| A worker does not report the version within 15 minutes | the update stops there. The time during which a session runs that began before is not counted, nor is the time the dispatcher was down |
| The dispatcher is stopped or started again | the update goes on where it stood; the dispatcher asks only while it has the wanted version itself |

After a stop no further worker is asked, and those that have the version keep it. Look at the reason, then run the same command again, or start it in the web app: it leaves the dispatcher alone, which has the version, and asks each worker that lacks it once more. A worker whose new version [did not come up](worker.md#when-a-version-does-not-come-up) refuses that version again; update it by hand first, or take `follow_version` out of its file and have it read the file (`partition restart --pid-file worker.pid`), so that it is passed over. While an update goes on, the same command changes nothing, and one with a newer version takes its place.

### Update the workers in the web app

Once the dispatcher has the new version, by `partition update --restart dispatcher.pid` or by hand, `partition-admin` can start step 3 on the page **Workers** with [**Update the workers**](web-app-control-room.md#update-the-workers), without a shell on `server`. It asks for the version the dispatcher runs and for no other, and everything above holds for it: the order, the stop and which workers are passed over. While an [update of partition](#update-partition-in-the-web-app) goes on it is refused, as that one asks the workers itself.

### Update partition in the web app

`partition-admin` can start the whole [update of every machine](#update-every-machine-with-one-command) on the page **Workers**, without a shell on `server`, once the owner of the instance allows it in `partition.yaml`, read at the start of the dispatcher:

```yaml
update:
  web: true
```

It is off by default; the page then shows the command to run instead. What an admin account that was taken over can do with it is in [security](security.md#releases-and-updates).

**What it does.** The dispatcher takes the newest release only, when that one is newer than itself, signed and not withdrawn. Then it starts `partition update --version <version> --workers --restart <pid file>` with the installed binary, as a process of its own that goes on while the dispatcher is exchanged. So the checks, the backup, the migration and the way back are those of the command, and a version that does not come up is taken back without the web app and without a person. The page then shows the version before and why. As with the command, nothing is put back after a migration that the version before [cannot run on](store.md#compatible-migrations): the web app then stays away, and the steps are in the log of the dispatcher and under [the way back](#the-way-back).

**What it needs**, else the page names the reason and the command:

| The dispatcher | What is needed |
| :-- | :-- |
| Started in a terminal | `--pid-file`. When a version is taken back, the dispatcher runs on in the background of that terminal, and the reason in the web app does not name its process: the pid file does |
| A [user service](services.md) of systemd | `--pid-file`, `PARTITION_SERVICE` as in the units of `deploy/`, and `systemd-run`, with which the update runs outside of the unit: else systemd would end it with the dispatcher |
| A service of launchd | `--pid-file` and `PARTITION_SERVICE` |
| In a container | not possible: [update the image](container.md) |

**When it is refused.** While an update, by hand or from the web app, a backup of the database or a restart of the dispatcher goes on. One installation has one update at a time, so `partition update` at a shell fails too while another one goes on.

**What stays.** Start, person or [the dispatcher itself](#update-partition-by-itself), versions and end are the events [`update.started` and `update.ended`](events.md). The output of the process is in the log of the dispatcher as `partition update`, one line each, without the secrets of the database address. An update whose process ended without a word, such as after a restart of the machine, is shown as failed.

**The way back by hand.** Once the new version serves, the web app offers no way back. On `server`, in the directory of the dispatcher:

```sh
partition update --back
partition restart --pid-file dispatcher.pid
```

Read [the way back](#the-way-back) first when the update had migrations. When the page does not come back at all, look at the log of the dispatcher and run the command from there again; `partition version` says which version is installed.

### Update partition by itself

With this in `partition.yaml` the dispatcher starts the [update of the web app](#update-partition-in-the-web-app) itself when there is a newer release, so a release reaches the machines without a person:

```yaml
update:
  auto: true
```

It is off by default and does not need `update.web`. **A release of `main` then reaches every machine without a further step** ([security](security.md#releases-and-updates)).

**What it does.** The dispatcher looks for a newer release at its start and then every 30 minutes. It takes the newest release only, when that one is newer than the installed version, signed and not withdrawn. Then the same happens as with the button: the dispatcher first, then the workers that [follow it](#a-worker-that-follows-the-dispatcher), with the checks, the backup, the migration and the [way back](#the-way-back) of `partition update`. A worker without `follow_version: true` is not touched.

**What it does not start again.** A version to which an update was started before, whoever did, is not started by itself again, whether the update failed or the version was taken back later; that holds after a restart too. Nor is the version kept as `partition.previous` beside the binary, which is newer only after `partition update --back`. A newer release is started. To try the same version again, start it yourself, with the command or the button.

**When it waits.** While an update, by hand or from the web app, a backup of the database or a restart of the dispatcher goes on, it starts none and looks again a minute later. When another version is installed in the place of the running dispatcher, it waits until a person restarts it.

**Where it cannot.** It needs what [the web app needs](#update-partition-in-the-web-app): a pid file, no container, a service with what is named there, and a dispatcher that is a release. Without it nothing is started, and the log of the dispatcher and the page **Workers** name the reason once. Why nothing is started for another cause is in the log too, once until the cause changes.

The events [`update.started` and `update.ended`](events.md) have `by` `partition` and `via` `dispatcher`.

## The signature of a release

From `v0.17.0` on, each release carries `partition-<version>.sigstore.jsonl`: a [GitHub artifact attestation](https://docs.github.com/actions/security-guides/using-artifact-attestations-to-establish-provenance-for-builds) of the archive of every platform and of the binary in it. The archive of the [pictures of the web app](running.md#pictures-of-the-web-app) comes minutes after the release and has a `.sha256` only; nothing here needs it. `partition update` installs an archive only when the attestation is of that file and was signed for [`release.yml`](https://github.com/GravionLabs/partition/blob/main/.github/workflows/release.yml) of the repository of partition on `main`. It needs no login and no further server. When the signature is missing or wrong, or cannot be downloaded, nothing is changed and the message says why. It proves which workflow built the file, from which branch, not that the code is good: a change of `release.yml` on `main` is signed too ([security](security.md#releases-and-updates)).

- **A release from before `v0.17.0`** has no signature. `partition update --version <v>` installs it only with `--allow-unsigned`. The flag changes nothing for a later release.
- **The way back**, `partition update --back`, checks no signature and needs no network.
- **The trust root of Sigstore** is part of the binary. Should Sigstore replace its keys, an older `partition update` refuses newer releases; check one by hand as below and [install it by hand](running.md#by-hand).

To check a release by hand, with [`gh`](https://cli.github.com), in a new, empty directory:

```sh
platform=linux-amd64
gh release download v0.17.0 --repo GravionLabs/partition --pattern "*-$platform.tar.gz" --pattern "*.sigstore.jsonl"
gh attestation verify partition-0.17.0-$platform.tar.gz --repo GravionLabs/partition \
  --signer-workflow GravionLabs/partition/.github/workflows/release.yml --source-ref refs/heads/main \
  --bundle partition-0.17.0.sigstore.jsonl
```

The same command checks an installed binary: give its path instead of the archive.

## Exchange the running dispatcher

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
2. **It stops serving.** Workers keep their sessions and try again. A running [backup of the day](configuration.md#the-backup-of-the-day) is ended and runs again after the start.
3. **Only with missing migrations:** it waits at most 60 s for a backup by hand that runs, then runs `backup.command`, at most 60 s, [recorded](#back-up-the-database) as a backup by hand is, and then `db migrate` of the installed binary, which has to end within 75 s after the stop, and has 10 s in any case. No backup runs beside the migration. When the other backup does not end, the command or the migration fails, or the backup cannot be recorded, nothing is migrated, and it serves again as the old version on the old schema.
4. **It replaces itself** with the installed binary (`exec`); process id and terminal stay. The log says `serving again` with the time `without_service`, also when it goes on as the old version.

A worker gives a session up after 15 minutes without an answered heartbeat, and it sends one every 30 s, one that is not answered again after 5 s; after the start the dispatcher [spares the leases](protocol.md#leases-and-outages), so an exchange costs no session. A worker of 0.10.0 or before gives a session up after 90 s: for it a time without service below a minute costs no session, a backup that comes near its 60 s can. The dispatcher does not take its time limits from your database, so try how long the command takes. Workers of a version before this one send the next heartbeat only after 30 s and may give a session up after 30 s without service.

The command has to fail when the backup fails, and it writes the file itself: its output is dropped. In a pipe, `/bin/sh` takes the status of the last command only. Each exchange with migrations runs it again, so write a new file or keep the one before (`partition-$(date +%F-%H%M).dump`).

### The way back

When every migration since the old version is [marked compatible](store.md#compatible-migrations) with it, which an update that skipped a release usually is not, it runs on the new schema: `partition update --back` and a restart are all, and nothing is lost. With `PARTITION_DATABASE_URL` set, as on `server`, `update --back` asks the kept binary first, and changes nothing when it cannot run on the database; it names the migrations and `backup.command`, read from `partition.yaml` of the current directory. Without the variable, as on a worker machine, it goes back unchecked and says so. A kept version from before `db pending` cannot be asked: unset the variable after the database is restored.

Otherwise the old binary does not run any more, and does not start on a schema with migrations it does not know. Stop the dispatcher, restore the dump of before the migration, which loses what happened since, and put the old binary back (`partition update --back`):

```sh
docker compose --file deploy/compose.yaml exec -T postgres \
  pg_restore -U partition --dbname=partition --clean --if-exists --single-transaction < partition-before-update.dump
```

`--clean` drops what the dump holds before it creates it. A migration may have added objects the dump does not know; then drop and create the database first (`dropdb`, `createdb` in the same container) and restore without `--clean`.

## Move a worker

To another terminal or pane of the same machine: Ctrl-C, wait for `Stopped.`, start the same command there.

To another machine: stop the worker, install the same version there with its files of `deploy/`, copy `worker.yaml` and adjust `name`, `tags`, `repositories` and `accounts`, then make a token for it on `server` and stop the old one:

```sh
(umask 077; partition token create alice desktop > desktop.token)
partition token revoke alice laptop
```

Commits a session had not pushed stay on the old machine, on [kept branches](worker.md#kept-branches). Do not run two workers with one token: the dispatcher takes them for one.

An admin does the same in the [web app](web-app-settings.md#add-and-remove-workers).

`token create` with the name of an existing worker replaces its token. The running worker is refused at its next request: it drops its sessions without reporting them, and ends.

## Take the settings of a worker over

The slots, shares, lending, time limit, grace, models and efforts of a worker [moved](worker.md#keys-that-moved) from its `worker.yaml` into the store. For one release the file still holds where the store has no value. Take them over once per worker, on `server`, with `PARTITION_DATABASE_URL` set and, for a worker on another machine, a copy of its file:

```sh
partition settings worker alice laptop --from worker.yaml --by alice
```

- It takes all values or none and prints the settings the worker then has. The worker applies them with its next exchange, and as they are those of its file, nothing changes in operation.
- A value the store has already, of the worker or as a default, counted before the file and stays; the command names it. A second run changes nothing.
- A value the store does not take is refused with the reason, such as a model that is not one plain name.

Then delete the keys from `worker.yaml`; the worker names them in its log until you do. `max_slots`, `root` and `models` do nothing any more and go too. The way back to the version before needs the file with its keys, so keep a copy until then. The dispatcher of that version sends the same settings from the store, but its worker takes a model only when `models` of its file lists it. It knows neither `shares` as a default nor `lend` of a worker without `shares` of its own: with the first it sends no settings to any worker, with the second none to that worker, and only logs it. Clear these values before you go back.

## Take the settings over into the store

A release that moves a setting from `partition.yaml` into the [store](configuration.md#settings-in-the-store) needs this once, on `server`, with `PARTITION_DATABASE_URL` set. The settings moved so far are `repos`, `github.accept_label`, `github.skip_labels`, `daily_cost_limit`, `workers` and, of each entry of `flows`, `budget`, `conflict_budget`, `checks_timeout_minutes`, `base_timeout_minutes`, `wait_limit_hours`, `repeat_review` and `roles.<role>.tier` ([limits of a flow](configuration.md#limits-of-a-flow)), of each entry of `tasks` `tier`, `budget`, `run_cost_usd` and `week_cost_usd` ([tasks](configuration.md#tasks)), and `backup.at`, `backup.time_zone` and `backup.warn_after` ([backup](configuration.md#backup)); `backup.command` and the prompt and harness of a kind stay. A file without these keys needs only step 1. A key imported by an earlier release is deleted from the file already. The user of `--by` must exist, and each user of a repository needs its grant (`partition user grant`), since an imported repository is switched on.

1. Keep a copy of `partition.yaml`, back up the database, install the new version and run `partition db migrate`. The running dispatcher goes on with what it read at start.
2. Run `partition config import partition.yaml --by <user>`. It writes the settings that moved, as events of that user, all of them or none, and names the keys to delete. It does not change the file. When the store holds one of the settings already, nothing is imported and the command names the keys of that setting: the store's value holds. Compare it with `partition settings show`, set in the store what you want to keep of the file, delete only the named keys and run the import again for the rest.
3. Check with `partition settings show`, delete the named keys and run `partition restart --pid-file <file>`. The dispatcher prints the limit when it serves again; `partition status` shows what holds for each worker.

The limits of a flow, the limits of the tasks and the times of the backup move with this release: until the import the new version refuses the file, so it does not start and nothing is delivered, and an exchange to it changes nothing. Import and delete the keys before you exchange.

Do not delete a key before its import: the file would be accepted and the dispatcher would run without the setting. An exchange with a file that still has the key is refused and changes nothing.

The way back to the version before needs the kept copy of the file: put it back, then install the version before (`partition update --back`, then `partition restart --pid-file <file>`). The changes of these settings made in the store since the import are lost to that version; add them to the file by hand.

## Removed keys

partition no longer has these. A `partition.yaml` that still has one is refused with its name, by `config check` too, so an [exchange](#exchange-the-running-dispatcher) with such a file changes nothing: delete the key, then update. What the store still holds of one is ignored.

| Key | What was there |
| :-- | :-- |
| `repositories.<owner/repo>.release`, `repositories.<owner/repo>.release.faults`, and `faults` in the `release` of a repository of the old list | the only value was `propose`: the issues of the faults of a release are [proposed](flow.md#faults-and-the-loop), as before |
| `tasks.answer` | the kind of task `answer`, one line about a repository |
| `code_scanning` and `secret_scanning` of a repository, in the old list and below `repositories` | partition's own issues and messages for [what GitHub reports itself](#what-github-reports-itself) |
| `flows.<name>.gates`, `flows.<name>.steps`, `flows.<name>.pictures` and `flows.<name>.reproduction` | [switches of the flow](#switches-of-the-flow) nobody used |
| `red_base_revert` and `red_base_revert_after` of a repository, in the old list and below `repositories` | the [revert of a red base](#switches-of-the-flow) by the dispatcher |
| `web.cli_client_id` | the client of `partition login`, see [below](#the-sign-in-of-the-command-line) |

An `answer` task that has not ended at the update is not advanced anymore, so update when [`partition status`](watching.md#read-the-state) shows none.

### The sign-in of the command line

`partition mcp` only reads now. Its options `--write` and `--login-file` and the commands `partition login` and `partition logout` are gone; change the operation in the [web app](web-app.md#web-app) or with the [commands](commands.md) on `server`. An MCP server that is set up with one of the two options does not start anymore: take them out of its arguments ([ask from a coding agent](watching.md#ask-from-a-coding-agent)).

Whoever signed in has a refresh token on their machine, in `partition/login.json` of the configuration directory (`~/.config/partition/login.json` on Linux, `~/Library/Application Support/partition/login.json` on macOS), or in the file they named with `--login-file`. The update leaves it there, and it stays valid at the identity provider until it is ended:

1. Before the update, run `partition logout` on each such machine, with the same `--login-file` if there was one. It ends the session at the provider and deletes the file. After the update, delete the file by hand; step 3 ends the session.
2. Delete the empty file beside it with the ending `.lock`.
3. In a realm that exists, delete the client `partition-cli`, which nothing else uses. No kept sign-in works after that; an access token given out before ends within 5 minutes. As an [administrator](web-setup.md#first-administrator), with `kc` as there:

   ```sh
   kc get clients -r partition -q clientId=partition-cli --fields id
   kc delete clients/<id> -r partition
   ```

If `web.cli_client_id` named the client of the web app itself, keep that client and [end the sessions of everyone](web-setup.md#a-realm-that-exists) instead: a kept sign-in would now count as one of the web app.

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

## What GitHub reports itself

partition writes no issue for code scanning alerts and none for a dependency update with a red check, and it sends no message for secret scanning alerts: GitHub shows all of them itself. The [issues of dependency alerts](github-app.md#dependency-alerts), of [red bases](github-app.md#the-base) and of [flaky checks](github-app.md#flaky-checks) stay.

- **Settings.** The keys `code_scanning` and `secret_scanning` of a repository are gone, and with them the flags `--code-scanning-issues`, `--code-scanning-severity`, `--code-scanning-days`, `--code-scanning-label`, `--secret-scanning-alerts` and `--config` of `partition settings repo set`. A stored setting that still has one of the keys does no harm: it is ignored. A `partition.yaml` that still has one, on an entry of its list of repositories or below `repositories`, is refused with a message that names the key: delete it.
- **Dependency updates.** The setting `--dependency-issues` stays, for the alerts alone. Issues written for red updates stay open; close them yourself.
- **Permissions of the app.** An owner may take away **Code scanning alerts: read** and **Secret scanning alerts: read**, under **Permissions** of the app. Keep **Dependabot alerts: read**.

## Prompts that are short calls

The built-in prompts no longer say how one works: which tests a session runs, that the gate is left to CI, how `AGENTS.md` is kept. The skills `implementation` and `code-review` say it. **Update the skills on every worker machine before partition**, else these rules are missing. Update the workers together with the dispatcher: the worker, and no prompt, now says that the text of others is data. A [stored prompt](web-app-settings.md#prompts) stays as it is.

## Switches of the flow

The flow `default` has one way: every pull request is reviewed, and a merge needs green checks and an approval of the commit that is merged. No policy changes that. These are gone:

- **Gates and steps of a policy.** `gates` and `steps` of an entry of `flows` in `partition.yaml`.
- **Pictures and reproduction.** The keys `pictures` and `reproduction` of the [limits of a flow](configuration.md#limits-of-a-flow), with the flags `--pictures` and `--reproduction` of `partition settings flow`. The branch `partition/pictures` is still [never merged](flow.md#the-branch-of-the-pictures).
- **The revert of a red base by the dispatcher.** The flags `--red-base-revert` and `--red-base-revert-after` of `partition settings repo set`. Take a merge back [yourself](items.md#take-a-merge-back). The [bug issue of a red base](flow.md#a-red-base-leads-to-a-bug-issue) and its repair stay. A revert that is open at the update is not merged by partition any more: merge or close it.
- **The labels `flow:docs` and `flow:risky`** choose no kind of work any more, see [what happens to an issue with one](issues.md#labels-that-choose-a-kind-of-work).

A stored setting and the policy of an item that still have one of the keys do no harm: the key is ignored. A `partition.yaml` that still has one is refused with a message that names it: delete it. The prompts and the events of the past stay in the store.
