package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// toReview brings item 7 to a review of headA on pull request 12 and returns
// the claimed review.
func (e *reactEnv) toReview(touches ...string) *store.ClaimedJob {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), touches...); err != nil {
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
	e.finish(review, `{"verdict":"approve","commit":"`+head+`","findings":[],`+evidence+`}`)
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
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.approve(e.toReview(), headA)
	// One read before the review and one at the approval.
	if e.step() != flow.StepMerge || len(e.host.Merges()) != 0 || e.host.Reads() != 2 {
		t.Fatalf("before the checks: step %s, %d merges, %d reads", e.step(), len(e.host.Merges()), e.host.Reads())
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventTimerSet); n != 1 {
		t.Errorf("%d timers, want the one of the checks", n)
	}
	e.checks(events.ConclusionSuccess)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 || e.host.Merges()[0].Head != headA || e.host.Reads() != 3 {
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
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.approve(e.toReview(), headA)
	e.clock.Advance(59 * time.Minute)
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventTimerFired); n != 0 {
		t.Fatalf("%d timers fired before the deadline", n)
	}
	e.clock.Advance(time.Minute)
	// A second reaction loop on the same store is a restart.
	again, err := NewReactor(ReactorOptions{
		Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")), Tracker: e.tracker, CodeHost: e.host, Gate: e.host, Now: e.clock.Now,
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
	// One last read finds the checks still running, and the handover reads for the step of CI.
	if e.step() != flow.StepHandover || e.host.Reads() != 4 || len(e.host.Merges()) != 0 {
		t.Errorf("step %s after %d reads and %d merges", e.step(), e.host.Reads(), len(e.host.Merges()))
	}
	if got := e.handovers(); len(got) != 1 || got[0] != "the checks of "+headA+" did not finish within 60 minutes" {
		t.Errorf("handovers %q", got)
	}
}

func TestRedChecksGiveAFix(t *testing.T) {
	t.Parallel()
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
}

// restart replaces the reaction loop by a new one on the same store.
func (e *reactEnv) restart() {
	e.t.Helper()
	r, err := NewReactor(ReactorOptions{
		Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")), Tracker: e.tracker, CodeHost: e.host, Now: e.clock.Now,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
}

// waitForRedBase brings item 7 to the wait for a red base.
func waitForRedBase(t *testing.T) *reactEnv {
	t.Helper()
	e := newReactEnv(t, repairOff())
	e.host.BaseChecks(events.ConclusionFailure)
	e.approve(e.toReview(), headA)
	e.checks(events.ConclusionFailure)
	e.none()
	if e.step() != flow.StepMerge || len(e.handovers()) != 0 {
		t.Fatalf("step %s, handovers %q, want the merge to wait", e.step(), e.handovers())
	}
	return e
}

func TestARedBaseIsWaitedForAcrossRestarts(t *testing.T) {
	t.Parallel()
	t.Run("the base turns green and the head stays red", func(t *testing.T) {
		e := waitForRedBase(t)
		reads := e.host.Reads()
		e.clock.Advance(4 * time.Minute)
		e.react()
		if e.host.Reads() != reads {
			t.Errorf("%d reads before the 5 minutes", e.host.Reads()-reads)
		}
		// The timer falls due while the dispatcher is down.
		e.clock.Advance(3 * time.Minute)
		e.restart()
		e.react()
		e.react()
		if e.step() != flow.StepMerge || e.host.Reads() != reads+1 {
			t.Fatalf("step %s after %d reads, want one more and the wait to go on", e.step(), e.host.Reads()-reads)
		}
		e.host.BaseChecks(events.ConclusionSuccess)
		e.clock.Advance(flow.BaseRetryDelay)
		e.react()
		if fix := e.take(); e.step() != flow.StepFix || !strings.Contains(fix.Session.Prompt, "the checks of "+headA+" ended failure") {
			t.Errorf("step %s, session %+v, want a fix", e.step(), fix.Session)
		}
		if len(e.host.Merges()) != 0 {
			t.Errorf("merges %+v of a red head", e.host.Merges())
		}
	})
	t.Run("the head turns green", func(t *testing.T) {
		e := waitForRedBase(t)
		e.checks(events.ConclusionSuccess)
		if got := e.host.Merges(); e.step() != flow.StepMerged || len(got) != 1 || got[0].Head != headA {
			t.Errorf("step %s, merges %+v", e.step(), got)
		}
		e.clock.Advance(3 * time.Hour)
		e.react()
		if len(e.host.Merges()) != 1 || e.step() != flow.StepMerged {
			t.Errorf("after the timer of the wait: step %s, merges %+v", e.step(), e.host.Merges())
		}
	})
	t.Run("the base stays red", func(t *testing.T) {
		e := waitForRedBase(t)
		for range 23 {
			e.clock.Advance(flow.BaseRetryDelay)
			e.react()
		}
		if e.step() != flow.StepMerge {
			t.Fatalf("step %s after 115 minutes", e.step())
		}
		e.restart()
		e.clock.Advance(flow.BaseRetryDelay)
		e.react()
		e.none()
		if got := e.handovers(); e.step() != flow.StepHandover || len(got) != 1 ||
			got[0] != "the checks of "+headA+" failed, and the checks of the base main are red too" {
			t.Errorf("step %s, handovers %q", e.step(), got)
		}
		if len(e.host.Merges()) != 0 {
			t.Errorf("merges %+v of a red head", e.host.Merges())
		}
	})
}

// A conflict the pull request has before its review is solved first, without
// a review of a head that cannot be merged and without the budget.
func TestAConflictIsSolvedBeforeTheReview(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{ConflictPause: time.Millisecond})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	// GitHub does not know it at the first two reads.
	e.host.UnknownConflicts(2)
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	solve := e.take()
	if e.step() != flow.StepFix || solve.Session.Role != flow.RoleFix || !strings.Contains(solve.Session.Prompt, "conflicts with main") {
		t.Fatalf("step %s, session %+v", e.step(), solve.Session)
	}
	if got := e.itemState(7).SessionsUsed; got != 1 || e.host.Reads() != 3 {
		t.Errorf("%d sessions used after %d reads, want 1 after 3", got, e.host.Reads())
	}

	if err := e.host.Push(e.ctx, ref(7), 12, headB, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Conflict(repo, 12, false); err != nil {
		t.Fatal(err)
	}
	e.finish(solve, `{"head_commit":"`+headB+`"}`)
	e.react()
	review := e.take()
	if review.Session.Role != flow.RoleReview || review.Session.Ref != headB || strings.Contains(review.Session.Prompt, "approved this pull request") {
		t.Errorf("session %+v, want a full review of the new head", review.Session)
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headB)
	if e.step() != flow.StepMerged || e.host.Merges()[0].Head != headB {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// GitHub starts no checks for a pull request with a conflict: the approval
// must not wait for them.
func TestAConflictAtTheApprovalIsSolvedAtOnceAndItsReviewIsNarrow(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	e.approve(review, headA)
	solve := e.take()
	if e.step() != flow.StepFix || e.itemState(7).SessionsUsed != 1 {
		t.Fatalf("step %s, item %+v", e.step(), e.itemState(7))
	}
	if err := e.host.Push(e.ctx, ref(7), 12, headB, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Conflict(repo, 12, false); err != nil {
		t.Fatal(err)
	}
	e.finish(solve, `{"head_commit":"`+headB+`"}`)
	e.react()
	e.checks(events.ConclusionSuccess)
	// Only the commit the second review approves is merged.
	if len(e.host.Merges()) != 0 {
		t.Fatalf("merged %+v before the review", e.host.Merges())
	}
	again := e.take()
	if !strings.Contains(again.Session.Prompt, "approved this pull request at commit "+headA) {
		t.Errorf("the prompt of the second review does not name the approved commit:\n%s", again.Session.Prompt)
	}
	e.approve(again, headB)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 || e.host.Merges()[0].Head != headB {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

// A code host that does not answer does not hold up the review, and a read
// request a stop cut off is answered after the restart, once.
func TestAReadWithoutAnAnswerDoesNotHoldUpTheReview(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{ConflictPause: time.Millisecond})
	e.host.UnknownConflicts(100)
	if review := e.toReview(); review.Session.Role != flow.RoleReview {
		t.Errorf("session %+v, want the review", review.Session)
	}
	if e.host.Reads() != conflictReads {
		t.Errorf("%d reads, want %d", e.host.Reads(), conflictReads)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'error' <> ''`, flow.EventPullRead); n != 1 {
		t.Errorf("%d answers with an error, want 1", n)
	}
}

// stopHost ends the context of the reaction loop during a read.
type stopHost struct {
	CodeHost
	stop context.CancelFunc
}

func (h stopHost) PullFacts(ctx context.Context, repo string, number int) (events.PullState, error) {
	h.stop()
	return events.PullState{}, ctx.Err()
}

// A stop during the read is no answer: after the restart the read is done and
// finds the conflict.
func TestAReadCutOffByAStopIsDoneAgain(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	ctx, stop := context.WithCancel(e.ctx)
	defer stop()
	e.reactor.host = stopHost{CodeHost: e.host, stop: stop}
	_ = e.reactor.ProcessAll(ctx)
	if ctx.Err() == nil {
		t.Fatal("the read did not happen")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventPullRead); n != 0 {
		t.Errorf("%d answers recorded for a read a stop cut off", n)
	}
	e.reactor.host = e.host
	e.react()
	if job := e.take(); e.step() != flow.StepFix || !strings.Contains(job.Session.Prompt, "conflicts with main") {
		t.Errorf("step %s, session %+v, want the conflict solved", e.step(), job.Session)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'conflicts' = '1'`, flow.EventConflictSession); n != 1 {
		t.Errorf("%d events name the first conflict session, want 1", n)
	}
}

func TestAReadRequestOpenAtARestartIsAnsweredOnce(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.toReview()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		pos, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "read/" + ref(7).String() + "/999", Type: EventPullReadRequested, Item: ptr(ref(7)),
			Payload: []byte(`{"request":999,"pull":12,"head":"` + headA + `"}`),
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
	e.react()
	if got := e.host.Reads() - reads; got != 1 {
		t.Errorf("%d reads after the restart, want 1", got)
	}
	// The answer to a request the flow no longer waits for changes nothing.
	if e.step() != flow.StepReview {
		t.Errorf("step %s", e.step())
	}
	e.none()
}

func TestAConflictWithTheBaseGivesAFix(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// The case of pinax#304: the base is red in one check and the head in another,
// so the head is fixed at once, and the refusal names both.
func TestAHeadThatFailsWhereItsRedBaseDoesNotIsFixedAtOnce(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.host.BaseChecks(events.ConclusionFailure, "pages / Build the site")
	e.approve(e.toReview(), headA)
	e.host.FailedChecks(repo, 12, "pr-checks / Title")
	e.checks(events.ConclusionFailure)
	fix := e.take()
	if e.step() != flow.StepFix || !strings.Contains(fix.Session.Prompt, "not failed on main: `pr-checks / Title`") {
		t.Fatalf("step %s, session %+v, want a fix", e.step(), fix.Session)
	}
	var refused flow.MergeOutcome
	var payload []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT payload FROM events WHERE type = $1 AND payload->>'reason' = $2`, flow.EventMergeRefused, flow.RefusedChecksFailed).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &refused); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(refused.FailedChecks, []string{"pr-checks / Title"}) || !slices.Equal(refused.BaseFailedChecks, []string{"pages / Build the site"}) {
		t.Errorf("refusal %s", payload)
	}
}
