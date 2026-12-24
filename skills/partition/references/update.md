# Update, restart, stop and the way back

The full steps and exceptions are under [update](../../../docs/running.md#update). Read them and the release notes of the new version first. **The dispatcher goes first, then the workers.**

## Look

```sh
partition version
partition update --check
partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...>
```

`status` shows the version of the dispatcher and of each worker, and what runs.

## Update

With processes started with `--pid-file` ([one command](../../../docs/running.md#update-with-one-command)); a release with migrations needs `backup.command` in the configuration:

```sh
partition update --restart <pid file> <pid file>
```

Name the pid file of the dispatcher first. On a second machine, after the dispatcher, with the version the dispatcher got:

```sh
partition update --version <version> --restart <pid file>
```

The command waits for running sessions. A process that does not come up is put back, and one started by hand then runs in the terminal of the command: run it in a terminal the person keeps, not in a session of yours that ends. Without pid files, the person follows the [steps by hand](../../../docs/running.md#update).

## Restart

Have a process go on as the installed binary; a worker lets its sessions end first:

```sh
partition restart --pid-file <file>
```

## Stop

Ctrl-C in the terminal of each worker, then of the dispatcher, or the manager of the service ([stop](../../../docs/running.md#stop)). Stop only what the person names.

## The way back

Read [the way back](../../../docs/running.md#the-way-back) before anything else: it depends on the migrations since the old version.

```sh
partition update --back
partition restart --pid-file <file>
```

- When every migration since is marked compatible, this is all.
- Otherwise the old binary does not run on the database. It takes a restore of the backup, which **loses what happened since**. Say that in these words, name the backup file and its time, and have the person agree to the loss before any restore.

A withdrawn release is reported by `partition update --check`, with the reason.

## Only after a yes

Every stop, restart and update, also `--back`, and a restore of the database. `partition update` without `--check` already changes the binary.
