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

// Not parallel: it sets environment variables and the address of GitHub.
func TestTaskStartBreakdownReadsAnOpenFeature(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	t.Setenv("GH_TOKEN", "gho_secret")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues/5":
			fmt.Fprint(w, `{"number":5,"title":"[Feature] big","body":"The text","state":"open"}`)
		case "/repos/o/r/issues/5/sub_issues":
			fmt.Fprint(w, `[{"number":8,"title":"A part","state":"open"}]`)
		case "/repos/o/r/issues/6":
			fmt.Fprint(w, `{"number":6,"title":"[Feature] old","state":"closed"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()

	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"breakdown", "o/r"}, {"observe", "o/r", "--issue", "5"}} {
		if code := run(append([]string{"task", "start"}, args...), &stdout, &stderr); code != 2 {
			t.Errorf("%v: %d %q", args, code, stderr.String())
		}
	}
	stderr.Reset()
	if code := run([]string{"task", "start", "breakdown", "o/r", "--issue", "6"}, &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "o/r#6: the issue is closed") {
		t.Errorf("closed: %d %q", code, stderr.String())
	}
	if code := run([]string{"task", "start", "breakdown", "o/r", "--issue", "5"}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), "of kind breakdown") {
		t.Fatalf("%d %q %q", code, stdout.String(), stderr.String())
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
	if tasks != 1 || !strings.Contains(input, "The text") || !strings.Contains(input, `#8 (open) "A part"`) {
		t.Errorf("%d tasks, input %q", tasks, input)
	}
}
