# Conformance profiles

Every test belongs to one profile, as in OpenAI Symphony [`SPEC.md`](https://github.com/openai/symphony/blob/main/SPEC.md) §17.

| Profile          | Meaning                                                                   | Wrapper              | Runs in                                |
| :--------------- | :------------------------------------------------------------------------ | :------------------- | :------------------------------------- |
| Core             | deterministic and required for every state of the repository              | `core`               | `pnpm test`, `pnpm verify`             |
| Extension        | required only while the optional feature it names is shipped              | `extension(feature)` | `pnpm test`, `pnpm verify`             |
| Real Integration | depends on the environment (network, credentials, a real service); opt-in | `live(requirement)`  | `PARTITION_LIVE=1 pnpm test:live` only |

## How a test picks a profile

Wrap the suite with one wrapper of `test/helpers/profiles.ts` instead of `describe`:

```ts
core('loadWorkflow', () => { … });
extension('hot reload')('reload', () => { … });
live('a GitHub token')('tracker', () => { … });
```

- A test that needs anything from the environment is Real Integration, never Core.
- A live suite goes into a `*.live.test.ts` file: `pnpm test:live` reads only these files.
- A feature that is removed takes its Extension tests with it; they are not skipped.

## Live tests are skipped or run, never passed unseen

- Outside `pnpm test:live`, or without `PARTITION_LIVE=1`, a live test is reported as skipped. Its name states what it needs. This holds for `pnpm test` with the variable set, too.
- `pnpm test:live` fails without `PARTITION_LIVE=1`, it fails when there is no `*.live.test.ts` file, and it fails when no test passed (all skipped), so an enabled live job cannot pass empty. Do not pass `--reporter` to a live run: it replaces the reporter that checks this.
- A summary of a run (pull request, research log, measurement) lists the skipped live tests by name; `pnpm test --reporter=verbose` prints them. A skipped live test is never counted as passed.

## Mapping to Symphony §17

| Symphony section                      | Profile there      | Here                                                                 |
| :------------------------------------ | :----------------- | :------------------------------------------------------------------- |
| §17.1 Workflow and config parsing     | Core               | Core: loader (`test/workflow/`), templates (#14); hot reload with #5 |
| §17.2 Workspace manager and safety    | Core               | Core, with the runner (#5)                                           |
| §17.3 Tracker client                  | Core               | Core against recorded data (#5); real calls are Real Integration     |
| §17.4 Dispatch, reconciliation, retry | Core               | Core, with the runner (#5)                                           |
| §17.5 Coding-agent client             | Core               | Core against a fake harness (#5); a real harness is Real Integration |
| §17.6 Observability                   | Core and Extension | Core for agent-events; a status surface is Extension                 |
| §17.7 CLI and host lifecycle          | Core               | Core once the runner has a CLI (#5)                                  |
| §17.8 Real Integration Profile        | Real Integration   | Real Integration (#5, #6)                                            |
