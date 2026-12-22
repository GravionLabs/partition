---
name: go-implementation
description: 'Go implementation rules (gofmt, go vet, golangci-lint) extending `implementation`. Use when writing or changing Go code.'
metadata:
  requires: implementation
---

## Framework

- **Static checks**: `go vet ./...` is mandatory; `golangci-lint run` when the project has a `.golangci.y*ml`

## Review rules

- 🔴 Ignored error (`_ = f()` or unchecked return) on fallible calls; `panic` for expected failures
- 🔴 Data race: shared state written from goroutines without a mutex, channel or atomic
- 🟡 Error returned without context, wrapped with `%v` instead of `%w`, or compared with `==`/string matching instead of `errors.Is`/`errors.As`, or both logged and returned
- 🟡 Missing `ctx` on I/O functions, `context.Background()` inside request paths, `context` stored in a struct, missing `defer cancel()`
- 🟡 Goroutine without a stop condition; `defer` inside a loop that holds resources
- 🟡 `gofmt`, `go vet` or `golangci-lint` not clean; `//nolint` without a justifying comment
- 🟢 `util`/`common` packages, code that other modules must not import outside `internal/`, interfaces declared on the producer side, `init()` side effects or mutable package state
- 🟢 Tests follow `go-test`
