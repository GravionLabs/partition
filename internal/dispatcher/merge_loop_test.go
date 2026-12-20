package dispatcher

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// toReview brings item 7 to a review of headA on pull request 12 and returns
// the claimed review.
func (e *reactEnv) toReview() *store.ClaimedJob {
	e.t.Helper()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	return e.take()
}

func (e *reactEnv) approve(review *store.ClaimedJob, head string) {
	e.t.Helper()
	e.finish(review, `{"verdict":"approve","commit":"`+head+`","findings":[]}`)
	e.react()
}

func (e *reactEnv) checks(conclusion string) {
	e.t.Helper()
	if err := e.host.Checks(e.ctx, repo, 12, conclusion); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *reactEnv) step() string {
	e.t.Helper()
	return e.itemState(7).Step
}

func (e *reactEnv) handovers() []string {
	var out []string
	for _, w := range e.writes() {
		if reason, ok := strings.CutPrefix(w, "handover "); ok {
			out = append(out, reason)
		}
	}
	return out
}

func TestAnApprovalWaitsForTheChecksAndMergesAfterOneRead(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approve(e.toReview(), headA)
	if e.step() != flow.StepMerge || len(e.host.Merges()) != 0 || e.host.Reads() != 0 {
		t.Fatalf("before the checks: step %s, %d merges, %d reads", e.step(), len(e.host.Merges()), e.host.Reads())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventTimerSet); n != 1 {
		t.Errorf("%d timers, want the one of the checks", n)
	}
	e.checks(events.ConclusionSuccess)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 || e.host.Merges()[0].Head != headA || e.host.Reads() != 1 {
		t.Errorf("after the checks: step %s, merges %+v, %d reads", e.step(), e.host.Merges(), e.host.Reads())
	}
	e.none()
	// Every later event leaves the item merged and enqueues nothing.
	e.clock.Advance(2 * time.Hour)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("after the deadline: step %s, %d merges", e.step(), len(e.host.Merges()))
	}
	e.none()
}

func TestTheChecksTimerFiresOnceAcrossRestartsAndHandsOver(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approve(e.toReview(), headA)
	e.clock.Advance(59 * time.Minute)
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventTimerFired); n != 0 {
		t.Fatalf("%d timers fired before the deadline", n)
	}
	e.clock.Advance(time.Minute)
	// A second reaction loop on the same store is a restart.
	again, err := NewReactor(ReactorOptions{
		Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")), Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.react()
	if err := again.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventTimerFired); n != 1 {
		t.Errorf("%d timers fired, want 1", n)
	}
	// One last read finds the checks still running.
	if e.step() != flow.StepHandover || e.host.Reads() != 1 || len(e.host.Merges()) != 0 {
		t.Errorf("step %s after %d reads and %d merges", e.step(), e.host.Reads(), len(e.host.Merges()))
	}
	if got := e.handovers(); len(got) != 1 || got[0] != "the checks of "+headA+" did not finish within 60 minutes" {
		t.Errorf("handovers %q", got)
	}
}

func TestRedChecksGiveAFixAndRedChecksOnTheBaseHandOver(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approve(e.toReview(), headA)
	e.checks(events.ConclusionFailure)
	fix := e.take()
	if e.step() != flow.StepFix || fix.Session.Role != "fix" || !strings.Contains(fix.Session.Prompt, "ended failure") {
		t.Fatalf("step %s, session %+v", e.step(), fix.Session)
	}
	if e.itemState(7).SessionsUsed != 2 || len(e.host.Merges()) != 0 {
		t.Errorf("the fix does not count, or a merge was tried: %+v, %+v", e.itemState(7), e.host.Merges())
	}

	e = newReactEnv(t, ReactorOptions{})
	e.host.BaseChecks(events.ConclusionFailure)
	e.approve(e.toReview(), headA)
	e.checks(events.ConclusionFailure)
	e.none()
	if got := e.handovers(); e.step() != flow.StepHandover || len(got) != 1 || !strings.Contains(got[0], "the base main are red too") {
		t.Errorf("step %s, handovers %q", e.step(), got)
	}
}

func TestAConflictWithTheBaseGivesAFix(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	fix := e.take()
	if e.step() != flow.StepFix || !strings.Contains(fix.Session.Prompt, "conflicts with main") || len(e.host.Merges()) != 0 {
		t.Errorf("step %s, prompt %q, merges %+v", e.step(), fix.Session.Prompt, e.host.Merges())
	}
}

func TestAFailedMergeIsAskedForAgainAfterAMinuteAndNeverDoneTwice(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.host.FailMerges(errors.New("HTTP 502"), false)
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepMerge || len(e.host.Merges()) != 1 {
		t.Fatalf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventMergeFailed); n != 1 {
		t.Errorf("%d failed merges recorded, want 1", n)
	}
	e.react()
	if len(e.host.Merges()) != 1 {
		t.Errorf("the merge was tried again before its timer: %+v", e.host.Merges())
	}
	// The second call merges and then times out: the read after it records
	// the merge, and nothing merges again.
	e.host.FailMerges(context.DeadlineExceeded, true)
	e.clock.Advance(time.Minute)
	e.react()
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 2 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	e.clock.Advance(time.Hour)
	e.react()
	if len(e.host.Merges()) != 2 {
		t.Errorf("merges %+v after the item was merged", e.host.Merges())
	}
}

func TestAMergeRequestOpenAtARestartIsReadBeforeItIsDone(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approve(e.toReview(), headA)
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	// GitHub merged, and the dispatcher stopped before it recorded the
	// answer: the request is in the log and processed, its outcome is not.
	if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
		t.Fatal(err)
	}
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		pos, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "merge/" + ref(7).String() + "/999", Type: EventMergeRequested, Item: ptr(ref(7)),
			Payload: []byte(`{"request":999,"kind":"merge","pull":12,"head":"` + headA + `","gates":["checks-green","approved-commit"],"method":"squash"}`),
		})
		if err != nil {
			return err
		}
		return e.store.MarkProcessed(ctx, tx, ref(7), pos)
	})
	if err != nil {
		t.Fatal(err)
	}
	reads := e.host.Reads()
	e.react()
	if e.host.Reads() != reads+1 || len(e.host.Merges()) != 1 {
		t.Errorf("%d reads and merges %+v, want one read and no second merge", e.host.Reads()-reads, e.host.Merges())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND key = $2`, flow.EventMergeDone, "merged/merge/"+ref(7).String()+"/999"); n != 1 {
		t.Errorf("%d answers of the open request, want 1", n)
	}
	e.react()
	if e.host.Reads() != reads+1 {
		t.Errorf("the request was done again")
	}
}

func ptr[T any](v T) *T { return &v }
