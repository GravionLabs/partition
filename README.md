# partition

Research by GravionLabs. The second study: can a GitHub proxy, and later a coordinator with leases in Postgres, let several machines deliver issues without using up the owner's GitHub quota? See [ADR 0003](docs/adr/0003-scope-and-exit-criteria-of-the-second-study.md) and [AGENTS.md](AGENTS.md).

The first study (delivery as a declared `WORKFLOW.md`) ended with [ADR 0002](docs/adr/0002-stop-the-research-the-schema-criterion-is-met.md). Its documents are in [docs/study-1/](docs/study-1/), its code at the tag `study-1`.

## Build

```sh
go build -o partition ./cmd/partition
./partition version
```
