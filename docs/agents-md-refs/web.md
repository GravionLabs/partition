# The web app, for agents

Rules for a change in `web/`. How to change a page is in the skill [web-page](../../.agents/skills/web-page/SKILL.md).

- Follow [STYLEGUIDE.md](../STYLEGUIDE.md) and the base guide it names. Use the components and tokens (`--h-*`) of Helix. When Helix lacks something, say so in the pull request instead of copying it.
- In `web/`: `npm ci`, `npm run lint`, `npm test`, `npm run build`, and `npm start` for a development server.
- The build writes to `internal/web/static/app/`, which is not committed. `go build` embeds it afterwards.
- `helix-ui` and `helix-app` are pinned to one version and updated together.
- The types in `web/src/app/data/read.ts` are renewed by hand after a change of a `schema/protocol/read-*.schema.json`: `npm test` names every property that is missing.
