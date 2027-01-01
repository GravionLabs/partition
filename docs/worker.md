# Headless worker

`partition worker` runs the jobs of the [worker protocol](protocol.md) with `claude -p`, package [`internal/worker`](../internal/worker/). You start it by hand on `laptop` and on `server`, or it runs as a service of your account: [on `server`](services.md#run-as-services) with systemd, [on `laptop`](services.md#run-a-worker-as-a-service-on-macos) as a LaunchAgent. Linux and macOS. On `server` it can also run under [a user of the system of its own](worker-account.md). Terms: [worker](../GLOSSARY.md#worker), [slot](../GLOSSARY.md#slot), [share](../GLOSSARY.md#share), [harness](../GLOSSARY.md#harness), [tier](../GLOSSARY.md#tier).

It needs `git`, `gh` (logged in), `claude` (logged in) and `ps` on the machine.

What the worker needs from a coding agent is an [interface](#what-a-harness-has-to-provide). Claude Code is its only implementation beside a scripted one of the tests, so `harnesses[].harness` accepts `claude` and no other name.

## Start

```sh
partition token create <user> <worker>          # on server; put the token into a file
chmod 600 worker.token
cp deploy/worker.example.yaml worker.yaml       # set the fingerprint, tags and paths
partition worker --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml
```

An admin can also add the worker in the [web app](web-app-settings.md#add-and-remove-workers), which shows the token once with a `worker.yaml` to begin with.

The token file must have mode 0600, or the worker refuses to start. The token is the only credential the worker sends to the dispatcher. With a [session app](github-app.md#the-session-app), the worker and the session act on GitHub with [the token of the job](#the-token-of-the-job); without one, with the machine's own `gh` login, which stays on the machine.

With `--logs-url`, `--logs-key-file` and `--logs-fingerprint` the worker also sends its log lines to the log viewer ([logs.md](logs.md#send-the-log-lines)). The lines of a job carry `repo`, `item`, `job`, `lease` and `role`, and every line `service` and `worker`, the name of the token. In the viewer, `item = '<owner/repo>#<n>'` finds everything about one item, the lines of the dispatcher too.

## Check the files

After a change of `worker.yaml`, check it before the worker is started or exchanged, as [`partition config check`](configuration.md#checks) does for `partition.yaml`:

```sh
partition worker --check --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml
```

It reads the token file, `worker.yaml` and the files of the `--logs-` flags and ends with status 0, or names what is wrong. It writes no pid file and pulls no job, so it also runs beside a running worker. It does not contact the dispatcher; only for the [preconditions of fenced sessions](#preconditions-of-fenced-sessions) does it read from GitHub with `gh`.

When the files are right it prints the names of the variables of its environment that [no session gets](#environment-of-a-session), never a value, and `Held back from sessions: none` when there are none. With a login variable among them it says what a session then needs:

```text
Held back from sessions:
  CARGO_HOME
  GH_TOKEN
Among them GH_TOKEN: a session then needs a login stored on this machine, or the name in inherit of worker.yaml.
```

The names are those of the shell the command runs in. A worker that runs as a service has another environment: its log names them at each start.

## Preconditions of fenced sessions

A session is fenced when it cannot do on its machine what only the owner may ([ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md)). `partition worker --check` says which preconditions for that hold on its machine, each with `yes`, `no` or `unknown` and the reason:

```sh
partition worker --check --dispatcher-dir ~owner/partition --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml
```

```text
Preconditions of fenced sessions:
  the login of gh is no owner or admin of the repositories: yes (gh has no login)
  a ready mark of that login does not count: yes (gh has no login of a person)
  the dispatcher is out of reach of a session: yes (the user of the sessions cannot read its files and cannot write its binary)
```

The command ends with the same status as without them, so they never hold back an [exchange](#exchange-for-the-installed-binary). With `--strict` it ends with status 1 when one is `no` or `unknown`. The checks read and change nothing, print no token and no path of a key, take at most 10 seconds and set nothing up. A worker refuses no start because of them.

Run the command as the user of the worker, from the environment the worker has: `gh` gets the [variables a session gets](#environment-of-a-session), and the third check looks at the environment of the command.

| Check | How it is judged | When it is `no` or `unknown` |
| :-- | :-- | :-- |
| the login of `gh` is no owner or admin | `gh api` names the login and its rights on each repository of the `shares` and of each clone below `repositories`, at most 50. No login and the token of an app are `yes` | `no`: log out (`gh auth logout`) under the worker account, or take the role away from the login. `unknown`: without a clone or a share there is nothing to check, which ends with the first job; else GitHub or `gh` did not answer as the reason says |
| a ready mark of that login does not count | the mark counts from a person with write access ([the ready mark](github-app.md#the-ready-mark)). No login of a person and no write access to any of those repositories are `yes` | `no`: the same login must have no write access, or `gh` no login. `unknown`: as above |
| the dispatcher is out of reach | `--dispatcher-dir` names the directory of the dispatcher, laid out as in [services](services.md#the-files). Looked at: `PARTITION_DATABASE_URL` and `POSTGRES_PASSWORD` in the environment; whether `partition.yaml`, `deploy/.env`, the private keys (`*.key`, `*.pem`) there and in `~/.config/partition` of its owner and `database.env` there can be read; whether `~/.local/bin/partition` of its owner, or a `partition` in the directory, can be written or replaced. A directory the user cannot enter puts what is below it out of reach; in one they can enter but not list, the documented names (`app.pem`, `ca.key` and so on) are looked at | `no`: run the worker under a user of its own, give the owner's home directory and the directory of the dispatcher mode 0700, take the variable out of the environment of the worker. `unknown`: name the directory with `--dispatcher-dir`; the reason says when it does not exist, holds no `partition.yaml`, no binary was found or a directory can be entered but not listed |

The third check sees only these places: a key or a binary somewhere else is not judged.

A running worker makes the same checks after its start and then every hour, with the paths and shares then in force, and sends the results with its registration ([read.md](read.md#preconditions-of-fenced-sessions)). Give it `--dispatcher-dir` as well, or the third one is `unknown`. A version of partition from before this does not know the flag: take it out of the arguments before you go back to one.

## Exchange for the installed binary

After an [update](running.md#with-partition-update) a worker started with `--pid-file` goes on as the new version without being stopped:

```sh
partition worker --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml --pid-file worker.pid
partition restart --pid-file worker.pid         # in another terminal
```

`--pid-file` writes the process id and the version, one a line, once the worker is registered, and removes the file at the end. The start is refused while the file names a process that still runs, and when it holds something else; the file of a process that ended is replaced. Give every worker a file of its own. Without the flag nothing changes.

`partition restart` sends SIGUSR1, only to a process of the same user that is a partition started with `--pid-file`. The new version takes new jobs at once, on the slots that are free, and the old process only ends the sessions it has. No session and no lease passes from one process to the other. The worker:

1. runs the installed binary, the file it was started from, with `version` and with `worker --check` and its own arguments, which checks the flags and the files they name and contacts no dispatcher. When one fails, the worker says why and goes on as the old version.
2. pulls no more jobs and starts the installed binary as its child, a [helper worker](../GLOSSARY.md#helper-worker), with the same arguments and environment. The helper registers and pulls jobs; from then on [`partition status`](watching.md#read-the-state) shows its version. It gets what the worker knows of its [settings](#settings-of-the-dispatcher), [accounts at their limit](#account-limits) and [kept worktrees](#what-a-session-leaves-behind).
3. waits for its running sessions, each at most its `time_limit`; `grace` does not apply. Leases are renewed and results are sent as usual.
4. asks the helper to pull no more and replaces itself with the installed binary (`exec`), with the same arguments and environment. Process id, terminal and service stay; it registers and, once the helper said again what it holds, pulls jobs. The helper ends its sessions and then itself.

Both processes together never hold more sessions than the slots, [limits](queue.md#limit-the-slots-of-a-worker), [shares](#shares) and schedule of the worker allow: an exchange gives no extra slot. Only one of the two pulls at a time. A request while an exchange still runs, also while the helper ends its sessions, starts no second helper; it follows once the helper ended.

A helper that does not start, ends at once or is not registered within 30 seconds changes nothing: the worker says why, waits for its sessions without pulling and then replaces itself.

[Stopping](#stop) the main process stops the helper too, each with `grace` for its sessions; a second signal ends both. The helper runs in a process group of its own, so a signal of the terminal reaches it through the main process only. When the main process dies, the helper pulls no more, stops its sessions as a stopped worker does and ends.

The terminal shows, shortened:

```text
level=INFO msg="exchange asked for, no more jobs are pulled" sessions=1
level=INFO msg=registered user=alice worker=laptop
level=INFO msg="the new version takes new jobs" version=0.3.0 helper=4711
level=INFO msg="job leased" job=job-18 …
level=INFO msg="result sent" job=job-17 outcome=succeeded
level=INFO msg="no more jobs are pulled, the helper ends its sessions" sessions=1
level=INFO msg="exchanging for the installed binary" version=0.3.0
level=INFO msg=registered user=alice worker=laptop
```

or, when the installed binary does not pass:

```text
level=ERROR msg="not exchanged, the worker goes on as before" version=0.2.0 error="partition 0.3.0 in /home/alice/.local/bin/partition refuses the configuration: …"
```

SIGINT, SIGTERM and SIGHUP work as [below](#stop) also while the worker waits: it stops with its helper, and is not exchanged.

## Follow the version of the dispatcher

The dispatcher can ask a worker for a [version](../GLOSSARY.md#wanted-version). It sends the number only ([protocol](protocol.md#the-version-of-a-worker)); what the worker installs is the release of partition with that number, in the place of its own binary. A person starts that [for every machine](updating.md#update-every-machine-with-one-command) with one command on `server`; the dispatcher asks one worker after the other.

A worker follows only with this in its `worker.yaml`, which the dispatcher cannot change, and only when it was started with `--pid-file`. It is off by default. With its registration it says whether it follows.

```yaml
follow_version: true
```

**Give such a worker a binary of its own**, in a directory its account can write, as [the worker account](worker-account.md#7-files-binary-and-token-of-the-worker) has it. What it installs and puts back changes every process that starts from the same file, the dispatcher too.

When it is asked for a version, the worker, beside its running sessions:

1. decides whether it follows. It goes on as before when the version is not newer than its own, was [tried before](#when-a-version-does-not-come-up), is from before the first signed release or is [withdrawn](releases.md#withdraw-a-release), when it is a build of its own, or when a person installed yet another version in its place.
2. installs the release as [`partition update`](updating.md#the-signature-of-a-release) does, which checks the signature of the archive, and then checks the signature of the installed binary. When the binary is that version already, it only checks it; the version of the worker then has to be kept beside it as `partition.previous`.
3. starts `partition worker exchange` from `partition.previous`, a process of its own that outlives the worker, and that one asks it for the [exchange](#exchange-for-the-installed-binary). Sessions go on as described there, and no lease passes from one process to the other. Each time before the installed binary runs, as the helper and in place of the worker, its signature is checked again.

When a step fails, the version before is put back in its place and the worker goes on as before. It logs the reason (`the version the dispatcher asks for is not taken`) and sends it with its registration. A reason of steps 1 and 2 is looked at again after an hour while the dispatcher still asks, or at once after a restart or when a person starts the update again, since a missing network comes back.

A worker that is stopped while it waits for its sessions puts the version before back; the next start tries again.

### When a version does not come up

The process of step 3 waits as [`partition update --restart`](updating.md#update-with-one-command) does, 3 minutes from when the worker left the old version. When the new version ends or is not registered by then, also because the dispatcher cannot be reached, that process puts the version before back and starts the worker on it:

- **A service** is stopped and started through its manager. Under systemd the process runs in a scope of its own (`systemd-run --user --scope`), since systemd stops a service with every process in it. Without `systemd-run` nothing is exchanged.
- **A worker started by hand** goes on in the background of its terminal, under a new process id: Ctrl-C does not reach it. Its log says how to stop it.

The worker then reports the reason, and does not try that version again by itself, whatever the end was. The versions it tried are in `<worker.yaml>.tried` beside the file. To try one again, install it by hand with `partition update --version <v> --restart <pid file>`, or stop the worker, delete that file and start it.

When the machine goes down between the install and the end of the exchange, nobody watches the start of the new version; `partition update --back` puts the one before back.

## Configuration

A YAML file; an unknown field is refused. Example: [`deploy/worker.example.yaml`](../deploy/worker.example.yaml).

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

The file holds what belongs to the machine: who the worker is and which dispatcher it trusts, its paths, its harnesses with their command and login, its tags, what a session inherits and what leaves the machine. What belongs to the operation is in the store: see [settings of the dispatcher](#settings-of-the-dispatcher). The store takes no path, command or argument.

### Keys that moved

`slots`, `shares`, `lend`, `time_limit`, `grace` and the `model` and `effort` of a tier moved to the [settings of the store](configuration.md#settings-of-the-workers). For one release the file may still have them:

- A key for which the store has a value, for this worker or as a default, is ignored, and the log warns with the names and the new place (`keys of worker.yaml are ignored`).
- A key for which the store has none still holds.

[`partition settings worker <user> <worker> --from <worker.yaml>`](updating.md#take-the-settings-of-a-worker-over) takes the values over. Then delete the keys: the next release no longer reads them.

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
- It gets the environment of the worker without `PARTITION_DATABASE_URL` and the mark of the service, and the version of the release in `PARTITION_VERSION`. A version is letters, digits, `.`, `_`, `+` and `-`, at most 128 characters. Nothing from an issue, a pull request, release notes or the repository is part of the command line.
- A worker that stops lets a running command finish within its grace time, then kills it and reports the failure. An [exchange of the binary](#exchange-for-the-installed-binary) waits for it.
- The end of the output of a failed command, at most 4096 bytes, is stored in the event log and shown to whoever may read it. A command must print no secret.
- No session gets the command, `PARTITION_VERSION` or any variable set for the deployment. partition does not keep a session from reading the configuration file, or from using the rights of the account, while both run under one account.

**The risk.** A deploy command has every right of the worker's account. Where that account may use Docker, that is in effect root on the machine. Name only a command that you would run yourself after each release, and keep it and what it calls where a session cannot change it.

**A worker under an account of its own** ([#848](https://github.com/GravionLabs/partition/issues/848)) loses the rights a person's account has today. Moving it has to give that account exactly what each deploy command needs, and keep sessions, which run under [another account](adr/0015-sessions-run-under-an-account-of-their-own.md), out of those rights, out of the configuration and out of the command's files.

## What a harness has to provide

A [harness](../GLOSSARY.md#harness) is registered as a kind in `codingAgents` of [`internal/worker`](../internal/worker/harness.go): a name, which `worker.yaml` and a job give it, and an implementation of the interface there. A new kind is a change of the code; no key of a file registers one.

The kind provides:

- **A check of its configuration.** It refuses an entry of `harnesses` the agent cannot run, when the file is loaded.
- **A session.** It is started with the entry of `harnesses`, the tier of the job, the model (empty leaves it to the agent), the worktree, a temporary directory the agent may write to, the prompt and the instructions of the worker.

The session provides:

- **The command** to run, with its arguments, directory and input. The worker sets the [environment](#environment-of-a-session), starts it in a process group of its own and stops it.
- **The events** of each line of its standard output, in the [agent-events](../schema/agent-events/) form: `step.started` and `step.finished` for a tool call, paired by an id, `partition.text` for a text and `run.finished` for the end. A line it cannot read gives none. What it knows of its tools it applies itself: the input of a call holds [nothing that is never sent](#what-is-sent), and the output of a call counts as the content of a file unless the event says otherwise.
- **The usage** of the session, as the [result](protocol.md#result) reports it.
- **The account limit**: whether the account is at its limit and until when, from the output, the end of the standard error and whether the process failed.

The agent itself has to follow the instructions and write its result as JSON to the file in `PARTITION_RESULT`; without it the session counts as failed.
## The token of the job

A job of a dispatcher with a [session app](github-app.md#the-session-app) carries a GitHub token for its one repository ([ADR 0015](adr/0015-sessions-run-under-an-account-of-their-own.md)). A job without a token runs with the logins of the machine, as everything else on this page says. For a job with one:

- **Its own commands.** The `git` and `gh` commands of the worker for the job, such as the clone, the fetch and the [quota](#quota-of-the-login), log in with the token. The quota is then that of the session app.
- **The files.** The token is in a directory of mode 0700 in the temporary directory of the worker (`$TMPDIR`), outside every clone and worktree, in files of mode 0600: `hosts.yml` for `gh`, and `token`, which the credential helper of `git` reads with every command. The session gets the directory as `GH_CONFIG_DIR`, so it does not have your `gh` settings and aliases. The directory goes when the session ends, also when it is stopped or its lease is lost. What a worker that died or crashed left goes when a worker of the same user starts.
- **No other login.** `GH_TOKEN`, `GITHUB_TOKEN`, their `GH_ENTERPRISE_` forms, `SSH_AUTH_SOCK` and the askpass variables are not passed on, also when `inherit` names them. Credential helpers, extra HTTP headers and SSH keys that your git config names for GitHub are not used. Every HTTP, HTTPS and SSH URL of the host, not only of the repository of the job, is rewritten to HTTPS with the user of the token, so that no `url.<…>.insteadOf` of yours to a URL with a login applies. So is a URL that names a login your `~/.netrc` has for the host when the job starts. The host is matched in lower case, as `GH_HOST` spells it and as `GitHub.com`; a URL with another spelling, such as `GITHUB.COM`, is not rewritten: over HTTPS it still gets the token, over HTTP the command fails before it sends anything. A rewrite under an `includeIf` that holds only inside a clone and names more of the path than the host is not seen. The rewrites are in a file that stands for the system config of git and includes it. SSH is off for the job, for every host. A token that GitHub refuses fails the command: nothing else is tried. A job whose clone has a user or password in the URL of `origin` fails before the fetch.
- **`~/.netrc`.** No entry of it for the host is used, a `default` one included: git sends the token with its first request, so curl does not look for a password there. This needs git 2.46 or later (`http.proactiveAuth`). With an older git the first request has only the user of the token, and curl can add a password of `~/.netrc`: on macOS that of any entry for the host, elsewhere that of an entry for the login `x-access-token` or of one without a login. Entries for other hosts still apply.
- **A new token.** From 15 minutes before the token ends, the worker asks the dispatcher for a [new one](protocol.md#token) every few seconds until it has it, for as long as it has the lease, and replaces the files. The running session reads the new one with its next command.
- **Outage of the dispatcher.** The session goes on. Once the token has ended, a `git` command that connects to the host, such as a fetch or a push, waits for the next token; `gh` fails until then.
- **The pull request** has the session app as its author, so its description names the user of partition its item belongs to, as ``Partition user: `<name>` ``. The session is told to write the line, and the worker adds it when it is missing after a session that succeeded. A failure to add it is logged.
- **Nothing sent or logged.** The worker replaces the tokens of the job with `[redacted]` in the result, the events and the course of the session.

The session runs under the account of the worker, so a session that sets out to can still find the logins of that account: the token replaces the logins, and the [worker account](worker-account.md) is what fences them.

## Environment of a session

A session takes over a named list of variables from the environment of the worker. Every other one is held back. The default:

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

- Variables of a toolchain that is not at its usual place, such as `CARGO_HOME`, `JAVA_HOME` or `DOCKER_HOST`, are not in the default. Name them, else a build in a session does not find the toolchain.
- A login of `gh` or of `claude` that exists only as a variable (`GH_TOKEN`, `GITHUB_TOKEN`, `ANTHROPIC_API_KEY`, `CLAUDE_CODE_OAUTH_TOKEN`) is held back too. A session then needs a login stored on the machine, or the name in `inherit`. The worker's own calls of `git` and `gh` keep the whole environment, so the clone works and only the session fails. A job with [a token](#the-token-of-the-job) needs none of these logins of `gh`.
- A list may not name `PARTITION_DATABASE_URL` or `PARTITION_SERVICE`: no session gets them. An entry is the name of a variable, without a value or a pattern.
- `inherit: all` hands a session the whole environment except those two, as before this key, and the worker warns at its start. It is kept for one release.

At its start the worker logs the names it holds back (`variables held back from sessions`), never a value, and warns when a login variable is among them. [`partition worker --check`](#check-the-files) prints them.

## Settings of the dispatcher

Slots, shares and lending, lean sessions, the time limit, the grace and the model and effort of each tier are [settings in the store](configuration.md#settings-of-the-workers), for all workers and for one. You change them in the [web app](web-app-settings.md#the-defaults-and-the-settings-of-a-worker) or with `partition settings`. The dispatcher sends them with its answers to `register`, `pull` and `heartbeat`, and the worker applies them while it runs, without a restart.

Without a value in the store the worker has the built-in ones:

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

- **From the next session on.** A session keeps what was in force at its start: its time limit, its grace, its model and effort and whether it is [lean](#lean-sessions). New `shares` and `lend` hold for the next pull. With more `slots` the worker pulls more; with fewer the running sessions end and no new one starts until there is room. `grace` is that of each running session when the worker [stops](#stop).
- **Without the dispatcher** the worker keeps the last values. So does one that gets an answer without settings.
- **The worker checks each value.** A value it cannot use is refused, the one before stays and the other keys still apply, for example `shares` whose sum is above the slots. The log names it, and `refused_settings` of the [state](read.md#settings-of-the-workers) says why. A refused value is checked again with the next change or start. Shares that were in force stay as they are when `slots` get fewer than their sum: they never lead to more sessions than the slots.
- **It registers again** after a change, with its slots, the applied revision, what it refused and its [kept worktrees](#kept-branches). Its leases stay. A registration that fails is tried again; sessions and pulls go on.

### Lean sessions

With `lean_sessions` on, a session starts with a smaller start context: the worker adds to its command, after the `args` of the harness and the tier,

```
--disallowedTools Workflow ListAgents ReportFindings
--settings {"syncClaudeAiSkills":false,"disableClaudeAiConnectors":true,"disableBundledSkills":true}
```

So the session is without these three tools, without the skills and connectors of claude.ai and without the bundled skills. A session that needs one of them can give a worse result without an error; a worker without a skill `code-review` of its own reviews without one. The setting is off unless you switch it on.

- A worker whose `args` of a harness or of a tier already hold `--settings` refuses the value, since one of the two would not hold.
- A worker of the release before does not know the key: it ignores it, applies the other settings and starts its sessions as before. It names no refusal, so the [state](read.md#settings-of-the-workers) and the web app show the value as applied. Its sessions count as without the setting in the figures. Update the worker for the setting to hold.
- The result of a session says in its usage whether it was lean. [`partition report`](report.md) then compares the sessions with and without it, once a session of the period was lean: the mean cost per session by role, and the handover rate of the items whose sessions were all lean or none.

### Model and effort

The settings name a model and an effort per harness and tier ([`tiers`](configuration.md#settings-of-the-workers)):

```yaml
tiers:
  claude:
    standard: {model: sonnet, effort: medium}
    strong: {model: opus, effort: high}
```

- A model is one plain name, such as `opus` or `claude-sonnet-4-5[1m]`, and an effort one the harness knows: `low`, `medium`, `high`, `xhigh` or `max` for `claude`. Anything else is refused where you change it, with the reason. Whether your login may use the model shows only when a session runs.
- A tier without a model has the built-in one. The built-in effort goes with the built-in model: a tier with a model of its own and no effort passes none, and the settings of the harness of the user on the machine decide, which can differ per machine and per model.
- The effort is passed as `--effort` and [reported](protocol.md#result) with the usage.
- A model the job names wins over that of the tier. A job names one when the [policy](configuration.md) of the dispatcher sets `roles.<role>.model` for its role.
- The worker refuses a value when the `args` of the harness or of the tier in `worker.yaml` already name `--model` or `--effort`, or when the file has no such harness. The value before stays, and the reason is reported under the key `tiers`, at most 16 of them. Beside such `args` the built-in value does not hold either.

At its registration the worker names the tiers and the efforts of each harness.

### The tier fast

An issue with the line [`Tier: fast`](issues.md#lines) gets sessions on the tier `fast`, which is Haiku with the effort `low` unless the settings say otherwise.

No job waits for a worker with `fast`. When the worker that takes the job named no such tier at its registration, the session runs on `standard`: the dispatcher logs `the worker has no tier fast, the session runs on standard` with the item, the job and the worker, and the job, its event `job.leased` and the report name `standard`. A worker of this version always has the tier with `claude`; one of the version before has it only when its file names it.

### Paths

Where the clones and worktrees are is only in `worker.yaml`: `repositories` and `worktree_dir`. A change holds from the next start or [exchange](#exchange-for-the-installed-binary). Nothing at the old path is moved or deleted: clones, worktrees and kept branches stay there. Look for them before the change with [`partition worker kept list`](#kept-branches).

## Fewer slots for a while

The registered `slots`, those of the [settings](#settings-of-the-dispatcher), are the maximum. [`partition slots`](queue.md#limit-the-slots-of-a-worker) on `server` lets a running worker use fewer of them, from 0, without a restart; the worker needs no change and goes on pulling.

For times that repeat, give the worker a [schedule](configuration.md#schedule-of-the-slots) on `server`, for example one slot by day and all at night:

```sh
partition settings schedule alice laptop laptop.yaml --by alice
```

```yaml
# laptop.yaml
time_zone: Europe/Berlin
schedule:
  # One slot by day, all at night and on the weekend.
  - {days: [mon, tue, wed, thu, fri], from: "08:00", to: "18:00", slots: 1}
```

## Shares

Without `shares` a free slot takes the next job of any repository, so the busiest one gets all of them. `shares` in the [settings](#settings-of-the-dispatcher) divides the slots of a worker:

```yaml
slots: 4
shares:
  - {repo: acme/shop, slots: 2}
  - {repo: acme/website, slots: 2}
lend: true
```

- While a slot is free, the worker asks first for jobs of the repositories whose share is not used up (`repos` of [pull](protocol.md#pull)). A share so comes before the priority and age of a job, which order the jobs inside a pull.
- With `lend: true`, when none of them has a job, it asks once more for any repository. A lent slot is not taken back: its session ends as usual, then the slot goes to a repository whose share is not used up.
- With `lend: false` the slots of a share without work stay free.
- Slots without a share (`slots` above the sum) take any repository. A repository without a share gets only those and lent ones. With `lend: false` and such a slot free, the worker pulls once, for any repository; the shares stay reserved.
- A [limit of the slots](queue.md#limit-the-slots-of-a-worker) counts all sessions of the worker: shares never lead to more jobs than it allows. The shares are not scaled down, so which share gets the slots follows the order of the pulls.
- Repositories are compared without case. They count the sessions of this worker only.

Shares need a dispatcher that knows them ([order of an update](updating.md#update)). An older dispatcher ignores `repos` and may hand out a job of another repository. The worker runs it, so no lease is lost, and logs a warning once; the shares do not hold until the dispatcher is updated.

Two workers on one machine need `repositories` folders of their own: each removes the leftover worktrees it finds there.

## A job

1. **Worktree.** The clone at `repositories` is made with `gh repo clone` when missing, then fetched. The worktree is `<clone>/<worktree_dir>/partition-<job>-<lease>`: detached at `ref` when it is a commit; on the branch `ref` when `origin` has it; else on a new branch `ref` from `origin/<base>`. The local branch is reset to that state; commits on it that no remote has get a [kept branch](#kept-branches) first. The job fails when a session that still runs, or a worktree partition did not make, has the branch.
2. **Session.** `claude -p --output-format stream-json --verbose` runs in the worktree with the model of the job or of its tier. The prompt goes to stdin. The session gets the [variables it inherits](#environment-of-a-session) from the environment of the worker, and `PARTITION_RESULT`, `PARTITION_TIER`, `AGENT_EVENTS_DIR` and `PARTITION_SESSION_MARK` ([what that opens](security.md#session)), and the [git variables](#what-a-session-runs-of-the-clone) under which git runs nothing the clone names. An appended system prompt tells the session which shape to write and the time in UTC at which it is stopped, worked out from its start and the `time_limit` in force then. An implement, fix or repair session is also told that what is not pushed by then is lost to the next session; the others are told the time only. A worker that stops ([below](#stop)) may end a session earlier.
3. **Result.** The file at `PARTITION_RESULT` holds the result object of `result_schema`, and may hold a `summary` of at most three sentences. Of a longer one the worker sends the first three; one that is missing or still refused is replaced by a fixed sentence. A missing or invalid file, an error of the session or its time limit is `outcome: failed`; a session its account's limit ended is `cancelled` ([below](#account-limits)). A failure summary holds only fixed sentences, for a worktree that could not be prepared also the cause; the details, such as paths and the output of git, are in the log of the worker. To a result that succeeded in the shape `commits` or `pull_request` the worker adds the [files that conflicted](protocol.md#files-that-conflicted) in the merges of the session, which it asks git (2.38 or newer; an older one names none). With every result the worker reports what the session used: how long it ran, and turns, tokens and cost from the result line of its output ([protocol.md](protocol.md#result)).
4. **Cleanup.** What the session [left behind](#what-a-session-leaves-behind) is removed: its processes when it ends, its containers after the result. Then the worktree is removed, with its uncommitted changes, unless the session left commits no remote has; then it is [kept](#kept-branches). A `.cleanup` file beside the worktree names it until this is done, so a failed cleanup, or that of a worker that died, is tried again at the next start and before the next job of the repository, at the paths in force then.

### What a session leaves behind

Nothing a session started is meant to outlive it. Only what is proven to belong to the job is removed, by one of two marks:

| What | Recognized by | What the worker does |
| :-- | :-- | :-- |
| a process | the [session mark](../GLOSSARY.md#session-mark) in `PARTITION_SESSION_MARK` of its environment, which names the worker, its run, the job and the lease | kills it (`SIGKILL`), also one that started a process group or session of its own |
| a Compose project | the working directory of a container (label `com.docker.compose.project.working_dir`) in the worktree of the job, symbolic links resolved | removes these containers with their anonymous volumes, then the networks and volumes of the project |

A worker that a session started adds its own mark to the ones it got, so the outer worker finds those sessions too. A process that drops the variable from its environment, such as one started with `env -i`, is not recognized.

Networks and volumes carry no working directory, so two more rules hold them back. They stay when the project has a container outside the worktree, as when two checkouts use one project name. They stay when they are older than the worktree: they hold what was there before, such as the data of a database of yours. A project whose containers the session removed itself (`docker compose down` without `--volumes`) is not known to the worker, and its volumes stay.

**When.** Processes are ended when the session ends, however it ends. Containers are removed with the worktree, after the result. When a worker starts, it first ends the processes that carry the mark of an earlier run of it, and removes the containers of the worktrees such a run left. A worker is the same across its runs when it has the same dispatcher URL and the same user and worker name. A run that still lives, and another worker on the machine, keep what is theirs. Another worker that shares the clone removes a left over worktree, but not its containers: it reports them, and the `.cleanup` file stays for the one that made it.

**Reported only, never removed**, as a warning in the log: a process without a mark, or with an environment that cannot be read, whose working directory is in the worktree of the job; a container without that label of Compose, such as one of `docker run`, that was made since the worktree or mounts a folder of it; and the networks and volumes held back above.

The worker logs every process, container, network and volume it removed, by number or name. A removal that fails is logged as a warning and does not fail the job. One of docker is tried again at the next start and before the next job of the repository; it removes no container made after the first try. When the containers cannot be listed, as with a daemon of docker that does not run, the other worktrees of the same pass are left for a later one without asking docker again. On a machine without `docker` there is nothing to remove.

Linux reads the processes from `/proc`, macOS with `ps` and `lsof`. macOS does not show the environment of some programs of the system, which are then only reported. Caches, images and build output stay.

### What the worker runs in the clone

The worktrees of a repository share one clone, so a session can write its hooks directory and its config, also through `include.path`. The git commands of the worker, also those of [`partition worker kept`](#kept-branches), execute nothing the clone names. They run with the settings of you, the system and global config and the environment of the worker, over those of the clone:

| What the clone names | What the worker does |
| :-- | :-- |
| hooks in its hooks directory, `core.hooksPath` | runs the hooks of your `core.hooksPath` when it is absolute or begins with `~`, else none. A hook you installed into the clone itself, such as one of `git lfs install`, does not run for the worker either |
| hooks of the config (`hook.<name>.command`) | switches off every event you have no hook for, and the hooks the clone names |
| `core.fsmonitor`, `core.sshCommand`, `core.askPass`, `core.gitProxy`, `core.alternateRefsCommand` | takes yours, else none, for ssh `GIT_SSH` or `ssh` |
| `credential.helper`, also for a URL | drops every helper and names yours again |
| `remote.origin.uploadpack` | fetches with yours, else `git-upload-pack`, and fetches nothing lazily into a partial clone |
| `ext::` URLs | never allows the `ext` transport, also when your config does |
| other transports, as `<name>::` URLs or `remote.origin.vcs`, and aliases as their helper (`alias.remote-<name>`) | allows only `file`, `git`, `http`, `https` and `ssh`, plus those your config allows (`protocol.<name>.allow`) and without those it forbids, or what `GIT_ALLOW_PROTOCOL` of your environment lists. So a remote helper of your own needs `protocol.<name>.allow`. For each allowed transport it takes your alias `remote-<name>`, else one that fails |
| a group of remotes named `origin` | does not fetch; the job fails |
| `filter.<name>.smudge`, `.clean`, `.process` | applies your filter of that name, else none |
| `merge.<name>.driver` | runs your driver of that name, else one that fails, when it does a merge again to see what conflicted |
| `gc.recentObjectsHook` | leaves the automatic maintenance out |

A filter that only the clone names is not applied when the worktree is made: the files are checked out as they are stored. When the clone names a `filter.<name>.process` for a filter of yours that has none, your filter of that name is not applied either. For that the worktree is made without a checkout and its files are checked out inside it, where a conditional include shows; your `post-checkout` hook runs after it as before.

Most of this holds by a fixed option or variable, also while a session of the same clone writes to it. A filter, a merge driver, a hook of the config for an event you have a hook for, `gc.recentObjectsHook`, `core.alternateRefsCommand`, a group of remotes and the promisor of a partial clone are read from the config before each git command: a session that writes one between that and the command is not held back. A program of yours, such as a filter or credential helper, reads the clone as it always does.

At the end of each job the worker logs once, with the job and the lease, the names of the hooks and keys of these kinds that changed in the clone since its start, never a value (`the clone changed during the job`). Nothing is removed or reset.

### What a session runs of the clone

**Hooks of a repository do not run in a session.** A session starts with the settings above in its environment (`GIT_CONFIG_KEY_<n>`, `GIT_CONFIG_VALUE_<n>`, `GIT_ALLOW_PROTOCOL`, `GIT_SSH_COMMAND` and the like), so that its git runs no hook of the clone and no program the config of the clone names, whether an earlier session or you put it there, apart from what is not held back below. Your own hooks, helpers, filters and ssh command stay, and a session commits, fetches and pushes with your logins as before. **A session can still switch them on for itself**, as with `git -c core.hooksPath=…` or by unsetting the variables: this protects a session from what others left, it does not confine it. The settings count for every repository the session runs git in, also one it makes itself.

Beside what the table names, a session also gets yours, else a harmless value, for these keys of the clone:

| What the clone names | Without one of yours |
| :-- | :-- |
| `alias.<name>` | an alias that fails |
| `diff.external`, `diff.<name>.command` | a plain `git diff` |
| `diff.<name>.textconv`, `core.pager`, `interactive.diffFilter`, `lfs.extension.<name>.clean`, `.smudge` | the text as it is |
| `pager.<command>`, `core.editor`, `sequence.editor`, `difftool`, `mergetool`, `browser` and `man` commands and paths, `tar.<format>.command`, `instaweb.httpd`, `imap.tunnel`, `sendemail.*cmd`, `sendemail.smtpServer` with an absolute path (also of an identity), `lfs.customtransfer.<name>.path` | a program that fails |
| `gpg.program`, `gpg.<format>.program`, `gpg.ssh.defaultKeyCommand` | `gpg`, `gpgsm`, `ssh-keygen`, a program that fails |
| `trailer.<name>.command`, `.cmd` | an empty trailer |
| `submodule.<name>.update` with a command | `checkout` |

- Git takes the first `uploadpack` and `receivepack` of a remote. So the session's `GIT_CONFIG_SYSTEM` is a file of the worker that names yours, else the programs of git, for `origin` and every remote the clone names one for, and then includes your system config. Git says `more than one uploadpack given, using the first` where the clone names one.
- A push into a repository on this machine, such as `git push .`, drops the settings of the environment for the side that receives it. So that file also holds your `core.hooksPath`, else none, and no hook in the hooks directory of the receiving repository runs.
- A file the config of the clone includes counts also while its condition does not hold, such as `onbranch:`.
- `gc.recentObjectsHook` cannot be taken back: with it in the clone no session starts, and the job fails until you remove it.
- Not held back: a program the config names that another session writes there while this one runs (the hooks directory and `core.hooksPath` hold also then). Also not held back: **in a push into a repository on this machine, every program the config of the receiving repository names can run**, whether an earlier session or you put it there. That config counts there without the settings of the environment and goes over the file of the worker. So a hook of its `core.hooksPath` or of its `hook.<name>.command` runs, so does its `core.alternateRefsCommand`, and, with `receive.denyCurrentBranch=updateInstead` and a push to the branch checked out there, its `core.fsmonitor` and filters. This holds for `git push .` and for a push to a remote whose URL is the clone or another local path, the clone included when an earlier session set it there.
- When the clone has hooks that are switched off, the worker logs their names once per job, never their content (`hooks of the clone are switched off for the session`).

**`git lfs` in the clone.** The hooks `git lfs` installs into a clone do not run, so a push of a session would send no LFS objects, and filters set with `git lfs install --local` are not applied. Set both up for yourself: the filters with `git lfs install`, and a hook directory of yours that holds a `pre-push` with `exec git lfs pre-push "$@"`, executable, named by its absolute path in `git config --global core.hooksPath`. That directory then stands for the hooks of all your repositories.

## Kept branches

What a stopped session committed and did not push stays on the machine and does not block the next session of the branch. The commits get the local branch `partition/kept/<job>-<lease>`; nothing is pushed. The worktree stays with its uncommitted changes, detached at the commit it was at, also in the middle of a merge or rebase. The log of the worker names both once, with `unpushed commits kept` and `worktree kept`. The worker removes them only when a person asks, or by itself once they are safe to remove and old enough ([below](#remove-kept-worktrees-from-the-web-app)).

- When HEAD and the branch of the session differ, or the name is taken, a further branch ends with `-2` and so on. No kept branch is ever overwritten.
- Unpushed commits on a local branch without a worktree of partition are kept under the job and lease of the session that needs the branch.
- The kept branch is made before anything else moves, so a worker that dies in between loses no commit; the next cleanup goes on.

The worker tells the dispatcher how many worktrees it keeps, how much disk their files use and the `<job>-<lease>` of each, so that [`partition status`](watching.md#read-the-state) and the web app show it. It counts them after the cleanup at its start, after the cleanup of each session and every 15 minutes, the last so that a worktree a person removed leaves the figures. When one changed it registers again; its leases stay. The count runs beside pulls, heartbeats and the preparation of worktrees and takes no lock of a clone. A worktree that disappears meanwhile is left out; one whose session still runs or whose cleanup is still to come is not counted. A count that fails is logged (`kept worktrees not counted`), and the worker then reports neither figure and no list until a later one succeeds.

The dispatcher knows the item of each `<job>-<lease>`, and names it in the [list of the read side](read.md#kept-worktrees): on the page of the workers in the web app and with `partition status --kept`. A worktree whose item is merged, or ended with its issue closed, is marked **safe to remove**: its kept commits are of no use. The list is that of the worktrees only; a kept branch without a worktree is not in it, and `partition worker kept list` shows it. [Remove them in the web app](#remove-kept-worktrees-from-the-web-app), let the worker remove the safe ones, or do it on the machine of the worker:

```sh
partition worker kept list --config worker.yaml           # --json: one JSON object
partition worker kept remove --config worker.yaml <job>-<lease>
partition worker kept remove --config worker.yaml --older-than 720h
```

Both commands read `worker.yaml` and the clones; they need neither a token nor a dispatcher, and a worker may run meanwhile. They look only at the clones at the [paths](#paths) of the file; a linked worktree beside a clone at these paths counts as part of that clone, not as one of its own. They know only the names partition gives, `partition/kept/job-<n>-lease-<n>` with its `-2` and so on, and the worktree `partition-job-<n>-lease-<n>`; anything else is neither listed nor removed.

**`list`** shows each kept branch with its `<job>-<lease>`, repository and the age of its last commit, and, when its worktree still exists, the path and size of the worktree. A kept worktree whose commits a remote already had has no branch and is listed with `-`. A worktree whose session still runs is marked `in use` when a kept branch has its name, and is not listed otherwise.

**`remove`** takes one `<job>-<lease>`, or with `--older-than` all whose last commit is older than the duration, written as in `worker.yaml` (`720h`). It removes the worktree, then all its kept branches, and prints what it removed. Before that it says per entry how many commits no remote has, those of HEAD of the worktree included, and whether the worktree has uncommitted changes, and asks; only `y` or `yes` deletes, and `--yes` skips the question. Ignored files of the worktree go with it and are not named.

- A worktree whose `.cleanup` file names a live process is refused, also when a kept branch has its name. With `--older-than` it is left out and named.
- A kept branch is deleted only at the commit that was shown: one that moved since, or is checked out, is left and named. A worktree whose HEAD moved since is left too.
- A directory that is no worktree any more, such as one that lost its `.git`, is not removed, and its branches stay; look at it and delete it by hand.
- A run that stops in between leaves the branches, and the same command finishes.
- Until the next session of the branch resets it, the local branch of the item can hold the removed commits too. `remove` names it and does not delete it; while it holds them, they are kept again before that session.

### Remove kept worktrees from the web app

On the page of the workers each kept worktree has **Remove**, and a worker with safe ones **Remove all safe**, for `partition-admin` ([web app](web-app-control-room.md)). The dialog names what goes; for one that is not safe it says that commits no remote has and uncommitted changes are lost. The dispatcher names the removal to the worker in its answers to it, and the worker carries it out beside its count by the rules of `remove` above. Until it has answered, the worktree shows **Removal waits for the worker**; a worker that is not there gets it when it registers again.

- A worktree whose session, or the cleanup after it, has not ended is refused, also a session of this worker itself. Only directories and branches with the names partition gives are removed.
- The outcome is the event `worker.kept_removed` or `worker.kept_refused`, with who asked ([events.md](events.md)). A refused removal waits no longer; ask again.
- One that is no longer there counts as removed.
- An outcome the dispatcher did not take is sent again. A worker that ends before that loses it: a removal a person asked for is answered when it is ordered again, one the worker did by itself then has no event.

**By itself.** The setting `remove_kept_after` of the [worker](configuration.md#settings-of-the-workers), by default `168h`, has the worker remove a safe worktree once its last commit is older than that; `off` never does. The dispatcher names the safe ones, those whose item is merged or ended with its issue closed, and the worker checks the age. One that is not safe is never removed without a person, and one without a commit is left. A worker of an older version removes nothing.

## Events

The worker writes a run in the [agent-events](https://github.com/GravionLabs/agent-events) format, a specification of JSON lines for the progress of an agent run: `run.started` (profile `partition@1`), `partition.job`, `partition.quota` ([quota](#quota-of-the-login)), `progress`, one `step.started` per tool call (its name only, no content) and `run.finished`. Lines in `*.jsonl` files below `AGENT_EVENTS_DIR` are forwarded too; `partition@1` is added to the profiles of their `run.started`, and a line the dispatcher would refuse is dropped and logged. Events go out with every heartbeat; a batch that was not accepted is sent again with the same ids.

## Quota of the login

While a session runs, the worker reads `gh api rate_limit`, a call that uses no quota: when the session starts, every five minutes, and when it ends. It sends `used`, `limit` and `reset` of `core` and `graphql`, and nothing else of the answer, as the event [`partition.quota`](protocol.md#the-partition-profile) of the session. Each session reads for itself, one reading at a time.

A reading that fails or takes longer than 5 s is logged as `quota not read`, without the output of `gh`, and is not tried again before the next one is due. The session goes on; only the last reading can hold its result back, by those 5 s at most. After a lost lease nothing is read. How the figures are to be read: [report.md](report.md#counted-figures).

## Command time

With the usage of a session the worker sends two numbers about its shell commands: how many calls of the shell tool it saw (`commands`) and how long they ran (`command_ms`, [protocol.md](protocol.md#result)). These two numbers leave the machine for the dispatcher. No text of a command and nothing of its output goes with them.

## The course of a session

With a log viewer (the three `--logs-` flags) the worker also sends what a session did, so one can read why it decided something. These lines carry `repo`, `item`, `job`, `lease` and `role` and go to the viewer only: not to the terminal, not to the dispatcher, not into the event log, not to GitHub. Without a viewer nothing of this happens. `session_logs: off` switches it off, `session_logs_except` leaves repositories out. `item = '<owner/repo>#<n>' and @m like 'session%'` shows the course.

### What is sent

| Line | Holds |
| :-- | :-- |
| `session text` | a text of the assistant, also of a subagent |
| `session tool call` | the name of the tool and its input |
| `session tool result` | whether the call failed, and the beginning of its output |
| `session end` | the outcome, the summary and the last text of the session |

- A text is cut at 4,000 characters, also an input and the last text; a tool result at 1,000. A cut one ends with `[cut]`. Of an output longer than 64 KiB only the beginning is looked at.
- Prompts and thinking are not sent. A field `prompt` of a tool call, such as the task of a subagent, is left out.
- Contents of files are left out, only their paths are sent; what remains is named below. Of `Read`, `Write`, `Edit` and the notebook tools only the path of the input goes out, and no output. No output goes out either of `Grep` when it shows the matching lines, of a shell command that prints files (such as `cat`, `head`, `sed` or `grep` with a file, `git diff`, `git show` or `gh pr diff`, also within `$(…)` or run by `xargs`, `find -exec`, `timeout` or `bash -c`, in a here-document that a shell runs or whose delimiter is unquoted and expands `$(…)`, or a loop or another group of commands that reads a file), or of an MCP tool that reads or writes files. The output of a command in the background or of a subagent, fetched later with `TaskOutput` or `BashOutput`, is never sent, whatever the command was. A very long command, or one with very many substitutions, counts as one that prints files. The text of a here-document in a command is left out, and so are here-strings and the arguments of `echo` and `printf` when their output goes to a file by a redirection or `tee`.
- Shell commands are recognized by their form, so contents of files can remain in them: in a script given to an interpreter (`python -c`, `perl -e`, `sed -i`), in a variable that is written later, in what is piped to another program that writes it (`patch`, `git apply`), and in the output of a program that prints files and is not known as such. The assistant may also quote a file in its texts.
- A line of the harness that cannot be read is dropped. A result whose call was not seen goes without its output.
- The viewer takes lines from a bounded buffer: what it does not take is lost. It never holds up a session, its result or its lease. It keeps the lines as long as it keeps the others ([logs.md](logs.md#logs-seq-on-server)).

### What is filtered

Each of these is replaced by `[redacted]`, before a text is cut, also when a line break splits it:

- the token of the worker and the key of the viewer;
- the values of environment variables of the worker whose names contain `TOKEN`, `KEY`, `SECRET` or `PASSWORD`, when they have at least 6 characters;
- GitHub tokens, Anthropic keys, partition tokens, JSON web tokens;
- private key blocks, `Authorization` and API key headers, `Bearer` and `Basic` credentials;
- users and passwords in URLs.

The value of a header and a `Bearer` or `Basic` credential may go on in the next lines: the first word of a following line is replaced with it, unless it names a header. That can replace a word that was no part of it.

**A secret in an unknown form can get through.** The filter knows the values and shapes above, not every secret: a password in a command line or a configuration, a key of another service that is in no environment variable, or one that is encoded passes. Telling which command prints a file is a guess too: a script of its own that prints one is not recognized. Who may read the viewer may read what the sessions did. When a secret got through, delete the lines in the viewer and replace the secret; where that risk is not acceptable, use `session_logs: off` or `session_logs_except`.

## Lease

A heartbeat every 30 s; one that is not answered is sent again after 5 s, so a dispatcher that [exchanges itself](updating.md#exchange-the-running-dispatcher) is met again in time. A session is kept for 15 minutes while its heartbeats get no answer, so it survives an outage of the dispatcher ([after a start](protocol.md#leases-and-outages)). On `lease_lost`, or after those 15 minutes, the session's process group gets SIGKILL at once, and so does every process the session started, also one in a process group of its own, as Claude Code runs each command: so it pushes nothing after that. Nothing more is sent under the lease. A process whose parent had ended before, in a group no other process of the session is in, is not found this way; it is ended right after by its [mark](#what-a-session-leaves-behind). What it had pushed stays on the branch, and the session that takes the job over fetches and goes on from there; what it had not pushed is kept on this machine only as [unpushed commits](#kept-branches).

When only the network of this machine is gone, the dispatcher goes on and gives the job to another worker after the lease time of 2 minutes: both sessions can then work on the item for up to 15 minutes. The fencing token refuses the result of the older one.

## Account limits

The limit message of a session that ended with an error (a rejected `rate_limit_event`, or an error text such as `You've hit your session limit · resets 3pm`) marks the account as at its limit until the reset time, one hour when none can be read. Every `pull` reports it until then, also when another session of the account still succeeds; of two reset times the later one holds. An account nothing is known of counts as available.

The session is reported `cancelled` with a summary that names the limit: nothing is wrong with the work, so it runs again on an account that is free, or waits until the limit ends ([flow.md](flow.md)). The result is sent only after a pull that is on its way is answered, so the worker does not take the same job again for that account. Such a pull may still bring another job; its session meets the limit too and is cancelled in turn. Any other error stays `failed`.

## Stop

SIGINT, SIGTERM or SIGHUP, also while the worker waits for an [exchange](#exchange-for-the-installed-binary): no more jobs are pulled, running sessions may finish within `grace`, then they are stopped and reported `cancelled`. A second signal ends the grace time at once. A cancelled session runs again on the next free worker and does not count against the budget of its item; the third in a row hands the item over ([flow.md](flow.md)). The next session does not go on from what a stopped one had not pushed; its commits and changes stay on the machine only when it had [unpushed commits](#kept-branches).
