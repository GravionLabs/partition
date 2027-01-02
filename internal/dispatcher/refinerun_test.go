package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// issues is what a RefineSource answers, the oldest first.
type issues []github.RefineIssue

func (i issues) LabeledIssues(_ context.Context, _, label string) ([]github.RefineIssue, error) {
	var out []github.RefineIssue
	for _, issue := range i {
		if issue.State == "open" && slices.Contains(issue.Labels, label) {
			out = append(out, issue)
		}
	}
	return out, nil
}

func (i issues) RefineIssue(_ context.Context, _ string, number int) (github.RefineIssue, error) {
	at := slices.IndexFunc(i, func(issue github.RefineIssue) bool { return issue.Number == number })
	if at < 0 {
		return github.RefineIssue{}, github.ErrNotFound
	}
	return i[at], nil
}

func labeled(number int, labels ...string) github.RefineIssue {
	return github.RefineIssue{Number: number, Title: "t" + strconv.Itoa(number), Body: "b", State: "open",
		Labels: append([]string{"partition:refine"}, labels...)}
}

type refineEnv struct {
	*reactEnv
	file   *config.File
	source issues
}

func newRefineEnv(t *testing.T, limit int, source ...github.RefineIssue) *refineEnv {
	t.Helper()
	r := config.Repo{Repo: repo, Base: "main", User: "owner", RefineIssues: true}
	if limit > 0 {
		r.RefineLimit = &limit
	}
	file, err := new(config.File).WithStored(config.Stored{Repos: []config.Repo{r}})
	if err != nil {
		t.Fatal(err)
	}
	return &refineEnv{reactEnv: newReactEnv(t, ReactorOptions{TaskPolicy: configured}), file: file, source: source}
}

// refiner is the routine of the refine runs, with no wait and nothing read yet.
func (e *reactEnv) refiner() *refiner {
	r := e.reactor
	return newRefiner(r.store, r.flows, e.routineOpts.Refine, r.accepted != nil, refiner{
		pin:     func(ctx context.Context) (context.Context, refineRunSettings) { return r.repositories.pin(ctx) },
		tracker: r.refinements, releases: r.issueReleases, reads: &refineReads{}, now: r.now, log: r.log,
	})
}

func (e *refineEnv) start(named ...int) StartedRefine {
	e.t.Helper()
	done, err := StartRefine(e.ctx, e.store, e.source, e.file, repo, named)
	if err != nil {
		e.t.Fatal(err)
	}
	e.react()
	return done
}

func (e *refineEnv) show() string {
	e.t.Helper()
	var out bytes.Buffer
	if err := ShowRefine(e.ctx, e.store, e.file, repo, e.clock.Now(), &out); err != nil {
		e.t.Fatal(err)
	}
	return out.String()
}

func (e *refineEnv) refineTasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'refine'`)
}

// refinement is the result of a session that read the text of an issue.
func refinement(t *testing.T, number int, body string) string {
	t.Helper()
	data, err := json.Marshal(protocol.Refinement{Verdict: protocol.RefinementChanged,
		TextSHA256: protocol.TextSHA256("t"+strconv.Itoa(number), body), Title: "t", Body: refinedBody,
		Blockers: []string{}, Size: "S", SameFiles: []string{}, Questions: []protocol.RefinementQuestion{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.ValidateResult(protocol.ResultRefinement, data); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const refinedBody = "## Acceptance criteria\n\n1. It works.\n\nTests: a test\n\nTouches: a.go\n\n## Risk\n\nLow.\n\n## Out of scope\n\nThe rest."

func leftOut(done StartedRefine) map[int]string {
	out := map[int]string{}
	for _, l := range done.LeftOut {
		out[l.Number] = l.Reason
	}
	return out
}

func TestARefineRunTakesTheLabeledPBIsAndBugsOldestFirst(t *testing.T) {
	t.Parallel()
	closed := labeled(5, "pbi")
	closed.State = "closed"
	e := newRefineEnv(t, 2,
		labeled(2, "feature"), labeled(3, "Bug"), labeled(4, "pbi", "ready"), closed,
		labeled(7, "pbi"), labeled(8, "pbi"), labeled(9, "pbi"))
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	done := e.start()
	if done.Run != 1 || !slices.Equal(done.Taken, []int{3, 8}) {
		t.Fatalf("%+v", done)
	}
	for number, want := range map[int]string{2: "neither the label pbi nor bug", 4: "it is accepted", 7: "it is in work",
		9: "at most 2 issues"} {
		if got := leftOut(done)[number]; !strings.Contains(got, want) {
			t.Errorf("#%d left out with %q, want %q", number, got, want)
		}
	}
	if len(done.LeftOut) != 4 || e.refineTasks() != 2 {
		t.Errorf("%+v, %d tasks", done.LeftOut, e.refineTasks())
	}
}

func TestOneRefineRunOfARepositoryIsOpenAtATime(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(3, "pbi"), labeled(8, "pbi"))
	if done := e.start(); done.Run != 1 {
		t.Fatalf("%+v", done)
	}
	_, err := StartRefine(e.ctx, e.store, e.source, e.file, repo, []int{8})
	if err == nil || !strings.Contains(err.Error(), "run 1 of "+repo+" is still open") {
		t.Fatalf("err = %v", err)
	}

	// Discarded: the task nobody took is taken back, the one that runs finishes.
	running := e.take()
	if name, err := DiscardRefine(e.ctx, e.store, repo); err != nil || name != "run 1 of "+repo {
		t.Fatalf("%q, %v", name, err)
	}
	e.react()
	e.react()
	if _, err := DiscardRefine(e.ctx, e.store, repo); err == nil {
		t.Error("a run that is not open was discarded")
	}
	if got := e.show(); !strings.Contains(got, "No refine run of "+repo+" is open.") {
		t.Error(got)
	}
	e.finish(running, refinement(t, 3, "b"))
	e.react()
	e.react()
	e.noJob()
	if n := e.events(EventRefineClosed); n != 1 || e.events(EventRefineReady) != 0 {
		t.Errorf("%d closed", n)
	}
	if done := e.start(8); done.Run != 2 || e.refineTasks() != 3 {
		t.Errorf("%+v", done)
	}
}

func TestAnIssueIsNotRefinedAgainUnlessItChangedOrIsNamed(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(3, "pbi"))
	e.start()
	e.finish(e.take(), refinement(t, 3, "b"))
	e.react()
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		t.Fatal(err)
	}
	e.react()
	done := e.start()
	if done.Run != 0 || leftOut(done)[3] != "its text is that of its last refinement" || e.events(EventRefineRequested) != 1 {
		t.Fatalf("%+v", done)
	}
	// Named, also without the label.
	e.source[0].Labels = []string{"pbi"}
	if done := e.start(); done.Run != 0 || len(done.LeftOut) != 0 {
		t.Fatalf("%+v", done)
	}
	done = e.start(3, 3, 99)
	if done.Run != 2 || !slices.Equal(done.Taken, []int{3}) || leftOut(done)[99] != "there is no such issue" {
		t.Fatalf("%+v", done)
	}
	if _, err := DiscardRefine(e.ctx, e.store, repo); err != nil {
		t.Fatal(err)
	}
	e.react()
	// A changed text is taken again.
	e.source[0].Labels, e.source[0].Body = []string{"pbi", "partition:refine"}, "new"
	if done := e.start(); done.Run != 3 {
		t.Fatalf("%+v", done)
	}
}

func TestARefineRunIsReadyWhenAllItsTasksEndedHoweverTheyDid(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(1, "pbi"), labeled(2, "pbi"), labeled(3, "pbi"), labeled(4, "pbi"))
	e.start()
	if got := e.show(); !strings.Contains(got, "Refine run 1 of "+repo+": running") || !strings.Contains(got, "#4  running (") {
		t.Error(got)
	}
	drop := func(number int) {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(e.ctx, `SELECT item_number FROM events WHERE type = 'task.requested' AND payload->>'input' = $1`,
			"#"+strconv.Itoa(number)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if err := DropTask(e.ctx, e.store, store.ItemRef{Repo: repo, Number: n, Kind: store.KindTask}); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	drop(4)
	e.end(e.take(), protocol.OutcomeFailed)
	// The second succeeds; the script writes the result file, as the harness does.
	e.scriptedBy(e.take(), "#!/bin/sh\ncat > \"$TRACE\"\ncat > \"$PARTITION_RESULT\" <<'RESULT'\n"+
		refinement(t, 2, "b")+"\nRESULT\n")
	e.ended()
	if e.events(EventRefineEnded) != 3 || e.events(EventRefineReady) != 0 {
		t.Fatalf("%d ended, %d ready", e.events(EventRefineEnded), e.events(EventRefineReady))
	}
	// The third loses its lease until its budget is used.
	for range flow.DefaultTaskBudget {
		e.take()
		e.clock.Advance(2 * time.Minute)
		if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	e.react()
	e.react()
	e.noJob()
	if e.events(EventRefineEnded) != 4 || e.events(EventRefineReady) != 1 || e.events(EventRefineClosed) != 0 {
		t.Fatalf("%d ended, %d ready", e.events(EventRefineEnded), e.events(EventRefineReady))
	}
	got := e.show()
	for _, want := range []string{"ready to be shown", "#1  failed: the session ended failed: it ended (", "#2  done: changed (",
		"#3  failed: the budget of 3 sessions", "#4  dropped: the task was dropped ("} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if _, err := StartRefine(e.ctx, e.store, e.source, e.file, repo, []int{1}); err == nil {
		t.Error("a ready run is open")
	}
}

func TestARefineRunWithoutAResultIsNotOpen(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(1, "pbi"))
	e.start()
	e.end(e.take(), protocol.OutcomeFailed)
	e.react()
	if e.events(EventRefineClosed) != 1 || e.events(EventRefineReady) != 0 {
		t.Fatal("not closed")
	}
	if done := e.start(); done.Run != 2 {
		t.Errorf("%+v", done)
	}
}

func TestARestartStartsNoRefineTaskTwiceAndAPauseAndTheCostLimitHold(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(1, "pbi"), labeled(2, "pbi"))
	e.pause("")
	restart := func() {
		t.Helper()
		r, err := NewReactor(ReactorOptions{Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")),
			Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now, TaskPolicy: configured}, RoutineOptions{})
		if err != nil {
			t.Fatal(err)
		}
		e.reactor = r
		e.react()
	}
	e.start()
	restart()
	restart()
	if e.refineTasks() != 2 {
		t.Fatalf("%d tasks", e.refineTasks())
	}
	e.noJob()
	e.unpause("")
	e.limit(1)
	e.finishCosting(e.take(), refinement(t, 1, "b"), 3)
	restart()
	e.noJob()
	e.setLimit(10)
	e.finish(e.take(), refinement(t, 2, "b"))
	restart()
	restart()
	if e.refineTasks() != 2 || e.events(EventRefineEnded) != 2 || e.events(EventRefineReady) != 1 {
		t.Errorf("%d tasks, %d ended, %d ready", e.refineTasks(), e.events(EventRefineEnded), e.events(EventRefineReady))
	}
}

func TestARefineRunDoesNotTakeACollectingIssue(t *testing.T) {
	t.Parallel()
	e := newRefineEnv(t, 0, labeled(1, "pbi", "partition:refinement"))
	if done := e.start(1); len(done.Taken) != 0 || leftOut(done)[1] != "it is the collecting issue of a refine run" {
		t.Errorf("%+v", done)
	}
}
