# MCP tools

The tools of [`partition mcp`](watching.md#ask-from-a-coding-agent), the server of the Model Context Protocol for a coding agent. Each asks the [read side](read.md) with a read token; none changes anything. A test compares this page with the registered tools.

The other references: [endpoints](endpoints.md) and [events](events.md).

| Tool | What it reads | Calls |
| :-- | :-- | :-- |
| `state` | what needs a person, runs and waits | `GET /v1/state` |
| `workers` | the workers with their slots, limits, kept worktrees, version and last heartbeat | `GET /v1/state` |
| `item` | one item with its step, the findings, evidence and notes of its reviews and its events | `GET /v1/findings`, `GET /v1/state`, `GET /v1/item-events` |
| `figures` | the figures of a period of at most 90 days | `GET /v1/totals` |
