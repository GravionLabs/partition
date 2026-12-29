# Documents and the site, for agents

## Which page

A feature is documented on the page of its subject:

| Page | Subject |
| :--- | :--- |
| `docs/quick-start.md` | the checklist from nothing to the first merged issue |
| `docs/running.md` | from nothing to a running instance, stop and remove; links to the pages below |
| `docs/updating.md` | backup, update, the way back, moving a worker |
| `docs/items.md` | a person and an item: ready mark, findings, take over, give back, take a merge back |
| `docs/queue.md` | pause, priority, slots, items in work, daily cost limit |
| `docs/watching.md` | state, health, coding agent, idle instance, notifications |
| `docs/services.md` | services, closed terminals, tmux |
| `docs/worker-account.md` | the worker under an account of its own, the session app and the ruleset |
| `docs/container.md` | the dispatcher with Docker Compose |
| `docs/logs.md` | the log server Seq |
| `docs/releases.md` | releases and candidates |
| `docs/gate.md` | the gate of this repository |
| `docs/web-app.md` | the web app: what holds on every page; links to its pages |
| `docs/web-app-control-room.md` | the control room, the board, the workers, the tasks |
| `docs/web-app-items.md` | the page of an item with its actions, all items, the intake |
| `docs/web-app-dashboard.md` | the dashboard, the items of a period, the releases |
| `docs/web-app-settings.md` | the settings and the flows |
| `docs/web-setup.md` | its certificates, sign-in and listener |
| `docs/tasks.md` | tasks: sessions that deliver no issue |
| `docs/refinement.md` | refinement and project reviews |
| `docs/figures.md` | what each figure of Today and the dashboard says |

## Written by hand, compared with the code

Tests hold these references to the code, so change them in the same pull request: `docs/commands.md`, `docs/configuration.md`, `docs/environment.md`, `docs/ports.md`, `docs/events.md`, `docs/endpoints.md`, `docs/mcp-tools.md`, `docs/issues.md`, `docs/architecture.md` and the table of keys in `docs/worker.md`.

## Flows

- The diagrams of `docs/flow.md` are written from the code: `go test ./internal/flow -run TestFlowDocDiagrams -update`.
- The workflow diagram of the site is `site/src/components/Workflow.astro`. It changes with the steps of the default flow, by hand.

## The site

- `site/pages.mjs` lists the files of `docs/` that are published. Edit them in `docs/`, never the written page.
- `npm test` and `npm run build` in `site/` check it. The build fails on a dead link and on a missing picture.
