package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// revertHub is issue 7 of o/r, merged with pull request 12.
type revertHub struct {
	mu       sync.Mutex
	conflict bool
	writes   []string
	pulls    []map[string]any
	comments []map[string]any
	// labels are those of the issue beside ready.
	labels []string
}

func (h *revertHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	data, _ := io.ReadAll(r.Body)
	var in struct {
		Body  string `json:"body"`
		Query string `json:"query"`
		Vars  struct {
			Body string `json:"body"`
		} `json:"variables"`
	}
	_ = json.Unmarshal(data, &in)
	if r.Method != http.MethodGet && r.URL.Path != "/graphql" {
		h.writes = append(h.writes, r.Method+" "+r.URL.Path)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /user":
		answer(map[string]any{"login": "owner"})
	case "GET /repos/o/r":
		answer(map[string]any{"permissions": map[string]any{"push": true}})
	case "POST /graphql":
		if !strings.HasPrefix(in.Query, "mutation") {
			answer(map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
				"id": "PR_12", "title": "feat: x", "state": "MERGED", "merged": true, "mergedAt": "2030-01-02T10:00:00Z",
				"baseRefName": "main", "mergeCommit": map[string]any{"oid": "abc123"}}}}})
			return
		}
		if h.conflict {
			answer(map[string]any{"errors": []any{map[string]any{"message": "conflict"}}})
			return
		}
		h.writes = append(h.writes, "revert")
		h.pulls = append(h.pulls, map[string]any{"number": 20, "state": "open", "body": in.Vars.Body, "html_url": "u/20",
			"head": map[string]any{"ref": "revert-12-x", "repo": map[string]any{"full_name": "o/r"}}, "base": map[string]any{"ref": "main"}})
		answer(map[string]any{"data": map[string]any{"revertPullRequest": map[string]any{
			"revertPullRequest": map[string]any{"number": 20, "url": "u/20"}}}})
	case "GET /repos/o/r/pulls":
		answer(append([]map[string]any{}, h.pulls...))
	case "GET /repos/o/r/pulls/20":
		answer(h.pulls[0])
	case "GET /repos/o/r/compare/abc123...main", "GET /repos/o/r/pulls/12/files":
		if strings.Contains(r.URL.Path, "compare") {
			answer(map[string]any{"files": []any{map[string]any{"filename": "a.go"}}})
		} else {
			answer([]any{map[string]any{"filename": "a.go"}})
		}
	case "GET /repos/o/r/issues/7":
		labels := []any{map[string]any{"name": "ready"}}
		for _, l := range h.labels {
			labels = append(labels, map[string]any{"name": l})
		}
		answer(map[string]any{"number": 7, "state": "closed", "labels": labels})
	case "GET /repos/o/r/issues/7/comments":
		answer(append([]map[string]any{}, h.comments...))
	case "POST /repos/o/r/issues/7/comments":
		h.comments = append(h.comments, map[string]any{"body": in.Body})
		answer(map[string]any{})
	case "PATCH /repos/o/r/issues/7", "DELETE /repos/o/r/issues/7/labels/ready",
		"DELETE /repos/o/r/issues/7/labels/agent:auto", "DELETE /repos/o/r/issues/7/labels/partition:auto":
		answer(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func runRevert(stdin string, args ...string) (int, string) {
	var out bytes.Buffer
	code := revertCommand(args, strings.NewReader(stdin), &out, &out)
	return code, out.String()
}

func TestItemRevertChecksItsArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{}, {"o/r#7"}, {"--reason", " ", "o/r#7"}, {"--reason", "x"}, {"--reason", "x", "o/r#7", "o/r#8"}} {
		if code, out := runRevert("", args...); code != 2 || !strings.Contains(out, "usage") {
			t.Errorf("%q: %d %q", args, code, out)
		}
	}
	if code, out := runRevert("", "--reason", "x", "o/r#task-1"); code != 1 || !strings.Contains(out, "task") {
		t.Errorf("task: %d %q", code, out)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestItemRevertAsksOpensAndFindsItAgain(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	t.Setenv("GH_TOKEN", "gho_secret")
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := &revertHub{}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })

	if code, out := runRevert("", "--reason", "broken", "o/r#7"); code != 1 || !strings.Contains(out, "no merged pull request") {
		t.Fatalf("without a merge: %d %q", code, out)
	}
	item := store.ItemRef{Repo: "o/r", Number: 7}
	if _, _, err := s.AppendEvent(ctx, store.NewEvent{Source: events.SourceGitHub, Key: events.MergedKey("o/r", 12),
		Type: events.PullMerged, Item: &item, Payload: []byte(`{"pull":12}`)}); err != nil {
		t.Fatal(err)
	}

	code, out := runRevert("n\n", "--reason", "broken", "o/r#7")
	if code != 1 || len(h.writes) != 0 || !strings.Contains(out, "Nothing was written.") {
		t.Fatalf("no: %d %q, writes %q", code, out, h.writes)
	}
	for _, want := range []string{"#12: feat: x", "abc123", "2030-01-02T10:00:00Z"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
	h.conflict = true
	code, out = runRevert("", "--reason", "broken", "--yes", "o/r#7")
	if code != 1 || len(h.writes) != 0 || !strings.Contains(out, "  a.go") {
		t.Fatalf("conflict: %d %q, writes %q", code, out, h.writes)
	}
	h.conflict = false
	code, out = runRevert("y\n", "o/r#7", "--reason", "broken")
	want := []string{"revert", "DELETE /repos/o/r/issues/7/labels/ready", "PATCH /repos/o/r/issues/7", "POST /repos/o/r/issues/7/comments"}
	if code != 0 || !slices.Equal(h.writes, want) {
		t.Fatalf("yes: %d %q, writes %q", code, out, h.writes)
	}
	if strings.Contains(out, "gho_secret") {
		t.Errorf("the token is printed: %q", out)
	}
	code, out = runRevert("", "--reason", "broken", "o/r#7")
	if code != 0 || !strings.Contains(out, "open already: u/20") || len(h.writes) != len(want) {
		t.Fatalf("second call: %d %q, writes %q", code, out, h.writes)
	}
	recorded, err := s.EventByKey(ctx, store.SourceDispatcher, events.RevertedKey(item, 20))
	if err != nil || recorded == nil {
		t.Fatalf("item.reverted: %v, %v", recorded, err)
	}
}

// An issue that keeps either name of the accept label stays accepted (#582).
// Not parallel: it sets environment variables and the address of GitHub.
func TestItemRevertTakesOffBothNamesOfTheAcceptLabel(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "labels", "--accept", "agent:auto", "--by", "alice"})
	t.Setenv("GH_TOKEN", "gho_secret")
	ctx := context.Background()
	pool, err := store.Connect(ctx, os.Getenv(envDatabaseURL))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := &revertHub{labels: []string{"agent:auto", "partition:auto"}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	githubAPIURL = server.URL
	t.Cleanup(func() { githubAPIURL = "" })
	item := store.ItemRef{Repo: "o/r", Number: 7}
	if _, _, err := s.AppendEvent(ctx, store.NewEvent{Source: events.SourceGitHub, Key: events.MergedKey("o/r", 12),
		Type: events.PullMerged, Item: &item, Payload: []byte(`{"pull":12}`)}); err != nil {
		t.Fatal(err)
	}
	if code, out := runRevert("", "--reason", "broken", "--yes", "o/r#7"); code != 0 {
		t.Fatalf("%d %q", code, out)
	}
	for _, name := range []string{"partition:auto", "agent:auto", "ready"} {
		if !slices.Contains(h.writes, "DELETE /repos/o/r/issues/7/labels/"+name) {
			t.Errorf("%s stays: %q", name, h.writes)
		}
	}
}
