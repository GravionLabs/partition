# The web app, for agents

Rules for a change in `web/`. The steps for a page are in the skill [web-page](../../.agents/skills/web-page/SKILL.md).

## Look

- Follow [STYLEGUIDE.md](../STYLEGUIDE.md) and the base guide it names.
- Look for a component or a view in Helix, in its docs and its demo, before writing markup or styles. Use its tokens (`--h-*`) for color, space and font. When Helix lacks something, say so in the pull request instead of copying it.
- Look at a changed page in a browser, light and dark, wide and at 400 px, before the pull request. Show it there and name the page of Helix or of the app it was compared with.
- Commit no picture: push them to the branch `partition/pictures` and link them by that branch.

## Build and tests

- In `web/`: `npm ci`, `npm run lint`, `npm test`, `npm run build`, and `npm start` for a development server. Node.js is as in `web/.nvmrc`.
- The build writes to `internal/web/static/app/`, which is not committed. `go build` embeds it afterwards; a binary built without it says on its start page that the app is missing.
- `helix-ui` and `helix-app` are pinned to one version and updated together.
- `internal/dispatcher/browser_demo_test.go` checks the [accessibility](../STYLEGUIDE.md#accessibility) of every route. A new route gets its page there.
- A `.ts` file has at most 500 lines: split off the template and styles of a part into a component of its own first, then rules without Angular into a file with a test.

## Types of the read side

The types in `web/src/app/data/read.ts` are renewed by hand. After a change of a `schema/protocol/read-*.schema.json`, or of a schema one refers to:

1. Run `npm test` in `web/`: `read-types.spec.ts` names every property without a typed field, such as `workers[].version`.
2. Add the field in `read.ts`. A new `read-*` schema also gets its type in that spec.
