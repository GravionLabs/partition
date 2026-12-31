# Workflows and scanners, for agents

The jobs `lint-workflows` and `secrets` of `ci.yml` check every pull request with actionlint, zizmor and gitleaks.

An exception has its reason in `.github/zizmor.yml`, `.github/actionlint.yaml` or `.gitleaks.toml`. A `gitleaks:allow` comment and a `.gitleaksignore` count for nothing in CI.

A merge needs the check `verify`, which sums up the [parts of the gate](../gate.md#the-parts). A pull request from `agent/**` gets the check `light` instead, unless it changes a workflow or a protected path, and its merge train the whole gate ([the two steps](../gate.md#the-two-steps)). GitHub takes a skipped check for a passed one: never name a job `verify` that may be skipped. CI never uses `--local`.
