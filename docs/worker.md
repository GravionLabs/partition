# Headless worker

`partition worker` runs the jobs of the [worker protocol](protocol.md) with `claude -p` (package [`internal/worker`](../internal/worker/)). Any number of worker machines can serve one dispatcher.

Terms: [worker](../GLOSSARY.md#worker), [slot](../GLOSSARY.md#slot), [share](../GLOSSARY.md#share), [harness](../GLOSSARY.md#harness), [tier](../GLOSSARY.md#tier).

What a worker machine needs:

| Need | Detail |
| :-- | :-- |
| operating system | Linux or macOS |
| network | reaches the dispatcher over HTTPS, such as `https://dispatcher.example:8443` |
| tools | `git`, `ps`, and `gh` and `claude`, both logged in; on macOS also `lsof` |
| newer git | 2.38 to report [conflicted files](#a-job), 2.46 to keep [`~/.netrc`](#the-token-of-the-job) out |

You start a worker by hand, or it runs as a service of your account:

- Linux: [with systemd](services.md#run-as-services), also under [a user of the system of its own](worker-account.md).
- macOS: [as a LaunchAgent](services.md#run-a-worker-as-a-service-on-macos).

What the worker needs from a coding agent is an [interface](#what-a-harness-has-to-provide). Claude Code is its only implementation beside a scripted one of the tests, so `harnesses[].harness` accepts `claude` and no other name.

## Start

1. On the dispatcher host, create a token and put it into a file on the worker machine, here `worker-1.token`.
2. Give the file mode 0600, or the worker refuses to start.
3. Copy the example file and set the fingerprint, tags and paths ([configuration](#configuration)).
4. Start the worker.

```sh
partition token create <user> <worker>          # on the dispatcher host
chmod 600 worker-1.token
cp deploy/worker.example.yaml worker-1.yaml
partition worker --dispatcher https://dispatcher.example:8443 --token-file worker-1.token --config worker-1.yaml
```

An admin can also add the worker in the [web app](web-app-settings.md#add-and-remove-workers), which shows the token once with a `worker.yaml` to begin with.

The token is the only credential sent to the dispatcher. On GitHub, worker and session use [the token of the job](#the-token-of-the-job) with a [session app](github-app.md#the-session-app), else the machine's `gh` login, which stays there.

**Log viewer.** With `--logs-url`, `--logs-key-file` and `--logs-fingerprint` the worker also sends its log lines ([logs.md](logs.md#send-the-log-lines)). Job lines carry `repo`, `item`, `job`, `lease` and `role`; all carry `service` and `worker` (the token's name). `item = '<owner/repo>#<n>'` finds everything about one item, also from the dispatcher.

## Check the files

Check a changed `worker.yaml` before you start or exchange the worker, as [`partition config check`](configuration.md#checks) does for `partition.yaml`:

```sh
partition worker --check --dispatcher https://dispatcher.example:8443 --token-file worker-1.token --config worker-1.yaml
```

- It reads the token file, `worker.yaml` and the files of the `--logs-` flags. It ends with status 0, or names what is wrong.
- It writes no pid file and pulls no job, so it also runs beside a running worker.
- It does not contact the dispatcher. Only for the [preconditions of fenced sessions](#preconditions-of-fenced-sessions) does it read from GitHub with `gh`.

On success it prints the names, never values, of its variables that [no session gets](#environment-of-a-session), or `Held back from sessions: none`. For a login variable it says what a session needs:

```text
Held back from sessions:
  CARGO_HOME
  GH_TOKEN
Among them GH_TOKEN: a session then needs a login stored on this machine, or the name in inherit of worker.yaml.
```

The names are those of the shell the command runs in. A worker that runs as a service has another environment: its log names them at each start.

## Preconditions of fenced sessions

A session is fenced when it cannot do on its machine what only the owner may. `partition worker --check` says which preconditions hold on its machine, each with `yes`, `no` or `unknown` and the reason:

```sh
partition worker --check --dispatcher-dir ~owner/partition --dispatcher https://dispatcher.example:8443 --token-file worker-1.token --config worker-1.yaml
```

```text
Preconditions of fenced sessions:
  the login of gh is no owner or admin of the repositories: yes (gh has no login)
  a ready mark of that login does not count: yes (gh has no login of a person)
  the dispatcher is out of reach of a session: yes (the user of the sessions cannot read its files and cannot write its binary)
```

- Run it as the worker's user, in its environment: `gh` gets the [session variables](#environment-of-a-session), the third check reads the command's environment.
- They do not change the exit status, except with `--strict`: then 1 when one is `no` or `unknown`. So they never hold back an [exchange](#exchange-for-the-installed-binary).
- They only read, print no token or key path and take at most 10 seconds. No worker refuses to start because of them.

| Check | `yes` when |
| :-- | :-- |
| the login of `gh` is no owner or admin | there is no login, it is the token of an app, or it has neither role |
| a ready mark of that login does not count | there is no login of a person, or it has no write access to any of the repositories. A [ready mark](github-app.md#the-ready-mark) counts from a person with write access |
| the dispatcher is out of reach of a session | the user can neither read the dispatcher's secrets nor write or replace its binary |

**The first two checks.** `gh api` names the login and its rights on each repository of the `shares` and of each clone below `repositories`, at most 50.

| Result | What to do |
| :-- | :-- |
| first check `no` | log out (`gh auth logout`) under the worker account, or take the role away from the login |
| second check `no` | the same login must have no write access, or `gh` no login |
| `unknown` | without a clone or a share there is nothing to check; that ends with the first job. Else GitHub or `gh` did not answer, as the reason says |

**The third check** looks only at these places. `--dispatcher-dir` names the dispatcher's directory, laid out as in [services](services.md#the-files).

- `PARTITION_DATABASE_URL` and `POSTGRES_PASSWORD` in the environment.
- Whether these can be read: `partition.yaml`, `deploy/.env`, the private keys (`*.key`, `*.pem`) there and in `~/.config/partition` of its owner, and `database.env` there.
- Whether `~/.local/bin/partition` of its owner, or a `partition` in the directory, can be written or replaced.
- A directory the user cannot enter puts what is below it out of reach. In one they can enter but not list, the documented names (`app.pem`, `ca.key` and so on) are looked at.

| Result | What to do |
| :-- | :-- |
| `no` | run the worker under a user of its own, give the owner's home directory and the directory of the dispatcher mode 0700, take the variable out of the worker's environment |
| `unknown` | name the directory with `--dispatcher-dir`. The reason says when it does not exist, holds no `partition.yaml`, no binary was found or a directory can be entered but not listed |

**A running worker** checks at start and hourly, and sends the results with its registration ([read.md](read.md#preconditions-of-fenced-sessions)).

- Give it `--dispatcher-dir` as well, or the third check is `unknown`.
- A version of partition from before this flag does not know it: take it out of the arguments before you go back to one.

## Exchange for the installed binary

After an [update](running.md#with-partition-update), a worker started with `--pid-file` goes on as the new version without being stopped:

```sh
partition worker --dispatcher https://dispatcher.example:8443 --token-file worker-1.token --config worker-1.yaml --pid-file worker.pid
partition restart --pid-file worker.pid         # in another terminal
```

`--pid-file` writes process id and version, one a line, once the worker is registered, and removes the file at the end. Give every worker its own file. The start is refused while it names a running process or holds something else; a dead process's file is replaced.

`partition restart` sends SIGUSR1, only to a partition of the same user started with `--pid-file`. No session or lease passes between processes. The worker:

1. Runs the installed binary, the file it was started from, with `version` and with `worker --check` and its own arguments. This contacts no dispatcher. When one fails, the worker says why and goes on as the old version.
2. Pulls no more and starts the installed binary as its child, a [helper worker](../GLOSSARY.md#helper-worker), with the same arguments and environment.
3. Waits for its sessions as usual, each at most its `time_limit`; `grace` does not apply.
4. Asks the helper to pull no more and replaces itself with the installed binary (`exec`), with the same arguments and environment. Process id, terminal and service stay.
5. Registers and, once the helper said again what it holds, pulls jobs. The helper ends its sessions and then itself.

The helper takes new jobs on free slots at once, so [`partition status`](watching.md#read-the-state) shows its version. It gets what the worker knows of its [settings](#settings-of-the-dispatcher), [accounts at their limit](#account-limits) and [kept worktrees](#what-a-session-leaves-behind).

Rules during an exchange:

- Both processes together never hold more sessions than the slots, [limits](queue.md#limit-the-slots-of-a-worker), [shares](#shares) and schedule allow. Only one of the two pulls at a time.
- Another request starts no second helper; it follows once the helper ended.
- A helper that does not start, ends at once or is not registered within 30 seconds changes nothing: the worker says why, waits for its sessions without pulling and then replaces itself.
- [Stopping](#stop) the main process stops the helper too, each with `grace` for its sessions; a second signal ends both. SIGINT, SIGTERM and SIGHUP also work while the worker waits: it is then not exchanged.
- Terminal signals reach the helper only through the main process. If that dies, the helper stops as a stopped worker does.

The terminal shows, shortened:

```text
level=INFO msg="exchange asked for, no more jobs are pulled" sessions=1
level=INFO msg=registered user=alice worker=worker-1
level=INFO msg="the new version takes new jobs" version=0.3.0 helper=4711
level=INFO msg="job leased" job=job-18 …
level=INFO msg="result sent" job=job-17 outcome=succeeded
level=INFO msg="no more jobs are pulled, the helper ends its sessions" sessions=1
level=INFO msg="exchanging for the installed binary" version=0.3.0
level=INFO msg=registered user=alice worker=worker-1
```

or, when the installed binary does not pass:

```text
level=ERROR msg="not exchanged, the worker goes on as before" version=0.2.0 error="partition 0.3.0 in /home/alice/.local/bin/partition refuses the configuration: …"
```

## Follow the version of the dispatcher

The dispatcher can ask a worker for a [version](../GLOSSARY.md#wanted-version). It sends only the number ([protocol](protocol.md#the-version-of-a-worker)). The worker installs the release of partition with that number in the place of its own binary.

One command on the dispatcher host [updates every machine](updating.md#update-every-machine-with-one-command), one worker after the other.

A worker follows only when started with `--pid-file` and with this in its `worker.yaml` (off by default; registered with the dispatcher):

```yaml
follow_version: true
```

**Give such a worker a binary of its own**, in a directory its account can write, as [the worker account](worker-account.md#7-files-binary-and-token-of-the-worker) has it. What it installs and puts back changes every process that starts from the same file, the dispatcher too.

When asked for a version, the worker does this beside its running sessions:

1. Decides whether it follows. It goes on as before in any of these cases:
   - the version is not newer than its own;
   - the version was [tried before](#when-a-version-does-not-come-up);
   - the version is from before the first signed release, or is [withdrawn](releases.md#withdraw-a-release);
   - its own binary is a build of its own;
   - a person installed yet another version in its place.
2. Installs the release as [`partition update`](updating.md#the-signature-of-a-release) does, which checks the signature of the archive, and then checks the signature of the installed binary. A binary that is that version already is only checked; the worker's version then has to be kept beside it as `partition.previous`.
3. Starts `partition worker exchange` from `partition.previous`, a process that outlives the worker and asks it for the [exchange](#exchange-for-the-installed-binary). Each time before the installed binary runs, as the helper and in place of the worker, its signature is checked again.

**When a step fails**, the version before is put back. The worker goes on, logs the reason (`the version the dispatcher asks for is not taken`) and registers it.

A failure of steps 1 or 2 is retried hourly while the dispatcher still asks, and at once after a restart or a new update command.

A worker that is stopped while it waits for its sessions puts the version before back; the next start tries again.

### When a version does not come up

The process of step 3 waits as [`partition update --restart`](updating.md#update-with-one-command) does, 3 minutes from when the worker left the old version. When the new version ends or is not registered by then, also because the dispatcher cannot be reached, that process puts the version before back and starts the worker on it:

| Worker | What happens |
| :-- | :-- |
| a service | stopped and started through its manager |
| started by hand | goes on in the background of its terminal, under a new process id: Ctrl-C does not reach it. Its log says how to stop it |

Under systemd the process runs in a scope of its own (`systemd-run --user --scope`), since systemd stops a service with every process in it. Without `systemd-run` nothing is exchanged.

The worker reports the reason and never retries that version by itself, however it ended. Tried versions are in `<worker.yaml>.tried` beside the file. To try one again:

- install it by hand with `partition update --version <v> --restart <pid file>`, or
- stop the worker, delete that file and start it.

If the machine goes down mid-exchange, nobody watches the new version start; `partition update --back` restores the old one.

## Configuration

`worker.yaml` is a YAML file; an unknown field is refused. Example: [`deploy/worker.example.yaml`](../deploy/worker.example.yaml).

| Key | Type | Default | Meaning |
| :-- | :-- | :-- | :-- |
| `name` | string | `worker` | sent with `register`, informational |
| `tags` | list of strings | none | matched against the `needs:<tag>` labels |
| `inherit` | list of strings or `all` | none | names of variables a session takes over [beyond the default](#environment-of-a-session), or `all` of them |
| `repositories` | string | required | where clones live, with `{owner}` and `{repo}`; `~/` is the home directory |
| `worktree_dir` | string | `.worktrees` | worktree directory inside a clone |
| `dispatcher_fingerprint` | string | required | `sha256:<64 hex>` of the dispatcher's certificate; no other certificate is trusted |
| `follow_version` | boolean | none | `true` lets the worker [install the version the dispatcher asks for](#follow-the-version-of-the-dispatcher); needs `--pid-file` |
| `deploy` | map | none | per repository (`owner/repo`) the command that [deploys a release](#deployment) of it |
| `deploy.<repo>` | section | none | one repository |
| `deploy.<repo>.command` | list of strings | none | the program and its arguments, run without a shell; an entry needs it |
| `deploy.<repo>.time_limit` | duration | none | a command that runs longer is killed; without it `30m`, at most `24h` |
| `harnesses` | list | required | the coding agents of the machine |
| `harnesses[].harness` | string | required | a [registered kind](#what-a-harness-has-to-provide): `claude`; another is refused with the list of the known ones |
| `harnesses[].accounts` | list of strings | required | exactly one: a job names none |
| `harnesses[].command` | string | the harness name | the binary |
| `harnesses[].args` | list of strings | none | added to every session, for example the permission mode |
| `harnesses[].tiers` | map | none | what a tier of a job stands for, by name of the tier: `standard`, `strong`, [`fast`](#the-tier-fast) or one a policy names |
| `harnesses[].tiers.<tier>` | section | none | one tier |
| `harnesses[].tiers.<tier>.args` | list of strings | none | more arguments |
| `session_logs` | string | `on` | `off` keeps the [course of sessions](#the-course-of-a-session) from the log viewer |
| `session_logs_except` | list of strings | none | repositories, `owner/repo`, whose sessions are not sent; compared without case |
| `slots` | integer | `1` | [moved](#keys-that-moved): sessions at once |
| `shares` | list | none | [moved](#keys-that-moved): [divides the slots](#shares) among repositories |
| `shares[].repo` | string | required | `owner/repo`, each once |
| `shares[].slots` | integer | required | at least 1; the sum of all is at most `slots` |
| `lend` | boolean | `true` | [moved](#keys-that-moved): whether a slot of an idle share goes to another repository; only with `shares` |
| `time_limit` | duration | `1h` | [moved](#keys-that-moved): a longer session is stopped and reported `failed` |
| `grace` | duration | `10m` | [moved](#keys-that-moved): time running sessions get after SIGINT |
| `harnesses[].tiers.<tier>.model` | string | none | [moved](#keys-that-moved): the model of the tier |
| `harnesses[].tiers.<tier>.effort` | string | none | [moved](#keys-that-moved): its effort; with it, `--effort` in the `args` of the tier or the harness is refused |

Where a value lives:

| Place | Holds |
| :-- | :-- |
| `worker.yaml` | what belongs to the machine: who the worker is, which dispatcher it trusts, paths, harnesses with command and login, tags, what a session inherits and what leaves the machine |
| the store | what belongs to the operation ([settings of the dispatcher](#settings-of-the-dispatcher)); it takes no path, command or argument |

### Keys that moved

`slots`, `shares`, `lend`, `time_limit`, `grace` and the `model` and `effort` of a tier moved to the [settings of the store](configuration.md#settings-of-the-workers). For one release the file may still have them:

- A key for which the store has a value, for this worker or as a default, is ignored. The log warns with the names and the new place (`keys of worker.yaml are ignored`).
- A key for which the store has none still holds.

Take the values over with [`partition settings worker <user> <worker> --from <worker.yaml>`](updating.md#take-the-settings-of-a-worker-over), then delete the keys: the next release no longer reads them.

`max_slots`, `root` and `harnesses[].models` bounded what the store could set. They are gone: for one release a file with them still loads, they do nothing, and the log names them.

## Deployment

With `deploy`, the worker runs a command after a [release of the repository was published](releases.md#deployment). Only this file names commands: the dispatcher learns the names of the repositories, never a command.

```yaml
deploy:
  acme/shop:
    command: [/usr/local/bin/deploy-shop, production]
    time_limit: 20m
```

- The command runs without a shell, as the account of the worker, in the worker's working directory, one at a time. No harness starts and no model is called.
- It gets the worker's environment without `PARTITION_DATABASE_URL` and the mark of the service, plus the version of the release in `PARTITION_VERSION`.
- A version is letters, digits, `.`, `_`, `+` and `-`, at most 128 characters. Nothing from an issue, a pull request, release notes or the repository is part of the command line.
- A worker that stops lets a running command finish within its grace time, then kills it and reports the failure. An [exchange of the binary](#exchange-for-the-installed-binary) waits for it.
- The end of the output of a failed command, at most 4096 bytes, is stored in the event log and shown to whoever may read it. A command must print no secret.
- No session gets the command or the deployment's variables. Under one shared account, a session can still read the configuration and use the account's rights.

**The risk.** A deploy command has every right of the worker's account. Where that account may use Docker, that is in effect root on the machine. Name only a command that you would run yourself after each release, and keep it and what it calls where a session cannot change it.

**A worker under its own account** ([#848](https://github.com/GravionLabs/partition/issues/848)) lacks a person's rights. Give it exactly what each deploy command needs, and keep sessions, under another account, away from those rights, the configuration and the command's files.

## What a harness has to provide

A [harness](../GLOSSARY.md#harness) is registered as a kind in `codingAgents` of [`internal/worker`](../internal/worker/harness.go): a name, which `worker.yaml` and a job give it, and an implementation of the interface there. A new kind is a change of the code; no key of a file registers one.

| The kind provides | Detail |
| :-- | :-- |
| a check of its configuration | refuses an entry of `harnesses` the agent cannot run, when the file is loaded |
| a session | started with the entry of `harnesses`, the tier, the model (empty leaves it to the agent), the worktree, a temporary directory the agent may write to, the prompt and the worker's instructions |

The session provides:

- **The command** to run, with arguments, directory and input. The worker sets the [environment](#environment-of-a-session), starts it in a process group of its own and stops it.
- **The events** of each line of its standard output, in the [agent-events](../schema/agent-events/) form: `step.started` and `step.finished` for a tool call, paired by an id, `partition.text` for a text and `run.finished` for the end. A line it cannot read gives none.
- **Its tool knowledge**, which it applies itself: the input of a call holds [nothing that is never sent](#what-is-sent), and the output of a call counts as the content of a file unless the event says otherwise.
- **The usage**, as the [result](protocol.md#result) reports it.
- **The account limit**: whether the account is at its limit and until when, from the output, the end of the standard error and whether the process failed.

The agent itself has to follow the instructions and write its result as JSON to the file in `PARTITION_RESULT`; without it the session counts as failed.

## The token of the job

A job of a dispatcher with a [session app](github-app.md#the-session-app) carries a GitHub token for its one repository; this section is about such a job. Others run with the machine's logins.

The session still runs under the worker's account and can, if it sets out to, find that account's logins. Only the [worker account](worker-account.md) fences them.

**Who uses it.** The worker's `git` and `gh` commands for the job, such as clone, fetch and the [quota](#quota-of-the-login), log in with the token. The quota is then that of the session app.

**Where it is.**

- A directory of mode 0700 in the worker's temporary directory (`$TMPDIR`), outside every clone and worktree.
- Files of mode 0600: `hosts.yml` for `gh`, and `token`, which the credential helper of `git` reads with every command.
- It is the session's `GH_CONFIG_DIR`: no `gh` settings or aliases of yours.
- It goes when the session ends, however it ends. A crashed worker's leftovers go when a worker of the same user starts.

**No other login.**

- `GH_TOKEN`, `GITHUB_TOKEN`, their `GH_ENTERPRISE_` forms, `SSH_AUTH_SOCK` and the askpass variables are not passed on, also when `inherit` names them.
- Credential helpers, extra HTTP headers and SSH keys that your git config names for GitHub are not used. SSH is off for the job, for every host.
- A token that GitHub refuses fails the command: nothing else is tried.
- A job whose clone has a user or password in the URL of `origin` fails before the fetch.

**URL rewrites.** Every HTTP, HTTPS and SSH URL of the host, not only of the job's repository, is rewritten to HTTPS with the user of the token, so no `url.<…>.insteadOf` of yours to a URL with a login applies.

- A URL that names a login your `~/.netrc` has for the host when the job starts is rewritten too.
- The host is matched in lower case, as `GH_HOST` spells it and as `GitHub.com`.
- Another spelling, such as `GITHUB.COM`, is not rewritten: over HTTPS it still gets the token, over HTTP the command fails before it sends anything.
- A rewrite under an `includeIf` that holds only inside a clone and names more of the path than the host is not seen.
- The rewrites are in a file that stands for the system config of git and includes it.

**`~/.netrc`.** No entry for the host is used, a `default` one included: git sends the token with its first request, so curl looks for no password there.

- This needs git 2.46 or later (`http.proactiveAuth`).
- With an older git the first request has only the user of the token, and curl can add a password of `~/.netrc`.
- On macOS that is the password of any entry for the host; elsewhere that of an entry for the login `x-access-token` or of one without a login.
- Entries for other hosts still apply.

**A new token.** From 15 minutes before the token ends, the worker asks the dispatcher for a [new one](protocol.md#token) every few seconds until it has it, as long as it has the lease, and replaces the files. The running session reads it with its next command.

**Dispatcher outage.** The session goes on. After the token ends, `git` commands that connect (fetch, push) wait for the next one; `gh` fails until then.

**The pull request** has the session app as author, so its description names the user of partition the item belongs to, as ``Partition user: `<name>` ``. The session is told to write the line. The worker adds a missing one after a session that succeeded, and logs a failure to add it.

**Nothing sent or logged.** The worker replaces the tokens of the job with `[redacted]` in the result, the events and the course of the session.

## Environment of a session

A session takes over a named list of variables from the worker's environment. Every other one is held back. The default:

| For | Variables |
| :-- | :-- |
| programs, home and temporary directories | `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, `TMPDIR`, `TMP`, `TEMP` |
| certificates and proxies | `SSL_CERT_FILE`, `SSL_CERT_DIR`, `ALL_PROXY`, `all_proxy`, `HTTPS_PROXY`, `https_proxy`, `HTTP_PROXY`, `http_proxy`, `NO_PROXY`, `no_proxy` |
| user, shell, terminal and locale | `USER`, `LOGNAME`, `SHELL`, `TERM`, `TZ`, `LANG`, every `LC_` variable whose name does not contain `TOKEN`, `KEY`, `SECRET` or `PASSWORD` |
| XDG base directories | `XDG_CACHE_HOME`, `XDG_CONFIG_DIRS`, `XDG_CONFIG_HOME`, `XDG_DATA_DIRS`, `XDG_DATA_HOME`, `XDG_RUNTIME_DIR`, `XDG_STATE_HOME` |
| the logins of `git`, `gh` and `claude` | `DBUS_SESSION_BUS_ADDRESS` (the key ring `gh` uses on Linux), `SSH_AUTH_SOCK`, `GH_HOST`, `GH_CONFIG_DIR`, `CLAUDE_CONFIG_DIR` |

The worker adds `PARTITION_RESULT`, `AGENT_EVENTS_DIR`, `PARTITION_TIER` and `PARTITION_SESSION_MARK`, the [session mark](#what-a-session-leaves-behind).

`inherit` adds names to the default:

```yaml
inherit: [CARGO_HOME, JAVA_HOME, DOCKER_HOST]
```

- Name the variable of a toolchain at an unusual place, such as `CARGO_HOME`, else a session's build does not find it.
- A login of `gh` or `claude` that exists only as a variable (`GH_TOKEN`, `GITHUB_TOKEN`, `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN`) is held back too. A session then needs a login stored on the machine, or the name in `inherit`.
- The worker's own `git` and `gh` calls keep the whole environment: the clone works, only the session fails. A job with [a token](#the-token-of-the-job) needs no `gh` login.
- A list may not name `PARTITION_DATABASE_URL` or `PARTITION_SERVICE`: no session gets them. An entry is the name of a variable, without a value or a pattern.
- `inherit: all` hands a session the whole environment except those two, and the worker warns at its start. It is kept for one release.

At its start the worker logs the names it holds back (`variables held back from sessions`), never a value, and warns when a login variable is among them. [`partition worker --check`](#check-the-files) prints them.

## Settings of the dispatcher

Slots, shares and lending, lean sessions, the time limit, the grace and the model and effort of each tier are [settings in the store](configuration.md#settings-of-the-workers), for all workers and for one.

- You change them in the [web app](web-app-settings.md#the-defaults-and-the-settings-of-a-worker) or with `partition settings`.
- The dispatcher sends them with its answers to `register`, `pull` and `heartbeat`.
- The worker applies them while it runs, without a restart.

Without a value in the store the built-in one holds:

| Setting | Built in |
| :-- | :-- |
| slots | 1 |
| shares | none |
| lending | on |
| lean sessions (`lean_sessions`) | off |
| time limit of a session | 1 hour |
| grace after SIGINT | 10 minutes |
| removal of safe [kept worktrees](#remove-kept-worktrees-from-the-web-app) (`remove_kept_after`) | after 168 hours |
| tier `fast` of `claude` | `haiku` with the effort `low` |
| tier `standard` of `claude` | `sonnet` |
| tier `strong` of `claude` | `opus` |

When a change holds:

| Setting | Holds |
| :-- | :-- |
| time limit, model, effort, [lean](#lean-sessions) | from the next session on; a running one keeps what was in force at its start |
| `shares`, `lend` | from the next pull |
| more `slots` | the worker pulls more |
| fewer `slots` | running sessions end, no new one starts until there is room |
| `grace` | of each running session when the worker [stops](#stop) |

- **Without the dispatcher**, or with an answer without settings, the worker keeps the last values.
- **The worker checks each value.** One it cannot use is refused, such as `shares` whose sum is above the slots: the one before stays and the other keys still apply.
- The log names a refused value, and `refused_settings` of the [state](read.md#settings-of-the-workers) says why. It is checked again with the next change or start.
- Shares in force stay when `slots` get fewer than their sum: they never lead to more sessions than the slots.
- **It registers again** after a change, with its slots, the applied revision, what it refused and its [kept worktrees](#kept-branches). Its leases stay. A failed registration is tried again; sessions and pulls go on.

### Lean sessions

With `lean_sessions` on, a session starts with a smaller start context. It is off unless you switch it on. The worker adds to its command, after the `args` of the harness and the tier:

```
--disallowedTools Workflow ListAgents ReportFindings
--settings {"syncClaudeAiSkills":false,"disableClaudeAiConnectors":true,"disableBundledSkills":true}
```

So it lacks these tools, claude.ai skills and connectors, and bundled skills. One that needs them can give a worse result without an error; without an own skill `code-review`, reviews run without one.

- A worker whose `args` of a harness or tier already hold `--settings` refuses the value, since one of the two would not hold.
- A worker of the release before silently ignores the key: the [state](read.md#settings-of-the-workers) and web app show it as applied, the figures count its sessions as not lean. Update it.
- The result of a session says in its usage whether it was lean.
- Once a session of the period was lean, [`partition report`](report.md) compares both kinds: mean cost per session by role, and the handover rate of the items whose sessions were all lean or none.

### Model and effort

The settings name a model and an effort per harness and tier ([`tiers`](configuration.md#settings-of-the-workers)):

```yaml
tiers:
  claude:
    standard: {model: sonnet, effort: medium}
    strong: {model: opus, effort: high}
```

- A model is one plain name, such as `opus` or `claude-sonnet-4-5[1m]`. An effort is one the harness knows: `low`, `medium`, `high`, `xhigh` or `max` for `claude`.
- Anything else is refused where you change it, with the reason. Whether your login may use the model shows only when a session runs.
- A tier without a model has the built-in one.
- The built-in effort goes with the built-in model. A tier with a model of its own and no effort passes none: the user's harness settings on the machine decide, which can differ per machine and model.
- The effort is passed as `--effort` and [reported](protocol.md#result) with the usage.
- A model the job names wins over that of the tier. A job names one when the [policy](configuration.md) of the dispatcher sets `roles.<role>.model` for its role.
- The worker refuses a value when the `args` of the harness or tier in `worker.yaml` already name `--model` or `--effort`, or the file has no such harness. The value before stays, and the reason is reported under the key `tiers`, at most 16 of them. Beside such `args` the built-in value does not hold either.

At its registration the worker names the tiers and the efforts of each harness.

### The tier fast

An issue with the line [`Tier: fast`](issues.md#lines) gets sessions on the tier `fast`: Haiku with the effort `low` unless the settings say otherwise.

No job waits for a worker with `fast`. If the worker taking the job registered no such tier:

- the session runs on `standard`;
- the dispatcher logs `the worker has no tier fast, the session runs on standard` with item, job and worker;
- the job, its event `job.leased` and the report name `standard`.

A worker of this version always has the tier with `claude`; one of the version before has it only when its file names it.

### Paths

Only `worker.yaml` says where clones and worktrees are: `repositories` and `worktree_dir`. A change holds from the next start or [exchange](#exchange-for-the-installed-binary).

Nothing at the old path is moved or deleted: clones, worktrees and kept branches stay there. Look for them before the change with [`partition worker kept list`](#kept-branches).

## Fewer slots for a while

The registered `slots`, those of the [settings](#settings-of-the-dispatcher), are the maximum. [`partition slots`](queue.md#limit-the-slots-of-a-worker) on the dispatcher host lets a running worker use fewer of them, from 0. The worker needs no change or restart and goes on pulling.

For times that repeat, give the worker a [schedule](configuration.md#schedule-of-the-slots) on the dispatcher host, for example one slot by day and all at night:

```sh
partition settings schedule alice worker-1 worker-1-schedule.yaml --by alice
```

```yaml
# worker-1-schedule.yaml
time_zone: Europe/Berlin
schedule:
  # One slot by day, all at night and on the weekend.
  - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
```

## Shares

`shares` in the [settings](#settings-of-the-dispatcher) divides the slots of a worker among repositories. Without it a free slot takes the next job of any repository, so the busiest one gets all of them.

```yaml
slots: 4
shares:
  - {repo: acme/shop, slots: 2}
  - {repo: acme/website, slots: 2}
lend: true
```

- While a slot is free, the worker asks first for jobs of the repositories whose share is not used up (`repos` of [pull](protocol.md#pull)). So a share comes before the priority and age of a job, which order the jobs inside a pull.
- With `lend: true`, when none of them has a job, it asks once more for any repository. A lent slot is not taken back: after its session it goes to a repository whose share is not used up.
- With `lend: false` the slots of a share without work stay free.
- Slots without a share (`slots` above the sum) take any repository. A repository without a share gets only those and lent ones.
- With `lend: false` and such a slot free, the worker pulls once, for any repository; the shares stay reserved.
- A [limit of the slots](queue.md#limit-the-slots-of-a-worker) counts all sessions of the worker: shares never lead to more jobs than it allows. Shares are not scaled down, so the order of the pulls decides which share gets the slots.
- Repositories are compared without case. Shares count the sessions of this worker only.

Shares hold only with a dispatcher that knows them ([order of an update](updating.md#update)). An older one ignores `repos`; the worker runs what it gets and warns once.

Two workers on one machine need `repositories` folders of their own: each removes the leftover worktrees it finds there.

## A job

1. **Worktree.**
   - The clone at `repositories` is made with `gh repo clone` when missing, then fetched.
   - The worktree is `<clone>/<worktree_dir>/partition-<job>-<lease>`: detached at `ref` when it is a commit; on the branch `ref` when `origin` has it; else on a new branch `ref` from `origin/<base>`.
   - The local branch is reset to that state; commits on it that no remote has get a [kept branch](#kept-branches) first.
   - The job fails when a session that still runs, or a worktree partition did not make, has the branch.
2. **Session.**
   - `claude -p --output-format stream-json --verbose` runs in the worktree with the model of the job or of its tier. The prompt goes to stdin.
   - It gets its [environment](#environment-of-a-session) ([what that opens](security.md#session)) and the [git variables](#what-a-session-runs-of-the-clone).
   - An appended system prompt says which shape to write and the UTC time at which the session is stopped, from its start and the `time_limit` then in force. A worker that [stops](#stop) may end it earlier.
   - Implement, fix and repair sessions are also told that what is not pushed by then is lost to the next session.
3. **Result.**
   - The file at `PARTITION_RESULT` holds the result object of `result_schema`, and may hold a `summary` of at most three sentences. Of a longer one the worker sends the first three; a missing or still refused one is replaced by a fixed sentence.
   - A missing or invalid file, an error of the session or its time limit is `outcome: failed`. A session its account's limit ended is `cancelled` ([account limits](#account-limits)).
   - A failure summary holds only fixed sentences, plus the cause for a worktree that could not be prepared. Details, such as paths and git output, are in the worker's log.
   - To a successful result of the shape `commits` or `pull_request` the worker adds the [files that conflicted](protocol.md#files-that-conflicted) in the session's merges, which it asks git (2.38 or newer; an older one names none).
   - Every result reports the usage: run time, and turns, tokens and cost from the result line of the output ([protocol.md](protocol.md#result)).
4. **Cleanup.**
   - [Processes and containers](#what-a-session-leaves-behind) are removed, then the worktree with its uncommitted changes. With commits no remote has, it is [kept](#kept-branches).
   - A `.cleanup` file beside the worktree names it until done. A failed or interrupted cleanup is retried at the next start and before the repository's next job, at the paths then in force.

### What a session leaves behind

Nothing a session started should outlive it. The worker removes only what provably belongs to the job:

| What | Recognized by | What the worker does |
| :-- | :-- | :-- |
| a process | the [session mark](../GLOSSARY.md#session-mark) in `PARTITION_SESSION_MARK` of its environment, which names the worker, its run, the job and the lease | kills it (`SIGKILL`), also one that started a process group or session of its own |
| a Compose project | the working directory of a container (label `com.docker.compose.project.working_dir`) in the job's worktree, symbolic links resolved | removes these containers with their anonymous volumes, then the project's networks and volumes |

A nested worker adds its mark to those it got, so the outer worker finds its sessions too. A process that drops the variable (`env -i`) is not recognized.

Networks and volumes carry no working directory. So they **stay** when:

- the project has a container outside the worktree, as when two checkouts use one project name;
- they are older than the worktree: they hold what was there before, such as the data of a database of yours;
- the session removed the project's containers itself (`docker compose down` without `--volumes`): the worker does not know the project then.

**When.**

- Processes end when the session ends, however it ends; containers go with the worktree, after the result.
- A starting worker first removes the processes and containers an earlier run of it left. It is the same worker when dispatcher URL, user and worker name match.
- Live runs and other workers keep what is theirs. One sharing the clone removes a leftover worktree but only reports its containers; the `.cleanup` file stays for their owner.

**Reported only, never removed**, as a warning in the log:

- a process without a mark, or with an unreadable environment, whose working directory is in the job's worktree;
- a container without that Compose label, such as one of `docker run`, that was made since the worktree or mounts a folder of it;
- the networks and volumes held back above.

**Log and failures.**

- The worker logs every process, container, network and volume it removed, by number or name.
- A failed removal only warns. Docker removals are retried at the next start and before the repository's next job, never for containers made after the first try.
- If containers cannot be listed (daemon down), the pass's other worktrees wait too. Without `docker` there is nothing to remove.
- Caches, images and build output stay.

**By operating system.** Linux reads the processes from `/proc`, macOS with `ps` and `lsof`. macOS does not show the environment of some system programs, which are then only reported.

### What the worker runs in the clone

The worktrees of a repository share one clone, so a session can write its hooks directory and its config, also through `include.path`.

The worker's git commands, also [`partition worker kept`](#kept-branches), execute nothing the clone names. Your system and global config and the worker's environment override the clone's:

| What the clone names | What the worker does |
| :-- | :-- |
| hooks in its hooks directory, `core.hooksPath` | runs the hooks of your `core.hooksPath` when it is absolute or begins with `~`, else none. So a hook installed into the clone, such as by `git lfs install`, does not run |
| hooks of the config (`hook.<name>.command`) | switches off every event you have no hook for, and the hooks the clone names |
| `core.fsmonitor`, `core.sshCommand`, `core.askPass`, `core.gitProxy`, `core.alternateRefsCommand` | takes yours, else none; for ssh `GIT_SSH` or `ssh` |
| `credential.helper`, also for a URL | drops every helper and names yours again |
| `remote.origin.uploadpack` | fetches with yours, else `git-upload-pack`, and fetches nothing lazily into a partial clone |
| `ext::` URLs | never allows the `ext` transport, also when your config does |
| other transports, as `<name>::` URLs or `remote.origin.vcs`, and aliases as their helper (`alias.remote-<name>`) | allows only some transports, see below, and takes your alias `remote-<name>` for each, else one that fails |
| a group of remotes named `origin` | does not fetch; the job fails |
| `filter.<name>.smudge`, `.clean`, `.process` | applies your filter of that name, else none |
| `merge.<name>.driver` | when it repeats a merge to see what conflicted: runs your driver of that name, else one that fails |
| `gc.recentObjectsHook` | leaves the automatic maintenance out |

**Allowed transports** are `file`, `git`, `http`, `https` and `ssh`, plus those your config allows (`protocol.<name>.allow`), without those it forbids. Or they are what `GIT_ALLOW_PROTOCOL` of your environment lists. So a remote helper of your own needs `protocol.<name>.allow`.

**Filters.** One that only the clone names is not applied when the worktree is made: the files are checked out as they are stored.

When the clone names a `filter.<name>.process` for a filter of yours that has none, yours is not applied either. For that the worktree is made without a checkout and its files are checked out inside it, where a conditional include shows; your `post-checkout` hook runs after it as before.

**Limits.** Most of this holds even while a session writes to the clone. But filters, merge drivers, config hooks for events you have a hook for, `gc.recentObjectsHook`, `core.alternateRefsCommand`, remote groups and a partial clone's promisor are read before each git command: one written in between is not held back.

A program of yours, such as a filter or credential helper, reads the clone as always.

At the end of each job the worker logs once, with job and lease, the names of the hooks and keys of these kinds that changed in the clone since its start, never a value (`the clone changed during the job`). Nothing is removed or reset.

### What a session runs of the clone

**Hooks of a repository do not run in a session.** A session starts with the settings above in its environment (`GIT_CONFIG_KEY_<n>`, `GIT_CONFIG_VALUE_<n>`, `GIT_ALLOW_PROTOCOL`, `GIT_SSH_COMMAND` and the like).

- Its git runs no hook of the clone and no program the clone's config names, whether an earlier session or you put it there, apart from the [gaps below](#what-a-session-runs-of-the-clone).
- Your hooks, helpers, filters, ssh command and logins stay.
- The settings count for every repository the session runs git in, also one it makes itself.
- **A session can switch the hooks on again** (`git -c core.hooksPath=…`, unset variables). This protects it from others' leftovers; it does not confine it.

Beside what the table above names, a session also gets yours, else a harmless value, for these keys of the clone:

| What the clone names | Without one of yours |
| :-- | :-- |
| `alias.<name>` | an alias that fails |
| `diff.external`, `diff.<name>.command` | a plain `git diff` |
| `diff.<name>.textconv`, `core.pager`, `interactive.diffFilter`, `lfs.extension.<name>.clean`, `.smudge` | the text as it is |
| `pager.<command>`, `core.editor`, `sequence.editor`, `difftool`, `mergetool`, `browser` and `man` commands and paths, `tar.<format>.command`, `instaweb.httpd`, `imap.tunnel`, `sendemail.*cmd`, `sendemail.smtpServer` with an absolute path (also of an identity), `lfs.customtransfer.<name>.path` | a program that fails |
| `gpg.program`, `gpg.<format>.program`, `gpg.ssh.defaultKeyCommand` | `gpg`, `gpgsm`, `ssh-keygen`, a program that fails |
| `trailer.<name>.command`, `.cmd` | an empty trailer |
| `submodule.<name>.update` with a command | `checkout` |

How that is done:

- Git takes the first `uploadpack` and `receivepack` of a remote. So the session's `GIT_CONFIG_SYSTEM` is a worker file that names yours, else git's programs, for `origin` and every remote the clone names one for, and then includes your system config. Git says `more than one uploadpack given, using the first` where the clone names one.
- A push into a repository on this machine, such as `git push .`, drops the environment settings for the receiving side. So that file also holds your `core.hooksPath`, else none, and no hook in the receiving repository's hooks directory runs.
- A file the clone's config includes counts also while its condition does not hold, such as `onbranch:`.
- `gc.recentObjectsHook` cannot be taken back: with it in the clone no session starts, and the job fails until you remove it.

**Not held back:**

- A program the config names that another session writes there while this one runs. The hooks directory and `core.hooksPath` hold also then.
- **In a push into a repository on this machine, every program the receiving repository's config names can run**, whether an earlier session or you put it there. That config counts there without the environment settings and goes over the worker's file.
- So a hook of its `core.hooksPath` or `hook.<name>.command` runs, so does its `core.alternateRefsCommand`, and, with `receive.denyCurrentBranch=updateInstead` and a push to the checked out branch, its `core.fsmonitor` and filters.
- This holds for `git push .` and for a push to a remote whose URL is the clone or another local path, the clone included when an earlier session set it there.

When the clone has hooks that are switched off, the worker logs their names once per job, never their content (`hooks of the clone are switched off for the session`).

**`git lfs` in the clone.** The hooks `git lfs` installs into a clone do not run, so a push of a session would send no LFS objects, and filters set with `git lfs install --local` are not applied. Set both up for yourself:

1. Install the filters with `git lfs install`.
2. Make a hook directory of yours with an executable `pre-push` that holds `exec git lfs pre-push "$@"`.
3. Name it by its absolute path in `git config --global core.hooksPath`. That directory then stands for the hooks of all your repositories.

## Kept branches

Commits a stopped session did not push stay on the machine, without blocking the branch's next session.

- The commits get the local branch `partition/kept/<job>-<lease>`; nothing is pushed.
- The worktree stays with its uncommitted changes, detached at the commit it was at, also in the middle of a merge or rebase.
- The worker's log names both once, with `unpushed commits kept` and `worktree kept`.
- Removal happens when a person asks, or [by itself](#remove-kept-worktrees-from-the-web-app).
- If HEAD and the session's branch differ, or the name is taken, a further branch ends with `-2` and so on; none is overwritten.
- Unpushed commits on a local branch without a partition worktree are kept under the job and lease of the session needing the branch.
- The kept branch is made first, so a worker dying midway loses no commit.

**Counting.** The worker tells the dispatcher how many worktrees it keeps, the disk their files use and the `<job>-<lease>` of each, which [`partition status`](watching.md#read-the-state) and the web app show.

- It counts after cleanup at start and after each session, and every 15 minutes (so manual removals show). On a change it registers again.
- The count takes no clone lock and blocks nothing. It skips worktrees that vanish meanwhile, run a session or await cleanup.
- A failed count is logged (`kept worktrees not counted`); no figures or list are reported until one succeeds.

**Safe to remove.** The dispatcher knows the item of each `<job>-<lease>` and names it in the [list of the read side](read.md#kept-worktrees): on the page of the workers in the web app and with `partition status --kept`. A worktree whose item is merged, or ended with its issue closed, is marked so: its kept commits are of no use.

That list has worktrees only; `partition worker kept list` also shows branches without one. Remove them in the web app or on the worker machine:

```sh
partition worker kept list --config worker.yaml           # --json: one JSON object
partition worker kept remove --config worker.yaml <job>-<lease>
partition worker kept remove --config worker.yaml --older-than 720h
```

Both commands read `worker.yaml` and the clones. They need no token or dispatcher, and a worker may run meanwhile.

- They look only at the clones at the [paths](#paths) of the file. A linked worktree beside such a clone counts as part of it, not as a clone of its own.
- They know only the names partition gives, `partition/kept/job-<n>-lease-<n>` with its `-2` and so on, and the worktree `partition-job-<n>-lease-<n>`. Anything else is neither listed nor removed.

**`list`** shows each kept branch with its `<job>-<lease>`, repository and age of its last commit, and, when its worktree exists, the path and size.

- A kept worktree whose commits a remote already had has no branch and is listed with `-`.
- A worktree whose session still runs is marked `in use` when a kept branch has its name, and is not listed otherwise.

**`remove`** takes one `<job>-<lease>`, or with `--older-than` all whose last commit is older than the duration, written as in `worker.yaml` (`720h`). It removes the worktree, then all its kept branches, and prints what it removed.

- First it says per entry how many commits no remote has, those of the worktree's HEAD included, and whether the worktree has uncommitted changes, and asks. Only `y` or `yes` deletes; `--yes` skips the question.
- Ignored files of the worktree go with it and are not named.
- A worktree whose `.cleanup` file names a live process is refused, also when a kept branch has its name. With `--older-than` it is left out and named.
- A kept branch is deleted only at the commit shown: one that moved since, or is checked out, is left and named. So is a worktree whose HEAD moved since.
- A directory that is no worktree any more (lost `.git`) and its branches stay; check and delete by hand.
- A run that stops in between leaves the branches, and the same command finishes.
- Until the next session of the branch resets it, the item's local branch can hold the removed commits too. `remove` names it and does not delete it; while it holds them, they are kept again before that session.

### Remove kept worktrees from the web app

On the page of the workers, for `partition-admin` ([web app](web-app-control-room.md)), each kept worktree has **Remove**, and a worker with safe ones **Remove all safe**.

1. The dialog names what goes; for one that is not safe it says that commits no remote has and uncommitted changes are lost.
2. The dispatcher names the removal to the worker in its answers to it.
3. The worker carries it out by the rules of `remove`. Until then: **Removal waits for the worker**; an absent worker gets it on registering.

- A worktree whose session, or the cleanup after it, has not ended is refused, also a session of this worker itself. Only directories and branches with partition's names are removed.
- The outcome is the event `worker.kept_removed` or `worker.kept_refused`, with who asked ([events.md](events.md)). A refused removal waits no longer; ask again.
- One that is no longer there counts as removed.
- An outcome the dispatcher did not take is sent again. A worker that ends before that loses it: a removal a person asked for is answered when ordered again, one the worker did by itself then has no event.

**By itself.** The [worker setting](configuration.md#settings-of-the-workers) `remove_kept_after` (default `168h`, or `off`) removes a safe worktree once its last commit is older. Unsafe ones need a person; one without a commit is left. An older worker removes nothing.

## Events

The worker writes a run in the [agent-events](https://github.com/GravionLabs/agent-events) format, a specification of JSON lines for the progress of an agent run:

- `run.started` (profile `partition@1`), `partition.job`, `partition.quota` ([quota](#quota-of-the-login)), `progress`, one `step.started` per tool call (name only, no content) and `run.finished`.
- Lines in `*.jsonl` files below `AGENT_EVENTS_DIR` are forwarded too. `partition@1` is added to the profiles of their `run.started`; a line the dispatcher would refuse is dropped and logged.
- Events go out with every heartbeat; a batch that was not accepted is sent again with the same ids.

## Quota of the login

Each session reads `gh api rate_limit` (uses no quota) at start, every five minutes and at the end.

It sends `used`, `limit` and `reset` of `core` and `graphql`, and nothing else of the answer, as the session's event [`partition.quota`](protocol.md#the-partition-profile). How to read the figures: [report.md](report.md#counted-figures).

A reading that fails or takes longer than 5 s is logged as `quota not read`, without the output of `gh`, and is not retried before the next is due. The session goes on; only the last reading can hold its result back, by those 5 s at most. After a lost lease nothing is read.

## Command time

With the usage of a session the worker sends two numbers to the dispatcher: how many calls of the shell tool it saw (`commands`) and how long they ran (`command_ms`, [protocol.md](protocol.md#result)). No text of a command and nothing of its output goes with them.

## The course of a session

With a log viewer (the three `--logs-` flags) the worker also sends what a session did.

- The lines carry `repo`, `item`, `job`, `lease` and `role` and go to the viewer only: not to the terminal, the dispatcher, the event log or GitHub.
- `session_logs: off` switches it off; `session_logs_except` leaves repositories out.
- `item = '<owner/repo>#<n>' and @m like 'session%'` shows the course.

### What is sent

| Line | Holds |
| :-- | :-- |
| `session text` | a text of the assistant, also of a subagent |
| `session tool call` | the name of the tool and its input |
| `session tool result` | whether the call failed, and the beginning of its output |
| `session end` | the outcome, the summary and the last text of the session |

A text, an input and the last text are cut at 4,000 characters, a tool result at 1,000. A cut one ends with `[cut]`. Of an output longer than 64 KiB only the beginning is looked at.

**Left out:**

- Prompts and thinking. A field `prompt` of a tool call, such as the task of a subagent, is left out too.
- Contents of files; only their paths are sent. Of `Read`, `Write`, `Edit` and the notebook tools only the input path goes out, and no output.
- The output of `Grep` when it shows matching lines, and of an MCP tool that reads or writes files.
- The output of a command in the background or of a subagent, fetched later with `TaskOutput` or `BashOutput`, whatever the command was.
- The text of a here-document in a command, and here-strings and the arguments of `echo` and `printf` when their output goes to a file by a redirection or `tee`.

The output of a shell command that prints files is not sent either:

- such as `cat`, `head`, `sed` or `grep` with a file, `git diff`, `git show` or `gh pr diff`;
- also within `$(…)` or run by `xargs`, `find -exec`, `timeout` or `bash -c`;
- in a here-document that a shell runs, or whose delimiter is unquoted and expands `$(…)`;
- in a loop or another group of commands that reads a file.

A very long command, or one with very many substitutions, counts as one that prints files.

**What can remain.** Shell commands are recognized by their form, so contents of files can remain:

- in a script given to an interpreter (`python -c`, `perl -e`, `sed -i`);
- in a variable that is written later;
- in what is piped to another program that writes it (`patch`, `git apply`);
- in the output of a program that prints files and is not known as such.

The assistant may also quote a file in its texts.

**Losses.** Unreadable harness lines are dropped; a result without a seen call goes without output. The viewer's buffer is bounded: overflow is lost, and nothing ever waits for it. Retention is that of other lines ([logs.md](logs.md#logs-seq)).

### What is filtered

Each of these is replaced by `[redacted]`, before a text is cut, also when a line break splits it:

- the token of the worker and the key of the viewer;
- the values of the worker's environment variables whose names contain `TOKEN`, `KEY`, `SECRET` or `PASSWORD`, when they have at least 6 characters;
- GitHub tokens, Anthropic keys, partition tokens, JSON web tokens;
- private key blocks, `Authorization` and API key headers, `Bearer` and `Basic` credentials;
- users and passwords in URLs.

The value of a header and a `Bearer` or `Basic` credential may go on in the next lines: the first word of a following line is replaced with it, unless it names a header. That can replace a word that was no part of it.

**A secret in an unknown form can get through.** The filter knows only the values and shapes above. A password in a command line or a configuration, a key of another service that is in no environment variable, or an encoded one passes. Telling which command prints a file is a guess too: a script of your own that prints one is not recognized.

Who may read the viewer may read what the sessions did. When a secret got through, delete the lines in the viewer and replace the secret. Where that risk is not acceptable, use `session_logs: off` or `session_logs_except`.

## Lease

- The worker sends a heartbeat every 30 s. An unanswered one is sent again after 5 s, so a dispatcher that [exchanges itself](updating.md#exchange-the-running-dispatcher) is met again in time.
- A session is kept for 15 minutes while its heartbeats get no answer, so it survives an outage of the dispatcher ([after a start](protocol.md#leases-and-outages)).
- On `lease_lost`, or after those 15 minutes, the session's process group gets SIGKILL at once, as does every process the session started, also one in a process group of its own, as Claude Code runs each command. So it pushes nothing after that, and nothing more is sent under the lease.
- A process whose parent had ended before, in a group no other process of the session is in, is not found this way; it is ended right after by its [mark](#what-a-session-leaves-behind).
- What the session had pushed stays on the branch, and the session that takes the job over goes on from there. What it had not pushed is kept on this machine only as [unpushed commits](#kept-branches).

When only this machine's network is gone, the dispatcher gives the job to another worker after the lease time of 2 minutes: both sessions can then work on the item for up to 15 minutes. The fencing token refuses the result of the older one.

## Account limits

A session that ended with an error and a limit message (a rejected `rate_limit_event`, or an error text such as `You've hit your session limit · resets 3pm`) marks the account as at its limit until the reset time, or for one hour when none can be read.

- Every `pull` reports it until then, also when another session of the account still succeeds. Of two reset times the later one holds. An account nothing is known of counts as available.
- The session is reported `cancelled` with a summary that names the limit: nothing is wrong with the work, so it runs again on a free account, or waits until the limit ends ([flow.md](flow.md)).
- The result is sent only after a pull that is on its way is answered, so the worker does not take the same job again for that account. Such a pull may still bring another job; its session meets the limit and is cancelled in turn.

Any other error stays `failed`.

## Stop

On SIGINT, SIGTERM or SIGHUP, also while the worker waits for an [exchange](#exchange-for-the-installed-binary):

1. No more jobs are pulled.
2. Running sessions may finish within `grace`, then they are stopped and reported `cancelled`. A second signal ends the grace time at once.

A cancelled session runs again on the next free worker, outside the item's budget; the third in a row hands the item over ([flow.md](flow.md)). Unpushed work is not continued; it stays only with [unpushed commits](#kept-branches).

## Background

- Why sessions are fenced, and the token of the job: [ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md).
- Why partition installs and enables no service: [ADR 0011](adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md).
