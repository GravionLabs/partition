package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

const draftReason = "the merge was refused: draft: pull request #12 is a draft; mark it as ready for review and give the item back"

func (e *reactEnv) draft(draft bool) {
	e.t.Helper()
	if err := e.host.Draft(repo, 12, draft); err != nil {
		e.t.Fatal(err)
	}
}

// handedOverAsDraft checks that the item was handed over after one request to
// merge, without a merge call or a session.
func (e *reactEnv) handedOverAsDraft() {
	e.t.Helper()
	if e.step() != flow.StepHandover || len(e.host.Merges()) != 0 {
		e.t.Fatalf("step %s, merges %+v, want a handover without a merge call", e.step(), e.host.Merges())
	}
	if got := e.handovers(); !slices.Equal(got, []string{draftReason}) {
		e.t.Errorf("handovers %q", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, flow.EventRepairSession, flow.EventMergeFailed); n != 0 {
		e.t.Errorf("%d repair sessions or failed merges, want none", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventMergeRequested); n != 1 {
		e.t.Errorf("%d merges asked for, want one", n)
	}
	e.none() // no session waits for a worker
}

// Items run on every version, and none of them knows the reason: each hands
// over at once.
func TestEveryVersionHandsOverAnApprovedDraft(t *testing.T) {
	t.Parallel()
	for _, f := range flow.Builtin().All() {
		if f.Name() != "default" {
			continue
		}
		t.Run(fmt.Sprintf("v%d", f.Version()), func(t *testing.T) {
			only, err := flow.NewRegistry(f)
			if err != nil {
				t.Fatal(err)
			}
			e := newReactEnv(t, ReactorOptions{Flows: only})
			review := e.toReview()
			e.draft(true)
			e.checks(events.ConclusionSuccess)
			e.approve(review, headA)
			e.handedOverAsDraft()
		})
	}
}

func TestADraftThatIsReadyAndGivenBackIsMerged(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	review := e.toReview()
	e.draft(true)
	// The checks have not finished: the handover does not wait for them.
	e.approve(review, headA)
	e.handedOverAsDraft()
	e.checks(events.ConclusionSuccess)
	e.clock.Advance(flow.MergeRetryDelay)
	e.react()
	e.handedOverAsDraft() // nothing marks it as ready or tries again

	e.draft(false)
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.approve(e.take(), headA)
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestADraftIsRefusedBeforeItsConflictAndChecks(t *testing.T) {
	t.Parallel()
	state := open(headA, events.ConclusionFailure)
	state.Draft, state.Mergeable = true, events.Conflicting
	host := &stubHost{reads: []events.PullState{state}}
	typ, o := (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedDraft || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
}

// A pull request made a draft between the read and the merge call.
func TestADraftFoundAfterAFailedMergeCallIsRefused(t *testing.T) {
	t.Parallel()
	draft := open(headA, "success")
	draft.Draft = true
	host := &stubHost{reads: []events.PullState{open(headA, "success"), draft}, mergeErr: errors.New("HTTP 405")}
	typ, o := (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedDraft || len(host.merged) != 1 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
}
