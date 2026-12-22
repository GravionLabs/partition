---
name: go-test
description: >
  Go test rules using go test (testify, t.Parallel, race detector, build-tag
  integration tests). Use when writing or running tests in a Go project.
---

## Test Runner

Defaults below; override: `implementation`.

- **Framework**: standard `testing` package; `testify` (`assert`/`require`) optional, only if already in `go.mod`
- **Run all**: `go test ./...`
- **Targeted run** (per commit): `go test ./path/to/pkg -run '^TestName$'` for the packages of the changed code; unknown mapping: `go test -short ./...`
- **Race detector**: `go test -race ./...` (before the pull request and in CI)
- **Coverage**: `go test -cover ./...` or `go test -coverprofile=cover.out ./... && go tool cover -func=cover.out`

## Writing Tests

- `t.Parallel()` in tests and subtests without shared mutable state
- Integration tests (DB, HTTP, containers) behind a build tag: first line `//go:build integration`, run with `go test -tags=integration ./...`

## Gotchas

- `t.Parallel()` with `t.Setenv` panics; do not combine them
- Never call `t.Fatal` in a spawned goroutine; collect results and assert in the test goroutine

## Review rules

Bar for a new test: `implementation` `references/test-quality.md`; catalog: `code-review` `references/test-antipatterns.md`. Forms here:

- 🔴 A lone `assert.NotNil(t, got)`, or an `err != nil` check without `errors.Is`/`errors.As` as the only assertion
- 🟡 `t.Run` table rows that do not differ in behavior
- 🟡 A test that simulates a missing tool sets `PATH` to a directory that holds only the tools the test needs (`t.Setenv("PATH", dir)` with `dir` from `t.TempDir()`), never system paths such as `/usr/bin:/bin`: the tool may exist on the CI image and the test turns red there
