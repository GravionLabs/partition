# The log viewer

The log viewer is optional: an instance [set up without it](running.md) works the same.

## Logs: Seq

[Seq](https://datalust.co/docs) is the log viewer. The dispatcher and the workers [send their log lines](#send-the-log-lines) to it when asked to, and run the same without it. The free Individual license covers [one person](https://datalust.co/pricing) who uses the web interface; do not share the login.

The UI is on port 8444 and the ingestion on port 45341, both over TLS, on one private IPv4 address of the dispatcher host. Plain HTTP is not published.

### Certificate

On the dispatcher host, outside the repository. `<dispatcher host>` is the name that browsers and workers will use:

```sh
mkdir -p ~/partition-seq && cd ~/partition-seq
(umask 077; openssl req -x509 -newkey rsa:2048 -nodes -days 825 \
  -keyout seq.key -out seq.crt -subj "/CN=<dispatcher host>" \
  -addext "subjectAltName=DNS:<dispatcher host>,IP:<server LAN address>" \
  -addext "basicConstraints=critical,CA:FALSE" \
  -addext "extendedKeyUsage=serverAuth")
openssl x509 -in seq.crt -noout -fingerprint -sha256
```

Keep the fingerprint. The certificate is self-signed, so each machine that opens the UI has to trust it once. Copy `seq.crt`, never `seq.key`, to that machine, compare the fingerprint, then:

- **macOS** (Safari, Chrome): `security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db seq.crt`
- **Linux** (Chrome, Chromium; needs `certutil`): `certutil -d sql:$HOME/.pki/nssdb -A -t P,, -n partition-seq -i seq.crt`
- **Firefox:** open the UI, compare the fingerprint the warning shows, and accept the exception.

`curl` needs no trust store: `curl --cacert seq.crt https://<dispatcher host>:8444/`. After 825 days, or for another name, make a new certificate the same way, trust it again and restart Seq.

### Start

Read the [license terms](https://datalust.co/doc/eula-current.pdf) first. Then make the hash of an admin password that you choose; the password goes neither into the shell history nor into a file:

```sh
(printf 'Password: '; read -rs password; echo
 printf '%s' "$password" | docker run --rm -i -e ACCEPT_EULA=Y datalust/seq:2026.2.17959 config hash)
```

Set these in `deploy/.env` (mode 0600, made in [step 1](running.md#1-database)):

| Variable | Value |
| :-- | :-- |
| `SEQ_BIND_ADDRESS` | the private IPv4 address of the dispatcher host in the private network; any other, also `0.0.0.0`, is refused |
| `SEQ_ACCEPT_EULA` | `Y`, when you accept the license terms |
| `SEQ_ADMIN_PASSWORD_HASH` | the hash, in single quotes |
| `SEQ_CERT_FILE` | the full path of `seq.crt` |
| `SEQ_KEY_FILE` | the full path of `seq.key` |

```sh
docker compose -f deploy/compose.logs.yaml up -d
docker compose -f deploy/compose.logs.yaml logs seq    # when something is wrong
```

Compose refuses to start while one of the values is missing.

### First login

Open `https://<dispatcher host>:8444/` and log in as `admin` with the password. The hash counts only for the first start of an empty volume; change the password later in the UI.

Then set how long logs are kept: **Data → Storage → Add retention policy**, choose all events, delete them after **14 days**, and save. That policy is stored in the volume, and it is the one place where the 14 days are set. Until it exists Seq deletes nothing.

### An API key that may only ingest

Ingestion without a key is refused. In the UI: **Data → Ingestion → Add API key**, title `partition`, permission **Ingest** and no other. Seq shows the token once. Store it in a file of mode 0600 outside the repository, on each machine that will send:

```sh
(umask 077; read -rs key && printf '%s\n' "$key" > seq.key.txt)
```

To try it from the dispatcher host, in the directory of `seq.crt`; the event then shows in the UI:

```sh
printf 'X-Seq-ApiKey: %s\n' "$(cat seq.key.txt)" |
  curl --cacert seq.crt -H @- -H 'Content-Type: application/vnd.serilog.clef' \
    --data-binary "{\"@t\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",\"@m\":\"hello\"}" \
    https://<dispatcher host>:45341/ingest/clef
```

### Send the log lines

`partition dispatch` and `partition worker` take three flags. They go together; without them nothing is sent.

| Flag | Value |
| :-- | :-- |
| `--logs-url` | the ingestion, `https://<dispatcher host>:45341` |
| `--logs-key-file` | the file with the API key, mode 0600, or the command refuses to start |
| `--logs-fingerprint` | the fingerprint of `seq.crt`, as `sha256:<64 hex>` |

The fingerprint in that form, in the directory of `seq.crt`:

```sh
openssl x509 -in seq.crt -noout -fingerprint -sha256 | cut -d= -f2 | tr -d : | tr A-F a-f | sed 's/^/sha256:/'
```

Add the flags to the command of [step 5](running.md#5-start-the-dispatcher) or [6](running.md#6-start-the-workers), for example:

```sh
partition worker --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml \
  --logs-url https://<dispatcher host>:45341 --logs-key-file seq.key.txt --logs-fingerprint sha256:<64 hex>
```

Only the certificate with that fingerprint is trusted, so `seq.crt` need not be copied to a machine that only sends, and after a new certificate every command needs the new value. No flag turns the check off.

The terminal shows what it shows without the flags. The lines go out in batches from a bounded buffer. A viewer that is slow, down or refuses never holds up a request, a lease or a session: lines are dropped, and once a minute the terminal says how many, with the last cause (`log lines not sent to the viewer`). At a stop the command sends what is left for at most 5 seconds. Tokens, keys and `Authorization` headers are removed from every line. A worker with these flags also sends the [course of its sessions](worker.md#the-course-of-a-session), filtered, unless `worker.yaml` says `session_logs: off`.

### The events of the log

With the flags, the dispatcher also sends every event of the log, after it is stored, so that the events of an item stand between its log lines. Each has `position`, `source`, `type`, `key`, `item` where it has one, the time of the event and a readable line such as `step changed: review → fix`. Of the payload only fields named per type are sent, under `data`: for example the reason of a handover, the findings of a review and the outcome, duration and cost of a session. An event of a type that is not named is sent without its payload. Findings and reasons can quote code of a private repository, so keep the viewer as private as the repository.

The dispatcher remembers the last event the viewer took and goes on after it, also after a restart, but with events of the last 24 hours only. An event may be there twice; `position` tells the copies apart. While the viewer is down, the dispatcher asks again after a growing wait of at most a minute, and nothing else waits for it. The viewer is a copy for reading and may have gaps; the log in Postgres stays the authority ([store.md](store.md)). Run `partition db migrate` after the update that brought this.

### Search for one item

Every line has `service` (`dispatcher` or `worker`) and, where it applies, `worker`, `repo`, `item`, `job`, `lease` and `role`, with the same names in both. `item` is always `<owner/repo>#<n>`. In the search field of the UI:

```text
item = 'acme/shop#147'
```

shows the lines of the dispatcher and of every worker about that item, and its events. Add `and service = 'worker'` for one side, or search `job = 'job-17'` for one session.

### Saved searches

Run each in the search field and keep it as a [signal](https://datalust.co/docs/signals): press **add to signal** in the filter bar and give it the title here. They search the [events of the log](#the-events-of-the-log).

| Title | Search |
| :-- | :-- |
| One item | `item = 'acme/shop#147'` |
| Handovers of today | `type = 'tracker.write' and data.kind = 'handover' and @Timestamp >= DatePart(now(), 'date', 0h)` |
| Failed sessions | `(type = 'job.result' and data.outcome = 'failed') or type = 'job.lease_lost'` |
| Red base | `type = 'base.red' or type = 'base.green'` |

"Today" starts at 00:00 UTC. A red base that was followed by `base.green` for the same `repo` is over.

### Slow passes

Items that advance late may wait for a slow pass of the [reaction loop](flow.md#the-reaction-loop). The dispatcher warns of what took more than 10 s, with the time in `duration`:

| Line | Meaning |
| :-- | :-- |
| `a pass of the reaction loop was slow` | The events that arrived during this pass waited for its end. |
| `a routine was slow` | The run of the [routine](routines.md) in `routine` took this long. No item waits for it; its next run comes later. |
| `a read of the milestones was slow` | The milestones of `repo` took this long. No item waits for it; a release that a milestone starts comes later. |

Two more lines name a routine in `routine`:

| Line | Meaning |
| :-- | :-- |
| `a routine failed` | The run ended with the `error`, which begins with `panic:` and holds the stack when it was a panic. The routine runs again at its interval. |
| `health: a routine had no good run for too long` | The part `routines` of the [health](read.md#health) is failing because of it. The line comes once, when the health is asked, until the routine had a good run. |

The lines are also in the terminal of an instance without the log viewer.

### Stop and removal

```sh
docker compose -f deploy/compose.logs.yaml stop              # the logs stay
docker compose -f deploy/compose.logs.yaml down              # containers only, the volume stays
docker compose -f deploy/compose.logs.yaml down --volumes    # also the volume: logs, login, keys and policy are lost
```

Compose needs the values of `deploy/.env` for these too, so delete that file afterwards. After removal also delete `~/partition-seq` and the key files, and take the trust for `seq.crt` back on each machine. After a reboot Seq stays stopped until you start it again.
