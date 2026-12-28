package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// twoWaiting brings the items 7 and 8 to an approved head whose checks still
// run, headA of pull request 12 and headB of 13, on a red base.
func twoWaiting(t *testing.T) *reactEnv {
	t.Helper()
	e := newReactEnv(t, ReactorOptions{})
	e.host.BaseChecks(events.ConclusionFailure)
	e.approve(e.toReview(), headA)
	if err := e.tracker.Accept(e.ctx, ref(8)); err != nil {
		t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(8), 13, headB, "agent/8-delivery"); err != nil {
		t.Fatal(err)
	}
	e.finish(implement, `{"number":13,"head_commit":"`+headB+`"}`)
	e.react()
	e.approve(e.take(), headB)
	return e
}

func (e *reactEnv) checksOf(pull int, conclusion string) {
	e.t.Helper()
	if err := e.host.Checks(e.ctx, repo, pull, conclusion); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) steps() [2]string {
	e.t.Helper()
	return [2]string{e.itemState(7).Step, e.itemState(8).Step}
}

func TestARedBaseIsRepairedByOneItemWhileTheOtherWaits(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.checksOf(12, events.ConclusionFailure)
	e.checksOf(13, events.ConclusionFailure)
	e.react()
	repair := e.take()
	if s := repair.Session; repair.Item != ref(7) || s.Role != flow.RoleRepair || s.Ref != headA || s.ResultSchema != "verdict" ||
		!strings.Contains(s.Prompt, "the checks of the base main are red too") {
		t.Fatalf("session of %s %+v, want the repair for item 7", repair.Item, s)
	}
	if got := e.steps(); got != [2]string{flow.StepRepair, flow.StepMerge} {
		t.Fatalf("steps %v, want the second item to wait", got)
	}
	e.none()
	// The other item asks again, also of a new process, and starts none.
	e.restart()
	for range 5 {
		e.clock.Advance(time.Minute)
		if _, err := e.store.Heartbeat(e.ctx, e.worker, repair.LeaseRef); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND item_number = 8 AND payload->>'by' = $2`, flow.EventClaimRefused, ref(7).String()); n != 2 {
		t.Errorf("%d refused claims, want one per read", n)
	}

	// The session ran the checks again: those of item 7 pass, the base still
	// runs, and an approval of the repair merges what the review approved.
	e.host.BaseChecks("")
	e.checksOf(12, events.ConclusionSuccess)
	e.finish(repair, `{"verdict":"approve","commit":"`+headA+`","findings":[]}`)
	e.react()
	if got := e.host.Merges(); e.steps() != [2]string{flow.StepMerged, flow.StepMerge} || len(got) != 1 || got[0].Head != headA {
		t.Fatalf("steps %v, merges %+v", e.steps(), got)
	}
	// With the merge the claim has ended: a base that is red again is looked at
	// by the next item at its next read.
	e.host.BaseChecks(events.ConclusionFailure)
	e.clock.Advance(flow.BaseRetryDelay)
	e.react()
	if next := e.take(); next.Item != ref(8) || next.Session.Role != flow.RoleRepair {
		t.Errorf("session of %s %+v, want the repair for item 8", next.Item, next.Session)
	}
	if got := e.itemState(8).SessionsUsed; got != 1 {
		t.Errorf("%d sessions used, a repair does not count", got)
	}
}

// Two reactions at the same time ask for the claim, and one gets it.
func TestTwoItemsAtTheSameTimeGetOneClaim(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.checksOf(12, events.ConclusionFailure)
	e.checksOf(13, events.ConclusionFailure)
	var both sync.WaitGroup
	for _, n := range []int{7, 8} {
		both.Go(func() {
			if err := e.reactor.ProcessItem(e.ctx, ref(n)); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventClaimed); n != 1 {
		t.Errorf("%d claims granted, want 1", n)
	}
	got := e.steps()
	if slices.Sort(got[:]); got != [2]string{flow.StepMerge, flow.StepRepair} {
		t.Errorf("steps %v, want one repair", got)
	}
}

func TestADiagnosisOfTheBaseKeepsTheOthersWaiting(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.checksOf(12, events.ConclusionFailure)
	e.checksOf(13, events.ConclusionFailure)
	e.react()
	e.finish(e.take(), `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"The runner is gone."}]}`)
	e.react()
	if got := e.handovers(); e.itemState(7).Step != flow.StepHandover || len(got) != 1 || !strings.HasSuffix(got[0], "a person has to decide: The runner is gone") {
		t.Fatalf("handovers %q", got)
	}
	for range 23 {
		e.clock.Advance(flow.BaseRetryDelay)
		e.react()
	}
	e.none()
	if got := e.itemState(8).Step; got != flow.StepMerge {
		t.Errorf("step %s, want the wait to go on", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventRepairSession); n != 1 {
		t.Errorf("%d repair sessions for one red base", n)
	}
}

func TestARepairNoWorkerTookFreesTheBaseWhenItsIssueIsTakenBack(t *testing.T) {
	t.Parallel()
	e := twoWaiting(t)
	e.checksOf(12, events.ConclusionFailure)
	e.checksOf(13, events.ConclusionFailure)
	e.react()
	e.withdraw()
	e.react()
	e.none()
	e.clock.Advance(flow.BaseRetryDelay)
	e.react()
	if next := e.take(); next.Item != ref(8) || next.Session.Role != flow.RoleRepair {
		t.Errorf("session of %s %+v, want the repair for item 8", next.Item, next.Session)
	}
}

// What a repair pushes is merged only after a review of exactly that commit.
func TestWhatARepairPushedIsReviewedBeforeTheMerge(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.host.FailMerges(errors.New("HTTP 405"), false)
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	for range 2 {
		e.clock.Advance(time.Minute)
		e.react()
	}
	repair := e.take()
	if repair.Session.Role != flow.RoleRepair || !strings.Contains(repair.Session.Prompt, "failed 3 times; last: HTTP 405") {
		t.Fatalf("session %+v", repair.Session)
	}
	e.host.FailMerges(nil, false)
	if err := e.host.Push(e.ctx, ref(7), 12, headB, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	merges := len(e.host.Merges())
	e.finish(repair, `{"verdict":"approve","commit":"`+headB+`","findings":[]}`)
	e.checks(events.ConclusionSuccess)
	again := e.take()
	if len(e.host.Merges()) != merges || again.Session.Role != flow.RoleReview || again.Session.Ref != headB {
		t.Fatalf("merges %+v, session %+v, want a review first", e.host.Merges(), again.Session)
	}
	e.approve(again, headB)
	if got := e.host.Merges(); e.step() != flow.StepMerged || got[len(got)-1].Head != headB {
		t.Errorf("step %s, merges %+v", e.step(), got)
	}
}

// An item that started on version 4 keeps it, and gets no repair.
func TestAnItemOnV4OnlyWaitsForARedBase(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(7), FlowName: "default", FlowVersion: 4, Step: flow.StepNew})
	}); err != nil {
		t.Fatal(err)
	}
	e.host.BaseChecks(events.ConclusionFailure)
	e.approve(e.toReview(), headA)
	e.checks(events.ConclusionFailure)
	e.none()
	if item := e.itemState(7); item.FlowVersion != 4 || item.Step != flow.StepMerge {
		t.Errorf("item %+v, want v4 to wait", item)
	}
}
