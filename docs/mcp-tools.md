# MCP tools

The tools of [`partition mcp`](watching.md#ask-from-a-coding-agent), the server of the Model Context Protocol for a coding agent. A tool that reads asks the [read side](read.md) with a read token. The tools that write exist only with `--write`: they call the [web listener](endpoints.md#web-listener) as the signed-in person, with that person's rights, and answer what was before and after. A test compares this page with the registered tools.

The other references: [endpoints](endpoints.md) and [events](events.md).

| Tool | Read or write | What it does | Calls |
| :-- | :-- | :-- | :-- |
| `state` | read | what needs a person, runs and waits | `GET /v1/state` |
| `workers` | read | the workers with their slots, limits, kept worktrees, version and last heartbeat | `GET /v1/state` |
| `item` | read | one item with its step, the findings, evidence and notes of its reviews and its events | `GET /v1/findings`, `GET /v1/state`, `GET /v1/item-events` |
| `figures` | read | the figures of a period of at most 90 days | `GET /v1/totals` |
| `pause` | write | start nothing new and merge nothing, or only start no new item | `GET /v1/state`, `POST /v1/pause` |
| `unpause` | write | end a pause | `GET /v1/state`, `POST /v1/unpause` |
| `set_slots` | write | limit the slots of a worker, or remove the limit | `GET /v1/state`, `POST /v1/slots` |
| `give_back` | write | give a handed-over item back | `GET /v1/state`, `POST /v1/give-back` |
| `set_cost_limit` | write | set or end the cost limit of a day | `GET /v1/settings`, `POST /v1/settings` |
| `set_schedule` | write | replace or remove the schedule of a worker | `GET /v1/settings`, `POST /v1/settings` |
