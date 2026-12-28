# Workflows and scanners, for agents

The jobs `lint-workflows` and `secrets` of `ci.yml` lint the workflow files and scan the history for committed secrets. The gate does not run them. After a change of a workflow, run them at the root before a push, with shellcheck installed and actionlint, zizmor and gitleaks in the versions `ci.yml` names:

```bash
actionlint
zizmor --offline --config .github/zizmor.yml .github/workflows
gitleaks git --config .gitleaks.toml --redact --verbose --ignore-gitleaks-allow --log-opts="--diff-merges=first-parent HEAD" .
```

An exception has its reason in `.github/zizmor.yml`, `.github/actionlint.yaml` or `.gitleaks.toml`. A `gitleaks:allow` comment and a `.gitleaksignore` count for nothing in CI.

A merge needs the check `verify`, which sums up the [parts of the gate](../gate.md#the-parts). A pull request from `agent/**` gets the check `light` instead, unless it changes a workflow or a protected path, and its merge train the whole gate ([the two steps](../gate.md#the-two-steps)). GitHub takes a skipped check for a passed one: never name a job `verify` that may be skipped. CI never uses `--local`.
