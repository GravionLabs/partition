## 2026-12-22 A release tags the pushed commit, and `next-version` needs an optional tag prefix

- Hypothesis: baseline
- Source: #176; `versioning/gh-release` and `versioning/create-version-tag` of GravionLabs/ci at v1.31.0; GitVersion 6.8.2 and git-cliff on a local clone with `main` at `8389cfa`
- Observation:
  - `gh-release` checks out the head of the branch, not the commit of the run. A push during the gate would move the tag to a commit that run did not check.
  - Its notes come from `git-cliff --unreleased`, which is empty once the tag exists, as in a run that is run again after its tag.
  - With `tag-prefix: "[vV]"` GitVersion fails on `next-version: 0.1.0`; with `"[vV]?"` it gives 0.1.0, also after the merge of `release/next`, then patch for `fix` and `docs` and minor for `feat`.
- Consequence: `release.yml` tags the pushed commit itself before `gh-release`, writes the notes with `git-cliff --latest` and hands them over as the changelog file.
- Issues: #176
