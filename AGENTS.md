# AGENTS.md

partition is a software factory: ready GitHub issues become reviewed, merged code, with the coding agents of several machines. It is an event-driven multi-user, multi-agent system with one event log and exchangeable flows. The GitHub quota is a constraint, not the goal. It began as research; the second study ([Objective #32](https://github.com/GravionLabs/partition/issues/32), [ADR 0003](docs/adr/0003-scope-and-exit-criteria-of-the-second-study.md)) ended with a go, [ADR 0005](docs/adr/0005-go-the-dispatcher-moves-from-study-to-operation.md). Design: [ADR 0004](docs/adr/0004-events-dispatcher-workers-and-jobs.md). The first study ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents are in `docs/study-1/`, its code at the tag `study-1`. No work in GravionLabs/skills depends on this repository.

## Layout

| Path                   | What                                         |
| :--------------------- | :------------------------------------------- |
| `cmd/partition/`       | the binary and its commands                  |
| `internal/`            | packages of the binary, see below            |
| `internal/protocol/`   | worker protocol and event types              |
| `internal/store/`      | Postgres: event log, items, jobs, leases     |
| `internal/dispatcher/` | API, read side, lease expiry, reactions      |
| `internal/web/`        | serves the web app embedded in the binary    |
| `internal/webauth/`    | checks the access tokens of the web app      |
| `internal/events/`     | normalized events and their keys             |
| `internal/demo/`       | the invented data of the demo                |
| `internal/browsertest/` | drives Chrome in the tests of the web app   |
| `internal/github/`     | GitHub: event source, tracker, code host     |
| `internal/logs/`       | log lines to the viewer                      |
| `internal/mcp/`        | MCP server of `partition mcp`; reads, and writes for a signed-in person |
| `internal/notify/`     | short messages to the owner over HTTPS       |
| `internal/pinned/`     | HTTPS to the dispatcher with a pinned cert   |
| `internal/config/`     | `partition.yaml` and the files it names      |
| `internal/worker/`     | the headless worker                          |
| `internal/leftovers/`  | removes the Compose projects of test runs that stopped |
| `internal/flow/`       | the flow interface, gates and the flows      |
| `internal/report/`     | the figures of a period from the event log   |
| `internal/train/`      | the rules of a merge train, without I/O      |
| `internal/restart/`    | exchanges a process for the installed binary |
| `internal/signin/`     | sign-in of a person at the command line      |
| `internal/turn/`       | the turns of the gate and of the heavy tests of `deploy` on a machine |
| `internal/update/`     | installs a release in place of the binary    |
| `internal/fake/`       | fake tracker and code host, tests and demo   |
| `web/`                 | the web app: Angular with Helix (ADR 0007)   |
| `schema/`              | JSON Schemas: protocol, flow, agent-events   |
| `testdata/flow/`       | JSON fixtures every flow is held to          |
| `testdata/train/`      | JSON fixtures of the merge train             |
| `deploy/`              | compose files, user units, Keycloak, examples |
| `Dockerfile`           | image of the dispatcher from a finished binary |
| `scripts/verify.sh`    | the gate                                     |
| `tools/go.mod`         | the tools of the gate with fixed versions, a module of its own: govulncheck and golangci-lint |
| `scripts/select/`      | what of the gate a change reaches, with `scripts/changed-paths.json` |
| `scripts/check-previous.sh` | the last release against the new schema, by hand |
| `scripts/try-candidate.sh`  | a candidate in an instance of its own, by hand |
| `scripts/release-archives.sh` | the archives of a release (`release.yml`) |
| `scripts/demo.sh`      | the demo with invented data, never for operation |
| `scripts/turn/`        | takes a turn for `verify.sh` and `screenshots.sh` |
| `scripts/leftovers/`   | removes those projects for `verify.sh`        |
| `scripts/lint/`        | golangci-lint of `tools/go.mod` against `scripts/lint-baseline.txt`, which only shrinks ([gate.md](docs/gate.md#the-linter)) |
| `scripts/filesize/`    | holds the Go files to 800 lines, their functions to 100 and the files of the web app to 500, with lists that only shrink |
| `scripts/build-image.sh` | the image of the dispatcher from an archive |
| `scripts/publish-image.sh` | checks and pushes the image of a release (`release.yml`) |
| `scripts/prune-branches.sh` | deletes merged branches, local or with `--remote` on GitHub |
| `scripts/screenshots.sh [<page>…]` | pictures of the web app from the demo, of the named pages or all |
| `docs/architecture.md` | the design: parts, events, jobs, default flow, seams; tests compare it with the code |
| `docs/protocol.md`     | the worker protocol                          |
| `docs/read.md`         | the read side: state and event stream        |
| `docs/store.md`        | the store and its guarantees                 |
| `docs/github-app.md`   | GitHub App, events and their keys            |
| `docs/worker.md`       | the headless worker                          |
| `docs/quick-start.md`  | checklist from nothing to the first merged issue, the way to run partition; a test reads its commands |
| `docs/running.md`      | from nothing to a running instance, stop and remove, links to the pages below |
| `docs/updating.md`     | backup, update, the way back, moving a worker |
| `docs/items.md`        | a person and an item: ready mark, findings, take over, give back, take a merge back |
| `docs/queue.md`        | pause, priority, slots, items in work, daily cost limit |
| `docs/watching.md`     | state, health, coding agent, idle instance, notifications |
| `docs/services.md`     | services, closed terminals, tmux             |
| `docs/container.md`    | the dispatcher with Docker Compose           |
| `docs/logs.md`         | the log server Seq                           |
| `docs/releases.md`     | releases and candidates                      |
| `docs/gate.md`         | the gate, its turns and what stopped runs leave |
| `docs/web-app.md`      | the web app                                  |
| `docs/web-setup.md`    | its certificates, sign-in and listener       |
| `docs/tasks.md`        | tasks: sessions that deliver no issue        |
| `docs/refinement.md`   | guide: refinement and project reviews; a test reads the lines of its example |
| `docs/report.md`       | the report of a period and its figures       |
| `docs/commands.md`     | every command and flag, written by hand; tests compare it with usage and flags |
| `docs/events.md`                       | reference of event types; a test compares it with the sources |
| `docs/endpoints.md`                    | reference of HTTP routes; a test compares it with the routes |
| `docs/mcp-tools.md`                    | reference of MCP tools; a test compares it with the tools |
| `docs/flow.md`         | flows and the reaction loop                  |
| `docs/figures.md`      | what each figure of Today and the dashboard says; the web app links to it |
| `docs/handover.md`     | what a person does with a handed-over item   |
| `docs/issues.md`       | what partition reads from an issue; tests compare it with the code |
| `docs/images/`         | pictures of `scripts/screenshots.sh`, ignored by git |
| `docs/configuration.md` | `partition.yaml`; its table of keys is written by hand and tested, as that of `docs/worker.md` |
| `docs/environment.md`  | every `PARTITION_` variable and who reads it, written by hand and tested |
| `docs/ports.md`        | every listener and default port, written by hand and tested |
| `docs/adr/`            | decisions                                    |
| `GLOSSARY.md`          | the terms of partition, published on the site |
| `docs/STYLEGUIDE.md`   | how the web app looks; extends the guide of Helix |
| `docs/research-log/`   | findings of the second study, one file each |
| `docs/research-log.md` | the findings before that folder, closed      |
| `docs/*_test.go`       | tests of the documents                       |
| `site/`                | the public site: own pages, and pages written from `docs/` |
| `skills/partition/`    | skill for operating partition with a coding agent |
| `.agents/skills/`      | project skills: Go, and pages of the web app |
| `docs/study-1/`        | documents of the first study, read-only      |

## Commands

Go 1.26.12 or newer (an older Go 1.26 downloads it). The gate runs the Go tests with the race detector (`go test -race`), which needs cgo (`CGO_ENABLED=1`) and a C compiler on every machine that runs the gate, a worker's included. With it a package may take 30 minutes, `deploy`, which waits for [the turn of its heavy tests](docs/gate.md#heavy-tests-take-turns), 60 (`-timeout` in `verify.sh`) and each part of the gate in CI 45. Docker with Compose for the tests that need Postgres. Node.js as in `web/.nvmrc` with npm for the web app; Go builds and tests run without it.

| Command                                 | Does                                                             |
| :-------------------------------------- | :--------------------------------------------------------------- |
| `scripts/verify.sh`                     | the whole gate, [one run at a time](docs/gate.md#one-gate-at-a-time) on a machine: web app, site, `gofmt -l` empty, `go vet`, the Go linter, `go test -race`, govulncheck, with `PARTITION_TEST_FULL=1` |
| `go tool -modfile=tools/go.mod govulncheck -show verbose ./...` | known vulnerabilities, those the code reaches and the others; needs the network |
| `scripts/verify.sh --changed [<base>]`  | the gate for what the difference to the base reaches             |
| `scripts/verify.sh --changed --local [<base>]` | the short form for a run on a machine: what the change touches, the rest is left to the checks |
| `go run ./scripts/lint`                 | the Go linter alone, the whole module; `--prune` removes the lines of fixed findings from the baseline |
| `go test ./...`                         | tests; live and database tests are skipped                       |
| `PARTITION_TEST_DATABASE_URL=<url> go test ./...` | also the database tests, against your own Postgres 18  |
| `PARTITION_LIVE=1 go test ./...`        | also the live tests against GitHub                               |
| `PARTITION_TEST_FULL=1 go test ./...`   | also the random runs of the older versions of the default flow   |
| `go test ./internal/flow -run TestFlowDocDiagrams -update` | write the flow diagrams of `docs/flow.md` from the code |
| `go build -o partition ./cmd/partition` | build the binary                                                 |
| `scripts/build-image.sh <version> <dir>` | build the image from the release archive in `<dir>`             |

`scripts/verify.sh --changed` compares with `<base>`, by default the merge base with `origin/release/next`, uncommitted files included, and says what it runs, what it leaves out and why. `go vet`, `gofmt` and the linter run for the whole repository; a changed package is tested with every package that depends on it, also through its tests; the web app is linted, tested and built when `web/`, `schema/protocol/` or a Go file of `internal/protocol`, `internal/dispatcher` or `internal/flow` changes and built when a test needs it; the site in `site/` is tested and built when `site/`, `docs/`, `web/src/app/`, `README.md` or `GLOSSARY.md` changes. What Go does not see has a rule with its reason in `scripts/changed-paths.json`. In doubt everything runs: a path no rule knows, a missing base, `go.mod`, `go.sum`, `tools/`, the Node.js version, the workflows, `verify.sh`, the selection and its rules. A new test that reads a file outside its folder needs a rule there.

`scripts/verify.sh --changed --local` is the gate `.agents/config.json` names. Every session of a coding agent leaves it to the checks of the pull request ([gate.md](docs/gate.md#who-runs-it)). `--local` leaves to the checks of the pull request: of a package reached only through the app embedded in `internal/web`, every test but those that use the app or a browser (`apps` in `scripts/changed-paths.json`, a new one is added there); `deploy` and `scripts` when they are reached only because they start the binary; and, for a change of only `*.spec.ts` files or `web/src/testing/`, every Go test but those a rule names. The rest is as with `--changed`, and the output names what is left and why ([gate.md](docs/gate.md#the-gate)).

`scripts/verify.sh` first installs, lints, tests and builds the web app; then, in `site/`, installs, tests and builds the site, whose build fails on a dead link or a missing picture; without Node.js it skips both and says so. It then starts a throwaway Postgres 18 from `deploy/compose.test.yaml`, sets `PARTITION_TEST_DATABASE_URL` and removes the container at the end. Without Docker it skips the database tests and says so.

The accessibility check is `internal/dispatcher/browser_demo_test.go`: axe-core, the keyboard and reduced motion on every route of the demo ([STYLEGUIDE.md](docs/STYLEGUIDE.md#accessibility)). It is part of `go test` and of the gate when `web/` changes.

In `web/`: `npm ci`, `npm run lint`, `npm test`, `npm run build`, and `npm start` for a development server. The build writes to `internal/web/static/app/`, which is not committed; `go build` afterwards embeds it, and a binary built without it says on its start page that the app is missing. The types of the read side in `web/src/app/data/read.ts` are renewed by hand: after a change of a `schema/protocol/read-*.schema.json`, or of a schema one refers to, run `npm test` in `web/`; `read-types.spec.ts` names every property without a typed field (`workers[].version`). Add the field there; a new `read-*` schema also gets its type in that spec.

`helix-ui` and `helix-app` (the frame from its entry `/web`) are pinned to one version and updated together.

`npm test` and `npm run build` in `site/` check the site, also in the gate; the build fails on a dead link. `site/pages.mjs` lists the files of `docs/` that are published: edit them in `docs/`, never the written page. The workflow diagram is `site/src/components/Workflow.astro`: it changes with the steps of the default flow.

The jobs `lint-workflows` and `secrets` of `ci.yml` lint the workflow files and scan the history for committed secrets; the gate does not run them. Run them at the root with actionlint 1.7.12, shellcheck, zizmor 1.32.0 and gitleaks 8.30.1 (versions as in `ci.yml`), after a change of a workflow and before a push:

```bash
actionlint
zizmor --offline --config .github/zizmor.yml .github/workflows
gitleaks git --config .gitleaks.toml --redact --verbose --ignore-gitleaks-allow --log-opts="--diff-merges=first-parent HEAD" .
```

An exception has its reason in `.github/zizmor.yml`, `.github/actionlint.yaml` or `.gitleaks.toml`; a `gitleaks:allow` comment and a `.gitleaksignore` count for nothing in CI.

CI runs the gate in GitHub Actions (`.github/workflows/ci.yml`) on every pull request, in [parts](docs/gate.md#the-parts) beside each other (`verify.sh --part`); the deliver loop merges only after the check `verify`, which sums them up, passed. A pull request into `release/next` and a push to it run what they reach, with the selection and rules of the base commit; a push to `partition/train/**`, a pull request into `main`, `release.yml` and `candidate.yml` run everything. CI never uses `--local`.

## Rules

- Write everything in US English.
- A new term goes into [GLOSSARY.md](GLOSSARY.md), and documents use its words.
- A feature documents itself on the page of its subject, such as `docs/queue.md` or `docs/web-app.md`, not in `docs/running.md`, which only leads from nothing to a running instance.
- Every code change ships with tests. Tests against GitHub are live tests: they skip unless `PARTITION_LIVE=1` is set. Tests that need Postgres skip unless `PARTITION_TEST_DATABASE_URL` is set.
- Before a commit, run the tests of what you changed and `gofmt`, `go vet` or lint of the changed packages. Leave `scripts/verify.sh`, also with `--changed --local`, to the checks of the pull request. Run it here only when the change is about these checks themselves or a person asks for it, once and never two at the same time. When a check of the pull request fails, run that test or step here before you push the fix. Never use `--no-verify`. Everything runs before a merge into `main`, for a release and for a candidate.
- Work in `web/`: follow [docs/STYLEGUIDE.md](docs/STYLEGUIDE.md) and the base guide it names; look for a component or a view in Helix, in its docs and its demo, before writing markup or styles; use its tokens (`--h-*`) for color, space and font; when Helix lacks something, say so in the pull request instead of copying it. Steps: [web-page](.agents/skills/web-page/SKILL.md).
- A changed page: look at it in a browser, light and dark, wide and at 400 px, before the pull request; show it there and name the page of Helix or of the app it was compared with. Commit no picture: push them to the branch `partition/pictures` and link them by that branch ([web-page](.agents/skills/web-page/SKILL.md)).
- A Go file that is no test has at most 800 lines, one responsibility each. A `.ts` file below `web/src/` that is no `*.spec.ts` has at most 500: split off the template and styles of a part into a component of its own first, then rules without Angular into a file with a test. The longer ones are in the lists of `scripts/filesize/`, which only shrink: never add a file or raise a number.
- A function or method of such a Go file has at most 100 lines, its literals included: give a step a function of its own with a name, do not cut by lines. The longer ones are in a list there, which only shrinks in the same way.
- Fix a finding of the linter; never add a line to `scripts/lint-baseline.txt`. A fixed finding loses its line.
- Standard library first. A new dependency is named and justified in the pull request.
- A migration is compatible with the version before unless there is a reason, and what is removed goes one release later; its first line says it, and the pull request of one marked compatible names a run of `scripts/check-previous.sh` ([store.md](docs/store.md#compatible-migrations)).
- Never log or store a token. Key files are written with mode 0600.
- A person may run dispatcher, workers, database and sign-in as services of their own account ([ADR 0011](docs/adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)): partition brings example files in `deploy/`, installs and enables nothing, and has no system unit and no timer ("no timer" means one of the system, such as a systemd timer or cron; the dispatcher goes by its own clock, as for flows and [rhythms](docs/flow.md#reviews-on-a-rhythm)). The default compose files keep `restart: "no"`.
- Name machines by role, `server` and `laptop`, never by host name.
- An ADR stays `Proposed` until the owner accepts it. ADRs are not published on the site, and no page of it links to one.
- Every finding is a new file `docs/research-log/<YYYY-MM-DD>-<slug>.md` in the [entry format](docs/research-log.md#entry-format); no index is edited. An issue or pull request that says a finding is in the research log means this folder.
- GravionLabs/skills is read-only from here; the policy of its ADR 0029 is not changed from here.
- Issue levels as in GravionLabs: `[Objective]`, `[Feature]`, `[PBI]`; there is no Task level.
- Work on a branch from `release/next`; a pull request targets `release/next`.
