# AGENTS.md

partition is a research repository for [Objective #1](https://github.com/GravionLabs/partition/issues/1): can the GravionLabs delivery flow be declared in a repo-owned `WORKFLOW.md`, and does a neutral runner of it beat the workflow skills? The answer is a decision ADR (#7). Scope and exit criteria: [ADR 0001](docs/adr/0001-scope-and-exit-criteria-of-the-research.md). No work in GravionLabs/skills depends on this repository.

## Layout

| Path                       | What                                                              |
| :------------------------- | :---------------------------------------------------------------- |
| `schema/`                  | JSON Schema of the `WORKFLOW.md` frontmatter, the source of truth |
| `src/`                     | TypeScript: loader and prompt rendering                           |
| `test/`                    | tests; language-neutral cases under `test/fixtures/`              |
| `examples/`                | the GravionLabs delivery written as `WORKFLOW.md` (#15)           |
| `docs/adr/`                | decisions                                                         |
| `docs/research-log.md`     | findings, one entry each                                          |
| `docs/measurement-plan.md` | the four measures of ADR 0001                                     |
| `docs/conformance.md`      | test profiles Core, Extension, Real Integration                   |

## Commands

Node.js 26 or newer and pnpm.

| Command                           | Does                                                      |
| :-------------------------------- | :-------------------------------------------------------- |
| `pnpm install`                    | install                                                   |
| `pnpm verify`                     | the gate: format and lint check, type check, tests        |
| `pnpm test`                       | Core and Extension tests; live tests are reported skipped |
| `PARTITION_LIVE=1 pnpm test:live` | only the live tests; fails when there is none             |
| `pnpm run format`                 | format with oxfmt                                         |

CI is local only (`pnpm verify`, the gate in `.agents/config.json`) until the repository is public.

## Rules

- Write everything in US English.
- Every code change ships with tests. Pick a profile for each suite ([docs/conformance.md](docs/conformance.md)).
- Run `pnpm verify` before a commit. Never use `--no-verify`.
- A rule the schema can express goes into `schema/`, not into code. A rule in code instead is listed in the header comment of the file.
- Test cases of the loader and the templates are fixtures that name no TypeScript or library detail. Do not format `test/fixtures/`: the bytes are the case.
- An ADR stays `Proposed` until the owner accepts it.
- Every finding goes into the [research log](docs/research-log.md).
- GravionLabs/skills is read-only from here: read it at a ref, call its gate scripts, never copy them.
- Issue levels as in GravionLabs: `[Objective]`, `[Feature]`, `[PBI]`; there is no Task level.
- Work on a branch from `release/next`; a pull request targets `release/next`.
