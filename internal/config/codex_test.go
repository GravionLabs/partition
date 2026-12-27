package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestAPolicyNamesCodexForTheReviewOnly(t *testing.T) {
	// validFile names it for the role review.
	f, err := LoadMoved(writeFile(t, validFile), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	_, _, p, err := f.Route("GravionLabs/other", nil)
	if err != nil || p.Roles[flow.RoleReview].Harness != flow.CodexHarness {
		t.Fatalf("%+v, %v", p.Roles, err)
	}
	for _, role := range []string{flow.RoleImplement, flow.RoleFix, flow.RoleRepair} {
		content := strings.Replace(validFile, "review: {harness: codex}", "review: {harness: codex}\n      "+role+"2: {}", 1)
		content = strings.NewReplacer("      implement: {prompt: prompts/implement.md, tier: strong}\n", "",
			"      fix: {}\n", "", role+"2: {}", role+": {harness: codex}").Replace(content)
		if !strings.Contains(content, " "+role+": {harness: codex}") {
			t.Fatal("the file was not changed")
		}
		_, err := LoadMoved(writeFile(t, content), flow.Builtin())
		if err == nil || !strings.Contains(err.Error(), ".roles."+role+".harness: codex only reviews") {
			t.Errorf("%s: %v", role, err)
		}
	}
	content := validFile + "\ntasks:\n  sync:\n    harness: codex\n"
	if _, err := LoadMoved(writeFile(t, content), flow.Builtin()); err == nil || !strings.Contains(err.Error(), "tasks.sync.harness: codex only reviews") {
		t.Errorf("a task: %v", err)
	}
}
