package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GravionLabs/partition/internal/github"
)

// issueHub is issue 7 of o/r as GitHub serves it to a person.
type issueHub struct {
	mu       sync.Mutex
	push     bool
	body     string
	comments []map[string]any
	labels   []map[string]any
	writes   []string
	requests []string
	// shown runs after the first read of the issue.
	shown func(*issueHub)
}

func newIssueHub(t *testing.T) *issueHub {
	h := &issueHub{push: true, body: "Do it.\x1b[2J\u202e"}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	t.Setenv("GH_TOKEN", "gho_secret")
	return h
}

func (h *issueHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer gho_secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	data, _ := io.ReadAll(r.Body)
	var in struct {
		Body   string   `json:"body"`
		Labels []string `json:"labels"`
	}
	_ = json.Unmarshal(data, &in)
	h.requests = append(h.requests, r.Method+" "+r.URL.Path)
	if r.Method != http.MethodGet {
		h.writes = append(h.writes, r.Method+" "+r.URL.Path)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /user":
		answer(map[string]any{"login": "owner"})
	case "GET /repos/o/r":
		answer(map[string]any{"permissions": map[string]any{"push": h.push}})
	case "GET /repos/o/r/issues/7":
		answer(map[string]any{"number": 7, "title": "T", "state": "open", "body": h.body, "labels": h.labels})
		if h.shown != nil {
			h.shown(h)
			h.shown = nil
		}
	case "GET /repos/o/r/issues/7/comments":
		answer(append([]map[string]any{}, h.comments...))
	case "GET /repos/o/r/collaborators/owner/permission":
		answer(map[string]any{"permission": "admin"})
	case "GET /repos/o/r/issues/7/dependencies/blocked_by":
		answer([]any{})
	case "POST /repos/o/r/issues/7/comments":
		h.comments = append(h.comments, map[string]any{"id": 1, "body": in.Body, "author_association": "OWNER",
			"user": map[string]any{"login": "owner"}})
		answer(map[string]any{})
	case "POST /repos/o/r/issues/7/labels":
		for _, l := range in.Labels {
			h.labels = append(h.labels, map[string]any{"name": l})
		}
		answer([]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runIssue(stdin string, args ...string) (int, string) {
	var out bytes.Buffer
	code := issueCommand(args, strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyAsksThenMarks(t *testing.T) {
	h := newIssueHub(t)
	code, out := runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, "label:") || !strings.Contains(out, "mark:") {
		t.Fatalf("check: %d %q", code, out)
	}
	for _, no := range []string{"", "n\n", "\n"} {
		code, out = runIssue(no, "ready", "--label", "ready", "o/r#7")
		if code != 1 || !strings.Contains(out, "Nothing was written.") || len(h.writes) != 0 {
			t.Fatalf("answer %q: %d %q, writes %q", no, code, out, h.writes)
		}
	}
	if !strings.Contains(out, "Title: T") || !strings.Contains(out, `Do it.\u{001B}[2J\u{202E}`) || strings.ContainsAny(out, "\x1b\u202e") {
		t.Errorf("shown = %q", out)
	}
	code, out = runIssue("y\n", "ready", "--label", "ready", "o/r#7")
	if code != 0 || len(h.writes) != 2 {
		t.Fatalf("yes: %d %q, writes %q", code, out, h.writes)
	}
	code, out = runIssue("", "ready", "o/r#7", "--yes", "--label", "ready")
	if code != 0 || len(h.writes) != 2 || !strings.Contains(out, "nothing was changed") {
		t.Fatalf("second run: %d %q, writes %q", code, out, h.writes)
	}
	code, out = runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 0 || !strings.Contains(out, "would be accepted") {
		t.Fatalf("check: %d %q", code, out)
	}
	if strings.Contains(out, "gho_secret") {
		t.Error("the token was printed")
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyCheckLeavesAMarkOfAnAppToTheDispatcher(t *testing.T) {
	h := newIssueHub(t)
	h.body = "Do it."
	h.labels = []map[string]any{{"name": "ready"}}
	sum := sha256.Sum256([]byte(h.body))
	h.comments = []map[string]any{{"id": 1, "body": fmt.Sprintf("<!-- ready: sha256=%x -->", sum),
		"author_association": "NONE", "user": map[string]any{"login": "partition[bot]", "type": "Bot"}}}
	code, out := runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, "may be accepted") || !strings.Contains(out, "only the dispatcher can judge") ||
		strings.Contains(out, "would not be accepted") || len(h.writes) != 0 {
		t.Fatalf("%d %q, writes %q", code, out, h.writes)
	}
}

// missingWarning is what both commands print for an issue without any part.
const missingWarning = "A session that delivers code will miss:\n" +
	"  " + github.MissingCriteria + "\n  " + github.MissingTouches + "\n" +
	"  " + github.MissingTests + "\n  " + github.MissingLevel + "\n"

const wholeIssue = "## Acceptance criteria\n\n1. It works.\n\nTouches: internal/\nTests: the runs themselves\nLevel: low\n"

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyCheckNamesTheMissingPartsAndKeepsItsExitStatus(t *testing.T) {
	h := newIssueHub(t)
	code, out := runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	// The reasons stand first, the missing parts after them.
	if code != 1 || !strings.Contains(out, "would not be accepted") || !strings.HasSuffix(out, missingWarning) ||
		strings.Index(out, "mark:") > strings.Index(out, missingWarning) {
		t.Fatalf("not accepted: %d %q", code, out)
	}
	if code, out = runIssue("", "ready", "--yes", "--label", "ready", "o/r#7"); code != 0 {
		t.Fatalf("mark: %d %q", code, out)
	}
	code, out = runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 0 || !strings.HasSuffix(out, "from --label).\n"+missingWarning) {
		t.Fatalf("accepted: %d %q", code, out)
	}

	h.body, h.comments = wholeIssue, nil
	runIssue("", "ready", "--yes", "--label", "ready", "o/r#7")
	code, out = runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 0 || strings.Contains(out, "will miss") {
		t.Fatalf("whole text: %d %q", code, out)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyShowsTheMissingPartsBeforeItAsks(t *testing.T) {
	h := newIssueHub(t)
	code, out := runIssue("n\n", "ready", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, missingWarning+"Mark this title and text") || len(h.writes) != 0 {
		t.Fatalf("asked: %d %q, writes %q", code, out, h.writes)
	}
	code, out = runIssue("", "ready", "--yes", "--label", "ready", "o/r#7")
	if code != 0 || !strings.Contains(out, missingWarning) || len(h.writes) != 2 {
		t.Fatalf("--yes: %d %q, writes %q", code, out, h.writes)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyHintsAtTheTestsThatTouchesLeavesOut(t *testing.T) {
	const hint = "`Touches:` does not cover these paths of the `Tests:` line:\n  deploy\n  web/src/testing\\u{202E}\n"
	h := newIssueHub(t)
	h.body = wholeIssue + "Tests: `internal/github`, `deploy/`, `web/src/testing\u202e`\n"
	code, out := runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 1 || !strings.HasSuffix(out, hint) || len(h.writes) != 0 {
		t.Fatalf("not accepted: %d %q", code, out)
	}
	code, out = runIssue("n\n", "ready", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, hint+"Mark this title and text") || len(h.writes) != 0 {
		t.Fatalf("asked: %d %q, writes %q", code, out, h.writes)
	}
	// It refuses nothing.
	code, out = runIssue("", "ready", "--yes", "--label", "ready", "o/r#7")
	if code != 0 || !strings.Contains(out, hint) || len(h.writes) != 2 {
		t.Fatalf("--yes: %d %q, writes %q", code, out, h.writes)
	}
	code, out = runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
	if code != 0 || !strings.HasSuffix(out, "from --label).\n"+hint) {
		t.Fatalf("accepted: %d %q", code, out)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyNamesTheWorkflowFilesTheTextReleases(t *testing.T) {
	const says = "The mark releases these workflow files:"
	h := newIssueHub(t)
	h.body = wholeIssue + "Touches: `.github/workflows/ci.yml`, .github/workflows/\u202ex.yml, docs/\n"
	code, out := runIssue("n\n", "ready", "--label", "ready", "o/r#7")
	at, named, asks := strings.Index(out, says), strings.Index(out, "\n  .github/workflows/ci.yml\n  .github/workflows/\\u{202E}x.yml\nMark this title"), strings.Index(out, "[y/N]")
	if code != 1 || at < 0 || named < at || asks < named || len(h.writes) != 0 {
		t.Fatalf("asked: %d %q, writes %q", code, out, h.writes)
	}
	h.body = wholeIssue + "Touches: .github/workflows/\n"
	if code, out = runIssue("", "ready", "--yes", "--label", "ready", "o/r#7"); code != 0 || !strings.Contains(out, "\n  .github/workflows/ (every file in it)\n") {
		t.Fatalf("the folder: %d %q", code, out)
	}
	h.body = wholeIssue + "Touches: .github/\n"
	if _, out = runIssue("n\n", "ready", "--label", "ready", "o/r#7"); strings.Contains(out, says) {
		t.Fatalf("a wider folder: %q", out)
	}
}

// The warnings come from the text that is read already.
// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyAsksTheAPINothingForTheMissingParts(t *testing.T) {
	const (
		issue    = "GET /repos/o/r/issues/7"
		comments = issue + "/comments"
		blockers = issue + "/dependencies/blocked_by"
		parent   = issue + "/parent"
	)
	for _, body := range []string{"Do it.", wholeIssue} {
		h := newIssueHub(t)
		h.body = body
		runIssue("", "ready", "--check", "--label", "ready", "o/r#7")
		if want := []string{issue, comments, blockers, parent}; !slices.Equal(h.requests, want) {
			t.Errorf("--check of %q asked %q, want %q", body, h.requests, want)
		}
		h.requests = nil
		runIssue("n\n", "ready", "--label", "ready", "o/r#7")
		if want := []string{"GET /user", "GET /repos/o/r", issue}; !slices.Equal(h.requests, want) {
			t.Errorf("ready of %q asked %q, want %q", body, h.requests, want)
		}
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyNeedsWriteAccess(t *testing.T) {
	h := newIssueHub(t)
	h.push = false
	code, out := runIssue("", "ready", "--yes", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, "no write access") || len(h.writes) != 0 {
		t.Fatalf("%d %q, writes %q", code, out, h.writes)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyWritesNothingWhenTheTextChanges(t *testing.T) {
	h := newIssueHub(t)
	h.shown = func(h *issueHub) { h.body = "Delete everything." }
	code, out := runIssue("", "ready", "--yes", "--label", "ready", "o/r#7")
	if code != 1 || !strings.Contains(out, "changed since it was shown") || len(h.writes) != 0 {
		t.Fatalf("%d %q, writes %q", code, out, h.writes)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestIssueReadyTakesTheLabelOfTheStore(t *testing.T) {
	h := newIssueHub(t)
	// Without the store the label is a flag, and the command says so.
	t.Setenv(envDatabaseURL, "")
	if code, out := runIssue("", "ready", "--yes", "o/r#7"); code != 1 || !strings.Contains(out, "--label") {
		t.Fatalf("%d %q", code, out)
	}
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--accept-label", "agent:auto", "--by", "alice"})
	code, out := runIssue("", "ready", "--yes", "o/r#7")
	if code != 0 || fmt.Sprint(h.labels) != "[map[name:partition:auto]]" {
		t.Fatalf("%d %q, labels %v", code, out, h.labels)
	}
	// The old name counts until the changeover ends, then only the new one.
	h.labels = []map[string]any{{"name": "agent:auto"}}
	if _, out = runIssue("", "ready", "--check", "o/r#7"); strings.Contains(out, "is missing") {
		t.Fatalf("%q", out)
	}
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--old-labels-ended", "--by", "alice"})
	if _, out = runIssue("", "ready", "--check", "o/r#7"); !strings.Contains(out, `"partition:auto" is missing`) {
		t.Fatalf("%q", out)
	}
	if code, out = runIssue("", "ready", "o/other#7"); code != 1 || !strings.Contains(out, "not in the store") {
		t.Fatalf("%d %q", code, out)
	}
}

// Not parallel: it sets environment variables.
func TestPersonTokenComesFromGh(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho gho_from_gh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if token, err := personToken(t.Context()); err != nil || token != "gho_from_gh" {
		t.Errorf("token = %q, %v", token, err)
	}
}

func TestIssueUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"close"}, {"ready"}, {"ready", "o/r#7", "o/r#8"}, {"ready", "--check", "--yes", "o/r#7"}} {
		if code, _ := runIssue("", args...); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
}

func TestIssueReadyRefusesATask(t *testing.T) {
	t.Parallel()
	if code, out := runIssue("", "ready", "o/r#task-7"); code != 1 || !strings.Contains(out, "is a task, not an issue") {
		t.Errorf("exit %d: %s", code, out)
	}
}
