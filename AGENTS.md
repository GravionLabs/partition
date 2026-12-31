# AGENTS.md

partition is a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines. The design is in [docs/architecture.md](docs/architecture.md), the decisions are in `docs/adr/`.

## Checks

- Before a commit, run the tests of what you changed (`go test ./internal/<package>`) and `gofmt`, `go vet` or lint of the changed packages; the Go linter is `go run ./scripts/lint`. Never use `--no-verify`.
- The gate is `scripts/verify.sh --changed --local`. Leave it, and every wider run of `verify.sh`, to the checks of the pull request. Run it here only when the change is about these checks themselves or a person asks for it, once and never two at the same time.
- When a check of the pull request fails, run that test or step here before you push the fix.
- `scripts/ui-review.mjs [<page>...]` measures the pages of the web app; it is no part of the gate ([skill ui-review](.agents/skills/ui-review/SKILL.md)).
- Build the binary with `go build -o partition ./cmd/partition`. It embeds the web app only when that was built before (`npm ci && npm run build` in `web/`).

A test that lacks what it needs is skipped, so a green run may have tested less than you think:

| Tests | Run only with |
| :--- | :--- |
| database | `PARTITION_TEST_DATABASE_URL=<url>` of a throwaway Postgres 18 |
| live, against GitHub | `PARTITION_LIVE=1` |
| random runs of the older versions of the default flow | `PARTITION_TEST_FULL=1` |
| browser | Chrome, the database and the built web app |

## Rules

- Work on a branch from `release/next`; a pull request targets `release/next`.
- Write everything in US English.
- Issue types are `[Objective]`, `[Feature]` and `[PBI]`; there is no Task type.
- Every code change ships with tests.
- Standard library first. A new dependency is named and justified in the pull request.
- The lists of known violations in `scripts/filesize/longer/` (one file per entry) and `scripts/lint-baseline.txt` only shrink: never add a line or raise a number. Split a file by responsibility and a function by steps that have a name, not by lines.
- Never log or store a token. Key files are written with mode 0600.
- partition brings example files for services in `deploy/`, but installs and enables nothing, and has no system unit and no timer of the system, such as a systemd timer or cron ([ADR 0011](docs/adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). The dispatcher goes by its own clock.
- Name machines by role, `server` and `laptop`, never by host name.
- A new term goes into [GLOSSARY.md](GLOSSARY.md), and documents use its words.
- A feature documents itself on the page of its subject, such as `docs/queue.md` or `docs/web-app.md`, not in `docs/running.md`, which only leads from nothing to a running instance.
- An ADR stays `Proposed` until the owner accepts it. ADRs are not published on the site, and no page of it links to one.
- A finding is a new file `docs/research-log/<YYYY-MM-DD>-<slug>.md` in the [entry format](docs/research-log.md#entry-format); no index is edited.
- The repository GravionLabs/skills is read-only from here, and the policy of its ADR 0029 is not changed from here.

## Footguns

- A new test that reads a file outside its folder needs a rule in `scripts/changed-paths.json`, or the gate leaves it out when that file changes.
- A new test that uses the web app or a browser is added there under `apps`.

## Read before

- Before changing `web/` or a `schema/protocol/read-*.schema.json`, read [docs/agents-md-refs/web.md](docs/agents-md-refs/web.md).
- Before changing `docs/`, `site/` or the steps of a flow, read [docs/agents-md-refs/documents.md](docs/agents-md-refs/documents.md).
- Before changing `.github/workflows/` or adding an exception for a scanner, read [docs/agents-md-refs/workflows.md](docs/agents-md-refs/workflows.md).
- Before adding a migration, read [docs/store.md](docs/store.md#compatible-migrations).
- Before changing `scripts/verify.sh`, `scripts/select/`, `tools/` or a test that starts containers, read [docs/gate.md](docs/gate.md).

## Adding a rule

A new rule is not obvious from the code, has cost time more than once, names the file, command or condition, and cannot be a test or a lint; one that can becomes that check. An agent does not add it here: it writes a section "Suggested AGENTS.md additions" in the description of the pull request, and a person decides. No map of the code and no state of the work belongs here. A test holds this file and each file of `docs/agents-md-refs/` to 8,000 characters.
