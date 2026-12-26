package main

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The workflow closes issues and does nothing else: no other step, right or secret comes in unseen.
func TestAPushToReleaseNextOnlyClosesTheMergedIssues(t *testing.T) {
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
        description: Only print the issues that would be closed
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
