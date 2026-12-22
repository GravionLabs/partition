## 2026-12-22 Notes on our own instances left the published pages

- Hypothesis: baseline
- Source: `docs/github-app.md` and `docs/running.md` at `1e05179`; the reading of the sandbox was made on 2026-12-19 with the owner's login
- Observation: two notes held only for instances of GravionLabs. (1) GravionLabs/delivery-sandbox: the default branch `main` has no branch protection and no ruleset. The ruleset `release (trial #1834)` covers `refs/heads/release/**`, is active, requires the status check `test` and lets only the repository role admin bypass. So the app may merge into `main` with its permissions, and into a `release/*` branch once `test` is green; it must stay out of the bypass list. Squash, merge commits and rebase are all allowed. (2) A dispatcher from before #204 took the app from `~/.config/gravionlabs/deliver.json` (or below `XDG_CONFIG_HOME`), or from `DELIVER_APP_ID` and `DELIVER_APP_KEY_FILE`. Neither is read any more, and the dispatcher does not start without the new keys: add `github.app_id` and `github.app_key_file` to `partition.yaml`, or name the old file in `github.app_config`. A `keyFile` that others can read is refused: `chmod 600` it. Then run `partition config check partition.yaml`.
- Consequence: published pages hold only what every instance needs; a note on one of our instances is a finding here.
- Issues: #202
