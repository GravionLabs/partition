# Read side

A display, for example [poimen](https://github.com/GravionLabs/poimen) (a desktop app that runs terminals and coding agents), reads the state of the dispatcher and follows the events that change it, without access to Postgres. It only reads: the read side changes no table and appends no event. The decision is the amendment [Read side of ADR 0004](adr/0004-events-dispatcher-workers-and-jobs.md#amendment-read-side); the shapes of the messages are in [protocol.md](protocol.md#read-side).

## Read token

On `server`, with `PARTITION_DATABASE_URL` set:

```sh
(umask 077; partition token create-read alice > alice.read-token)        # what belongs to alice
(umask 077; partition token create-read alice --all > alice.read-token)  # what belongs to every user
partition token revoke-read alice
```

A read token starts with `ptr_`, is shown once and only its SHA-256 hash is stored. A user has at most one; a new one replaces the older one. It is not a worker token: each is refused where the other belongs.

A user sees their own workers and items. The user of an item is its stored owner and, before it has one, the `user` of its repository in `partition.yaml`. Without `--all` a token sees:

- the workers of its user;
- the items of its user, and their waiting jobs and leases;
- the events of those items, except one that names a worker of another user;
- no event without an item.

## Exchanges

Both are served on the listener of the worker protocol, with its certificate, so a reader pins the same fingerprint. It presents `Authorization: Bearer <read token>`; without a token, or with an unknown, revoked or worker token, the status is 401.

```sh
curl --cacert dispatcher.crt -H "Authorization: Bearer $(cat alice.read-token)" https://<server name>:8443/v1/state
curl --cacert dispatcher.crt -H "Authorization: Bearer $(cat alice.read-token)" -N 'https://<server name>:8443/v1/events?after=128'
```

- **`GET /v1/state`** answers with the workers, items, waiting jobs and leases, and the `position` of the stream they were read at, all from one read-only transaction.
- **`GET /v1/events?after=<position>`** answers with a `text/event-stream` of the events after the position. The header `Last-Event-ID` wins over `after`. `after=0` is the whole log. A request without a position is 400; a position beyond the last one, as after a restored database, is 409: read the state again.

## How to follow

1. Read the state.
2. Open the stream after its `position`. It holds every event the state does not contain, and none it does.
3. Remember the `id` of the last message handled. After a disconnect, ask for the events after it: every event comes once.

Positions have gaps, also because of events the reader may not see; a gap is no loss. A heartbeat, a registration, an account limit and a new waiting job append no event, so read the state again for them.

An account at its limit is what the last `pull` of the worker reported; a worker that has not pulled since it reached a limit does not show it yet.

## Data of an event

Payloads are not carried whole, since those of a session can name paths and commands. `data` holds only the fields the amendment names per type, those present in the event, and is empty for any other type. A field that is named but holds an object where a value is expected is left out. The ids `job` and `lease` in `data` are those of the event, numbers for the events of the dispatcher, while the state writes them as `job-17` and `lease-31`.

## The stream stays open

- The request timeout does not apply. While there is nothing to send, the dispatcher writes a comment every 15 s.
- The dispatcher speaks HTTP/1.1 only, so each stream has its own connection.
- A reader that does not take a write within 10 s is disconnected and resumes later. No database transaction is open while the dispatcher writes or waits.
- A stream ends when its token stops holding, at the latest with the next comment, and when the dispatcher stops.
