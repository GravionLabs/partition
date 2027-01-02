# Updating and moving

Update, go back, move a worker. Commands run where [the running guide](running.md) keeps its files. New installation: [install from a release](running.md#install-from-a-release).

## Back up the database

[`backup.command`](configuration.md#backup) of `partition.yaml` makes the backup; partition has no format of its own. To restore, see [restore](restore.md).

By hand, on the dispatcher host:

```sh
export PARTITION_DATABASE_URL=…      # the dispatcher's, as for db migrate
partition db backup                  # reads partition.yaml of this directory
partition db backup --config /path/to/partition.yaml
```

- It runs in the directory of `partition.yaml`, writes to your terminal and ends with its exit status. The dispatcher goes on serving.
- It cannot ask for a password or anything else.
- After 1 hour, or with Ctrl-C, its processes are killed and the run fails.
- It fails without `backup.command`, during another backup (such as the [daily one](configuration.md#the-backup-of-the-day)) and when the run cannot be recorded.

[`partition status`](watching.md#read-the-state) shows the last good backup, or `none recorded`, and warns after [`warn_after`](configuration.md#backup). The one before an [exchange](#exchange-the-running-dispatcher) migrates counts too.

Daily backups need [`at` and `time_zone`](configuration.md#the-backup-of-the-day). The command itself removes old dumps ([example](configuration.md#backup)).

## Update

**Update the dispatcher first, then the workers.** This is the one rule for the order; other pages link here. The [exceptions](#exceptions) below change it for some versions.

A new dispatcher understands older workers; an older one ignores what it does not know, such as [shares](worker.md#shares). [`partition status`](watching.md#read-the-state) shows versions and which workers differ.

Ways to update:

- [One command](#update-with-one-command) per machine, for processes started with `--pid-file`.
- The dispatcher [exchanges itself](#exchange-the-running-dispatcher), instead of steps 2, 4 and 5.
- By hand:

1. Ctrl-C in each worker terminal and wait for `Stopped.`, so running sessions report to the dispatcher that gave them out.
2. Ctrl-C in the dispatcher terminal.
3. On the dispatcher host, [install](running.md#install-from-a-release) the new version and take [its files of `deploy/`](running.md#the-files-of-deploy). Then [copy your files](#copy-your-files). Steps 4 to 6 run in the new directory.
4. Run `partition db migrate`, then `partition config check partition.yaml`.
5. Start the [dispatcher](running.md#5-start-the-dispatcher).
6. On each worker machine, install the same version and start the [worker](running.md#6-start-the-workers) in the directory of its worker file and token file. If you take the files of `deploy/` there too, first copy these two into the new directory.

### Copy your files

With a binary built from the repository the directory stays the same, and there is nothing to copy. Otherwise:

- Copy `deploy/.env` into the new `deploy/`.
- Copy into the new directory: `partition.yaml`, the files it names by a relative path, `dispatcher.crt`, `dispatcher.key` and, if you have them, the worker files, token files and [certificates for browsers](web-setup.md#certificates-for-browsers).
- `cp -p` keeps the mode 0600 of keys and tokens.
- Change full paths in these files that still point to the old directory.

The database volume stays, as long as the folder is still called `deploy`. A running Postgres needs nothing.

### Keep a worker running

A worker started with `--pid-file` may skip step 1 if the new version replaces its binary in place, it stays in its directory and no [exception](#exceptions) changes the order. Then:

1. Before step 2, [`pause`](queue.md#pause) and wait until [`partition status`](watching.md#read-the-state) shows no running session. A session whose heartbeat is not answered for 15 minutes (90 s for a worker of 0.10.0 or before) is stopped.
2. `unpause` after step 5.
3. Install on the worker machine and run `partition restart --pid-file worker.pid`.

The new version takes new jobs at once. The old process ends its sessions and goes on in the same terminal ([what you see](worker.md#exchange-for-the-installed-binary)).

### Exceptions

Find the ones that hold for the version you come from.

- **Without the second factor.** The update changes nothing in an existing Keycloak realm. Take the new [files of `deploy/`](running.md#the-files-of-deploy), set `KEYCLOAK_BACKUP_DIR` and [switch it on](web-setup.md#a-realm-that-exists). Every account then sets up a one-time password at its next sign-in.
  - Going back needs the dump that step made, or `kc update realms/partition -s browserFlow=browser`, which asks a second factor only of who set one up.
  - With [further identity providers](web-setup.md#further-identity-providers), use the dump.
- **0.10.0 or before.** A worker waits for its sessions once more, and its free slots stay empty until the last one ended. Later updates [take new jobs at once](worker.md#exchange-for-the-installed-binary).
- **Without `inherit`.** A session no longer gets the whole environment of the worker, only a [default list](worker.md#environment-of-a-session). A build or login that needs another variable fails until you name it in `inherit` of the worker file.
  - After installing, `partition worker --check` with the arguments of the worker shows what is held back.
  - An older worker refuses the key: add it only once the new version is installed, and remove it before you go back.
  - A worker reads the file at its start or exchange: after a change, run `partition restart --pid-file worker.pid` or stop and start it.
- **Slots and models in the worker file.** They moved to the store. An older worker works with this dispatcher, and the file still holds where the store has no value. [Take the settings of each worker over](#take-the-settings-of-a-worker-over) before the next release.
  - A tier for which the file names no model now has the [built-in one](worker.md#settings-of-the-dispatcher). So `Tier: fast` runs on Haiku also with a worker whose file has no `fast`. Set the models in the store to have it otherwise.
- **Without the kind of an item (before migration `0008`).** Stop the dispatcher (step 2) and dump the database before step 4. An older binary does not run on the new schema, so the dump is the only way back. Dump while Postgres runs, from the directory of `deploy/`, into a file with mode 0600 outside the repository:

  ```sh
  (umask 077 && docker compose --file deploy/compose.yaml exec -T postgres \
    pg_dump -U partition --format=custom partition > partition.dump)
  ```

- **Flow versions that are gone.** An open item on one is not worked on after the update: [find these items first](#items-on-a-version-that-goes).
- **Reviews that give no evidence: workers first.** Update and start the workers while the old dispatcher runs, then the dispatcher. An old worker does not tell its session the shape of the [evidence](flow.md#evidence-of-a-review), which can cost a second review or a handover.
- **The dispatcher found the GitHub App by itself.** The default file and the variables under older names are no longer read, and the dispatcher does not start without a named app. Before step 4, set one of these ([keys](configuration.md#keys)):
  - `github.app_id` and `github.app_key_file`;
  - `github.app_config`, naming a JSON file with them;
  - `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE`, which come before the file.

  A key file that others can read is refused: `chmod 600` it.

### Items on a version that goes

A flow has at most two versions ([details](flow.md#registry-and-versions)). Of `default`, v20 and v21 are left.

1. Before you update, list the open items on a version that goes:

   ```sh
   docker compose --file deploy/compose.yaml exec -T postgres psql -U partition partition -c "
     SELECT repo, number, flow_name, flow_version, step FROM items
     WHERE kind = 'issue' AND flow_name = 'default' AND flow_version < 20
       AND step NOT IN ('new', 'merged', 'closed')
     ORDER BY repo, number"
   ```

2. Let the old version finish them, or close their issues.
3. If `partition.yaml` names one of these versions with [`version`](configuration.md#try-a-version-of-a-flow), take it out.

After the update the dispatcher logs each item that is left. Close its issue, then open and release it again, which starts it on the latest version. Or go back to the release before.

**To go back**, stop the dispatcher and [put the old version back](#the-way-back). It reads every item on the version it had and goes on with the open ones and the events that came meanwhile. 0.15.0 also has the version of an item that was started anew.

## Update with one command

`partition update --restart <pid file>...` installs the release and moves the processes to it in argument order, each after the one before names the new version.

**Give the dispatcher first, then the workers**, as under [update](#update), unless the notes of a release or an exception ask for another order.

Each machine needs:

- `partition` installed [from a release](running.md#with-partition-update), and every process started from that binary with `--pid-file`;
- on the dispatcher host, [`backup.command`](configuration.md#backup) in `partition.yaml`, for a release with migrations.

A worker under [an account of its own](worker-account.md#update-the-worker) has its own binary and is updated in that account.

It acts on its own machine only. If the installed binary has no `--restart` yet, run `partition update` alone first.

**Dispatcher host.** Start each process in its own terminal, as in steps [5](running.md#5-start-the-dispatcher) and [6](running.md#6-start-the-workers), with one flag more:

```sh
partition dispatch … --pid-file dispatcher.pid        # terminal of the dispatcher
partition worker … --pid-file worker.pid              # terminal of the worker, if one runs here
```

In another terminal, in the same directory:

```sh
partition update --check                                        # what is installed and what is there
partition update --restart dispatcher.pid worker.pid            # or with --version 0.2.0
partition status --dispatcher https://<dispatcher host>:8443 …  # all have the new version
```

The dispatcher [exchanges itself](#exchange-the-running-dispatcher), with backup and migration. The worker takes new jobs at once on free slots; its old process ends its sessions, then becomes the new version ([how](worker.md#exchange-for-the-installed-binary)).

Terminals, services and process ids stay. For services, give the same command their pid files.

**Other worker machines**, afterwards, with the dispatcher's version:

```sh
partition update --version 0.2.0 --restart worker.pid
```

**While it waits** it says for what, such as `waiting for 2 sessions to end; partition 0.11.0 takes new jobs meanwhile` (the old process's version number). Ctrl-C ends only the command: sessions go on, the binary stays, and asked processes still switch when ready. It lists who has which version; run it again to go on.

### Started by hand or as a service

| Kind of process | How it is known |
| :-- | :-- |
| Started by hand in a terminal | no `PARTITION_SERVICE` in its environment |
| Of a service | its unit or property list sets `PARTITION_SERVICE` to `systemd:<unit>` (such as `systemd:partition-worker.service`) or `launchd:<label>` |

Other values are refused at start; sessions do not inherit it. A service without it counts as started by hand, so the command would start a second process beside the manager's.

### When a process does not come up

`--limit` (default 3 minutes) is the time to come up after leaving the old version; waiting for sessions does not count.

| What happens | What the command does |
| :-- | :-- |
| A check refuses the version, or backup or migration fails | the process goes on; the old version is put back; nothing further is asked |
| A hand-started process ends or misses the limit | stops it, puts the old version back and starts it with its arguments and directory **in the command's terminal**, which it takes over |
| A service misses the limit, also after its manager restarted it | stops it through its manager, puts the old version back, the manager starts it. A manager's restart that comes up in time counts as up |
| The manager cannot stop the service | changes nothing; names the steps by hand |
| Failure after [compatible migrations](store.md#compatible-migrations) | as above for a process that does not come up; the database stays migrated, no restore |
| Failure after another migration, any process | changes nothing; stops a service that did not come up; names migrations, backup command and [the way back](#the-way-back) steps |

- Already exchanged processes keep the new version until `partition restart`; the command names them.
- It starts no process that was not running; a pid file without one is refused before installing.
- A process without `<pid file>.state` (older version) is exchanged, but without progress, refusals (see its terminal), limit or rollback.
- Only the binary changes. For changed [files of `deploy/`](running.md#the-files-of-deploy) or an [exception](#exceptions), do those steps.

### Operating system differences

A restarted process keeps its environment on Linux; on macOS it gets the command's, so set what it needs there.

Manager commands, which the command runs or, failing that, names:

| | stop | start |
| :-- | :-- | :-- |
| systemd | `systemctl --user stop <unit>` | `systemctl --user reset-failed <unit>`, then `systemctl --user start <unit>` |
| launchd | `launchctl bootout gui/<uid>/<label>` | `launchctl bootstrap gui/<uid> ~/Library/LaunchAgents/<label>.plist` |

### A worker that follows the dispatcher

With `follow_version: true` in its file, a worker installs the version its dispatcher asks for, without ending a session ([how](worker.md#follow-the-version-of-the-dispatcher)).

- It takes only newer, signed, not withdrawn releases.
- If a version does not come up, it goes back itself and does not retry it.
- To go older, run `partition update --back` and `partition restart` on that machine.
- Older workers refuse the key: add it after installing, remove it before going back.

### Update every machine with one command

On the dispatcher host, with `PARTITION_DATABASE_URL` set as for the dispatcher:

```sh
partition update --version 0.18.0 --workers --restart dispatcher.pid
```

1. It changes nothing if the release is withdrawn or older than installed, the database is unreachable or the dispatcher does not run.
2. It installs and [exchanges the dispatcher](#update-with-one-command), with backup, migration and way back as above. If that fails, no worker is asked.
3. It stores the [wanted version](../GLOSSARY.md#wanted-version) and ends. The dispatcher then asks workers one at a time, by user and name, each after the one before reports the version. No session ends, no lease moves.

Give only the dispatcher's pid file. Each worker, also on the dispatcher host, needs `follow_version: true` and [its own binary](worker.md#follow-the-version-of-the-dispatcher); update others on their machine.

[`partition status`](watching.md#read-the-state) shows the wanted version and why each worker lacks it.

| Case | What happens |
| :-- | :-- |
| A worker is switched off | it is passed over, and asked once it registers again, also days later |
| A worker does not take the version or goes back to the one before, also after its turn | the update stops and gives the reason of the worker |
| A worker does not report the version within 15 minutes | the update stops. Not counted: the time a session runs that began before, and the time the dispatcher was down |
| The dispatcher is stopped or started again | the update goes on where it stood; the dispatcher asks only while it has the wanted version itself |

After a stop no further worker is asked, and those that have the version keep it.

1. Look at the reason.
2. A worker whose new version [did not come up](worker.md#when-a-version-does-not-come-up) refuses it again. Update it by hand, or remove `follow_version` from its file and run `partition restart --pid-file worker.pid`, so it is passed over.
3. Run the same command again, or start it in the web app, which leaves the dispatcher alone. Each worker that lacks the version is asked once more.

While an update runs, the same command changes nothing; a newer version replaces it.

### Update the workers in the web app

After the dispatcher has the new version, `partition-admin` can ask the workers with [**Update the workers**](web-app-control-room.md#update-the-workers) on the page **Workers**. It asks for the dispatcher's version only, with the order, stops and skips above. It is refused during an [update of partition](#update-partition-in-the-web-app).

### Update partition in the web app

`partition-admin` can start the whole [update of every machine](#update-every-machine-with-one-command) on the page **Workers**. The owner of the instance allows it in `partition.yaml`, which the dispatcher reads at its start:

```yaml
update:
  web: true
```

Off by default; the page then shows the command. Risk of a taken-over admin account: [security](security.md#releases-and-updates).

The dispatcher takes only the newest release, if newer than itself, signed and not withdrawn. It runs `partition update --version <version> --workers --restart <pid file>` as a separate process that outlives the exchange.

So checks, backup, migration and way back are the command's. A version that does not come up is taken back without the web app or a person, and the page shows the version before and why. After a migration the old version [cannot run on](store.md#compatible-migrations), nothing is put back and the web app stays away: see the dispatcher log and [the way back](#the-way-back).

**What it needs**, else the page names the reason and the command:

| The dispatcher | What is needed |
| :-- | :-- |
| Started in a terminal | `--pid-file`. When a version is taken back, the dispatcher runs on in the background of that terminal. The reason in the web app does not name its process: the pid file does |
| A [user service](services.md) of systemd | `--pid-file`, `PARTITION_SERVICE` as in the units of `deploy/`, and `systemd-run`, which runs the update outside the unit, so systemd does not end it with the dispatcher |
| A service of launchd | `--pid-file` and `PARTITION_SERVICE` |
| In a container | not possible: [update the image](container.md) |

**Refused** during another update (so `partition update` at a shell fails too), a database backup or a dispatcher restart.

**What stays:** [`update.started` and `update.ended`](events.md) (who started, versions, end), and the output as `partition update` lines in the dispatcher log, without database secrets. A process that ended silently, such as by a reboot, shows as failed.

**The way back by hand** (the web app has none). Read [the way back](#the-way-back) first if there were migrations. On the dispatcher host, in the dispatcher's directory:

```sh
partition update --back
partition restart --pid-file dispatcher.pid
```

If the page stays away, run these from there after reading the dispatcher log. `partition version` shows what is installed.

### Update partition by itself

With this in `partition.yaml` the dispatcher starts the [update of the web app](#update-partition-in-the-web-app) itself when there is a newer release:

```yaml
update:
  auto: true
```

Off by default; `update.web` is not needed. **A release of `main` then reaches every machine without a further step** ([security](security.md#releases-and-updates)).

- It checks at start and every 30 minutes, with the button's rules and steps. Only workers that [follow](#a-worker-that-follows-the-dispatcher) are updated.
- It has [the web app's needs](#update-partition-in-the-web-app) (pid file, no container, service setup) and a released dispatcher. Else log and page **Workers** say why, once.
- Other reasons not to start are logged once until they change.
- Its events have `by` `partition` and `via` `dispatcher`.
- A version anyone already started is not started again, even after a failure, rollback or restart. Nor is `partition.previous` beside the binary (newer only after `--back`). Retry by command or button.
- During an update, backup or restart it retries a minute later. If another binary was installed over the running dispatcher, it waits for a person to restart it.

## The signature of a release

From `v0.17.0`, each release has `partition-<version>.sigstore.jsonl`, a [GitHub artifact attestation](https://docs.github.com/actions/security-guides/using-artifact-attestations-to-establish-provenance-for-builds) of each platform's archive and binary.

- `partition update` installs only an archive attested as signed for [`release.yml`](https://github.com/GravionLabs/partition/blob/main/.github/workflows/release.yml) of partition's repository on `main`. No login or server is needed.
- A missing, wrong or undownloadable signature changes nothing; the message says why.
- It proves which workflow and branch built the file, not that the code is good ([security](security.md#releases-and-updates)).
- Older releases need `--allow-unsigned` with `--version <v>`; it changes nothing for later ones.
- `--back` checks no signature and needs no network.
- Sigstore's trust root is in the binary. If its keys change, older binaries refuse new releases: check and [install by hand](running.md#by-hand).
- The [web app pictures](running.md#pictures-of-the-web-app) archive, published minutes later, has only a `.sha256`; nothing here needs it.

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

The dispatcher replaces itself with the installed binary. Process id and terminal stay.

1. Name a command that backs up the database in `partition.yaml` ([backup](configuration.md#backup)):

   ```yaml
   backup:
     command: umask 077 && docker compose --file deploy/compose.yaml exec -T postgres pg_dump -U partition --format=custom partition > partition-before-update.dump
   ```

2. Start the dispatcher with `--pid-file`, install the new version and ask it to exchange:

   ```sh
   partition dispatch … --pid-file dispatcher.pid     # step 5, one flag more
   partition update                                   # or install by hand
   partition restart --pid-file dispatcher.pid        # in another terminal
   ```

The pid file appears once the listeners are open. The new version must replace the started file; it keeps directory, flags, `partition.yaml` and environment.

What the exchange does:

1. **Checks, while still serving:** `version`, `config check` of its `partition.yaml` and `db pending` (missing migrations) with the new binary. It says why and changes nothing when:
   - a check fails;
   - the database has migrations the installed binary does not know and that are not [marked compatible](store.md#compatible-migrations) with it;
   - migrations are missing and `partition.yaml` had no `backup.command` at the start.
2. **It stops serving.** Workers keep their sessions and try again. A running [backup of the day](configuration.md#the-backup-of-the-day) is ended and runs again after the start.
3. **Only with missing migrations:**
   - It waits at most 60 s for a running backup by hand. No backup runs beside the migration.
   - It runs `backup.command`, at most 60 s, [recorded](#back-up-the-database) like a backup by hand.
   - It runs `db migrate` of the installed binary, which has to end within 75 s after the stop, and has 10 s in any case.
   - When the other backup does not end, the command or the migration fails, or the backup cannot be recorded, nothing is migrated. It serves again as the old version on the old schema.
4. **It replaces itself** (`exec`). The log says `serving again` with the time `without_service`, also when it goes on as the old version.

The backup command:

- It must fail when the backup fails. In a pipe, `/bin/sh` takes the status of the last command only.
- It writes the file itself: its output is dropped.
- Each exchange with migrations runs it again, so write a new file or keep the one before (`partition-$(date +%F-%H%M).dump`).

**Time without service.** The dispatcher does not take its time limits from your database, so try how long the command takes.

| Worker | Gives a session up after |
| :-- | :-- |
| This version | 15 minutes without an answered heartbeat. It sends one every 30 s, an unanswered one again after 5 s. After the start the dispatcher [spares the leases](protocol.md#leases-and-outages), so an exchange costs no session |
| 0.10.0 or before | 90 s. Below a minute without service costs no session; a backup near its 60 s can |
| A version before this one | Sends the next heartbeat only after 30 s, and may give a session up after 30 s without service |

### The way back

If all migrations since the old version are [compatible](store.md#compatible-migrations) (rarely after skipping a release), run `partition update --back` and restart; nothing is lost.

- With `PARTITION_DATABASE_URL` set, as on the dispatcher host, `--back` first asks the kept binary. If it cannot run on the database, nothing changes; the migrations and `backup.command` (from `./partition.yaml`) are named.
- Without it, as on a worker machine, it goes back unchecked and says so.
- A kept version older than `db pending` cannot be asked: unset the variable after restoring.

**Otherwise** the old binary does not start on the new schema. Restoring loses everything since the dump.

1. Stop the dispatcher.
2. Restore the dump from before the migration:

   ```sh
   docker compose --file deploy/compose.yaml exec -T postgres \
     pg_restore -U partition --dbname=partition --clean --if-exists --single-transaction < partition-before-update.dump
   ```

3. Put the old binary back: `partition update --back`.

`--clean` drops what the dump holds before it creates it. A migration may have added objects the dump does not know: then drop and create the database first (`dropdb`, `createdb` in the same container) and restore without `--clean`.

## Move a worker

**To another terminal or pane of the same machine:** Ctrl-C, wait for `Stopped.`, start the same command there.

**To another machine:**

1. Stop the worker.
2. Install the same version on the new machine, with its files of `deploy/`.
3. Copy the worker file and adjust `name`, `tags`, `repositories` and `accounts`.
4. On the dispatcher host, make a token for the new worker and revoke the old one:

   ```sh
   (umask 077; partition token create alice worker-2 > worker-2.token)
   partition token revoke alice worker-1
   ```

An admin does the same in the [web app](web-app-settings.md#add-and-remove-workers).

- Commits a session had not pushed stay on the old machine, on [kept branches](worker.md#kept-branches).
- Do not run two workers with one token: the dispatcher takes them for one.
- `token create` with the name of an existing worker replaces its token. The running worker is refused at its next request, drops its sessions without reporting them and ends.

## Take the settings of a worker over

The slots, shares, lending, time limit, grace, models and efforts of a worker [moved](worker.md#keys-that-moved) from its file into the store. For one release the file still holds where the store has no value.

1. Take them over once per worker, on the dispatcher host, with `PARTITION_DATABASE_URL` set and, for a worker on another machine, a copy of its file:

   ```sh
   partition settings worker alice worker-1 --from worker-1.yaml --by alice
   ```

2. Delete the keys from the worker file; the worker names them in its log until you do. `max_slots`, `root` and `models` do nothing any more and go too.

What the command does:

- It takes all values or none and prints the settings the worker then has. The worker applies them with its next exchange; nothing changes in operation.
- A value the store already has, of the worker or as a default, counted before the file and stays; the command names it. A second run changes nothing.
- A value the store does not take is refused with the reason, such as a model that is not one plain name.

**Going back** to the version before needs the file with its keys, so keep a copy. Its dispatcher sends the same settings from the store, with two limits:

- Its worker takes a model only when `models` of its file lists it.
- It knows neither `shares` as a default nor `lend` of a worker without `shares` of its own. With the first it sends no settings to any worker, with the second none to that worker, and only logs it. Clear these values before you go back.

## Take the settings over into the store

A release that moves a setting from `partition.yaml` into the [store](configuration.md#settings-in-the-store) needs this once, on the dispatcher host, with `PARTITION_DATABASE_URL` set. The user of `--by` must exist. Each user of a repository needs its grant (`partition user grant`), since an imported repository is switched on.

1. Keep a copy of `partition.yaml`, back up the database, install the new version and run `partition db migrate`. The running dispatcher goes on with what it read at start.
2. Run `partition config import partition.yaml --by <user>`. It writes the moved settings as events of that user, all or none, and names the keys to delete. It does not change the file.
3. Check with `partition settings show`, delete the named keys and run `partition restart --pid-file <file>`. The dispatcher prints the limit when it serves again; `partition status` shows what holds for each worker.

When the store already holds one of the settings, nothing is imported and the command names its keys: the store's value holds. Compare with `partition settings show`, set in the store what you want to keep of the file, delete only the named keys and run the import again for the rest.

The settings moved so far:

| In `partition.yaml` | Keys |
| :-- | :-- |
| top level | `repos`, `github.accept_label`, `github.skip_labels`, `daily_cost_limit`, `workers` |
| each entry of `flows` ([limits of a flow](configuration.md#limits-of-a-flow)) | `budget`, `conflict_budget`, `checks_timeout_minutes`, `base_timeout_minutes`, `wait_limit_hours`, `repeat_review`, `roles.<role>.tier` |
| each entry of `tasks` ([tasks](configuration.md#tasks)) | `tier`, `budget`, `run_cost_usd`, `week_cost_usd` |
| `backup` ([backup](configuration.md#backup)) | `backup.at`, `backup.time_zone`, `backup.warn_after` |

`backup.command` and the prompt and harness of a kind stay. A file without the moved keys needs only step 1. A key imported by an earlier release is already deleted from the file.

The limits of a flow, the limits of the tasks and the times of the backup move with this release. Until the import the new version refuses the file: it does not start and nothing is delivered, and an exchange to it changes nothing. Import and delete the keys before you exchange.

Do not delete a key before its import: the file would be accepted and the dispatcher would run without the setting. An exchange with a file that still has the key is refused and changes nothing.

**Going back:** put the kept copy of the file back, then `partition update --back` and `partition restart --pid-file <file>`. The version before does not see changes made in the store since the import: add them to the file by hand.

## Removed keys

A `partition.yaml` with one of these is refused by name, also by `config check`, and an [exchange](#exchange-the-running-dispatcher) changes nothing: delete the key, then update. Stored values are ignored, also in an item's policy.

| Key | What was there |
| :-- | :-- |
| `repositories.<owner/repo>.release`, `repositories.<owner/repo>.release.faults`, and `faults` in the `release` of a repository of the old list | the only value was `propose`: the issues of the faults of a release are [proposed](flow.md#faults-and-the-loop), as before |
| `tasks.answer` | the kind of task `answer`, one line about a repository |
| `code_scanning` and `secret_scanning` of a repository, in the old list and below `repositories` | partition's own issues and messages for [what GitHub reports itself](#what-github-reports-itself) |
| `flows.<name>.gates`, `flows.<name>.steps`, `flows.<name>.pictures` and `flows.<name>.reproduction` | [switches of the flow](#switches-of-the-flow) nobody used |
| `red_base_revert` and `red_base_revert_after` of a repository, in the old list and below `repositories` | the [revert of a red base](#switches-of-the-flow) by the dispatcher |
| `web.cli_client_id` | the client of `partition login`, see [below](#the-sign-in-of-the-command-line) |

An `answer` task that has not ended at the update is not advanced any more, so update when [`partition status`](watching.md#read-the-state) shows none.

### The sign-in of the command line

`partition mcp` only reads now. Change the operation in the [web app](web-app.md#web-app) or with the [commands](commands.md) on the dispatcher host.

`partition login`, `partition logout` and the options `--write` and `--login-file` are gone. An MCP server set up with one of these options does not start: remove it from its arguments ([ask from a coding agent](watching.md#ask-from-a-coding-agent)).

Whoever signed in has a refresh token on their machine. It stays valid at the identity provider until it is ended. It is in the file named with `--login-file`, or in:

| System | File |
| :-- | :-- |
| Linux | `~/.config/partition/login.json` |
| macOS | `~/Library/Application Support/partition/login.json` |

1. Before the update, run `partition logout` on each such machine, with the same `--login-file` if there was one. It ends the session at the provider and deletes the file. After the update, delete the file by hand; step 3 ends the session.
2. Delete the empty file beside it with the ending `.lock`.
3. In an existing realm, delete the client `partition-cli`, which nothing else uses. No kept sign-in works after that; an access token given out before ends within 5 minutes. As an [administrator](web-setup.md#first-administrator), with `kc` as there:

   ```sh
   kc get clients -r partition -q clientId=partition-cli --fields id
   kc delete clients/<id> -r partition
   ```

If `web.cli_client_id` named the client of the web app itself, keep that client and [end the sessions of everyone](web-setup.md#a-realm-that-exists) instead: a kept sign-in would now count as one of the web app.

## The old names of the labels

The labels `agent:auto`, `agent:plan` and `agent:proposal` are now `partition:auto`, `partition:plan` and `partition:proposal`. An update changes nothing: in each repository [both names count](configuration.md#the-old-names-of-the-labels) until a person ends its changeover.

Change over one repository after the other, on the dispatcher host, with `PARTITION_DATABASE_URL` set and your own `gh` login, which needs write access to the repository.

1. Correct what is outside partition and names the old labels, such as a decision record or a prompt of another repository. The command changes no document.
2. Change the repository over. The command shows what it will do and does it after a yes, or with `--yes`:

   ```sh
   partition labels rename <owner/repo> --by <user>
   ```

3. If it was interrupted, run it again. It does what is left; after a finished run it says there is nothing to change.
4. Where both labels existed, delete the old one on GitHub: each of its issues has the new one by now.
5. End the changeover; then only the new names count in the repository. It asks like step 2:

   ```sh
   partition labels rename --end <owner/repo> --by <user>
   ```

   It names the open issues that still have an old label and stops, also for one that has the new one too. Take the old label off them, or run step 2 again for those that lack the new one. With `--force` it ends anyway, and an issue with only an old accept label is withdrawn.
6. Once every repository is changed over, if the accept label of the instance had the old name, run `partition settings labels --accept partition:auto --by <user>`. `partition settings repo set <owner/repo> --inherit accept-label --by <user>` lets a repository take it from the instance again.

What step 2 changes:

- A label with only the old name is renamed on GitHub, so every issue has the new name at once. A new label of which neither name exists is created.
- Where both exist, each issue with the old one, also a closed one, gets the new one too and is named.
- The accept label and plan label of the repository are set to the new names if they had an old one, also an accept label from the instance, whose own setting stays.
- No label is deleted, and no issue is withdrawn or accepted again.

**Going back**, while the changeover has not ended:

```sh
partition labels rename --back <owner/repo> --by <user>
```

- It renames the labels to the old names, or where both exist gives the issues with the new one the old one too. It sets accept and plan label back, and creates and deletes no label.
- partition goes on writing the new names, so a new label can appear again; it counts all the same.
- After the end, first run `partition settings repo set <owner/repo> --old-labels-ended=false --by <user>`; the old names then count and `--back` works.
- An issue withdrawn at the end is accepted again once one of the names of its accept label counts.

## What GitHub reports itself

GitHub shows code scanning alerts, red dependency updates and secret scanning alerts itself; partition no longer writes issues or messages for them. Issues for [dependency alerts](github-app.md#dependency-alerts), [red bases](github-app.md#the-base) and [flaky checks](github-app.md#flaky-checks) stay.

- **Flags gone** from `partition settings repo set`: `--code-scanning-issues`, `--code-scanning-severity`, `--code-scanning-days`, `--code-scanning-label`, `--secret-scanning-alerts`, `--config`.
- `--dependency-issues` stays, for alerts only. Close open issues for red updates yourself.
- **App permissions** an owner may remove: **Code scanning alerts: read**, **Secret scanning alerts: read**. Keep **Dependabot alerts: read**.

## Prompts that are short calls

**Update the skills on every worker machine before partition.** The skills `implementation` and `code-review`, not the built-in prompts, now say which tests a session runs, that the gate is left to CI and how `AGENTS.md` is kept.

Update workers together with the dispatcher: the worker, not a prompt, now says that others' text is data. [Stored prompts](web-app-settings.md#prompts) stay.

## Switches of the flow

The flow `default` has one way: every pull request is reviewed, and a merge needs green checks and an approval of the merged commit. No policy changes that. These are gone:

- **Gates and steps of a policy:** `gates` and `steps` of an entry of `flows`.
- **Pictures and reproduction:** the keys `pictures` and `reproduction` of the [limits of a flow](configuration.md#limits-of-a-flow), with the flags `--pictures` and `--reproduction` of `partition settings flow`. The branch `partition/pictures` is still [never merged](flow.md#the-branch-of-the-pictures).
- **Revert of a red base by the dispatcher:** the flags `--red-base-revert` and `--red-base-revert-after` of `partition settings repo set`. Take a merge back [yourself](items.md#take-a-merge-back). The [bug issue of a red base](flow.md#a-red-base-leads-to-a-bug-issue) and its repair stay. Merge or close a revert that is open at the update: partition does not merge it any more.
- **The labels `flow:docs` and `flow:risky`** choose no kind of work any more ([what happens to such an issue](issues.md#labels-that-choose-a-kind-of-work)).

Past prompts and events stay in the store.

## Background

Decisions: [self-change](adr/0009-what-partition-may-change-about-itself.md), [file or store](adr/0010-which-settings-live-in-the-file-and-which-in-the-store.md), [services](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md), [flow limits](adr/0018-limits-and-rules-of-the-flows-live-in-the-store.md).
