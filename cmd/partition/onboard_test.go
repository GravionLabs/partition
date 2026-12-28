package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

// Not parallel: it sets environment variables and the address of GitHub.
func TestTaskStartOnboardGivesTheSessionWhatTheCheckSays(t *testing.T) {
	s := database(t)
	t.Setenv("GH_TOKEN", "gho_secret")
	var agents string
	labels := []any{}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var answer any
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("%s %s", r.Method, r.URL.Path)
		case r.URL.Path == "/repos/o/r/git/ref/heads/main":
			answer = map[string]any{"object": map[string]any{"sha": strings.Repeat("a", 40)}}
		case r.URL.Path == "/repos/o/r/labels":
			answer = labels
		case r.URL.Path == "/repos/o/r/contents/AGENTS.md" && agents != "":
			answer = map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(agents))}
		}
		if answer == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()

	ran(t, 1, []string{"task", "start", "onboard", "o/r"}, "the store does not hold it")
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})

	// AGENTS.md is missing: the task starts, also of a repository that is off.
	ran(t, 0, []string{"task", "start", "onboard", "o/r"}, "Started o/r#task-1 of kind onboard")
	all, err := s.EventsAfter(t.Context(), store.ItemRef{Repo: "o/r", Kind: store.KindTask, Number: 1}, 0)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	var request struct {
		Input string   `json:"input"`
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal(all[0].Payload, &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Lines) != 4 || !strings.Contains(request.Input, "create the label ready") {
		t.Errorf("%q\n%s", request.Lines, request.Input)
	}

	// Nothing but labels is missing: a person is told, and no task starts.
	agents = "The gate is `make`.\n"
	ran(t, 0, []string{"task", "start", "onboard", "o/r", "--cause", "again"}, "no task was started", "create the label ready")
	var out, errs bytes.Buffer
	if run([]string{"task", "show", "o/r#task-2"}, &out, &errs) == 0 {
		t.Errorf("a second task: %s", out.String())
	}
}

func TestTaskStartOnboardChecksItsArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"task", "start", "onboard", "o/r", "o/s"},
		{"task", "start", "onboard", "o/r", "--since", "2026-12-01"},
		{"task", "start", "onboard", "o/r", "--issue", "3"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}
