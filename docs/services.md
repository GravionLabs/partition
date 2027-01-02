# Services and terminals

How the processes of an instance stay up: as services of your account or in terminals.

| Operating system | Services | Section |
| :-- | :-- | :-- |
| Linux | systemd user units: database, sign-in, dispatcher, workers | [Run as services](#run-as-services) |
| macOS | a LaunchAgent for a worker | [Worker on macOS](#run-a-worker-as-a-service-on-macos) |

partition installs nothing: you copy example files of `deploy/` and switch them on ([ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). Never make them system units or LaunchDaemons, and never run them as root.

**As services, work goes on, and costs money, when nobody watches.** Before you switch on, set a [daily cost limit](queue.md#daily-cost-limit). To stop new sessions, [pause](queue.md#pause). Both hold over a restart.

## Run as services

For Linux. Needs: a first run [by hand](running.md#1-database) that works, with its files, tokens and logins.

### The files

| Path | What |
| :-- | :-- |
| `~/.local/bin/partition` | the binary ([install](running.md#by-hand)) |
| `~/partition/` | the directory of [the guide to run it](running.md): `partition.yaml`, certificate, keys, `deploy/`, and per worker `<name>.yaml` and `<name>.token` |
| `~/.config/partition/service.env` | **the one place of the `PATH`** of the services; addresses and further flags |
| `~/.config/partition/database.env` | `PARTITION_DATABASE_URL`, mode 0600 |

The units expect these paths; another place means editing the units. With the files of [a release](running.md#the-files-of-deploy), in `~/partition`:

```sh
mkdir -p ~/.config/partition ~/.config/systemd/user
cp deploy/service.env.example ~/.config/partition/service.env     # then fill in, with full paths
(umask 077 && cp deploy/database.env.example ~/.config/partition/database.env)
chmod 600 ~/.config/partition/database.env                        # then set the password of deploy/.env
cp deploy/partition-dispatcher.service deploy/partition-worker@.service ~/.config/systemd/user/
```

`service.env` has these variables ([the example](../deploy/service.env.example) says more):

| Variable | Value |
| :-- | :-- |
| `PATH` | where the services find `git`, `gh`, the harness and the build tools (`command -v git gh claude`) |
| `PARTITION_LISTEN` | address of the dispatcher host with a port, for `--listen` |
| `PARTITION_DISPATCH_FLAGS` | further flags of the dispatcher, such as `--web-listen 192.168.1.10:8446 --web-cert web.crt --web-key web.key`; may be empty |
| `PARTITION_DISPATCHER_URL` | URL of the dispatcher, for the workers |
| `PARTITION_WORKER_FLAGS` | further flags of the workers; may be empty |

- No unit holds a secret. The services use your logins of `gh` and the harness.
- A login that only a desktop session can unlock does not work after a restart without one.
- A worker can run [under an account of its own](worker-account.md) instead.
- The name behind the `@` of a worker unit names its files: `partition-worker@worker-1` reads `worker-1.yaml` and `worker-1.token`.
- A second worker on a machine needs its own token, configuration and `repositories` folder.

### Switch on

1. Stop the processes you started by hand (Ctrl-C).
2. Start the database and, if used, Keycloak with their restart policies. Name both files in every later `up`: without the second one the policy is gone.

   ```sh
   docker compose -f deploy/compose.yaml -f deploy/compose.restart.yaml up -d
   docker compose -f deploy/compose.keycloak.yaml -f deploy/compose.keycloak.restart.yaml up -d
   ```

3. Check that Docker starts with the machine (`systemctl is-enabled docker`).
4. Enable the units, and lingering, so that they start without a login. `enable-linger` may ask for an administrator's password.

   ```sh
   systemctl --user daemon-reload
   systemctl --user enable --now partition-dispatcher.service partition-worker@worker-1.service
   loginctl enable-linger
   partition status --dispatcher https://<dispatcher host>:8443 …
   ```

### How they behave

| Event | What happens |
| :-- | :-- |
| Failure | restart after 10 seconds; the dispatcher is tried for at least 5 minutes while the database is away; after 35 starts within 15 minutes a unit stays down |
| Revoked worker token | the worker ends and is retried up to that limit; it does not recover |
| Stop by you | stays until you start the unit, or, if enabled, until the next restart of the machine |
| `systemctl --user stop 'partition-worker@*'` | SIGTERM to the worker; sessions end within `grace` (10 minutes); systemd kills after 12 minutes (`TimeoutStopSec`) |
| Restart of the machine | systemd limits the stop of the user: stop the workers yourself first |

If you raise `grace`, in the file or the [settings of the store](worker.md#settings-of-the-dispatcher), raise `TimeoutStopSec` too.

For a unit that stays down:

1. Read the `Status:` line of `systemctl --user status`. It holds the last line partition wrote, such as `the dispatcher refused the worker: revoked_token`. It is empty if your account cannot read the journal.
2. Fix the reason.
3. Start the unit again:

   ```sh
   journalctl --user -u partition-dispatcher.service -n 30    # what led to it
   systemctl --user reset-failed partition-dispatcher.service
   systemctl --user start partition-dispatcher.service
   ```

**Updates stay with you.**

- An admin can [start one in the web app](updating.md#update-partition-in-the-web-app) if `partition.yaml` allows it.
- [`partition update --restart`](updating.md#update-with-one-command) takes the pid files `$XDG_RUNTIME_DIR/partition-dispatcher/dispatcher.pid` and `$XDG_RUNTIME_DIR/partition-worker-worker-1/worker.pid` and leaves the start to systemd.
- When a release changes the units, copy them again and run `systemctl --user daemon-reload`.

### Read the log

```sh
systemctl --user status partition-dispatcher.service 'partition-worker@*'
journalctl --user -u partition-dispatcher.service -u 'partition-worker@*' --since today -f
```

If `journalctl --user` shows nothing, your account may need the group `systemd-journal`.

### Back to a terminal

```sh
systemctl --user disable --now partition-dispatcher.service partition-worker@worker-1.service
docker compose -f deploy/compose.yaml up -d                    # without the file of restart policies
docker compose -f deploy/compose.keycloak.yaml up -d
loginctl disable-linger                                        # only if nothing else of yours needs it
rm ~/.config/systemd/user/partition-dispatcher.service ~/.config/systemd/user/partition-worker@.service
systemctl --user daemon-reload
```

Then [start by hand](running.md#5-start-the-dispatcher).

## Run a worker as a service on macOS

The worker runs as a LaunchAgent of your account, started by a small app, `Partition Worker.app`.

- The app is needed for the Local Network permission: a bare binary started by launchd gets `connect: no route to host`, and macOS asks nothing.
- You build it once from [`deploy/macos/`](../deploy/macos/). No release holds it, and a new version of partition needs no new app.
- It **starts at your login**, not before: a session needs your keychain. `gh` and the harness need a stored login.

First run a worker [by hand](running.md#6-start-the-workers), then stop it.

### Build and fill in

Needs: Xcode Command Line Tools (`xcode-select --install`), `partition` in `~/.local/bin`, and in `~/partition` the worker's files (here `worker-2.yaml` and `worker-2.token`, mode 0600) and `deploy/` of [a release](running.md#the-files-of-deploy) or a clone.

```sh
cd ~/partition
deploy/macos/build-app.sh ~/Applications
mkdir -p ~/Library/LaunchAgents
cp deploy/macos/io.gravionlabs.partition-worker.plist ~/Library/LaunchAgents/
```

Edit the copy with full paths, as launchd expands no `~` and no `$HOME`:

1. Replace every `/Users/you` with your home directory.
2. Set the URL of `--dispatcher` and the names of your token and configuration files.
3. Set `PATH` to the directories of `git`, `gh`, the harness and the build tools.
4. Check the file: `plutil -lint ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist`. It holds no secret.

### Switch on and allow the local network

1. Switch on: `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist`
2. Allow the question whether Partition Worker may find devices in your local network. The switch is later in System Settings → Privacy & Security → Local Network.
3. Check with `partition status`. A worker without the permission looks alive and does nothing.

The first `register` can fail once with `no route to host`; the worker retries and registers about 10 seconds later. **Building the app again may make macOS ask again.**

### Read the log

```sh
tail -f ~/Library/Logs/partition-worker.log
launchctl print gui/$(id -u)/io.gravionlabs.partition-worker    # state, process id, last exit code
```

The file only grows; partition does not rotate it.

### Stop

```sh
launchctl kill SIGTERM gui/$(id -u)/io.gravionlabs.partition-worker
# wait until the log says Stopped., then:
launchctl bootout gui/$(id -u)/io.gravionlabs.partition-worker
```

- The worker lets its sessions end within `grace` (10 minutes) and exits with 0, which launchd does not restart.
- Without `bootout`, the agent starts again at your next login.
- Never stop with `bootout` alone: launchd kills the app **after 60 seconds**. The worker, in its own process group, goes on, unknown to launchd.

### Restart

Stop with `launchctl kill SIGTERM` and, once the worker has ended:

```sh
launchctl kickstart gui/$(id -u)/io.gravionlabs.partition-worker
```

After a change of the property list, use `bootout` and `bootstrap` instead.

### How it behaves

| Event | What happens |
| :-- | :-- |
| Failure | restart at least 30 seconds after the last start; an exit with 0 is not restarted |
| Revoked token | restarted for ever, as launchd has **no restart limit**: read the log and `bootout` |
| Crash or restart of the machine | `~/partition/worker.pid` may be left; if its number belongs to another process, the worker refuses to start and names the file: remove it |
| Update | `partition update --restart worker.pid` in `~/partition` leaves the start to launchd ([update](updating.md#update-with-one-command)) |

Not tried on a real machine yet ([#360](https://github.com/GravionLabs/partition/issues/360)): a login after a restart of the machine, an update of the running worker and a stop while a session runs.

### Back to a terminal

[Stop](#stop) it, then:

```sh
rm ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist
rm -r ~/Applications/"Partition Worker.app"
```

Then [start by hand](running.md#6-start-the-workers), in a terminal that has the Local Network permission.

## The backup of the day

With [`at` of the setting `backup`](configuration.md#the-backup-of-the-day) the dispatcher backs up the database once a day, as a service or in a terminal. No timer is needed.

- A service that was down at that time backs up after its start.
- The command runs with the environment of the service: the program it calls has to be on the `PATH` of the unit.

## A machine that slept or was restarted

| Timer ([leases and outages](protocol.md#leases-and-outages)) | Time |
| :-- | :-- |
| Lease ends after the last heartbeat, while the dispatcher runs | 2 minutes |
| A started dispatcher spares the leases that were live when it last ran | 5 minutes |
| A worker keeps a session whose heartbeats get no answer | 15 minutes |

So a dispatcher outage of at most 15 minutes ends no session of a worker that runs on.

- **A worker machine slept** for more than 2 minutes: its leases ended and the sessions were queued again; one that counts against a budget counts again. On waking, the worker stops the session, sends nothing and pulls on. No restart needed ([lease](worker.md#lease)).
- **A worker machine was restarted,** without a service: [start the worker](running.md#6-start-the-workers) again; it cleans up left-over worktrees.

**The dispatcher host was restarted** without [services](#run-as-services):

1. Start the [database](running.md#1-database), the [dispatcher](running.md#5-start-the-dispatcher) and its [workers](running.md#6-start-the-workers), with `PARTITION_DATABASE_URL` set as before.
2. Start Keycloak and Seq if you use them.

The dispatcher resumes from the event log. Workers elsewhere need no restart. A session on the dispatcher host ended with it; its lease expires 5 minutes after the start.

## A closed terminal

- **Of a worker:** it takes no new job, and running sessions can end at once, reported as `cancelled`. The signal can arrive twice, like a second Ctrl-C without `grace`. To let sessions finish, press Ctrl-C and wait for `Stopped.` first.
- **Of the dispatcher:** it ends at once; with [`backup.command`](configuration.md#backup) it stops as with Ctrl-C and ends a running backup. Start it again; a session without an answered heartbeat for 15 minutes is stopped.

## tmux and poimen

To keep a process running after its window closes, run it in [tmux](https://github.com/tmux/tmux/wiki). It does not survive a reboot.

```sh
tmux new-session -s partition
partition worker --dispatcher https://<dispatcher host>:8443 --token-file worker-2.token --config worker.yaml
```

- Detach with Ctrl-b d, return with `tmux attach -t partition`.
- Closing the pane, or `tmux kill-session`, is a [closed terminal](#a-closed-terminal).
- A pane of [poimen](https://github.com/GravionLabs/poimen) works like a terminal.
- On macOS such a pane needs the Local Network permission: see [`no route to host`](running.md#no-route-to-host-on-macos).
