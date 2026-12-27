package config

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestThePromptFilesOfAConfiguration(t *testing.T) {
	path := writeFile(t, `
flows:
  own:
    flow: default
    roles:
      review: {prompt: review.md}
  standard: {flow: default}
routes: [{policy: standard}]
tasks:
  acceptance: {prompt: review.md}
`)
	write(t, filepath.Join(filepath.Dir(path), "review.md"), "Own review.", 0o600)
	f, err := LoadMoved(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	got := f.PromptFiles(flow.Builtin())
	// Named by one entry of flows, the default still holds for the other.
	review := got[flow.RoleReview]
	if !review.Default || !slices.Equal(review.Files, []PromptFile{{Key: "flows.own.roles.review", Text: "Own review."}}) {
		t.Errorf("review: %+v", review)
	}
	if task := got[flow.KindAcceptance]; task.Default || len(task.Files) != 1 || task.Files[0].Key != "tasks.acceptance" {
		t.Errorf("acceptance: %+v", task)
	}
	// No entry of the file has this role.
	if check := got[flow.RoleSyncReview]; !check.Default || len(check.Files) != 0 {
		t.Errorf("sync-review: %+v", check)
	}
}
