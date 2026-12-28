# ADR 0010: Which settings live in the file and which in the store

- Status: Accepted
- Date: 2026-12-23
- Issues: #313, #199
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0007](0007-a-web-app-on-the-read-side-of-the-dispatcher.md), [ADR 0009](0009-what-partition-may-change-about-itself.md)

## Context

The configuration of the dispatcher is one file, `partition.yaml`, read at start ([configuration](../configuration.md)). The store already holds which user may take jobs of which repository (`partition user grant`) and the limit of slots set by hand.

A new repository, another accept label or another cost limit takes an edit on the machine of the dispatcher and a restart. An exchange (`partition restart`) keeps the running sessions, but it still needs a shell on that machine. A second user cannot add a repository of their own.

## Decision

A setting is in one of two places:

- **The file** holds what decides what is merged or released without a person, and what belongs to the machine or is needed before the store is read. The file is kept in Git, so a change is reviewed like code and has a history.
- **The store** holds what changes in operation, at short notice, and may later be changed from the web app.

The owner decided on 2026-12-23 that this split is right. The rows of the table that go beyond it, such as the single switches of a repository, are proposed by this ADR.

### Every section of `partition.yaml`

| Section or key | Place | Why |
| :-- | :-- | :-- |
| `request_timeout` | file | belongs to the machine |
| `github.app_id`, `app_key_file`, `app_config`, `webhook_secret_file` | file | the identity of the instance and paths of key files |
| `github.reconcile`, `github.reader` | file | how this machine reads; `reader` needs a program on it |
| `github.accept_label`, `github.skip_labels` | store | the defaults of the repositories, and in the same place as their overrides |
| `repos[]`: `repo`, `base`, `user`, `accept_label`, `skip_labels`, `close_issues`, and a new switch on or off | store | change in operation; a user could manage their own |
| `repos[]`: `flaky_issues`, `red_base_issues`, `proposals`, `plan_issues`, `plan_label` | store | switch on sessions and issues; none of them merges or releases anything |
| `repos[].release`: `candidate_workflow`, `release_workflow`, `test`, `test_needs` | store | describe the repository; a release is merged only once a person approved it |
| `repos[].release.faults` | file | says who releases work |
| `daily_cost_limit` (`usd`, `time_zone`) | store | changed at short notice |
| `workers` (schedules of the slots) | store | changed at short notice, beside the limit set by hand |
| `flows` (flow, version, roles, prompts, gates, budgets, merge method, timeouts, steps) | file | decides what is merged without a person |
| `routes` | file | decides which policy, so which rules of the merge, applies |
| `tasks`, with its budgets and cost limits | file | prompts and limits of sessions that no person started one by one |
| `backup.command` | file | a command the machine runs, needed before the store is migrated |
| `web` | file | sign-in and certificates; a change in the store could lock everyone out or let others in |
| `notify.url_file` | file | a path of a file with a secret |
| `self_release`, the goals and the protected paths of [ADR 0009](0009-what-partition-may-change-about-itself.md), not built yet | file | decide what is released and merged without a person |
| addresses, certificates and `PARTITION_DATABASE_URL`, not in the file | flags and environment | needed to start; unchanged |

`repos[].release.faults` and the settings of ADR 0009 are per repository. Once `repos` has moved, the file names them by `owner/repo` in a section of their own. A repository without an entry there has the safe value: `faults: propose`, `self_release: off`, no further path opened.

### Rules

- **One place.** The file and the store never both hold a setting. A dispatcher that knows a key as moved refuses a file that still has it, and names it.
- **Every change in the store is an event** with the person, the time, the old and the new value, since the history of Git is gone for it. The table of current settings can be rebuilt from the events. In the web app the person is the signed-in user; a command on `server` has to be given the user.
- **The same checks.** A change is checked as `config check` checks the file today. A refused change writes nothing.
- **Only an admin adds a repository**, since it lets partition start agents on the machines of the workers. The admin also sets its `user` and `base`. A repository starts switched off, so that no work is accepted before its settings and grants are complete.
- **A user manages their own.** The user of a repository may change its labels, switches and release section, and switch it on or off. The user of a worker may change its schedule. The instance labels and the cost limit of the day are for an admin.
- **A repository is switched off, not deleted.** It accepts no new item and starts no new task; items in work go on. (Note of 2026-12-24, owner decision: an admin may [remove one](#note-of-2026-12-24) that is switched off and has nothing open.)
- **An item keeps the policy of its acceptance**, as today, with the `user` and `base` it had then. The switches apply to what happens after the change, as they apply after a restart today.
- **The file may name a repository the store does not hold**, in `routes` and in the per-repository section. The dispatcher and `config check` say so and go on, so a change in the store cannot keep the dispatcher from starting.

### A changed file

A changed file is applied with `partition restart --pid-file`. It checks the file with `config check`, keeps the running sessions and starts with the new file; a refused file changes nothing. It needs a dispatcher that was started with `--pid-file`. Reading the file again without an exchange is not built.

A change in the store applies without a restart.

### When the first setting moves

Nothing moves before one of these is true:

- the web app may write settings, or
- a second user joins.

Owner, 2026-12-23: the web app may write settings. The first condition holds, so the settings of the table can move.

Before the first setting moves, the events of a change, the commands on `server` that read and change the setting, and the take-over below exist. Until then `partition.yaml` stays as it is.

### Taking over an existing `partition.yaml`

A person runs this once per release that moves settings, on `server`:

1. Keep a copy of the file, back up the database, install the new version and run `partition db migrate`. The running dispatcher goes on with what it read at start.
2. `partition config import partition.yaml` writes the settings that moved into the store, as events of the person who runs it. It takes all of them or none, is refused for a setting the store holds already, and names the keys to delete. It does not rewrite the file. An imported repository is switched on.
3. Delete these keys and run `partition restart --pid-file`.

An exchange with a file that was not imported is refused, so nothing changes. The way back to the version before needs the kept copy of the file, and loses the changes made in the store since.

### ADR 0007 if the web app writes settings

ADR 0007 has one write, "Hand over to poimen". When this ADR is accepted and the web app writes settings, that decision is superseded in part, and ADR 0007 says so:

- Settings in the store are a second kind of write. The web app does not write the file.
- `partition-admin` writes every setting in the store. `partition-operator` writes those of their own repositories and workers, as the rules above say. Without a role a person only reads, as today.
- The access token stays in a header and in no cookie. An account without a link still sees and writes nothing.
- The read tokens of programs do not write settings.

## Consequences

- A new repository or another cost limit no longer needs a shell on `server`, once the condition is met.
- The history of the moved settings is in the event log, not in Git, and they are part of the backup of the database, not of the file.
- Who can write the database can change these settings without a review. The preconditions for sessions of ADR 0009 therefore protect them as well.
- A repository added in the store gets the default route of the file, which may merge without a person. That is why only an admin adds one.
- `base` in the store decides where merges go, and a change of it is not reviewed. It is an event, and only an admin can make it.
- The configuration of an instance is read in two places. `config check` and the start of the dispatcher show both.

### Work that follows

The issues are made once the owner accepts this ADR.

| Work | When |
| :-- | :-- |
| events and table of the settings in the store | at the condition |
| repositories and instance labels from the store, with the commands on `server`, without a restart | at the condition |
| cost limit of the day and schedules from the store, with their commands | at the condition |
| the file section per repository, and the warning for a name the store does not hold | with the repositories |
| `partition config import`, the refusal of moved keys, `docs/configuration.md` and the example file | with the first move |
| write routes of the web listener with the roles, the pages of the web app, and the amendment of ADR 0007 | when the web app may write settings |

## Alternatives

- **Everything stays in the file**: rejected. A second user cannot add a repository, and every short-notice change needs a shell on `server`.
- **Everything moves to the store**: rejected. What is merged without a person would change without a review and without the history of Git.
- **The file as default and the store as override**: rejected. A setting would have two places, and reading either one would not tell which value holds.
- **Read the file again without an exchange**: not built. `partition restart` already applies a changed file and keeps the running sessions.
- **Move now**: rejected. With one user and no write in the web app, the store would add commands and events and save little.

## Note of 2026-12-24

The settings of a worker, adding and removing a worker, and removing a repository. The owner accepted these decisions on 2026-12-24. They amend this ADR, whose table covers `partition.yaml` only. `worker.yaml` is read on the machine of the worker at start ([worker](../worker.md#configuration)).

### Every key of `worker.yaml`

| Key of `worker.yaml` | Place | Why |
| :-- | :-- | :-- |
| `slots`, `shares`, `lend`, `time_limit`, `grace` | store | change in operation |
| `repositories`, `worktree_dir` | store, below `root` | wanted in the web app; the root keeps the machine in the hands of its owner |
| `max_slots` (new, optional) | file | the bound the machine sets for `slots`; without it the store decides alone |
| `root` (new) | file | the folder below which paths of the store may lie; without it the worker refuses every path of the store |
| `tags`, `session_logs`, `session_logs_except` | file | what the machine is, and what leaves it |
| `harnesses` | file | decides what is executed and with which rights |
| `name`, `dispatcher_fingerprint`, the token | file | needed before the worker can ask |

### Rules of the note

- **Defaults.** The store holds defaults for all workers and values of one worker, key by key. The value of the worker wins. `shares` has no default.
- **Who.** An admin changes everything. An operator changes the values of their own workers, not the defaults.
- **When.** A change applies without a restart, from the next session on. A running session keeps what it started with. With fewer slots than sessions, the sessions end and no new one starts.
- **The worker checks.** It refuses a value it cannot use (a path outside `root` or not writable, more than `max_slots`), key by key, keeps the value before and reports the reason. It never moves or deletes a clone, a worktree or a kept branch because a path changed.
- **Taking over.** The dispatcher cannot read the file of a worker. So the keys that moved may stay in `worker.yaml`: they hold only as long as the store has neither a value nor a default for that key, and with a dispatcher that sends no settings. The worker logs which keys of its file do not count. This is the one exception to the rule "One place".
- **Workers.** Only an admin adds a worker, renews its token and removes it, for every user. A token is shown once. Removing revokes the token; history and figures stay. partition starts no process on a machine from the web app.
- **Removing a repository.** Only an admin, only when it is switched off and has no open item, task or release. Its events, merged items and figures stay, and so do the clones on the machines. It can be added again and starts switched off.

### Consequences of the note

- Worse: who can write the database can now move the checkouts below `root` and change how much a machine does.

## Note of 2026-12-27: users, grants and budgets (proposed)

Proposed with issue #546: cost limits of a repository and of a user and the time zone of the day live in the store, and an admin writes them, users, grants and first links in the web app; [ADR 0023](0023-users-grants-and-budgets-in-the-web-app.md).

## Note of 2026-12-27

Proposed (#984, [ADR 0018](0018-limits-and-rules-of-the-flows-live-in-the-store.md)): the file of the running instance is in no Git repository, so ADR 0018 replaces the rule of this ADR. The file holds what is needed before the store is read, belongs to the machine, runs a command, names a secret or could lock everyone out; everything else is in the store. That moves most of `flows`, `routes`, `tasks`, `protected_paths`, `required_checks_only` and `backup`, which the table above gives to the file. It holds too for the prompts: they are [stored already](../read.md#read-and-change-prompts) as `prompt:<role>`, although the table gives them to the file.

**Status: Proposed.** It holds once the owner accepts it. [ADR 0022](0022-a-release-is-brought-to-an-environment-by-a-workflow.md) adds `deploy_workflow` and `environments` to the `release` section of a repository. Both are in the store, since nothing is deployed without the approval of a person.

## Note of 2026-12-27: one place for each setting of a worker

Decided with issue #1143. It replaces the [table of `worker.yaml`](#every-key-of-workeryaml) of the note of 2026-12-24 and its rules "The worker checks" for paths and "Taking over". No worker had a setting in the store until then.

| Setting of a worker | Place |
| :-- | :-- |
| name, address and fingerprint of the dispatcher, token | file, or the flags of the command |
| `repositories`, `worktree_dir` | file |
| `harnesses` with command, login and arguments, `tags`, `inherit`, `session_logs`, `session_logs_except` | file |
| `slots`, `shares`, `lend`, `time_limit`, `grace` | store |
| model and effort per harness and tier | store |

- **The file holds what belongs to the machine, the store what belongs to the operation.** The store takes no path, command or argument, so nothing in it can move a checkout or change what is executed. With that the bounds `max_slots`, `root` and `models` have no purpose and are gone.
- **A model is one plain word and an effort one the harness knows.** The change is refused where it is made. Any admin or operator of the worker can therefore choose any model of its login.
- **Every setting of the store has a default for all workers**, now also `shares`. Without a value the binary has one.
- **The exception to "One place" ends.** For one release a moved key of the file still holds where the store has no value, and is ignored with a warning where it has one. `partition settings worker --from` takes the values over. The release after removes the keys.
- Worse: whoever may change the settings of a worker decides alone how many sessions its machine runs. A limit by hand and the schedule only lower it.
