package dispatcher

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func projectReviewed() string {
	return `{"report":{"summary":"Stands well.","findings":[` +
		`{"part":"gap","severity":"high","security":true,"title":"Secret title","evidence":"ev","proposal":"pr","size":"M","path":"a.go:1","commit":"` + headA + `"},` +
		`{"part":"comparison","severity":"low","security":false,"title":"No audit","evidence":"ev","proposal":"pr","size":"S","url":"https://example.org/x"}],` +
		`"projects":[{"name":"Other","url":"https://example.org"}],"sources":["a source"],"untried":["a thing"]}}`
}

func TestAProjectReviewRunsAndIsShown(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	input := ProjectReviewInput(github.KnownIssueList{Issues: []github.KnownIssue{{Number: 3, Title: "Known\nthing"}}},
		github.KnownIssueList{Issues: []github.KnownIssue{{Number: 4, Title: "Declined"}}, More: true})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindProjectReview, Repo: repo, Input: input})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	s := job.Session
	if s.Role != flow.KindProjectReview || s.ResultSchema != protocol.ResultProjectReview || s.Tier != "strong" {
		t.Fatalf("session %+v", s)
	}
	for _, part := range []string{`#3 "Known thing"`, `#4 "Declined"`, "older ones are left out", "<<<data issues "} {
		if !strings.Contains(s.Prompt, part) {
			t.Errorf("no %q in\n%s", part, s.Prompt)
		}
	}
	if err := ShowTask(e.ctx, e.store, ref, &bytes.Buffer{}); err == nil {
		t.Error("a running task is shown")
	}
	e.finish(job, projectReviewed())
	e.react()
	check := e.take()
	if check.Session.Role != flow.RoleProjectReviewCheck {
		t.Fatalf("session %+v", check.Session)
	}
	e.finish(check, `{"checks":[{"finding":1,"confirmed":true},{"finding":2,"confirmed":false,"note":"no such page"}]}`)
	e.react()
	again := e.take()
	e.finish(again, projectReviewed())
	e.react()
	e.finish(e.take(), `{"checks":[{"finding":1,"confirmed":true},{"finding":2,"confirmed":false,"note":"no such page"}]}`)
	e.react()
	e.noJob()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Fatalf("step %s, %q", got.Step, e.reason(ref))
	}
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"of kind project-review: done", "Stands well.",
		"1. [gap, high, M] Secret title — SECURITY\n", "place: a.go:1 at " + headA,
		"2. [comparison, low, S] No audit — not confirmed\n", "page: https://example.org/x", "check: no such page",
		"Other https://example.org", "- a source", "- a thing"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("no %q in\n%s", part, out.String())
		}
	}
	if strings.Contains(out.String(), "did not finish") {
		t.Errorf("shown as unchecked:\n%s", out.String())
	}
	// The flaw is in the log, and nothing was written for the task.
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'job.result' AND payload::text LIKE '%Secret title%'`); n == 0 {
		t.Error("the finding is not in the log")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type <> 'job.result' AND payload::text LIKE '%Secret title%'`); n != 0 {
		t.Errorf("%d other events with the finding", n)
	}
	if writes := e.writes(); len(writes) != 0 {
		t.Errorf("writes %q", writes)
	}
}

func TestAnUncheckedProjectReportIsShownAsSuch(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindProjectReview, Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	e.finish(e.take(), projectReviewed())
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	if got := e.task(ref); got.Step != flow.StepFailed {
		t.Fatalf("step %s", got.Step)
	}
	var out bytes.Buffer
	if err := ShowTask(e.ctx, e.store, ref, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "did not finish") || !strings.Contains(out.String(), "Secret title") {
		t.Errorf("shown:\n%s", out.String())
	}
}

func TestAProjectReviewNoWorkerHasTakenIsDropped(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindProjectReview, Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	if err := DropTask(e.ctx, e.store, ref); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	e.noJob()
	if item := e.task(ref); item.Step != flow.StepDropped {
		t.Errorf("step %s", item.Step)
	}
}

func (e *reactEnv) review(allowCost bool, now time.Time) (store.ItemRef, error) {
	e.t.Helper()
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{
		Kind: flow.KindProjectReview, Repo: repo, AllowCost: allowCost, Now: func() time.Time { return now },
	})
	return ref, err
}

// reviewRun starts a project review and ends both of its sessions, each with
// half of the cost.
func (e *reactEnv) reviewRun(cost float64) store.ItemRef {
	e.t.Helper()
	ref, err := e.review(true, start)
	if err != nil {
		e.t.Fatal(err)
	}
	e.react()
	for _, result := range []string{projectReviewed(),
		`{"checks":[{"finding":1,"confirmed":true},{"finding":2,"confirmed":true}]}`} {
		e.spend(e.take(), result, cost/2)
		e.react()
	}
	if step := e.task(ref).Step; step != flow.StepDone {
		e.t.Fatalf("step %s: %s", step, e.reason(ref))
	}
	return ref
}

func (e *reactEnv) spend(job *store.ClaimedJob, result string, cost float64) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "Seen.", Result: json.RawMessage(result),
		Usage: &protocol.Usage{CostUSD: &cost},
	}); err != nil {
		e.t.Fatal(err)
	}
}

func refusedForCost(err error, part string) bool {
	return err != nil && strings.Contains(err.Error(), part) && strings.Contains(err.Error(), "--allow-cost")
}

func TestOneProjectReviewOfARepositoryAtATime(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	first, err := e.review(false, start)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		// Also with the flag, which is for costs only, and however long after.
		if _, err := e.review(true, start.Add(30*24*time.Hour)); err == nil ||
			!strings.Contains(err.Error(), first.String()+" still reviews "+repo) {
			t.Errorf("%s: %v", when, err)
		}
	}
	refused("new")
	e.react()
	refused("waiting")
	job := e.take()
	// Dropped while its session runs: it goes on.
	if err := DropTask(e.ctx, e.store, first); err != nil {
		t.Fatal(err)
	}
	e.react()
	refused("running")
	e.end(job, protocol.OutcomeFailed)
	e.react()
	if _, err := e.review(false, start); err != nil {
		t.Errorf("once it ended: %v", err)
	}
}

func TestACostPastALimitStopsFurtherProjectReviewsUntilAllowed(t *testing.T) {
	t.Parallel()
	later := func() time.Time { return start.Add(8 * 24 * time.Hour) }

	t.Run("a run", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		e.reviewRun(25.5)
		if _, err := e.review(false, later()); !refusedForCost(err, "cost $25.50, more than $25.00 a run") {
			t.Errorf("after a run past its limit: %v", err)
		}
		// The last run is within the limit again.
		e.reviewRun(25)
		if _, err := e.review(false, later()); err != nil {
			t.Errorf("after a run at the limit: %v", err)
		}
	})
	t.Run("seven days", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		for range 4 {
			e.reviewRun(24)
		}
		// $96 of the 7 days.
		e.reviewRun(5)
		if _, err := e.review(false, start); !refusedForCost(err, "last 7 days cost $101.00, more than $100.00") {
			t.Errorf("past the limit of 7 days: %v", err)
		}
		if _, err := e.review(false, later()); err != nil {
			t.Errorf("once the runs are older: %v", err)
		}
	})
	t.Run("a setting", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
		if err := setCostLimits(e.ctx, e.store, flow.KindProjectReview, CostLimits{RunCostUSD: 1, WeekCostUSD: 3}); err != nil {
			t.Fatal(err)
		}
		e.reviewRun(2)
		if _, err := e.review(false, start); !refusedForCost(err, "more than $1.00 a run") ||
			strings.Contains(err.Error(), "7 days") {
			t.Errorf("past the limit of a run: %v", err)
		}
		e.reviewRun(1.5)
		if _, err := e.review(false, start); !refusedForCost(err, "last 7 days cost $3.50, more than $3.00") {
			t.Errorf("past the limit of 7 days: %v", err)
		}
		// The limits of observe are their own.
		if limits, err := costLimitsOf(e.ctx, e.store, flow.KindObserve); err != nil || limits != (CostLimits{5, 20}) {
			t.Errorf("of observe: %+v, %v", limits, err)
		}
		if _, err := e.observe(false, start); err != nil {
			t.Errorf("an observation: %v", err)
		}
	})
}

func TestADroppedProjectReviewIsNoRun(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	drop := func(ref store.ItemRef) {
		t.Helper()
		if err := DropTask(e.ctx, e.store, ref); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.react()
		if step := e.task(ref).Step; step != flow.StepDropped {
			t.Fatalf("step %s", step)
		}
	}
	e.reviewRun(26)
	// A review no worker took does not hide the cost of the one before it.
	untaken, err := e.review(true, start)
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	drop(untaken)
	if _, err := e.review(false, start); !refusedForCost(err, "cost $26.00") {
		t.Errorf("after a dropped review: %v", err)
	}

	// Nor is one that cost more than a run may, but that cost was spent.
	costly, err := e.review(true, start)
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	e.spend(e.take(), projectReviewed(), 80)
	e.react()
	drop(costly)
	_, err = e.review(false, start)
	if !refusedForCost(err, "cost $26.00") || !strings.Contains(err.Error(), "last 7 days cost $106.00") ||
		strings.Contains(err.Error(), costly.String()) {
		t.Errorf("after a dropped review with a cost: %v", err)
	}
}

func TestTheInputOfAProjectReviewWithNothingKnown(t *testing.T) {
	t.Parallel()
	got := ProjectReviewInput(github.KnownIssueList{}, github.KnownIssueList{})
	if strings.Count(got, "- none\n") != 2 || strings.Contains(got, "left out") {
		t.Errorf("%q", got)
	}
}

// showProjectReport names the part structure like any other, with its place.
func TestAStructureFindingIsShown(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	showProjectReport(&b, protocol.ProjectReport{Summary: "s", Findings: []protocol.ProjectFinding{{Part: protocol.PartStructure,
		Severity: "medium", Size: "L", Title: "Two jobs in one", Evidence: "40 changes", Proposal: "cut it", Path: "a.go", Commit: headA}}}, true)
	for _, part := range []string{"1. [structure, medium, L] Two jobs in one\n", "place: a.go at " + headA, "evidence: 40 changes", "proposal: cut it"} {
		if !strings.Contains(b.String(), part) {
			t.Errorf("no %q in\n%s", part, b.String())
		}
	}
}
