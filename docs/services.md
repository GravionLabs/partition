# Services and terminals

How the processes of an instance stay up: as services of your account, or in terminals, and what happens when a machine sleeps or a terminal closes.

## Run as services

On `server` (Linux), database, sign-in, dispatcher and workers can run as services of your account: they come back after a crash and after a restart of the machine ([ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). partition installs nothing: you copy the example files of `deploy/` and switch them on. Never make them system units and never run them as root. This section is about `server`; on a Mac, [a worker runs as a LaunchAgent](#run-a-worker-as-a-service-on-macos).

**Work then goes on, and costs money, when nobody watches.** A closed terminal no longer stops it. To stop new sessions, [pause](queue.md#pause), and set a [daily cost limit](queue.md#daily-cost-limit) before you switch on; both hold over a restart.

Do a first run [by hand](running.md#1-database-on-server) before: the files, tokens and logins have to work.

### The files

The units expect:

| Path | What |
| :-- | :-- |
| `~/.local/bin/partition` | the binary ([install](running.md#by-hand)) |
| `~/partition/` | the directory of [the guide to run it](running.md): `partition.yaml`, certificate, keys, `deploy/`, and per worker `<name>.yaml` and `<name>.token` |
| `~/.config/partition/service.env` | **the one place of the `PATH`** of the services, with `gh` and the harness; the addresses of dispatcher and workers and their further flags |
| `~/.config/partition/database.env` | `PARTITION_DATABASE_URL`, mode 0600 |

Another place for one of them means editing the units. With the files of [a release](running.md#the-files-of-deploy), in `~/partition`:

```sh
mkdir -p ~/.config/partition ~/.config/systemd/user
cp deploy/service.env.example ~/.config/partition/service.env     # then fill in, with full paths
(umask 077 && cp deploy/database.env.example ~/.config/partition/database.env)
chmod 600 ~/.config/partition/database.env                        # then set the password of deploy/.env
cp deploy/partition-dispatcher.service deploy/partition-worker@.service ~/.config/systemd/user/
```

`command -v gh claude git` in your terminal shows which directories the `PATH` needs. No unit holds a secret. The services use your logins of `gh` and the harness (a worker can run [under an account of its own](worker-account.md) instead); a login that only a desktop session can unlock does not work after a restart without one. Web app and log viewer are further flags of the dispatcher, in `PARTITION_DISPATCH_FLAGS`, such as `--web-listen 192.168.1.10:8446 --web-cert web.crt --web-key web.key`.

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
- **Updates stay with you.** An admin can [start one in the web app](updating.md#update-partition-in-the-web-app) when `partition.yaml` allows it. [`partition update --restart`](updating.md#update-with-one-command) takes the pid files of the units, `$XDG_RUNTIME_DIR/partition-dispatcher/dispatcher.pid` and `$XDG_RUNTIME_DIR/partition-worker-server/worker.pid`, and leaves the start of a process to systemd. When a release changes the units, copy them again and run `systemctl --user daemon-reload`.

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

Then [start by hand](running.md#5-start-the-dispatcher-on-server) as before. `up -d` without the file takes the restart policy away again.

## Run a worker as a service on macOS

On `laptop`, a worker can run as a LaunchAgent of your account ([ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). partition installs nothing: you build a small app from [the files of `deploy/macos/`](../deploy/macos/) once, copy the example property list and switch it on. Never make it a LaunchDaemon and never run it as root.

The app, `Partition Worker.app`, is a launcher. macOS gives the Local Network permission to an app, not to a bare binary that launchd starts: such a worker gets `connect: no route to host`, and macOS asks nothing. The app starts the installed `partition` as its child, so macOS asks for the app and gives the permission to it. No release holds it: you build it once, and it stays for every new version of partition.

**Work then goes on, and costs money, when nobody watches.** Before you switch on, [pause](queue.md#pause) or set a [daily cost limit](queue.md#daily-cost-limit). The agent **starts at your login**, not before it: a session needs your keychain. `gh` and the harness need a login stored on the machine.

Do a first run [by hand](running.md#6-start-the-workers) before, and stop that worker.

### Build and fill in

You need the Xcode Command Line Tools (`xcode-select --install`), `partition` in `~/.local/bin` and, in `~/partition`, the files of the worker (here `laptop.yaml` and `laptop.token`, mode 0600) and `deploy/` of [a release](running.md#the-files-of-deploy) or of a clone.

```sh
cd ~/partition
deploy/macos/build-app.sh ~/Applications
mkdir -p ~/Library/LaunchAgents
cp deploy/macos/io.gravionlabs.partition-worker.plist ~/Library/LaunchAgents/
```

Then edit the copy. launchd expands no `~` and no `$HOME`, so write full paths:

- replace every `/Users/you` with your home directory;
- set the URL of `--dispatcher`, and the names of your token and configuration files;
- set `PATH` to the directories of `git`, `gh`, the harness and what the sessions build with (`command -v git gh claude` in your terminal shows them).

The file holds no secret. `plutil -lint ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist` checks that it is well formed.

### Switch on and allow the local network

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist
```

macOS asks once whether Partition Worker may find devices in your local network. Allow it; you find the switch later in System Settings → Privacy & Security → Local Network. The first `register` after a start can still fail once with `no route to host`; the worker tries again and registers about 10 seconds later. Then check with `partition status`, as on `server`: a worker without the permission looks alive and does nothing.

**Building the app again may make macOS ask again**, as its signature changes. A new version of partition needs no new app.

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

The signal reaches the worker once: it lets its sessions end within `grace` (10 minutes) and exits with 0, which launchd does not restart. Without the `bootout`, the agent starts again at your next login.

Do not stop with `bootout` alone: launchd kills the app **after 60 seconds**, whatever `ExitTimeOut` of a LaunchAgent says, long before `grace` ends. The worker, in a process group of its own, goes on then, but launchd no longer knows it.

### Restart

Stop with `launchctl kill SIGTERM` as above and, once the worker has ended, start it again:

```sh
launchctl kickstart gui/$(id -u)/io.gravionlabs.partition-worker
```

After a change of the property list, `bootout` and `bootstrap` it instead: launchd reads the file at the `bootstrap`.

### How it behaves

- **A failure restarts**, after at least 30 seconds since the last start; an exit with 0 does not. launchd has **no limit for the number of restarts**, unlike the systemd units: a worker whose token was revoked is started again for ever. Read the log, and `bootout` it.
- **A restart or a crash of the machine** can leave `~/partition/worker.pid` behind. If its number belongs to another process by then, the worker refuses to start and names the file: remove it.
- **Updates stay with you**, as on `server`: the worker has its pid file and `PARTITION_SERVICE`, so [`partition update --restart worker.pid`](updating.md#update-with-one-command), run in `~/partition`, leaves the start to launchd.

Not tried on a real machine yet ([#360](https://github.com/GravionLabs/partition/issues/360)): a login after a restart of the machine, an update of the running worker and a stop while a session runs.

### Back to a terminal

Stop it as [above](#stop), then:

```sh
rm ~/Library/LaunchAgents/io.gravionlabs.partition-worker.plist
rm -r ~/Applications/"Partition Worker.app"
```

Then [start by hand](running.md#6-start-the-workers) as before, in a terminal that has the Local Network permission.

## The backup of the day

With [`at` of the setting `backup`](configuration.md#the-backup-of-the-day) the dispatcher backs the database up once a day by its own clock, as a service or in a terminal; `deploy/` has no timer for it, and none is needed. A service that was down at that time backs up after its start. The command runs with the environment of the service, so a program it calls has to be on the `PATH` of the unit.

## A machine that slept or was restarted

A lease ends 2 minutes after the last heartbeat, but only while the dispatcher runs: after a start it spares the leases that were live when it last ran for 5 minutes, and a worker keeps a session for 15 minutes while its heartbeats get no answer ([leases and outages](protocol.md#leases-and-outages)). So an outage of the dispatcher, of at most 15 minutes, ends no session of a worker that runs on.

- **A laptop slept** for more than two minutes while the dispatcher ran: its leases ended, and the dispatcher queued those sessions again; a session that counts against a budget counts again. When the machine wakes, the worker learns that its lease is lost, stops the session, sends nothing and goes on pulling. It needs no restart. See [the lease](worker.md#lease).
- **A worker machine was restarted,** without a service: nothing of partition runs. Start the worker again ([step 6](running.md#6-start-the-workers)); it cleans up the worktrees left over.
- **`server` was restarted,** without [services](#run-as-services): start the database, the dispatcher and its worker again (steps [1](running.md#1-database-on-server), [5](running.md#5-start-the-dispatcher-on-server) and [6](running.md#6-start-the-workers)), with `PARTITION_DATABASE_URL` set as before, and Keycloak and Seq if you use them. The event log lets the dispatcher resume where it stopped. Workers elsewhere keep trying and need no restart; their sessions go on when the dispatcher is back within 15 minutes. A session of the worker on `server` ended with the machine: its lease expires 5 minutes after the start.

## A closed terminal

- **Of a worker:** the worker gets SIGHUP and takes no new job, but closing the terminal can end the running sessions at once. With any shell, the signal can arrive twice, and the worker takes the second one like a second Ctrl-C, without the `grace` time. What is stopped is reported as `cancelled`. To let running sessions finish, press Ctrl-C and wait for `Stopped.` before you close the terminal.
- **Of the dispatcher:** it ends at once, without finishing open requests; with [`backup.command`](configuration.md#backup) it stops as with Ctrl-C and ends a running backup. Workers keep trying; a session whose heartbeat is not answered for 15 minutes is stopped. Start the dispatcher again.

## tmux and poimen

To keep a worker or the dispatcher running after its window closes, run it in [tmux](https://github.com/tmux/tmux/wiki), which you start by hand; it is no service and does not survive a reboot (for that, [run as services](#run-as-services)):

```sh
tmux new-session -s partition
partition worker --dispatcher https://<server name>:8443 --token-file laptop.token --config worker.yaml
```

Detach with Ctrl-b d, return with `tmux attach -t partition`. Closing the pane itself, or `tmux kill-session`, is a [closed terminal](#a-closed-terminal).

A pane of [poimen](https://github.com/GravionLabs/poimen) works like a terminal: start the same command in it, and closing the pane closes the terminal. On macOS a worker in a tmux or poimen pane needs the Local Network permission like any other; if it is blocked, see [`no route to host`](running.md#no-route-to-host-on-laptop).
