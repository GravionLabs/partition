# Workflows and scanners, for agents

The jobs `lint-workflows` and `secrets` of `ci.yml` lint the workflow files and scan the history for committed secrets. The gate does not run them. After a change of a workflow, run them at the root before a push, with shellcheck installed and actionlint, zizmor and gitleaks in the versions `ci.yml` names:

```bash
actionlint
zizmor --offline --config .github/zizmor.yml .github/workflows
gitleaks git --config .gitleaks.toml --redact --verbose --ignore-gitleaks-allow --log-opts="--diff-merges=first-parent HEAD" .
```

The workflows of the templates are linted as a product gets them. After a change under `templates/`:

```bash
product=$(mktemp -d) && go run ./scripts/render-template "$product" && git init -q "$product"
(cd "$product" && actionlint)
zizmor --offline --config .github/zizmor.yml "$product/.github/workflows"
```

An exception has its reason in `.github/zizmor.yml`, `.github/actionlint.yaml` or `.gitleaks.toml`. A `gitleaks:allow` comment and a `.gitleaksignore` count for nothing in CI.

A merge needs the check `verify`, which sums up the [parts of the gate](../gate.md#the-parts). CI never uses `--local`.
