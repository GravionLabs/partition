# Restore

How the database comes back from a [backup](configuration.md#the-backup-of-the-day), and what partition does afterwards. The event log is then older than GitHub: what was merged, closed or released since the backup is missing in it.

The steps were tried with a copy of a real database on 2026-12-30, apart from GitHub and without workers ([what was and was not tried](research-log/2026-12-30-a-restore-ends-the-sessions-of-the-backup-and-gives-lease-numbers-twice.md)).

## Restore the database

On `server`, in the directory of `partition.yaml`, with `PARTITION_DATABASE_URL` set and the database of [`deploy/compose.yaml`](running.md#1-database-on-server).

1. **Stop every worker, then the dispatcher**, and wait until their logs say so ([services](services.md)). A worker lets its sessions end within `grace`. This step matters: a worker that runs on can hold a lease whose number the restored database gives out again.
2. **Keep the database as it is**, if it can still be read. It is the only record of what happened since the backup:

   ```sh
   partition db backup --config partition.yaml
   ```

3. **Replace the database** by the backup. This deletes what is in it:

   ```sh
   compose() { docker compose --file <path>/deploy/compose.yaml exec -T postgres "$@"; }
   compose dropdb -U partition partition
   compose createdb -U partition partition
   compose pg_restore -U partition --dbname=partition --no-owner --exit-on-error < <backup>.dump
   ```

4. **Skip the lease numbers** given out since the backup ([#1306](https://github.com/GravionLabs/partition/issues/1306) will make this step needless):

   ```sh
   compose psql -U partition partition -c "SELECT setval('lease_fencing_tokens', nextval('lease_fencing_tokens') + 1000000)"
   ```

5. **Check the schema.** `partition db pending` says whether the installed version needs a migration; `partition db migrate` applies it.
6. **Pause** before anything runs, so that nothing starts and nothing merges while the dispatcher catches up:

   ```sh
   partition pause --reason "restored from a backup"
   ```

7. **Start the dispatcher**, not the workers. Wait until it has read GitHub, then compare `partition status` with GitHub: see [below](#what-the-dispatcher-does-after-a-restore).
8. **Start the workers**, then `partition unpause`.

## What the dispatcher does after a restore

| In the backup | Afterwards |
| :-- | :-- |
| A session that ran | Its lease is spared for 5 minutes from the start, then it expires and the flow asks for the session again. It counts against the budget of the item. What the old session pushed is still on its branch. |
| A merge that was asked for | The dispatcher reads the pull request before it merges. One that is merged by now is taken as merged, and is not merged twice; one with another head or a conflict is not merged. |
| A job that waited | It waits on, in its old place. |
| A timer whose time has passed | It fires at once after the start. |
| An item accepted after the backup | It is not in the database. The reader finds the issue by its label and its ready mark and accepts it as new. Look for a pull request it already has before you unpause: that case was not tried. |
| A setting, user, token or pause changed after the backup | It has its old value. Set it again. A token created since is unknown, and **one revoked since is valid again**: revoke it once more. |

The dispatcher does not compare its log with GitHub beyond what it reads for open items. The figures of the [report](report.md) lack the time between the backup and the restore for good.
