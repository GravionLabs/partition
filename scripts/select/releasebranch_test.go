package main

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The workflow closes issues, deletes merged branches and does nothing else: no other step, right or secret comes
// in unseen.
func TestAPushToReleaseNextOnlyClosesIssuesAndDeletesBranches(t *testing.T) {
	t.Parallel()
	const name = ".github/workflows/release-branch.yml"
	text := file(t, name)
	var w map[string]any
	if err := yaml.Unmarshal([]byte(text), &w); err != nil {
		t.Fatal(err)
	}
	delete(w, "name")
	var want map[string]any
	if err := yaml.Unmarshal([]byte(`
on:
  push:
    branches: [release/next]
  workflow_dispatch:
    inputs:
      dry-run:
        description: Only print the issues that would be closed and the branches that would be deleted
        type: boolean
        default: true
permissions: {}
concurrency:
  group: release-branch-${{ github.ref }}
  cancel-in-progress: false
  queue: max
jobs:
  close-merged-issues:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    permissions:
      contents: read
      issues: write
      pull-requests: read
    steps:
      - uses: GravionLabs/ci/versioning/close-merged-issues@v1
        with:
          token: ${{ github.token }}
          dry-run: ${{ inputs.dry-run == true }}
  prune-branches:
    runs-on: ubuntu-latest
    timeout-minutes: 10
    permissions:
      contents: write
      pull-requests: read
    steps:
      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262
        with:
          persist-credentials: false
      - env:
          GH_TOKEN: ${{ github.token }}
          DRY_RUN: ${{ inputs.dry-run == true && '--dry-run' || '' }}
        run: |
          gh auth setup-git
          scripts/prune-branches.sh --remote ${DRY_RUN:+"$DRY_RUN"}
`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w, want) {
		t.Errorf("%s is\n%v\nwant\n%v", name, w, want)
	}
	if strings.Contains(text, "secrets.") {
		t.Errorf("%s reads a secret", name)
	}
}
