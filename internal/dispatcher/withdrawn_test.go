package dispatcher

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *reactEnv) accept() {
	e.t.Helper()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) withdraw() {
	e.t.Helper()
	if err := e.tracker.Withdraw(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
}

// hookHost runs a function during the first read or the first merge after it
// was set, before a read and after a merge.
type hookHost struct {
	CodeHost
	read, merged func()
}

func (h *hookHost) PullFacts(ctx context.Context, repo string, number int) (events.PullState, error) {
	if f := h.read; f != nil {
		h.read = nil
		f()
	}
	return h.CodeHost.PullFacts(ctx, repo, number)
}

func (h *hookHost) Merge(ctx context.Context, repo string, number int, head, method string) (string, error) {
	commit, err := h.CodeHost.Merge(ctx, repo, number, head, method)
	if f := h.merged; f != nil {
		h.merged = nil
		f()
	}
	return commit, err
}

// hook puts a hookHost between the reaction loop and the fake code host.
func (e *reactEnv) hook() *hookHost {
	h := &hookHost{CodeHost: e.host}
	e.reactor.host = h
	return h
}

func TestAWithdrawnItemStartsNothingAndAnAcceptanceWaitsForItsSession(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.withdraw()
	e.react()
	if got := e.handovers(); e.step() != flow.StepHandover || len(got) != 1 || !strings.HasPrefix(got[0], "the issue was taken back") {
		t.Fatalf("step %s, handovers %q", e.step(), got)
	}
	// Accepted again while the old session still runs: no second one waits.
	e.accept()
	e.react()
	if n := e.count(`SELECT count(*) FROM river_job WHERE finalized_at IS NULL`); n != 1 || e.step() != flow.StepHandover {
		t.Errorf("%d open jobs in step %s, want only the one that runs", n, e.step())
	}
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	// The verdict of the old session merges nothing.
	if len(e.host.Merges()) != 0 || e.step() != flow.StepReview || e.itemState(7).SessionsUsed != 0 {
		t.Fatalf("merges %+v, item %+v, want a new review", e.host.Merges(), e.itemState(7))
	}
	if got := e.tracker.Labels(ref(7)); len(got) != 0 {
		t.Errorf("labels %v, want none", got)
	}
	e.approve(e.take(), headA)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
	// The issue is closed after the merge.
	e.withdraw()
	e.react()
	if e.step() != flow.StepMerged || len(e.handovers()) != 1 {
		t.Errorf("step %s, handovers %q after the close", e.step(), e.handovers())
	}
}

func TestASessionNoWorkerHasTakenIsDropped(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.accept()
	e.react()
	e.withdraw()
	e.react()
	e.none()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventJobDropped); n != 1 || e.step() != flow.StepHandover {
		t.Errorf("%d dropped jobs in step %s", n, e.step())
	}
	e.accept()
	e.react()
	if job := e.take(); job.Session.Role != flow.RoleImplement || e.itemState(7).SessionsUsed != 1 {
		t.Errorf("session %+v, item %+v, want a new start", job.Session, e.itemState(7))
	}
	e.none()
}

func TestAMergeAskedForBeforeAWithdrawalIsNotDone(t *testing.T) {
	t.Parallel()
	// The withdrawal reaches the log after the merge was asked for, during the
	// read right before the call.
	ready := func(t *testing.T) (*reactEnv, *hookHost, *store.ClaimedJob) {
		e := newReactEnv(t, ReactorOptions{})
		review := e.toReview()
		e.checks(events.ConclusionSuccess)
		return e, e.hook(), review
	}
	t.Run("taken back", func(t *testing.T) {
		e, host, review := ready(t)
		host.read = e.withdraw
		e.approve(review, headA)
		e.none()
		if len(e.host.Merges()) != 0 || e.step() != flow.StepHandover || len(e.handovers()) != 1 {
			t.Errorf("merges %+v, step %s, handovers %q", e.host.Merges(), e.step(), e.handovers())
		}
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'reason' = $2`, flow.EventMergeRefused, flow.RefusedWithdrawn); n != 1 {
			t.Errorf("%d merges refused for the withdrawal, want 1", n)
		}
		e.react()
		if len(e.host.Merges()) != 0 {
			t.Errorf("merges %+v on the next sweep", e.host.Merges())
		}
	})
	t.Run("text changed and accepted", func(t *testing.T) {
		e, host, review := ready(t)
		host.read = func() { e.withdraw(); e.accept() }
		e.approve(review, headA)
		again := e.take()
		if len(e.host.Merges()) != 0 || e.step() != flow.StepReview || again.Session.Role != flow.RoleReview || len(e.handovers()) != 0 {
			t.Fatalf("merges %+v, step %s, session %+v", e.host.Merges(), e.step(), again.Session)
		}
		e.approve(again, headA)
		if len(e.host.Merges()) != 1 || e.step() != flow.StepMerged {
			t.Errorf("merges %+v, step %s", e.host.Merges(), e.step())
		}
	})
	t.Run("while GitHub merges", func(t *testing.T) {
		e, host, review := ready(t)
		host.merged = e.withdraw
		e.approve(review, headA)
		if len(e.host.Merges()) != 1 || e.step() != flow.StepMerged || len(e.handovers()) != 0 {
			t.Errorf("merges %+v, step %s, handovers %q", e.host.Merges(), e.step(), e.handovers())
		}
	})
	t.Run("a flow that does not follow withdrawals", func(t *testing.T) {
		e := newReactEnv(t, ReactorOptions{})
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref(7), FlowName: "default", FlowVersion: 3, Step: flow.StepNew})
		})
		if err != nil {
			t.Fatal(err)
		}
		review := e.toReview()
		e.checks(events.ConclusionSuccess)
		e.hook().read = e.withdraw
		e.approve(review, headA)
		if item := e.itemState(7); item.FlowVersion != 3 || item.Step != flow.StepMerged || len(e.host.Merges()) != 1 {
			t.Errorf("item %+v, merges %+v, want v3 to merge as before", item, e.host.Merges())
		}
	})
}

// An item a person has starts anew when its issue is accepted again.
func TestANewAcceptanceOfAHandedOverItemStartsItAnew(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.handOver(flow.RoleReview)
	e.withdraw()
	e.react()
	e.none()
	e.refused("owner", "is withdrawn")
	e.accept()
	e.react()
	if review := e.take(); review.Session.Role != flow.RoleReview || e.itemState(7).SessionsUsed != 0 {
		t.Errorf("session %+v, item %+v", review.Session, e.itemState(7))
	}
	if n := len(e.handovers()); n != 1 || slices.Contains(e.tracker.Labels(ref(7)), "agent:handover") {
		t.Errorf("%d handovers, labels %v", n, e.tracker.Labels(ref(7)))
	}
}
