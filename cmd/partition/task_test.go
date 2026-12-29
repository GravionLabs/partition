package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// Not parallel: it sets environment variables.
func TestTaskStartStartsOneTaskPerCause(t *testing.T) {
	t.Setenv(envDatabaseURL, storetest.NewMigratedDatabase(t, store.Migrate))
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	start := []string{"task", "start", "red-base", "o/r", "--cause", "red-abc"}
	if out := cmd(0, start...); !strings.Contains(out, "Started o/r#task-1 of kind red-base") {
		t.Errorf("first: %q", out)
	}
	if out := cmd(0, start...); !strings.Contains(out, "o/r#task-1 is that task already") {
		t.Errorf("second: %q", out)
	}
	if out := cmd(0, "task", "start", "--cause=other", "red-base", "o/r"); !strings.Contains(out, "o/r#task-2") {
		t.Errorf("other cause: %q", out)
	}
	if out := cmd(0, "task", "start", "red-base", "o/r"); !strings.Contains(out, "o/r#task-1 is that task already") {
		t.Errorf("without a cause: %q", out)
	}
	if out := cmd(1, "task", "start", "default", "o/r"); !strings.Contains(out, "no kind of task") {
		t.Errorf("a flow of issues: %q", out)
	}
}

func TestTaskStartChecksItsArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"task"}, {"task", "stop"}, {"task", "start", "red-base"}, {"task", "start", "red-base", "no-repo"},
		{"task", "start", "red-base", "o/r", "more"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), taskUsage) {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}

func TestStatusListsTasksApartFromTheItems(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	task := func(number int, step string) protocol.ReadTask {
		return protocol.ReadTask{Repo: "o/r", Number: number, Kind: "red-base", Step: step}
	}
	running, waiting, failed := task(1, "running"), task(2, "running"), task(3, "failed")
	running.Lease = &protocol.ReadLease{User: "owner", Worker: "mac", Since: now.Add(-time.Minute)}
	waiting.Waiting = &protocol.ReadWaitingJob{Role: "red-base", Since: now, Reason: protocol.WaitNoFreeSlot}
	failed.Reason = "the session ended failed"
	state := protocol.ReadState{ReadAt: now, Tasks: []protocol.ReadTask{
		running, waiting, failed, task(4, "done"), task(5, "dropped"),
		{Repo: "other/repo", Number: 6, Kind: "red-base", Step: "running"},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, onlyRepo(state, "o/r")); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Waiting (0)", "Tasks (3)",
		"o/r#task-1", "red-base", "runs on owner/mac",
		"o/r#task-2", "red-base session waits for a worker", "no_free_slot",
		"o/r#task-3", "failed", "the session ended failed",
		"Done tasks: 1, dropped: 1", "Merged items: 0")
	if strings.Contains(out.String(), "other/repo") {
		t.Errorf("output:\n%s", out.String())
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestTaskStartAcceptanceSaysWhatWasMergedAndWhoIsMissing(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(0, "user", "create", "owner")
	cmd(0, "user", "grant", "owner", "o/r")
	cmd(0, "token", "create", "owner", "mac")

	ctx := context.Background()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// appendAt writes the merge of an item, days before now.
	appendAt := func(days, number int, title, commit string) {
		t.Helper()
		at := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		s, err := store.New(pool, store.Options{Now: func() time.Time { return at }})
		if err != nil {
			t.Fatal(err)
		}
		ref := store.ItemRef{Repo: "o/r", Number: number}
		for typ, payload := range map[string]string{
			events.ItemAccepted: fmt.Sprintf(`{"number":%d,"title":%q}`, number, title),
			flow.EventMergeDone: fmt.Sprintf(`{"pull":%d,"commit":%q}`, number+100, commit),
		} {
			if _, _, err := s.AppendEvent(ctx, store.NewEvent{
				Source: store.SourceDispatcher, Key: fmt.Sprintf("%s/%d", typ, number), Type: typ, Item: &ref,
				Payload: json.RawMessage(payload),
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	commit := strings.Repeat("ab", 20)
	appendAt(30, 1, "ancient", strings.Repeat("1", 40))
	appendAt(3, 2, "recent", commit)
	appendAt(1, 3, "newest", strings.Repeat("3", 40))

	// input is what the last task was given.
	input := func() (string, []string) {
		t.Helper()
		var text string
		var needs []string
		if err := pool.QueryRow(ctx, `SELECT coalesce(payload->>'input', ''),
			ARRAY(SELECT jsonb_array_elements_text(coalesce(payload->'needs', '[]')))
			FROM events WHERE type = 'task.requested' ORDER BY position DESC LIMIT 1`).Scan(&text, &needs); err != nil {
			t.Fatal(err)
		}
		return text, needs
	}
	has := func(text string, titles ...string) {
		t.Helper()
		for _, title := range []string{"ancient", "recent", "newest"} {
			if strings.Contains(text, title) != slices.Contains(titles, title) {
				t.Errorf("items of %q: want %v", text, titles)
				return
			}
		}
	}

	out := cmd(0, "task", "start", "acceptance", "o/r", "--needs", "browser", "--needs=browser", "--needs", "gpu")
	if !strings.Contains(out, "of kind acceptance") || !strings.Contains(out, "has the tags browser, gpu: the task waits") {
		t.Errorf("without a matching worker: %q", out)
	}
	text, needs := input()
	has(text, "recent", "newest")
	if !slices.Equal(needs, []string{"browser", "gpu"}) || !strings.Contains(text, `#2 "recent" (pull request #102)`) {
		t.Errorf("needs %v, input %q", needs, text)
	}

	cmd(0, "task", "start", "acceptance", "o/r", "--cause", "a", "--since", time.Now().Add(-40*24*time.Hour).UTC().Format(time.RFC3339))
	text, _ = input()
	has(text, "ancient", "recent", "newest")

	if _, err := pool.Exec(ctx, `UPDATE workers SET tags = '{browser,gpu}'`); err != nil {
		t.Fatal(err)
	}
	out = cmd(0, "task", "start", "acceptance", "o/r", "--cause", "b", "--needs", "browser")
	if strings.Contains(out, "waits") {
		t.Errorf("with a matching worker: %q", out)
	}

	t.Setenv("GH_TOKEN", "gho_secret")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/commits/abababa" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"sha":%q,"commit":{"committer":{"date":%q}}}`, commit,
			time.Now().Add(-4*24*time.Hour).UTC().Format(time.RFC3339))
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()
	cmd(0, "task", "start", "acceptance", "o/r", "--cause", "c", "--since", "abababa")
	text, _ = input()
	has(text, "newest")
	if out := cmd(1, "task", "start", "acceptance", "o/r", "--since", "fffffff"); !strings.Contains(out, "--since fffffff") ||
		strings.Contains(out, "gho_secret") {
		t.Errorf("unknown commit: %q", out)
	}
}

func TestTaskStartChecksSinceAndNeeds(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"task", "start", "red-base", "o/r", "--since", "2026-12-01"},
		{"task", "start", "acceptance", "o/r", "--since", "yesterday"},
		{"task", "start", "acceptance", "o/r", "--needs", " "},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stderr.Len() == 0 {
			t.Errorf("partition %v = %d, %q", args, code, stderr.String())
		}
	}
}

// Not parallel: it sets environment variables.
func TestAnObservationByHandTakesThePeriodOfItsRhythm(t *testing.T) {
	database(t)
	ran(t, 0, []string{"settings", "repo", "add", "o/r", "--base", "main", "--user", "alice", "--by", "alice"})
	ran(t, 0, []string{"settings", "repo", "set", "o/r", "--observe-every", "2w", "--observe-at", "02:00",
		"--observe-time-zone", "UTC", "--by", "alice"})
	ran(t, 0, []string{"task", "start", "observe", "o/r"}, "Started o/r#task-1")
	pool, err := store.Connect(context.Background(), os.Getenv(envDatabaseURL))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var input, from string
	if err := pool.QueryRow(context.Background(),
		`SELECT payload->>'input' FROM events WHERE type = 'task.requested'`).Scan(&input); err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(input, "from ")
	from, _, _ = strings.Cut(after, " ")
	since, err := time.Parse(time.RFC3339, from)
	if err != nil || time.Since(since.Add(14*24*time.Hour)).Abs() > time.Hour {
		t.Errorf("the period starts at %q, want 14 days ago: %v", from, err)
	}
}

// Not parallel: it sets environment variables.
func TestTaskStartObserveAndShow(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	cmd(2, "task", "start", "observe", "o/r", "--since", "4f2a9c1")
	cmd(2, "task", "start", "red-base", "o/r", "--allow-cost")
	if out := cmd(0, "task", "start", "observe", "o/r", "--since", "2026-12-01"); !strings.Contains(out, "Started o/r#task-1 of kind observe") {
		t.Errorf("first: %q", out)
	}
	// Without --since it takes the period itself, so only the open one refuses.
	if out := cmd(1, "task", "start", "observe", "o/r"); !strings.Contains(out, "still observes") {
		t.Errorf("without --since: %q", out)
	}
	if out := cmd(1, "task", "start", "observe", "o/r", "--since", "2026-12-01", "--allow-cost"); !strings.Contains(out, "still observes") ||
		!strings.Contains(out, "not before ") {
		t.Errorf("second: %q", out)
	}
	if out := cmd(1, "task", "show", "o/r#task-1"); !strings.Contains(out, "has not ended") {
		t.Errorf("running: %q", out)
	}
	if out := cmd(1, "task", "show", "o/r#task-9"); !strings.Contains(out, "there is no task") {
		t.Errorf("missing: %q", out)
	}
	cmd(1, "task", "show", "o/r#1")
	cmd(2, "task", "show", "nonsense")
	cmd(2, "task", "show")
}

// Not parallel: it sets environment variables.
func TestTaskStartLearn(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}

	ctx := context.Background()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// reviewed writes a review of an item with one finding, days before now.
	reviewed := func(days, number int, text string) {
		t.Helper()
		at := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		s, err := store.New(pool, store.Options{Now: func() time.Time { return at }})
		if err != nil {
			t.Fatal(err)
		}
		var job int64
		if err := pool.QueryRow(ctx, `INSERT INTO river_job (args, kind, max_attempts, state, finalized_at)
			VALUES ('{"session":{"role":"review"}}', 'session', 1, 'completed', now()) RETURNING id`).Scan(&job); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Key: fmt.Sprintf("review/%d", number), Type: store.EventJobResult,
			Item: &store.ItemRef{Repo: "o/r", Number: number},
			Payload: json.RawMessage(fmt.Sprintf(`{"job":%d,"outcome":"succeeded","result":{"verdict":"changes",`+
				`"findings":[{"text":%q,"kind":"wrong-behavior"}]}}`, job, text)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	reviewed(30, 1, "ancient fault")
	reviewed(3, 2, "recent fault")

	// given checks what the last task was given: the start of its period, days
	// before now, and the findings in their block.
	given := func(days int, texts ...string) {
		t.Helper()
		var input string
		if err := pool.QueryRow(ctx, `SELECT coalesce(payload->>'input', '') FROM events
			WHERE type = 'task.requested' ORDER BY position DESC LIMIT 1`).Scan(&input); err != nil {
			t.Fatal(err)
		}
		var from string
		if _, err := fmt.Sscanf(input, "The period is from %s", &from); err != nil {
			t.Fatalf("input %q: %v", input, err)
		}
		start, err := time.Parse(time.RFC3339, from)
		want := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		if err != nil || start.Sub(want).Abs() > time.Hour {
			t.Errorf("the period starts at %q, want %d days ago", from, days)
		}
		_, block, found := strings.Cut(input, "<<<data findings ")
		block, _, closed := strings.Cut(block, "\ndata findings ")
		if !found || !closed {
			t.Fatalf("no block of findings:\n%s", input)
		}
		for _, text := range []string{"ancient fault", "recent fault"} {
			if strings.Contains(block, text) != slices.Contains(texts, text) {
				t.Errorf("findings of %d days: want %v:\n%s", days, texts, block)
			}
		}
	}

	cmd(2, "task", "start", "learn", "o/r", "--since", "4f2a9c1")
	if out := cmd(0, "task", "start", "learn", "o/r"); !strings.Contains(out, "Started o/r#task-1 of kind learn") {
		t.Errorf("first: %q", out)
	}
	// A learn task takes --allow-cost; the open one is the task asked for.
	if out := cmd(0, "task", "start", "learn", "o/r", "--allow-cost"); !strings.Contains(out, "is that task already") {
		t.Errorf("with --allow-cost: %q", out)
	}
	given(7, "recent fault")
	if out := cmd(0, "task", "start", "learn", "o/r", "--since", "2026-12-01"); !strings.Contains(out, "is that task already") {
		t.Errorf("second: %q", out)
	}
	cmd(0, "task", "start", "learn", "o/r", "--cause", "all", "--since",
		time.Now().Add(-40*24*time.Hour).UTC().Format(time.RFC3339))
	given(40, "ancient fault", "recent fault")
}

// A sync task comes from a conflict of a release pull request only.
func TestTaskStartRefusesASync(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "start", "sync", "o/r"}, &stdout, &stderr); code != 2 ||
		!strings.Contains(stderr.String(), "started by a conflict") {
		t.Errorf("code %d, stderr %q", code, stderr.String())
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestTaskStartProjectReviewGivesWhatIsKnown(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	t.Setenv("GH_TOKEN", "gho_secret")
	fail := false
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case fail || r.URL.Path != "/repos/o/r/issues" || r.Header.Get("Authorization") != "Bearer gho_secret":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Query().Get("state") == "open":
			fmt.Fprint(w, `[{"number":3,"title":"Open one"}]`)
		default:
			fmt.Fprint(w, `[{"number":4,"title":"Declined one","state_reason":"not_planned"}]`)
		}
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()

	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "start", "project-review", "o/r"}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), "of kind project-review") {
		t.Fatalf("%d %q %q", code, stdout.String(), stderr.String())
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var input string
	if err := pool.QueryRow(ctx, `SELECT payload->>'input' FROM events WHERE type = 'task.requested'`).Scan(&input); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input, `#3 "Open one"`) || !strings.Contains(input, `#4 "Declined one"`) {
		t.Errorf("input %q", input)
	}

	// Without the issues no task starts.
	fail = true
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "start", "project-review", "o/r", "--cause", "x"}, &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "reading the issues of o/r") || strings.Contains(stderr.String(), "gho_secret") {
		t.Errorf("%d %q", code, stderr.String())
	}
	var tasks int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE type = 'task.requested'`).Scan(&tasks); err != nil || tasks != 1 {
		t.Errorf("%d tasks, %v", tasks, err)
	}
}

// Not parallel: it sets environment variables and the address of GitHub.
func TestTaskStartProjectReviewStartsOneTaskPerRepository(t *testing.T) {
	database := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, database)
	t.Setenv("GH_TOKEN", "gho_secret")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/gone/issues" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `[]`)
	}))
	defer hub.Close()
	old := githubAPIURL
	githubAPIURL = hub.URL
	defer func() { githubAPIURL = old }()

	cmd := func(wantCode int, args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"task", "start"}, args...), &stdout, &stderr); code != wantCode {
			t.Fatalf("%v = %d, want %d; stdout %q, stderr %q", args, code, wantCode, stdout.String(), stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	// A name that is none starts nothing.
	cmd(2, "project-review", "o/a", "nonsense")
	// Only a project review takes several.
	cmd(2, "learn", "o/a", "o/b")

	out, _ := cmd(0, "project-review", "o/a", "o/b")
	for _, want := range []string{"Started o/a#task-1 of kind project-review", "Started o/b#task-2 of kind project-review"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %q", want, out)
		}
	}
	// A review that runs and issues that cannot be read do not stop the others,
	// also with the flag for costs.
	out, errs := cmd(1, "project-review", "o/a", "o/gone", "o/c", "--allow-cost")
	for _, want := range []string{"o/a: o/a#task-1 still reviews o/a", "reading the issues of o/gone"} {
		if !strings.Contains(errs, want) {
			t.Errorf("no %q in %q", want, errs)
		}
	}
	if !strings.Contains(out, "Started o/c#task-") || strings.Contains(out, "o/a#") || strings.Contains(errs, "gho_secret") {
		t.Errorf("%q %q", out, errs)
	}
}

// Not parallel: it sets environment variables.
func TestTaskStartRefineStartsOneTaskPerIssueAndShowsItsResult(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	for _, args := range [][]string{
		{"task", "start", "refine", "o/r"}, {"task", "start", "refine", "o/r", "--issue", "0"},
		{"task", "start", "refine", "o/r", "--issue", "-1"}, {"task", "start", "red-base", "o/r", "--issue", "12"},
	} {
		if out := cmd(2, args...); !strings.Contains(out, "--issue") {
			t.Errorf("%v: %q", args, out)
		}
	}
	if out := cmd(0, "task", "start", "refine", "o/r", "--issue", "12"); !strings.Contains(out, "Started o/r#task-1 of kind refine") {
		t.Errorf("first: %q", out)
	}
	if out := cmd(0, "task", "start", "refine", "o/r", "--issue", "13"); !strings.Contains(out, "Started o/r#task-2") {
		t.Errorf("another issue: %q", out)
	}
	for n, want := range map[string]string{"12": "o/r#task-1 is that task already", "13": "o/r#task-2 is that task already"} {
		if out := cmd(0, "task", "start", "refine", "o/r", "--issue", n); !strings.Contains(out, want) {
			t.Errorf("issue %s again: %q", n, out)
		}
	}
	if out := cmd(1, "task", "show", "o/r#task-1"); !strings.Contains(out, "has not ended") {
		t.Errorf("show: %q", out)
	}
}

func TestTaskStartRefusesTheTaskThatOnlyAnAnswerStarts(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "start", "refine-answers", "o/r"}, &stdout, &stderr); code != 2 ||
		!strings.Contains(stderr.String(), "started by an answer") {
		t.Errorf("%d, %q", code, stderr.String())
	}
}

// Not parallel: it sets environment variables.
func TestTaskDismissDismissesAFailedTaskOnce(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.GrantRepo(ctx, "alice", "o/r"); err != nil {
		t.Fatal(err)
	}
	ref, _, err := s.StartTask(ctx, store.NewTask{
		Repo: "o/r", Flow: flow.KindRedBase, Version: 1, Requested: flow.EventTaskRequested, StepNew: flow.StepFailed,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := func(wantCode int, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String() + stderr.String()
	}
	name := ref.String()
	if out := cmd(2, "task", "dismiss", name); !strings.Contains(out, taskUsage) {
		t.Errorf("without --by: %q", out)
	}
	if out := cmd(2, "task", "dismiss", "o/r#1", "--by", "alice"); !strings.Contains(out, taskUsage) {
		t.Errorf("an issue: %q", out)
	}
	if out := cmd(1, "task", "dismiss", name, "--by", "bob"); !strings.Contains(out, "not granted") {
		t.Errorf("a user without the repository: %q", out)
	}
	if out := cmd(0, "task", "dismiss", name, "--by", "alice"); out != name+" is dismissed.\n" {
		t.Errorf("first: %q", out)
	}
	if out := cmd(0, "task", "dismiss", "--by", "alice", name); !strings.Contains(out, "Nothing changed") {
		t.Errorf("second: %q", out)
	}
}
