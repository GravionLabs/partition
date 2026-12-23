## 2026-12-23 The base does not know the last release, so its version counts from the first

- Hypothesis: baseline
- Source: #217; GitVersion 6.8.2 with the rules of `versioning/determine-version` of GravionLabs/ci on a fresh clone, `release/next` at `c4299e7`, `main` at `1e67588` (`v0.2.0`)
- Observation: on `release/next` GitVersion gives 0.1.0 with 160 commits, although 0.2.0 is released: the tag is on the merge commit on `main`, which is no ancestor of the base. On a merge of the same commit into `main` it gives 0.3.0 with 17 commits, on the branches `main` and `release/next` alike, and that is what the next release gets. Tags `candidate/…` on the base, also one with a higher version, changed neither this version nor the notes of the release. The issue took the version of the base for right, from a time before the first release.
- Consequence: `candidate.yml` takes the version from such a merge, made in the run and never pushed; a candidate is `0.3.0-rc017`, above the last release.
- Issues: #217
