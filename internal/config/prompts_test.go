package config

import (
	"path/filepath"
	"slices"
	"strings"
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
	// The keys still work, and each is named with the place that takes over.
	warnings := f.PromptKeys()
	if len(warnings) != 2 || !strings.HasPrefix(warnings[0], "flows.own.roles.review.prompt still works") ||
		!strings.HasPrefix(warnings[1], "tasks.acceptance.prompt still works") {
		t.Fatalf("warnings %q", warnings)
	}
	for _, warning := range warnings {
		if !strings.Contains(warning, "in the web app, Settings, General, Prompts") {
			t.Errorf("the warning names no place: %s", warning)
		}
	}
}
