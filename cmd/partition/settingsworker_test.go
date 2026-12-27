package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsWorkerCommandsCheckTheirArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for _, args := range [][]string{
		{"settings", "worker"}, {"settings", "worker", "a"}, {"settings", "worker", "a", "b", "f"},
		{"settings", "worker", "a", "b", "--by", "a"}, {"settings", "worker", "a", "b", "--clear"},
		{"settings", "worker", "a", "b", "f", "--clear", "--by", "a"},
		{"settings", "worker-defaults", "f"}, {"settings", "worker-defaults", "--clear"},
		{"settings", "worker-defaults", "a", "f", "--by", "a"},
	} {
		ran(t, 2, args, "usage:")
	}
}

func TestSettingsWorkerCommands(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"token", "create", "alice", "laptop"})
	file := func(text string) string {
		path := filepath.Join(t.TempDir(), "w.yaml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	events := func() (n int) {
		t.Helper()
		settings, err := s.ChangedSettings(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, set := range settings {
			if set.By != "alice" || set.Revision == 0 {
				t.Errorf("%+v", set)
			}
		}
		return len(settings)
	}

	ran(t, 0, []string{"settings", "worker-defaults"}, "holds no settings of the workers")
	ran(t, 0, []string{"settings", "worker-defaults", "--clear", "--by", "alice"}, "Nothing changed")
	ran(t, 1, []string{"settings", "worker-defaults", file("shares: []\n"), "--by", "alice"}, "not a default")
	ran(t, 1, []string{"settings", "worker", "alice", "laptop", file("tags: [a]\n"), "--by", "alice"}, "tags")
	ran(t, 1, []string{"settings", "worker", "alice", "other", "--clear", "--by", "alice"}, "there is no worker")
	ran(t, 1, []string{"settings", "worker", "alice", "laptop", file("slots: 1\n"), "--by", "bob"}, `user "bob"`)
	ran(t, 1, []string{"settings", "worker-defaults", file("tiers: {claude: {standard: {args: [x]}}}\n"), "--by", "alice"}, "args")
	ran(t, 1, []string{"settings", "worker-defaults", file("harnesses: [{harness: claude, command: x}]\n"), "--by", "alice"}, "harnesses")
	if n := events(); n != 0 {
		t.Fatalf("%d settings after refusals", n)
	}

	defaults := file("slots: 2\ntime_limit: 30m\n")
	ran(t, 0, []string{"settings", "worker-defaults", defaults, "--by", "alice"}, "Set the settings of the workers")
	ran(t, 0, []string{"settings", "worker-defaults", defaults, "--by", "alice"}, "Nothing changed")
	ran(t, 0, []string{"settings", "worker-defaults"}, "slots: 2\ntime_limit: 30m\n")
	own := file("shares:\n  - {repo: acme/shop, slots: 1}\nlend: false\n")
	ran(t, 0, []string{"settings", "worker", "alice", "laptop", own, "--by", "alice"}, "Set the settings of alice/laptop")
	ran(t, 0, []string{"settings", "worker", "alice", "laptop"}, "repo: acme/shop", "lend: false")
	tiered := file("tiers: {claude: {standard: {model: opus, effort: high}}}\n")
	ran(t, 0, []string{"settings", "worker", "alice", "laptop", tiered, "--by", "alice"}, "Set the settings of alice/laptop")
	ran(t, 0, []string{"settings", "worker", "alice", "laptop"}, "claude:", "standard:", "model: opus", "effort: high")
	ran(t, 0, []string{"settings", "show"}, "worker_defaults:", "alice/laptop worker:")
	if n := events(); n != 2 {
		t.Errorf("%d settings", n)
	}
	ran(t, 0, []string{"settings", "worker", "alice", "laptop", "--clear", "--by", "alice"}, "Removed the settings of alice/laptop")
	ran(t, 0, []string{"settings", "worker", "alice", "laptop"}, "holds no settings of alice/laptop")
}
