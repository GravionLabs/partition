# Endpoints

Every HTTP route of the dispatcher. It has two listeners: that of the workers, which also serves readers and the webhook of GitHub, and, when [`--web-listen`](web-setup.md#web-listener) is given, that of the [web app](configuration.md#web-app). A route of one does not exist on the other. Both speak HTTPS only. A test compares this page with the registered routes.

"Schema" names a file of [`schema/protocol`](../schema/protocol/); `#request` and `#response` are its two shapes, and `—` says that there is none. The other references: [events](events.md) and [MCP tools](mcp-tools.md).

## Listener of the workers

A worker sends its worker token, a reader its [read token](read.md#read-token), each as `Authorization: Bearer <token>`. The route of the [health](read.md#health) takes no token.

| Route | Who may call it | Request | Answer |
| :-- | :-- | :-- | :-- |
| `GET /healthz` | anyone, without a token | — | the [health](read.md#health): a JSON list of parts, with 200 or 503 |
| `POST /v1/register` | a worker token | [`register`](../schema/protocol/register.schema.json)`#request` | [`register`](../schema/protocol/register.schema.json)`#response` |
| `POST /v1/pull` | a worker token | [`pull`](../schema/protocol/pull.schema.json)`#request` | [`pull`](../schema/protocol/pull.schema.json)`#response` |
| `POST /v1/heartbeat` | a worker token | [`heartbeat`](../schema/protocol/heartbeat.schema.json)`#request` | [`heartbeat`](../schema/protocol/heartbeat.schema.json)`#response` |
| `POST /v1/events` | a worker token | [`events`](../schema/protocol/events.schema.json)`#request` | [`events`](../schema/protocol/events.schema.json)`#response` |
| `POST /v1/result` | a worker token | [`result`](../schema/protocol/result.schema.json)`#request` | [`result`](../schema/protocol/result.schema.json)`#response` |
| `POST /v1/kept-removed` | a worker token | [`kept-removed`](../schema/protocol/kept-removed.schema.json)`#request` | [`kept-removed`](../schema/protocol/kept-removed.schema.json)`#response` |
| `POST /v1/token` | a worker token that holds the lease | [`token`](../schema/protocol/token.schema.json)`#request` | [`token`](../schema/protocol/token.schema.json)`#response` |
| `POST /v1/deploy` | a worker token | [`deploy`](../schema/protocol/deploy.schema.json)`#request` | [`deploy`](../schema/protocol/deploy.schema.json)`#response` |
| `POST /v1/deploy-result` | a worker token | [`deploy-result`](../schema/protocol/deploy-result.schema.json)`#request` | [`deploy-result`](../schema/protocol/deploy-result.schema.json)`#response` |
| `GET /v1/state` | a read token | — | [`read-state`](../schema/protocol/read-state.schema.json) |
| `GET /v1/events` | a read token | — | a stream of [`read-event`](../schema/protocol/read-event.schema.json) |
| `GET /v1/findings` | a read token | — | [`read-findings`](../schema/protocol/read-findings.schema.json) |
| `GET /v1/item-events` | a read token | — | [`read-item-events`](../schema/protocol/read-item-events.schema.json) |
| `GET /v1/totals` | a read token | — | [`read-totals`](../schema/protocol/read-totals.schema.json) |
| `GET /v1/trends` | a read token | — | [`read-trends`](../schema/protocol/read-trends.schema.json) |
| `GET /v1/activity` | a read token | — | [`read-activity`](../schema/protocol/read-activity.schema.json) |
| `GET /v1/report` | a read token | — | [`read-report`](../schema/protocol/read-report.schema.json) |
| `GET /v1/item-figures` | a read token | — | [`read-item-figures`](../schema/protocol/read-item-figures.schema.json) |
| `GET /v1/flows` | a read token | — | [`read-flows`](../schema/protocol/read-flows.schema.json) |
| `GET /v1/intake` | a read token | — | [`read-intake`](../schema/protocol/read-intake.schema.json) |
| `GET /v1/open-issues` | a read token | — | [`read-open-issues`](../schema/protocol/read-open-issues.schema.json) |
| `GET /v1/open-issue` | a read token | — | [`read-open-issue`](../schema/protocol/read-open-issue.schema.json) |
| `POST /webhooks/github` | GitHub, with the signature of the [webhook secret](github-app.md#configuration); there is the route only when GitHub is configured | a delivery of GitHub | — |

The exchanges of a worker are described in [the protocol](protocol.md), the reads in [the read side](read.md#exchanges).

## Web listener

A person sends the access token of their sign-in as `Authorization: Bearer <token>`; a worker token and a read token are refused. "A linked person" is one whose account is [linked to a user](configuration.md#web-app). `partition-admin` and `partition-operator` stand for the [roles](configuration.md#web-app) the configuration names. Without a `web` section only `/healthz`, `/` and the 404 of `/v1/` exist.

| Route | Who may call it | Request | Answer |
| :-- | :-- | :-- | :-- |
| `GET /healthz` | anyone, without a token | — | the [health](read.md#health), as on the listener of the workers |
| `GET /config.json` | anyone | — | what a sign-in needs |
| `GET /v1/me` | a signed-in person; an account without a link gets 403 with its `sub` | — | the user and the roles |
| `GET /v1/state` | a linked person | — | [`read-state`](../schema/protocol/read-state.schema.json) |
| `GET /v1/events` | a linked person | — | a stream of [`read-event`](../schema/protocol/read-event.schema.json) |
| `GET /v1/findings` | a linked person | — | [`read-findings`](../schema/protocol/read-findings.schema.json) |
| `GET /v1/item-events` | a linked person | — | [`read-item-events`](../schema/protocol/read-item-events.schema.json) |
| `GET /v1/totals` | a linked person | — | [`read-totals`](../schema/protocol/read-totals.schema.json) |
| `GET /v1/trends` | a linked person | — | [`read-trends`](../schema/protocol/read-trends.schema.json) |
| `GET /v1/activity` | a linked person | — | [`read-activity`](../schema/protocol/read-activity.schema.json) |
| `GET /v1/report` | a linked person | — | [`read-report`](../schema/protocol/read-report.schema.json) |
| `GET /v1/setting-figures` | a linked person | — | [`read-setting-figures`](../schema/protocol/read-setting-figures.schema.json) |
| `GET /v1/item-figures` | a linked person | — | [`read-item-figures`](../schema/protocol/read-item-figures.schema.json) |
| `GET /v1/flows` | a linked person | — | [`read-flows`](../schema/protocol/read-flows.schema.json) |
| `GET /v1/intake` | a linked person | — | [`read-intake`](../schema/protocol/read-intake.schema.json) |
| `GET /v1/open-issues` | a linked person | — | [`read-open-issues`](../schema/protocol/read-open-issues.schema.json) |
| `GET /v1/open-issue` | a linked person | — | [`read-open-issue`](../schema/protocol/read-open-issue.schema.json) |
| `GET /v1/settings` | a linked person, who sees [what their role allows](read.md#read-and-change-settings) | — | [`settings`](../schema/protocol/settings.schema.json) |
| `GET /v1/limits` | `partition-operator` or `partition-admin` | — | [`read-limits`](../schema/protocol/read-limits.schema.json) |
| `POST /v1/settings` | `partition-admin`; `partition-operator` for their own [settings](read.md#read-and-change-settings) | [`setting-change`](../schema/protocol/setting-change.schema.json) | [`setting-change-response`](../schema/protocol/setting-change-response.schema.json), [`setting-conflict`](../schema/protocol/setting-conflict.schema.json) with 409 |
| `GET /v1/prompts` | a linked person | — | [`read-prompts`](../schema/protocol/read-prompts.schema.json) |
| `POST /v1/prompts` | `partition-prompt-editor` ([prompts](read.md#read-and-change-prompts)) | [`prompt-change`](../schema/protocol/prompt-change.schema.json) | [`prompt-change-response`](../schema/protocol/prompt-change-response.schema.json), also with 409 |
| `GET /v1/github/repositories` | `partition-admin` | — | [`read-repositories`](../schema/protocol/read-repositories.schema.json) |
| `GET /v1/github/repository-check` | `partition-admin` | — | [`read-repository-check`](../schema/protocol/read-repository-check.schema.json) |
| `POST /v1/take-over` | `partition-operator`, for their own items; with `partition-admin` too, for every item | [`take-over`](../schema/protocol/take-over.schema.json) | [`take-over-response`](../schema/protocol/take-over-response.schema.json) |
| `POST /v1/give-back` | `partition-operator`, for their own items; with `partition-admin` too, for every item | [`give-back`](../schema/protocol/give-back.schema.json) | [`give-back-response`](../schema/protocol/give-back-response.schema.json) |
| `POST /v1/solve` | `partition-operator`, for their own items; with `partition-admin` too, for every item | [`solve`](../schema/protocol/solve.schema.json) | [`solve-response`](../schema/protocol/solve-response.schema.json) |
| `POST /v1/dismiss-task` | `partition-operator`, for their own tasks; with `partition-admin` too, for every task | [`dismiss-task`](../schema/protocol/dismiss-task.schema.json) | [`dismiss-task-response`](../schema/protocol/dismiss-task-response.schema.json) |
| `POST /v1/check-update` | `partition-admin` | [`check-update`](../schema/protocol/check-update.schema.json) | [`check-update-response`](../schema/protocol/check-update-response.schema.json) |
| `POST /v1/update-workers` | `partition-admin` | [`update-workers`](../schema/protocol/update-workers.schema.json) | [`update-workers-response`](../schema/protocol/update-workers-response.schema.json) |
| `POST /v1/update-partition` | `partition-admin` | [`update-partition`](../schema/protocol/update-partition.schema.json) | [`update-partition-response`](../schema/protocol/update-partition-response.schema.json) |
| `POST /v1/pause` | `partition-admin`; `partition-operator` for their own repositories | [`pause`](../schema/protocol/pause.schema.json) | [`pause-response`](../schema/protocol/pause-response.schema.json) |
| `POST /v1/unpause` | as `POST /v1/pause` | [`unpause`](../schema/protocol/unpause.schema.json) | [`pause-response`](../schema/protocol/pause-response.schema.json) |
| `POST /v1/priority` | as `POST /v1/pause` | [`priority`](../schema/protocol/priority.schema.json) | [`priority-response`](../schema/protocol/priority-response.schema.json) |
| `POST /v1/ready` | as `POST /v1/pause` of a repository, [to mark an issue as ready](read.md#hand-an-issue-over) | [`ready`](../schema/protocol/ready.schema.json) | [`ready-response`](../schema/protocol/ready-response.schema.json) |
| `POST /v1/refine` | as `POST /v1/ready` | [`refine`](../schema/protocol/refine.schema.json) | [`refine-response`](../schema/protocol/refine-response.schema.json) |
| `GET /v1/refine-questions` | a linked person; the repositories as `GET /v1/open-issues`, [the questions of refine runs](read.md#questions-of-refine-runs) | — | [`read-refine-questions`](../schema/protocol/read-refine-questions.schema.json) |
| `POST /v1/refine-answers` | as `POST /v1/ready` | [`refine-answers`](../schema/protocol/refine-answers.schema.json) | [`refine-answers-response`](../schema/protocol/refine-answers-response.schema.json) |
| `POST /v1/slots` | `partition-operator`, for their own workers; with `partition-admin` too, for every worker | [`slots`](../schema/protocol/slots.schema.json) | [`slots-response`](../schema/protocol/slots-response.schema.json) |
| `POST /v1/workers` | `partition-admin` | [`worker-change`](../schema/protocol/worker-change.schema.json) | [`worker-change-response`](../schema/protocol/worker-change-response.schema.json), [`worker-refused`](../schema/protocol/worker-refused.schema.json) with 409 for running sessions |
| `POST /v1/kept-remove` | `partition-admin` | [`kept-remove`](../schema/protocol/kept-remove.schema.json) | `version`, `user`, `worker`, `asked`, see [read.md](read.md#remove-kept-worktrees) |
| `/v1/` | every other path under it answers 404 | — | — |
| `/` | anyone | — | the web app |

The reads and writes of a person are described in [the read side](read.md#a-signed-in-person).
