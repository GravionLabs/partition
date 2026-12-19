# AGENTS.md

partition is a research repository. The second study ([Objective #32](https://github.com/GravionLabs/partition/issues/32)) asks whether a GitHub proxy, and later a coordinator with leases in Postgres, lets several machines deliver issues without using up the owner's GitHub quota. Scope, hypotheses and exit criteria: [ADR 0003](docs/adr/0003-scope-and-exit-criteria-of-the-second-study.md). The first study ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md); its documents are in `docs/study-1/`, its code at the tag `study-1`. No work in GravionLabs/skills depends on this repository.

## Layout

| Path                   | What                                         |
| :--------------------- | :------------------------------------------- |
| `cmd/partition/`       | the binary and its commands                  |
| `internal/`            | packages of the binary (added per PBI)       |
| `scripts/verify.sh`    | the gate                                     |
| `docs/adr/`            | decisions                                    |
| `docs/research-log.md` | findings of the second study, one entry each |
| `docs/study-1/`        | documents of the first study, read-only      |

## Commands

Go 1.26 or newer.

| Command                               | Does                                              |
| :------------------------------------ | :------------------------------------------------ |
| `scripts/verify.sh`                   | the gate: `gofmt -l` empty, `go vet`, `go test`   |
| `go test ./...`                       | tests; live tests are skipped                     |
| `PARTITION_LIVE=1 go test ./...`      | also the live tests against GitHub                |
| `go build -o partition ./cmd/partition` | build the binary                                |

CI is local only (`scripts/verify.sh`, the gate in `.agents/config.json`) while the repository is private.

## Rules

- Write everything in US English.
- Every code change ships with tests. Tests against GitHub are live tests: they skip unless `PARTITION_LIVE=1` is set.
- Run `scripts/verify.sh` before a commit. Never use `--no-verify`.
- Standard library first. A new dependency is named and justified in the pull request.
- Never log or store a token. Key files are written with mode 0600.
- An ADR stays `Proposed` until the owner accepts it.
- Every finding goes into the [research log](docs/research-log.md).
- GravionLabs/skills is read-only from here; the policy of its ADR 0029 is not changed by this study.
- Issue levels as in GravionLabs: `[Objective]`, `[Feature]`, `[PBI]`; there is no Task level.
- Work on a branch from `release/next`; a pull request targets `release/next`.
