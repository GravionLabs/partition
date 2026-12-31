# The gate and the workflows, for agents

How the gate works is in [gate.md](../gate.md), a page for people. The tests of `scripts/select` hold a change to it; they do not see these:

- CI selects with the program and the rules of the base commit: a change of `scripts/select/` or `scripts/changed-paths.json` does not choose its own checks.
- The `checks` of `.agents/config.json` are not the gate: CI and `scripts/verify.sh` do not read them. An entry that takes more than 10 seconds is not `fast`.
- A renamed file takes its lines of `scripts/lint-baseline.txt` along by hand. When a newer linter or Go finds more, fix those findings or list them in the same pull request.
- A red `govulncheck`: raise the dependency it names, or for the standard library the `go` line of `go.mod`.
- A gate that waits for its turn has no time limit of its own, and a command with one may end it. Never start a second gate.
- A test that starts a Compose stack names its project `partition-*test-<pid>`, so that what a stopped run left is removed.
- Test runs of several machines do not share one Docker daemon.
- Paths that only `partition.yaml` protects are not known to CI.
- The ways back, an empty `light.branches` in `scripts/changed-paths.json` and `scripts/verify.sh --changed` as the gate, are decisions of a person.
- An exception for a scanner has its reason in `.github/zizmor.yml`, `.github/actionlint.yaml` or `.gitleaks.toml`.
- GitHub takes a skipped check for a passed one: never name a job `verify` that may be skipped.
