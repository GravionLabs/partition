# Running the dispatcher and the workers by hand

This guide takes the owner from nothing to a running dispatcher on `server` with one worker on `server` and one on `mac`, and back to nothing. Nothing of partition starts by itself: no systemd unit, no launchd agent, no cron entry, no restart policy. After a reboot nothing of partition runs until you start it again. Machines are named by role; the host names stay out of the repository.

**Operation in this guide: reader only.** [ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md) is `Proposed`, so the webhook ingress it proposes is not open. The dispatcher reads GitHub on its own interval and turns changes into events. No webhook endpoint is served, no port is reachable from outside the LAN, and no webhook secret is needed. When the owner accepts the ingress, this section is replaced and the webhook steps are added.

## Prerequisites

| Where | What |
| :-- | :-- |
| `server` (Linux) | Docker with Compose, the `partition` binary, `git`, `gh` logged in, `claude` logged in |
| `mac` | the `partition` binary, `git`, `gh` logged in, `claude` logged in |

Only with `github.reader: pinax` ([configuration.md](configuration.md)), `server` also needs `pinax` 0.13.0 or newer on the `PATH` of the dispatcher ([releases](https://github.com/GravionLabs/pinax/releases); check with `pinax --version`). Without it the reader logs a warning and reads with REST.

Build the binary once on each machine from the repository (Go 1.26 or newer):

```sh
go build -o partition ./cmd/partition
```

Keep the working files of this guide (`deploy/.env`, certificate, keys, token files, `partition.yaml`, `worker.yaml`) outside the repository, or in a directory git ignores. The token and key files are never committed.

## 1. Database on server

```sh
cp deploy/.env.example deploy/.env    # then set POSTGRES_PASSWORD in it
chmod 600 deploy/.env
docker compose -f deploy/compose.yaml up -d
```

The compose file has no restart policy and binds Postgres to loopback (`127.0.0.1:5432`) only. Every command below that needs the database reads its URL from `PARTITION_DATABASE_URL`; set it in the terminal that runs the command, with the password you chose:

```sh
export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
partition db migrate
```

Run `partition db migrate` again after every update of `partition`; it applies only what is missing. Whether the dispatcher or the workers go first does not matter for their results; for the change to `default` v6 the workers first is better ([flow.md](flow.md#evidence-of-a-review)).

## 2. Certificate on server

```sh
partition cert init --host <server name>
```

`<server name>` is the name or LAN address that the workers use in their `--dispatcher` URL; the certificate is valid for that name only. The command writes `dispatcher.crt` and `dispatcher.key` (mode 0600) and prints the fingerprint, `sha256:<64 hex>`. Keep the fingerprint: each worker pins it in `dispatcher_fingerprint`, and no other certificate is trusted. A new certificate means a new fingerprint and an update of every worker configuration.

## 3. The owner, the repository and the tokens

```sh
partition user create owner
partition user grant owner GravionLabs/delivery-sandbox
(umask 077; partition token create owner server > server.token)
(umask 077; partition token create owner mac > mac.token)
```

The subshell with `umask 077` creates each token file at mode 0600 from the start, so no other user can read it, not even for a moment.

`partition token create` shows each token once; the store keeps only its hash. Run it on `server`, where the database is. Give `mac.token` to `mac` over a channel you trust, and keep it at mode 0600 there. Never paste a token into a commit, an issue or a log.

## 4. Configuration

On `server`:

```sh
cp deploy/partition.example.yaml partition.yaml
partition config check partition.yaml
```

`config check` runs the checks of the dispatcher without starting it; with `PARTITION_DATABASE_URL` set it also checks that the user exists. The example names `GravionLabs/delivery-sandbox` and the user `owner`. Leave `github.webhook_secret_file` unset: without it the dispatcher is reader only.

Each worker needs its own `worker.yaml`, copied from `deploy/worker.example.yaml` on its machine and edited:

- `name`: the role, `server` or `mac`;
- `slots`, `tags`, `repositories`: as the machine has them;
- `dispatcher_fingerprint`: the fingerprint of step 2;
- `harnesses[].accounts`: exactly one account name of this machine's `claude` login.

The file holds no secret; it is checked with `partition worker` on start, and an unknown field is refused. See [worker.md](worker.md) for each field.

## 5. Start the dispatcher on server

In its own terminal or poimen pane:

```sh
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
```

`--listen` takes the LAN address of `server` with a port, for example `192.168.1.10:8443`. The dispatcher refuses an address with no host or one that listens on every interface, so it is reachable on the LAN only. Nothing else on `server` is opened. The reader reads GitHub once at start and every `github.reconcile` (5 minutes by default; `--reconcile` overrides it). Stop it with Ctrl-C.

## 6. Start the workers

On `server`, in its own terminal or pane:

```sh
partition worker --dispatcher https://<server name>:8443 --token-file server.token --config worker.yaml
```

On `mac`, with the file copied there, in its own terminal or pane:

```sh
partition worker --dispatcher https://<server name>:8443 --token-file mac.token --config worker.yaml
```

The worker checks the dispatcher's certificate against `dispatcher_fingerprint` and sends only its token. A worker whose token file is not mode 0600, or whose fingerprint does not match, refuses to start or to connect. The session pushes and opens pull requests with the `gh` login of its own machine. See [worker.md](worker.md).

### `no route to host` on mac

If the worker logs `register failed, tried again` with `connect: no route to host`, but `nc -vz <server name> 8443` on `mac` connects, macOS blocks the worker, not the network. macOS checks the Local Network permission of the app the worker was started from; Apple's own tools such as `nc` and `curl` are not blocked.

1. Allow that app in System Settings → Privacy & Security → Local Network, then start the worker again.
2. If it stays blocked, start the worker from Apple's Terminal.app, which needs no such permission.

The permission can be on and the connection still be blocked, as seen with poimen on 2026-12-22; see the [research log](research-log.md).

## Read the state

A display reads the state and follows the events with a read token, on the same address and certificate as the workers: [read.md](read.md).

```sh
(umask 077; partition token create-read owner > owner.read-token)
curl --cacert dispatcher.crt -H "Authorization: Bearer $(cat owner.read-token)" https://<server name>:8443/v1/state
```

`partition db migrate` creates its tables; run it after an update, before the dispatcher.

## Give a handed-over item back

An item with the label `agent:handover` waits for a person. The comment on the issue says why. Repair what is needed on the branch of its pull request and push, then on `server`, with `PARTITION_DATABASE_URL` set:

```sh
partition item resume <user> <owner/repo#n>
```

The running dispatcher goes on with a review of the current head and merges it when the review approves, with a new budget. Without an open pull request it starts again with an implement session. Nothing has to be given back when you merge the pull request yourself: the item is then recorded as merged. Items that started before `default` v3 cannot be given back. An item whose issue was taken back is not given back but accepted again: with `default` v4 it then starts anew by itself.

## Report

On `server`, with `PARTITION_DATABASE_URL` set. It only reads, so it can run at any time:

```sh
partition report --since 2026-12-22 --until 2026-12-22T18:00 --repo GravionLabs/cartouche
```

A time is a day or a minute in UTC, or RFC 3339 with an offset. Without `--until` the period ends now, without `--repo` it has every repository. The default is Markdown for the [research log](research-log.md); `--format json` gives the data.

- **Times.** Accepted to merged is the whole time, also when the item was accepted before the period. Working is the time with a session, waiting the time without one; both are cut to the period, and the time with a person is in neither.
- **Sessions** count in the period they started in. A review round is a review that ended with a verdict. A conflict is one the dispatcher found before a review or at a merge.
- **Repair sessions** are part of the sessions, and their cost is part of the cost. One gave the item back when the item went on after it instead of going to a person.
- **Merged by hand** is an item partition did not merge itself, also one that was handed over before.
- **Workers.** Busy is the time of all sessions together, active the time from the first to the last. Busy by active is the average number of sessions at a time. The slots are those of the last registration, not those of the period.
- **Cost** is what the harness reported. A session that was stopped or lost, or ran before the worker reported it, is counted as unknown, never as free, so the sum is a lower bound.
- **Double takes** are two leases of one item at the same time. The store rules them out; the report checks it.

## Stop

1. Ctrl-C in each worker terminal. Running sessions get their `grace` time (10 minutes by default), then they are stopped and reported.
2. Ctrl-C in the dispatcher terminal.
3. The database: `docker compose -f deploy/compose.yaml stop`. The data stays.

No ingress runs, so there is nothing else to stop. Once an ingress is opened by hand, its stop is part of this list.

## Remove

Only when you no longer need the running setup:

```sh
partition token revoke owner server
partition token revoke owner mac
partition token revoke-read owner
docker compose -f deploy/compose.yaml down              # containers only, the data stays
docker compose -f deploy/compose.yaml down --volumes    # also the database volume: all events are lost
```

Then, on each machine:

- remove the worktrees the workers made, `partition-<job>-<lease>` under `worktree_dir` of each clone (`git worktree list` in the clone shows them). A worktree that holds commits no remote has is kept by the worker and listed in its log; decide about each one first;
- delete the token files, `dispatcher.key`, `deploy/.env`, `partition.yaml` and `worker.yaml` once they hold nothing you need.

Revoking a token stops it at once; the worker holding it cannot pull jobs again.

## After a reboot

Nothing runs. Repeat steps 1, 5 and 6 to start it again; the event log lets the dispatcher resume where it stopped.
