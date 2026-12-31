# The state, and why an item waits

Reading changes nothing.

## Ask

With the MCP server: its [tools](../SKILL.md#mcp-tools); each says what it reads.

Without it ([read the state](https://github.com/GravionLabs/partition/blob/main/docs/watching.md#read-the-state)):

```sh
partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...>
partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...> --repo <owner/repo> --json
partition status --dispatcher <url> --token-file <file> --fingerprint <sha256:...> --kept   # kept worktrees of the workers, and which are safe to remove
```

Whether the dispatcher itself works, without a token ([health](https://github.com/GravionLabs/partition/blob/main/docs/watching.md#health)):

```sh
partition health --dispatcher <url> --fingerprint <sha256:...>
```

On the machine of the dispatcher:

```sh
partition item show <owner/repo#n>
partition task show <owner/repo#task-n>
partition release status <owner/repo>
partition report --since <time>
```

## Why an item waits

A waiting job names a `reason` ([what each means](https://github.com/GravionLabs/partition/blob/main/docs/read.md#why-a-job-waits)):

| `reason` | Remedy |
| :-- | :-- |
| `paused` | read who paused and why, then [settings.md](settings.md) |
| `daily_cost_limit` | wait for the next day, or [settings.md](settings.md) |
| `no_worker` | a worker of the user needs the grant for the repository: [repository.md](repository.md) |
| `user_disabled` | the person runs `partition user enable <user> --by <user>`, if that was not meant |
| `not_granted` | the person runs `partition user grant <user> <owner/repo>`, if that was not meant |
| `open_items_limit` | wait, or the person raises `partition settings repo set <owner/repo> --open-items-limit <n> --by <user>` |
| `no_worker_seen` | the person starts the worker marked `SILENT` on its machine |
| `no_worker_with_tags` | the person changes the worker configuration |
| `no_free_slot` | wait |
| `accounts_at_limit` | wait for the reset of the account named |
| `slot_limit` | [settings.md](settings.md) |
| `queued` | wait |

An item without a waiting job may wait for checks or for a red base; `item` shows its events. An issue that only open blockers hold back is listed apart and is no item yet.

A repository whose items do not move at all may be one the dispatcher cannot read: `state` and `partition status` name it, with the reason and since when ([codes](https://github.com/GravionLabs/partition/blob/main/docs/read.md#repositories-that-cannot-be-read)).

An issue that is not taken at all:

```sh
partition issue ready --check <owner/repo#n>
```

It writes nothing and names every reason. Accepting it: [issues.md](issues.md).

## Only after a yes

Nothing above changes anything. A remedy does: a restart, an unpause or adding a repository needs a yes of the person first, and so does `partition issue ready` without `--check`, which accepts an issue for unattended work.
