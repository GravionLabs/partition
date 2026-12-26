# Update, restart, stop and the way back

The full steps and exceptions are under [update](https://github.com/GravionLabs/partition/blob/main/docs/updating.md#update). Read them and the release notes of the new version first. **The dispatcher goes first, then the workers.**

## Look

```sh
partition version
partition update --check
partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...>
```

`status` shows the version of the dispatcher and of each worker, and what runs.

## Update

With processes started with `--pid-file` ([one command](https://github.com/GravionLabs/partition/blob/main/docs/updating.md#update-with-one-command)); a release with migrations needs `backup.command` in the configuration:

```sh
partition update --restart <pid file> <pid file>
```

Name the pid file of the dispatcher first. On a second machine, after the dispatcher, with the version the dispatcher got:

```sh
partition update --version <version> --restart <pid file>
```

The command waits for running sessions; a worker takes new jobs with the new version meanwhile. A process that does not come up is put back, and one started by hand then runs in the terminal of the command: run it in a terminal the person keeps, not in a session of yours that ends. Without pid files, the person follows the [steps by hand](https://github.com/GravionLabs/partition/blob/main/docs/updating.md#update).

## Restart

Have a process go on as the installed binary; the new version of a worker takes new jobs at once, while the old process ends its sessions:

```sh
partition restart --pid-file <file>
```

## Stop

Ctrl-C in the terminal of each worker, then of the dispatcher, or the manager of the service ([stop](https://github.com/GravionLabs/partition/blob/main/docs/running.md#stop)). Stop only what the person names.

## The way back

Read [the way back](https://github.com/GravionLabs/partition/blob/main/docs/updating.md#the-way-back) before anything else: it depends on the migrations since the old version.

```sh
partition update --back
partition restart --pid-file <file>
```

- When every migration since is marked compatible, this is all.
- Otherwise the old binary does not run on the database. It takes a restore of the backup, which **loses what happened since**. Say that in these words, name the backup file and its time, and have the person agree to the loss before any restore.

A withdrawn release is reported by `partition update --check`, with the reason.

## Only after a yes

Every stop, restart and update, also `--back`, and a restore of the database. `partition update` without `--check` already changes the binary.
