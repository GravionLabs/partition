# AGENTS.md

partition is a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines. The design is in [docs/architecture.md](docs/architecture.md), the decisions are in `docs/adr/`.

## Checks

- Before a commit, run the tests, `gofmt` and `go vet` of the changed packages, `go run ./scripts/lint` and the `checks` of `.agents/config.json`.
- The gate is `scripts/verify.sh --changed --local`. Leave it to the checks of the pull request.

A test that lacks what it needs is skipped, so a green run may have tested less than you think:

| Tests | Run only with |
| :--- | :--- |
| database | `PARTITION_TEST_DATABASE_URL=<url>` of a throwaway Postgres 18 |
| live, against GitHub | `PARTITION_LIVE=1` |
| browser | Chrome on the `PATH` or in `PARTITION_CHROME`, the database and the built web app |

## Rules

- Work on a branch from `release/next`; a pull request targets `release/next`.
- Write everything in US English.
- Issue types are `[Objective]`, `[Feature]` and `[PBI]`; there is no Task type.
- Standard library first. A new dependency is named and justified in the pull request.
- The lists of known violations in `scripts/filesize/longer/` (one file per entry) and `scripts/lint-baseline.txt` only shrink: never add a line or raise a number.
- Never log or store a token. Key files are written with mode 0600.
- A new term goes into [GLOSSARY.md](GLOSSARY.md), and documents use its words.
- The repository GravionLabs/skills is read-only from here, and the policy of its ADR 0029 is not changed from here.

## Read before

- Before changing `web/`, read [.agents/skills/web-page/SKILL.md](.agents/skills/web-page/SKILL.md).
- Before changing `docs/`, `site/` or the steps of a flow, read [docs/agents-md-refs/documents.md](docs/agents-md-refs/documents.md).
- Before changing `deploy/`, read [docs/agents-md-refs/deploy.md](docs/agents-md-refs/deploy.md).
- Before adding a migration, read [docs/store.md](docs/store.md#compatible-migrations).
- Before changing `scripts/verify.sh`, `scripts/select/`, `tools/`, `.github/workflows/`, an exception for a scanner or a test that starts containers, read [docs/agents-md-refs/gate.md](docs/agents-md-refs/gate.md).
