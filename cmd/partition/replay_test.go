package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// replaySet writes a set of o/r with these numbers and commits.
func replaySet(t *testing.T, repo string, issues ...string) string {
	t.Helper()
	content := "name: first\nrepository: " + repo + "\nissues:\n"
	for _, issue := range issues {
		number, commit, _ := strings.Cut(issue, " ")
		content += "  - {number: " + number + ", commit: " + commit + "}\n"
	}
	path := filepath.Join(t.TempDir(), "set.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// replayHub serves the issues and the commit of a replay check over newCheckHub.
func replayHub(t *testing.T) *checkHub {
	h := newCheckHub(t)
	sha := strings.Repeat("a", 40)
	h.extra = map[string]any{
		"/repos/o/r/issues/1":       map[string]any{"number": 1, "state": "closed"},
		"/repos/o/r/issues/2":       map[string]any{"number": 2, "state": "open"},
		"/repos/o/r/issues/3":       map[string]any{"number": 3, "state": "closed", "pull_request": map[string]any{}},
		"/repos/o/r/commits/" + sha: map[string]any{"sha": sha, "commit": map[string]any{"committer": map[string]any{"date": "2026-01-01T00:00:00Z"}}},
	}
	return h
}

func TestReplayCheckArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"replay"}, {"replay", "other", "x"}, {"replay", "start", "x"}, {"replay", "check"}, {"replay", "check", "a", "b"}, {"replay", "check", "--other", "a"},
	} {
		ran(t, 2, args, "partition")
	}
	ran(t, 1, []string{"replay", "check", "nowhere.yaml"}, "replay set")
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestReplayCheck(t *testing.T) {
	s := database(t)
	h := replayHub(t)
	config, _, _ := appConfig(t)
	sha := strings.Repeat("a", 40)
	good := replaySet(t, "O/R", "1 "+sha)
	check := func(code int, set string, want ...string) {
		t.Helper()
		ran(t, code, []string{"replay", "check", "--config", config, set}, want...)
	}

	check(1, good, "partition does not have the repository O/R")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	check(1, good, "o/r is not marked as a sandbox")
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "on", "--by", "alice"})
	if len(h.calls) != 0 {
		t.Errorf("GitHub was asked about a repository that is refused: %v", h.calls)
	}

	before, err := s.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	events := countEvents(t, s)
	check(0, good, "The set first can be delivered again: 1 issues of O/R.")
	missing := strings.Repeat("b", 40)
	check(1, replaySet(t, "o/r", "2 "+sha, "3 "+sha, "4 "+missing, "1 "+missing),
		"#2: the issue is open", "#3: it is a pull request", "#4: the repository has no such issue",
		"#4: the repository has no commit "+missing, "#1: the repository has no commit "+missing)
	// The app of the environment needs no file.
	ran(t, 1, []string{"replay", "check", good}, "the GitHub App cannot be loaded")
	_, keyFile, _ := appConfig(t)
	t.Setenv("PARTITION_GITHUB_APP_ID", "1")
	t.Setenv("PARTITION_GITHUB_APP_KEY_FILE", keyFile)
	ran(t, 0, []string{"replay", "check", good}, "can be delivered again")

	// Only the tokens to read are asked for with a write.
	for _, call := range h.calls {
		if !strings.HasPrefix(call, "GET ") && call != "POST /app/installations/5/access_tokens" {
			t.Errorf("a write: %s", call)
		}
	}
	after, err := s.Settings(context.Background())
	if err != nil || fmt.Sprint(before) != fmt.Sprint(after) || countEvents(t, s) != events {
		t.Errorf("the store changed: %v", err)
	}

	h.refuse["/repos/o/r/issues/1"] = true
	check(1, good, "HTTP "+fmt.Sprint(http.StatusInternalServerError))
	h.refuse = map[string]bool{"/repos/o/r/commits/" + sha: true}
	check(1, good, "HTTP 500")

	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "off", "--by", "alice"})
	check(1, good, "not marked as a sandbox")
}

// Not parallel: it sets environment variables.
func TestASandboxIsMarkedByOnOrOff(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	sandbox := func(want bool) {
		t.Helper()
		file, err := storedFile()
		if err != nil || len(file.Repos) != 1 || file.Repos[0].Sandbox != want {
			t.Errorf("%+v %v, want sandbox %v", file, err, want)
		}
	}
	sandbox(false)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "on", "--by", "alice"})
	sandbox(true)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--close-issues", "--by", "alice"})
	sandbox(true)
	for _, value := range []string{"yes", "true", ""} {
		ran(t, 2, []string{"settings", "repo", "set", "o/r", "--sandbox=" + value, "--by", "alice"}, "is on or off")
	}
	sandbox(true)
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--sandbox", "off", "--by", "alice"})
	sandbox(false)
}

// countEvents is how many events the log of s holds.
func countEvents(t *testing.T, s *store.Store) int {
	t.Helper()
	found, _, err := s.ViewerEvents(context.Background(), 0, time.Time{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}
