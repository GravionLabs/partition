package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Not parallel: it sets environment variables.
func TestSettingsFlowChecksItsArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{}, {"a", "b"}, {"standard", "--budget", "2"}, {"standard", "--by", "a"},
		{"standard", "--tier", "review", "--by", "a"}, {"standard", "--default", "other", "--by", "a"},
		{"standard", "--default", "", "--by", "a"}, {"standard", "--budget", "2", "--default", "budget", "--by", "a"},
		{"standard", "--config", "partition.yaml"},
	} {
		ran(t, 2, append([]string{"settings", "flow"}, args...), "partition")
	}
	// The checks of config check, before the store is asked.
	for flag, key := range map[string]string{
		"--budget=0": "flows.standard.budget", "--conflict-budget=1001": "flows.standard.conflict_budget",
		"--checks-timeout-minutes=0":   "flows.standard.checks_timeout_minutes",
		"--base-timeout-minutes=10081": "flows.standard.base_timeout_minutes",
		"--repeat-review=full":         "flows.standard.repeat_review", "--tier=nobody=strong": "flows.standard.roles.nobody.tier",
	} {
		ran(t, 1, []string{"settings", "flow", "standard", flag, "--by", "a"}, key)
	}
}

// Not parallel: it sets environment variables.
func TestSettingsFlow(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"user", "create", "bob"})
	flowCmd := func(args ...string) []string { return append([]string{"settings", "flow", "standard"}, args...) }
	ran(t, 0, flowCmd(), "flows.standard.budget: 5, default", "flows.standard.conflict_budget: 5, default",
		"flows.standard.repeat_review: a full review, default", "flows.standard.base_timeout_minutes: 120, default")
	// A store without the setting stays without it.
	ran(t, 0, flowCmd("--default", "budget", "--by", "alice"), "Nothing changed")
	ran(t, 0, []string{"settings", "show"}, "holds no setting", "flows.<policy>.budget: 5, default",
		"flows.<policy>.roles.<role>.tier: as the flow has it, default")

	ran(t, 0, flowCmd("--budget", "7", "--tier", "review=strong", "--by", "alice"), "Changed the limits of flows.standard", "accepted from now on")
	ran(t, 0, flowCmd("--repeat-review", "changes", "--by", "bob"), "Changed")
	ran(t, 0, flowCmd("--budget", "7", "--by", "bob"), "Nothing changed")
	ran(t, 0, flowCmd(), "flows.standard.budget: 7, set by alice at ", "flows.standard.repeat_review: changes, set by bob at ",
		"flows.standard.roles.review.tier: strong, set by alice at ", "flows.standard.base_timeout_minutes: 120, default")
	ran(t, 0, []string{"settings", "show"}, "flows.standard.budget: 7, set by alice at ", "flows.<policy>.budget: 5, default")

	// A refused change writes nothing and names the key.
	ran(t, 1, flowCmd("--conflict-budget", "3", "--budget", "0", "--by", "alice"), "flows.standard.budget")
	ran(t, 1, flowCmd("--budget", "3", "--by", "nobody"), "nobody")
	ran(t, 0, flowCmd(), "flows.standard.budget: 7,", "flows.standard.conflict_budget: 5, default")

	// With the file, also what its flow does not know is refused.
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows: {standard: {flow: draft}}\nroutes: [{policy: standard}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 1, flowCmd("--repeat-review", "changes", "--config", path, "--by", "alice"), "flows.standard.repeat_review: flow draft does not know it")
	// config check says which limits of the store have no effect.
	ran(t, 0, []string{"config", "check", path}, "flows.standard.repeat_review of the store has no effect", "passes all checks")

	ran(t, 0, flowCmd("--default", "budget,roles.review.tier", "--by", "bob"), "Changed")
	ran(t, 0, flowCmd(), "flows.standard.budget: 5, default", "flows.standard.repeat_review: changes, set by bob")
	if n, err := s.InstanceSettingHistory(context.Background(), "flow:standard"); err != nil || len(n) != 3 {
		t.Errorf("changes %+v, %v", n, err)
	}
}

// Not parallel: it sets environment variables.
func TestConfigImportOfFlowLimits(t *testing.T) {
	database(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := "flows:\n  standard:\n    flow: default\n    budget: 3\n    roles:\n      review: {tier: strong}\n  bug:\n    flow: default\n    repeat_review: changes\nroutes: [{policy: standard}]\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ran(t, 1, []string{"config", "check", path}, "flows.standard.budget", "partition config import")
	// One key the store holds already: nothing is imported.
	ran(t, 0, []string{"settings", "flow", "standard", "--budget", "9", "--by", "alice"})
	ran(t, 1, []string{"config", "import", path, "--by", "alice"}, "nothing is imported", "flow:standard",
		"delete only these keys from "+path+": flows.standard.budget, flows.standard.roles.review.tier; then run the import again")
	ran(t, 0, []string{"settings", "flow", "bug"}, "flows.bug.repeat_review: a full review, default")

	database(t)
	ran(t, 0, []string{"config", "import", path, "--by", "alice"},
		`Imported flows.bug: {"repeat_review":"changes"}`, `Imported flows.standard: {"budget":3,"roles":{"review":{"tier":"strong"}}}`,
		"Delete these keys from it: flows.bug.repeat_review, flows.standard.budget, flows.standard.roles.review.tier")
	ran(t, 0, []string{"settings", "flow", "standard"}, "flows.standard.budget: 3, set by alice")
}
