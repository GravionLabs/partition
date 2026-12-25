package dispatcher

import (
	"bytes"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
)

func projectReviewed() string {
	return `{"report":{"summary":"Stands well.","findings":[` +
		`{"part":"gap","severity":"high","security":true,"title":"Secret title","evidence":"ev","proposal":"pr","size":"M","path":"a.go:1","commit":"` + headA + `"},` +
		`{"part":"comparison","severity":"low","security":false,"title":"No audit","evidence":"ev","proposal":"pr","size":"S","url":"https://example.org/x"}],` +
		`"projects":[{"name":"Other","url":"https://example.org"}],"sources":["a source"],"untried":["a thing"]}}`
}

func TestAProjectReviewRunsAndIsShown(t *testing.T) {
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

func TestTheInputOfAProjectReviewWithNothingKnown(t *testing.T) {
	got := ProjectReviewInput(github.KnownIssueList{}, github.KnownIssueList{})
	if strings.Count(got, "- none\n") != 2 || strings.Contains(got, "left out") {
		t.Errorf("%q", got)
	}
}
