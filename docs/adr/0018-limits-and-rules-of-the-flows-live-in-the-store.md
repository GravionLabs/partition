# ADR 0018: Limits and rules of the flows live in the store

- Status: Accepted
- Date: 2026-12-27
- Issues: #984, #983
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md), [ADR 0009](0009-what-partition-may-change-about-itself.md), [ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md), [ADR 0015](0015-sessions-run-under-an-account-of-their-own.md)

## Context

[ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md#decision) gives `flows`, `routes`, `tasks`, `repositories.<owner/repo>.protected_paths`, `required_checks_only` and `backup` to the file, since the file is kept in Git and a change of it is reviewed. The file of the running instance is in no Git repository: a change has no review and no history. The store writes every change as an event with the person, the time, the old and the new value.

[Prompts are already stored](../read.md#read-and-change-prompts) as `prompt:<role>` and changed in the web app, while the table of ADR 0010 still gives them to the file.

## Decision

This ADR replaces the rule of ADR 0010 for where a setting lives:

- **The file** holds what is needed before the store is read, belongs to the machine, runs a command, names a secret or could lock everyone out.
- **The store** holds everything else.

The **rules of a merge** are the keys that decide what is merged without a person: `routes`, `flows.<name>.flow`, `version`, `steps`, `gates`, `merge_method`, `roles.<role>.harness`, `tasks.<kind>.harness`, `repositories.<owner/repo>.protected_paths`, `required_checks_only` and `release.faults`. They go to the store [once sessions no longer run with the login of the owner](#precondition-of-the-rules-of-a-merge), and only an admin changes them.

### Every key

"Admin", "operator" and "prompt editor" are the roles `partition-admin`, `partition-operator` and `partition-prompt-editor`. An operator changes only what belongs to their own repositories and workers. A key of the file is changed by whoever may write the file on that machine; no role of partition does.

"Start" means the next start or [exchange](../updating.md#exchange-the-running-dispatcher) of the dispatcher, for `worker.yaml` of the worker. "Keeps" means an item keeps the value of its acceptance, and a task that of its start. "New" means the new value also holds for items already in work. "No item" means the key is not a value of an item.

#### `partition.yaml`

| Key | Place | Who changes it | A change holds | Item in work |
| :-- | :-- | :-- | :-- | :-- |
| `request_timeout` | file | owner of the machine | at start | no item |
| `github.app_id`, `github.app_key_file`, `github.app_config`, `github.webhook_secret_file` | file | owner of the machine | at start | no item |
| `github.reconcile`, `github.reader` | file | owner of the machine | at start | no item |
| `github.accept_label`, `github.skip_labels` | store, moved already | admin; per repository also its operator | at once | keeps its acceptance |
| `repos[].repo`, `base`, `user` | store, moved already | admin | at once | keeps `base` and `user` |
| `repos[].accept_label`, `skip_labels` and the switch on or off | store, moved already | admin, operator | at once | new, for what happens after the change |
| `repos[].close_issues`, `delete_branches`, `flaky_issues`, `red_base_issues`, `red_base_repairs`, `dependency_issues`, `secret_scanning` | store, moved already | admin, operator | at once | new, for what happens after the change |
| `repos[].code_scanning.severity`, `days`, `label` | store, moved already | admin, operator | at once | no item |
| `repos[].plan_issues`, `plan_label`, `refine_issues`, `refine_label`, `refine_limit`, `refine_at`, `refine_on_label`, `refine_clears`, `refine_proposals`, `old_labels_ended` | store, moved already | admin, operator | at once | no item |
| `repos[].proposals`, `observe_patterns`, `review_proposals_limit`, `open_items_limit` | store, moved already | admin, operator | at once | no item |
| `repos[].rhythms.<kind>.every_days`, `every_weeks`, `at`, `time_zone` | store, moved already | admin, operator | at once | no item |
| `repos[].release.release_start`, `candidate_workflow`, `release_workflow`, `release_check`, `test`, `test_needs` | store, moved already | admin, operator | for releases started after the change | a release keeps its start |
| `repos[].release.faults`, `repositories.<owner/repo>.release.faults` | store, rule of a merge | admin | at once | new |
| `daily_cost_limit.usd`, `daily_cost_limit.time_zone` | store, moved already | admin | from the next claim on | no item |
| `workers[].user`, `worker`, `time_zone`, `schedule[].days`, `from`, `to`, `slots` | store, moved already | admin, operator | from the next claim on | no item |
| `repositories.<owner/repo>.protected_paths` | store, rule of a merge | admin | at once | new |
| `repositories.<owner/repo>.required_checks_only` | store, rule of a merge | admin | at once | new |
| `flows.<name>.flow`, `version` | store, rule of a merge | admin | from the next acceptance on | keeps |
| `flows.<name>.steps.<step>` | store, rule of a merge | admin | from the next acceptance on | keeps |
| `flows.<name>.gates`, `merge_method` | store, rule of a merge | admin | from the next acceptance on | keeps |
| `flows.<name>.roles.<role>.harness` | store, rule of a merge | admin | from the next acceptance on | keeps |
| `flows.<name>.roles.<role>.tier` | store | admin | from the next acceptance on | keeps |
| `flows.<name>.roles.<role>.prompt` | store, as `prompt:<role>` | prompt editor | from the next job on | new |
| `flows.<name>.budget`, `conflict_budget` | store | admin | from the next acceptance on | keeps |
| `flows.<name>.checks_timeout_minutes`, `base_timeout_minutes` | store | admin | from the next acceptance on | keeps |
| `flows.<name>.reproduction`, `repeat_review`, `pictures` | store | admin | from the next acceptance on | keeps |
| `tasks.<kind>.prompt` | store, as `prompt:<role>` | prompt editor | from the next job on | new |
| `tasks.<kind>.tier`, `budget` | store | admin | for tasks started after the change | keeps |
| `tasks.<kind>.harness` | store, rule of a merge | admin | for tasks started after the change | keeps |
| `tasks.<kind>.run_cost_usd`, `week_cost_usd` | store | admin | at the next start of a task | no item |
| `routes[].repo`, `label`, `policy` | store, rule of a merge | admin | from the next acceptance on | keeps |
| `backup.command` | file | owner of the machine | at start | no item |
| `backup.at`, `backup.time_zone`, `backup.warn_after` | store | admin | at once | no item |
| `notify.url_file` | file | owner of the machine | at start | no item |
| `web.issuer`, `audience`, `client_id`, `cli_client_id`, `keys_url`, `ca_file`, `roles_claim`, `admin_role`, `operator_role`, `prompt_editor_role`, `docs_url`, `log_viewer_url` | file | owner of the machine | at start | no item |

#### `worker.yaml`

A moved key holds without a restart, from the next session on; a running session keeps what it started with ([note of ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md#note-of-2026-12-24)). An item keeps nothing of these keys.

| Key | Place | Who changes it | A change holds |
| :-- | :-- | :-- | :-- |
| `name`, `dispatcher_fingerprint` | file | owner of the machine | at start |
| `tags`, `session_logs`, `session_logs_except`, `inherit` | file | owner of the machine | at start |
| `max_slots`, `root` | file | owner of the machine | at start |
| `slots`, `shares[].repo`, `shares[].slots`, `lend`, `time_limit`, `grace` | store, moved already | admin, operator; defaults admin | from the next session on |
| `repositories`, `worktree_dir` | store below `root`, moved already | admin, operator; defaults admin | from the next session on |
| `harnesses[].harness`, `accounts`, `command`, `args`, `tiers.<tier>.args` | file | owner of the machine | at start |
| `harnesses[].tiers.<tier>.model`, `effort` | store, from what the worker allows | admin, operator; defaults admin | from the next session on |

The file of the worker says which models and efforts the store may set. The worker refuses any other value, as it refuses a path outside `root`; a file that allows none takes none from the store. The key that says it is named by the issue that builds it, and is a key of the file.

### One source

- **Defaults are in the binary, and the store is the only other source.** Without a value in the store the default of the binary holds. For `flows` and `routes` that is the `default` flow with its own policy for every repository.
- **The file is taken over once** with `partition config import`, [as ADR 0010 describes](0010-which-settings-live-in-the-file-and-which-in-the-store.md#taking-over-an-existing-partitionyaml): all moved keys or none, as events of the person who runs it, refused for a setting the store holds already. Afterwards the dispatcher and `config check` refuse a file that still has a moved key, and name it.
- **No file as fallback.** A setting would have two places: reading the file or the store would not tell which value holds, and removing a value from the store would bring back an old value of the file, possibly a looser one, without an event and without anybody having named it.
- **The one exception** stays: a key of `worker.yaml` that moved holds as long as the store has neither a value nor a default for it, since the dispatcher cannot read that file.
- The rules of ADR 0010 for a change in the store stay: every change is an event, is checked as the file is checked, and a refused change writes nothing.

The keys move in two steps, so each is taken over once: first those that are no rule of a merge, then the rules. Between the steps the file still names the policies and their rules, and the store holds values by the name of the policy. A stored value for a policy the file does not name, or one the flow or version of the policy does not know, has no effect; the dispatcher and `config check` say so and go on.

### Loosening a rule of a merge

A change that **loosens** a rule of a merge asks for the admin role and a confirmation that names the old and the new value. A change that **tightens** one asks for the role only. The web app and the command ask the same, and a change whose old value is no longer the current one is refused.

| Tightens | Loosens |
| :-- | :-- |
| a gate added | a gate removed |
| a protected path added | a protected path removed |
| `required_checks_only` from `true` to `false` | from `false` to `true` |
| the step `review` from `off` to `on` | from `on` to `off` |

Every other change of a rule of a merge counts as loosening, since it cannot be judged: a change of `routes`, `flow`, `version`, `merge_method`, a harness or `release.faults`, and of the step `repair`. A change that both tightens and loosens loosens. A removed value is judged by the default that holds after it.

Where an item keeps a value, a tightened rule does not reach the items in work; a person [takes such an item over](../items.md) when it should.

### Precondition of the rules of a merge

No rule of a merge moves before sessions no longer run with the login of the owner: #848 runs the worker under an account of its own, and #954 gives a session the token of its job instead of a login. It holds when this is so for every worker of the instance, not for the one of #848 alone. A session with the login of the owner can do what the owner can, on `server` also write the database, so it could loosen the rules of its own merge without a review. Until then these keys stay in the file, and the store does not take them.

## Beyond the decisions of the owner

The owner decided on 2026-12-27 which keys move, which wait for the precondition, which stay and that there is no fallback. This ADR proposes in addition:

- **`release.faults`** goes with the rules of a merge. ADR 0010 gave it to the file as it says who releases work, which is none of the reasons for the file now.
- **`tasks.<kind>.harness`** goes with the harness of a role.
- **Prompts** stay one per role for the instance, as they are stored today. The import refuses a file whose entries do not give a role the same text, an entry without a prompt counting as the default, and names them: the person decides which text holds.
- **Settings of ADR 0009 not built yet**, `self_release` and the goals, are no keys of the file today. By the rule they go to the store; the raise of `self_release` loosens a rule of a merge.
- **The roles and the list of loosening changes** above.

## What changes in other ADRs

| ADR | What it says | With this ADR |
| :-- | :-- | :-- |
| 0009, [The steps to the aim](0009-what-partition-may-change-about-itself.md#the-steps-to-the-aim) and [Protected paths](0009-what-partition-may-change-about-itself.md#protected-paths) | a person raises `self_release` and adds protected paths in `partition.yaml` | In the store, by an admin. The list of the binary stays, and the setting still protects more, never less. |
| 0010, table of `partition.yaml` and rules | what decides a merge is in the file, which is kept in Git | Replaced by the rule and the tables above, also for the prompts that are stored already. |

## Consequences

- A limit or a rule changes without a shell on `server` and without a restart, and the event log says who changed what and when.
- No change is reviewed before it holds. The confirmation is what stands in for a review of a loosened rule.
- `reproduction`, `repeat_review` and `pictures` also decide what a merge asks for, and move before the precondition, without a confirmation. So do prompts, which are stored already. Until the precondition a session with the login of the owner could change them.
- The history of the moved settings is in the backup of the database, not in the file. The way back to the version before needs the copy of the file kept at the import.
- Not decided here: whether the write of a rule of a merge refuses the token of `partition login`, as [a change of a prompt](../read.md#read-and-change-prompts) does.

## Alternatives

- **The file stays, kept in Git**: rejected. It is not so in operation, and partition cannot ask for it.
- **The file as default and the store as override**: rejected, see [One source](#one-source).
- **Move the rules of a merge now**: rejected. Sessions could change them.

## Note of 2026-12-27: the keys of `worker.yaml`

Decided with issue #1143 ([note of ADR 0010](0010-which-settings-live-in-the-file-and-which-in-the-store.md#note-of-2026-12-27-one-place-for-each-setting-of-a-worker)). It changes the table [`worker.yaml`](#workeryaml) and [the one exception](#one-source):

- `repositories` and `worktree_dir` belong to the machine and are in the file only. `max_slots` and `root` are gone, and no key of the file says which models the store may set.
- `slots`, `shares`, `lend`, `time_limit`, `grace` and the model and effort of a tier are in the store only.
- The exception for a moved key of `worker.yaml` holds for one release and then ends.
