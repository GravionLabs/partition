package dispatcher

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func reporting() ReactorOptions {
	return ReactorOptions{Route: fixedRoute(flow.NameReport, flow.DefaultPolicy("owner", "main"))}
}

func investigation(security bool) string {
	flaw := "false"
	if security {
		flaw = "true"
	}
	return `{"report":{"summary":"The answer.","sections":[],"findings":[{"severity":"high","security":` + flaw +
		`,"title":"Secret title","place":"a.go:1","evidence":"e","proposal":"p"}],"sources":[],"untried":[]}}`
}

const confirmed = `{"checks":[{"finding":1,"confirmed":true}]}`

// toPublish works off both sessions of a report.
func (e *reactEnv) toPublish(security bool) {
	e.t.Helper()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if job.Session.Role != flow.RoleResearch || job.Session.ResultSchema != protocol.ResultInvestigation {
		e.t.Fatalf("session %+v", job.Session)
	}
	e.finish(job, investigation(security))
	e.react()
	check := e.take()
	if check.Session.Role != flow.RoleCheckReport || check.Session.ResultSchema != protocol.ResultReportCheck {
		e.t.Fatalf("session %+v", check.Session)
	}
	e.finish(check, confirmed)
	e.react()
}

func TestAReportIsWrittenAsACommentAndTheIssueClosed(t *testing.T) {
	t.Parallel()
	var woken []string
	opts := reporting()
	opts.Closed = func(repo string) { woken = append(woken, repo) }
	e := newReactEnv(t, opts)
	e.toPublish(false)
	e.react()
	if got := e.itemState(7); got.Step != flow.StepDone {
		t.Fatalf("step %s", got.Step)
	}
	if got := e.tracker.ReportComment(ref(7)); !strings.Contains(got, "The answer.") {
		t.Errorf("comment %q", got)
	}
	if len(woken) != 1 {
		t.Errorf("the reader was woken %d times", len(woken))
	}
	e.react()
	e.none()
	written := 0
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteReport {
			written++
		}
	}
	if written != 1 {
		t.Errorf("writes %q", e.writes())
	}
}

func TestAFailedWriteOfAReportIsTriedAgainByTime(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	e.tracker.Fail(errors.New("GitHub is down"))
	e.toPublish(false)
	if got := e.itemState(7); got.Step != flow.StepPublish {
		t.Fatalf("step %s", got.Step)
	}
	e.tracker.Fail(nil)
	e.react()
	if got := e.itemState(7); got.Step != flow.StepPublish {
		t.Fatalf("tried again before the wait: %s", got.Step)
	}
	e.clock.Advance(2 * time.Minute)
	e.react()
	e.react()
	if got := e.itemState(7); got.Step != flow.StepDone {
		t.Fatalf("step %s", got.Step)
	}
}

func TestASecurityFlawOfAPublicRepositoryIsNotPublished(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	e.toPublish(true)
	e.react()
	if got := e.itemState(7); got.Step != flow.StepHandover {
		t.Fatalf("step %s", got.Step)
	}
	comment := e.tracker.ReportComment(ref(7))
	if !strings.Contains(comment, "security flaw") || strings.Contains(comment, "Secret title") {
		t.Errorf("comment %q", comment)
	}
	writes := strings.Join(e.writes(), ",")
	if !strings.Contains(writes, "private security advisory") || strings.Contains(writes, "Secret title") {
		t.Errorf("writes %q", writes)
	}
	// The finding is in the log.
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'job.result' AND payload::text LIKE '%Secret title%'`); n != 1 {
		t.Errorf("%d results with the finding", n)
	}
}

func TestASecurityFlawOfAPrivateRepositoryIsPublished(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	e.tracker.Private(repo)
	e.toPublish(true)
	e.react()
	if got := e.itemState(7); got.Step != flow.StepDone || !strings.Contains(e.tracker.ReportComment(ref(7)), "Secret title") {
		t.Fatalf("step %s, %q", got.Step, e.tracker.ReportComment(ref(7)))
	}
}

func TestAReportWaitsForTheEndOfAPause(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	e.pause(repo)
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	e.unpause(repo)
	if job := e.take(); job.Session.Role != flow.RoleResearch {
		t.Errorf("session %+v", job.Session)
	}
}

// rogue is a report flow that asks for a merge.
type rogue struct{ flow.Report }

func (rogue) Decide(flow.Item, flow.Event, flow.Policy) flow.Decision {
	return flow.Decision{Step: flow.StepPublish, Actions: []flow.Action{
		{Kind: flow.ActionMerge, Pull: 1, Head: headA, Gates: []string{flow.GateChecksGreen}, Method: "squash"},
	}}
}

func TestADecisionOfAReportWithAPullRequestActionIsRefused(t *testing.T) {
	t.Parallel()
	registry, err := flow.NewRegistry(rogue{})
	if err != nil {
		t.Fatal(err)
	}
	opts := reporting()
	opts.Flows = registry
	e := newReactEnv(t, opts)
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	if err := e.reactor.ProcessAll(e.ctx); err == nil || !strings.Contains(err.Error(), "may not merge") {
		t.Fatalf("ProcessAll = %v", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'item.merge_requested'`); n != 0 {
		t.Errorf("%d merges asked for", n)
	}
}

func TestAnAnsweredReportCannotBeTakenOver(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	e.toPublish(false)
	e.react()
	if err := e.takeOver("owner"); err == nil || !strings.Contains(err.Error(), "not in work; its step is done") {
		t.Fatalf("take-over: %v", err)
	}
}

// A report that is done holds no files back, and no task may write one.
func TestADoneReportIsNotInWorkAndATaskWritesNone(t *testing.T) {
	t.Parallel()
	if !slices.Contains(InWork().Ended, flow.StepDone) {
		t.Errorf("ended %v", InWork().Ended)
	}
	d := flow.Decision{Actions: []flow.Action{{Kind: flow.ActionPublishReport}}}
	if err := refuseWrites(store.KindTask, flow.Task{Kind: flow.KindAcceptance}, d); err == nil {
		t.Error("a task may publish a report")
	}
}

// GET /v1/flows names both roles of the session that writes the report.
func TestTheFlowsNameBothRolesOfAnInvestigation(t *testing.T) {
	t.Parallel()
	for _, entry := range readFlows(flow.Builtin()) {
		if entry.Name != flow.NameReport {
			continue
		}
		step := entry.Versions[0].Steps[1]
		if step.Role != flow.RoleResearch || !slices.Equal(step.OtherRoles, []string{flow.RoleReviewApp}) {
			t.Errorf("step %+v", step)
		}
		return
	}
	t.Error("no report flow")
}

func TestTheCostLimitOfTheIssueHandsAReportOver(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, reporting())
	if err := e.tracker.AcceptLimited(e.ctx, ref(7), 2); err != nil {
		t.Fatal(err)
	}
	e.react()
	job := e.take()
	cost := 2.5
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Result: []byte(investigation(false)), Usage: &protocol.Usage{CostUSD: &cost},
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.none()
	if got := e.itemState(7); got.Step != flow.StepHandover {
		t.Fatalf("step %s", got.Step)
	}
	if writes := strings.Join(e.writes(), ","); !strings.Contains(writes, "cost limit of $2.00") {
		t.Errorf("writes %q", writes)
	}
}
