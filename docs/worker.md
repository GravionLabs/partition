# Headless worker

`partition worker` runs the jobs of the [worker protocol](protocol.md) with `claude -p`, package [`internal/worker`](../internal/worker/). The owner starts it by hand on `mac` and on `server`; it is no service. Linux and macOS.

It needs `git`, `gh` (logged in) and `claude` (logged in) on the machine.

## Start

```sh
partition token create <user> <worker>          # on server; put the token into a file
chmod 600 worker.token
cp deploy/worker.example.yaml worker.yaml       # set the fingerprint, tags and slots
partition worker --dispatcher https://server.lan:8443 --token-file worker.token --config worker.yaml
```

The token file must have mode 0600, or the worker refuses to start. The token is the only credential the worker sends to the dispatcher. The session pushes and opens the pull request with the machine's own `gh` login, which stays on the machine.

## Configuration

A YAML file; an unknown field is refused. Example: [`deploy/worker.example.yaml`](../deploy/worker.example.yaml).

| Field | Meaning | Default |
| :-- | :-- | :-- |
| `name` | sent with `register`, informational | `worker` |
| `tags` | matched against the `needs:<tag>` labels | none |
| `slots` | sessions at once | required |
| `repositories` | where clones live, with `{owner}` and `{repo}`; `~/` is the home directory | required |
| `worktree_dir` | worktree directory inside a clone | `.worktrees` |
| `dispatcher_fingerprint` | `sha256:<64 hex>` of the dispatcher's certificate; no other certificate is trusted | required |
| `time_limit` | a longer session is stopped and reported `failed`; the protocol carries no limit per job | `1h` |
| `grace` | time running sessions get after SIGINT | `10m` |
| `harnesses` | see below; only `claude` | required |

A harness has `harness`, `accounts` (exactly one: a job names none), `command` (default: the harness name), `args` (added to every session) and `tiers` (per tier of a job a `model`, used when the job names none, and more `args`).

## A job

1. **Worktree.** The clone at `repositories` is made with `gh repo clone` when missing, then fetched. The worktree is `<clone>/<worktree_dir>/partition-<job>-<lease>`: detached at `ref` when it is a commit; on the branch `ref` when `origin` has it; else on a new branch `ref` from `origin/<base>`. A local branch with unpushed commits is never reset: the job fails.
2. **Session.** `claude -p --output-format stream-json --verbose` runs in the worktree with the model of the job or of its tier. The prompt goes to stdin. The environment has `PARTITION_RESULT`, `PARTITION_TIER` and `AGENT_EVENTS_DIR`. An appended system prompt tells the session which shape to write.
3. **Result.** The file at `PARTITION_RESULT` holds the result object of `result_schema`, and may hold a `summary` of at most three sentences. A missing or invalid file, an error of the session or its time limit is `outcome: failed`; a session its account's limit ended is `cancelled` ([below](#account-limits)). A failure summary names no detail; the details are in the log of the worker. With every result the worker reports what the session used: how long it ran, and turns, tokens and cost from the result line of its output ([protocol.md](protocol.md#result)).
4. **Cleanup.** After the result the worktree is removed, with its uncommitted changes, unless it holds commits no remote has; then it is kept and logged. A `.cleanup` file beside the worktree names it until it is gone, so a failed cleanup, or that of a worker that died, is tried again at the next start and before the next job of the repository. A kept worktree has to be removed by hand, and blocks further jobs on its branch until then.

## Events

The worker writes a run in the [agent-events](https://github.com/GravionLabs/agent-events) format: `run.started` (profile `partition@1`), `partition.job`, `progress`, one `step.started` per tool call (its name only, no content) and `run.finished`. Lines in `*.jsonl` files below `AGENT_EVENTS_DIR` are forwarded too; `partition@1` is added to the profiles of their `run.started`, and a line the dispatcher would refuse is dropped and logged. Events go out with every heartbeat; a batch that was not accepted is sent again with the same ids.

## Lease

A heartbeat every 30 s. On `lease_lost`, or after 90 s without an answered heartbeat, the session's process group gets SIGTERM and after 30 s SIGKILL, and nothing more is sent under the lease.

## Account limits

The limit message of a session that ended with an error (a rejected `rate_limit_event`, or an error text such as `You've hit your session limit · resets 3pm`) marks the account as at its limit until the reset time, one hour when none can be read. Every `pull` reports it until then, also when another session of the account still succeeds; of two reset times the later one holds. An account nothing is known of counts as available.

The session is reported `cancelled` with a summary that names the limit: nothing is wrong with the work, so it runs again on an account that is free, or waits until the limit ends ([flow.md](flow.md)). The result is sent only after a pull that is on its way is answered, so the worker does not take the same job again for that account. Such a pull may still bring another job; its session meets the limit too and is cancelled in turn. Any other error stays `failed`.

## Stop

SIGINT, SIGTERM or SIGHUP: no more jobs are pulled, running sessions may finish within `grace`, then they are stopped and reported `cancelled`. A second signal ends the grace time at once. A cancelled session runs again on the next free worker and does not count against the budget of its item; the third in a row hands the item over ([flow.md](flow.md)). What a stopped session had not pushed is lost.
