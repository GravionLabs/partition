package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayStartArguments(t *testing.T) {
	t.Parallel()
	args := func(limit, name string) []string {
		return []string{"replay", "start", "set.yaml", "--config", "c", "--name", name, "--cost-limit", limit, "--by", "alice"}
	}
	for _, limit := range []string{"0", "-1", "10.5", "NaN", "Inf", "ten"} {
		ran(t, 2, args(limit, "a"), "--cost-limit is above 0 and at most 10 USD")
	}
	for _, name := range []string{"A", "a/b", "a..b", "-a", strings.Repeat("a", 41)} {
		ran(t, 2, args("1", name), "--name has at most 40")
	}
	// The cost limit is required.
	ran(t, 2, []string{"replay", "start", "set.yaml", "--config", "c", "--name", "a", "--by", "alice"}, "usage")
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestReplayStart(t *testing.T) {
	s := database(t)
	h := replayHub(t)
	config, _, _ := appConfig(t)
	sha := strings.Repeat("a", 40)
	h.extra["/repos/o/r/issues/1"] = map[string]any{"number": 1, "state": "closed", "title": "Add x", "body": "do x"}
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	ran(t, 0, []string{"user", "grant", "alice", "o/r"})
	ran(t, 0, []string{"settings", "repo", "on", "o/r", "--by", "alice"})
	start := func(code int, set, name string, want ...string) {
		t.Helper()
		ran(t, code, []string{"replay", "start", set, "--config", config, "--name", name, "--cost-limit", "10", "--by", "alice"}, want...)
	}
	good := replaySet(t, "o/r", "1 "+sha)

	start(1, good, "one", "o/r is not marked as a sandbox")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "on", "--by", "alice"})
	start(1, replaySet(t, "o/r", "2 "+sha), "one", "#2: the issue is open")
	if run, _, err := s.RunningReplay(context.Background()); err != nil || run != nil {
		t.Fatalf("a refused start left %+v, %v", run, err)
	}

	ran(t, 0, []string{"settings", "repo", "off", "o/r", "--by", "alice"})
	start(1, good, "one", "o/r is switched off")
	ran(t, 0, []string{"settings", "repo", "on", "o/r", "--by", "alice"})
	// Without a github section the environment names the app.
	keyFile := ""
	config, keyFile = configWithoutApp(t)
	start(1, good, "one", "the GitHub App cannot be loaded")
	t.Setenv("PARTITION_GITHUB_APP_ID", "1")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", keyFile)
	start(0, good, "one", "The replay run one of the set first is started")
	run, items, err := s.RunningReplay(context.Background())
	if err != nil || run == nil || len(items) != 1 {
		t.Fatalf("%+v %+v %v", run, items, err)
	}
	if run.Repo != "o/r" || run.Set != "first" || run.LimitUSD != 10 || run.StartedBy != "alice" || len(run.ConfigSHA256) != 64 {
		t.Errorf("run %+v", run)
	}
	i := items[0]
	if i.Title != "Add x" || i.Body != "do x" || i.Commit != sha || i.FlowName != "default" || i.FlowVersion == 0 ||
		!strings.Contains(string(i.Policy), `"base": "partition/replay-one-1"`) || !strings.Contains(string(i.Policy), `"user": "alice"`) {
		t.Errorf("item %+v %s", i, i.Policy)
	}
	start(1, good, "one", "a replay run has the name one already")
	start(1, good, "two", "the replay run one is running")
}

// configWithoutApp is the file of appConfig without its github section, and a
// key file for the environment.
func configWithoutApp(t *testing.T) (config, keyFile string) {
	t.Helper()
	full, keyFile, _ := appConfig(t)
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(data), "flows:\n")
	if !found {
		t.Fatalf("no flows in %s", data)
	}
	config = filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(config, []byte("flows:\n"+rest), 0o600); err != nil {
		t.Fatal(err)
	}
	return config, keyFile
}

// Not parallel: it sets environment variables.
func TestReplayAppOfTheEnvironmentWithAFileWithoutGitHub(t *testing.T) {
	t.Setenv("PARTITION_GITHUB_APP_ID", "")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", "")
	config, keyFile := configWithoutApp(t)
	if _, err := replayApp(config); err == nil || !strings.Contains(err.Error(), "the GitHub App cannot be loaded") ||
		strings.Contains(err.Error(), "replay check") {
		t.Errorf("without an app: %v", err)
	}
	t.Setenv("PARTITION_GITHUB_APP_ID", "1")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", keyFile)
	if _, err := replayApp(config); err != nil {
		t.Errorf("with the app of the environment: %v", err)
	}
}
