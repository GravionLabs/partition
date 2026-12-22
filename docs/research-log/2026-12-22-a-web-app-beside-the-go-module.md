## 2026-12-22 A web app beside the Go module: what the tools pick up and what the policy needs

- Hypothesis: baseline
- Source: branch agent/170-delivery on `server`, Node.js 26, Angular 22.3, `helix-ui` and `helix-shell` 23.15.0
- Observation: an npm dependency of the linter (`flatted`) ships a Go file, which `gofmt -l .`, `go vet ./...` and `go test ./...` would take as part of this module. Angular adds style elements while it runs, so a policy without `unsafe-inline` needs a nonce in the page of every response, and its default inlining of critical CSS adds an inline event handler that such a policy blocks.
- Consequence: `go.mod` ignores the `node_modules` directories and the gate formats only files of the repository; the start page gets a nonce per response and the inlining is off.
- Issues: #170
