package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestTaskTriageStartsOneTriageOfAnOpenIssue(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	t.Setenv("GH_TOKEN", "gho_secret")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues/5":
			fmt.Fprint(w, `{"number":5,"title":"It breaks","body":"The text","state":"open"}`)
		case "/repos/o/r/issues":
			fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()

	command := func(code int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if got := run(args, &stdout, &stderr); got != code {
			t.Fatalf("%v: %d %q %q", args, got, stdout.String(), stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	command(2, "task", "triage", "owner")
	command(2, "task", "triage", "owner", "o/r#task-1")
	if out := command(2, "task", "start", "triage", "o/r"); !strings.Contains(out, "partition task triage") {
		t.Errorf("task start: %q", out)
	}
	if out := command(1, "task", "triage", "owner", "o/r#5"); !strings.Contains(out, "does not hold it") {
		t.Errorf("unknown repository: %q", out)
	}
	command(0, "user", "create", "owner")
	command(0, "settings", "repo", "add", "o/r", "--base", "main", "--user", "owner", "--by", "owner")
	if out := command(1, "task", "triage", "owner", "o/r#5"); !strings.Contains(out, "switched off") {
		t.Errorf("switched off: %q", out)
	}
	command(0, "user", "grant", "owner", "o/r")
	command(0, "settings", "repo", "on", "o/r", "--by", "owner")
	if out := command(0, "task", "triage", "owner", "o/r#5"); !strings.Contains(out, "of kind triage") {
		t.Errorf("start: %q", out)
	}
	if out := command(1, "task", "triage", "owner", "o/r#5"); !strings.Contains(out, "had its triage already") {
		t.Errorf("again: %q", out)
	}
	// The limits of its session are settings.
	command(0, "settings", "task", "triage", "--max-cost-usd", "0.1", "--time-limit-seconds", "60", "--by", "owner")
	out := command(0, "settings", "task", "triage")
	for _, part := range []string{"tasks.triage.max_cost_usd: 0.1, set by owner", "tasks.triage.time_limit_seconds: 60, set by owner", "tasks.triage.tier: standard, default"} {
		if !strings.Contains(out, part) {
			t.Errorf("no %q in %q", part, out)
		}
	}
	if strings.Contains(out, "budget") {
		t.Errorf("a triage has no budget: %q", out)
	}
	if out := command(1, "settings", "task", "answer", "--max-cost-usd", "1", "--by", "owner"); !strings.Contains(out, "only the kind triage") {
		t.Errorf("another kind: %q", out)
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var input string
	var tasks int
	if err := pool.QueryRow(ctx, `SELECT min(payload->>'input'), count(*) FROM events WHERE type = 'task.requested'`).Scan(&input, &tasks); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || !strings.Contains(input, "The text") {
		t.Errorf("%d tasks, input %q", tasks, input)
	}
}
