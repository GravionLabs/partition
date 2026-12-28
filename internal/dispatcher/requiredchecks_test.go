package dispatcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAMergeThatWaitsOnlyForTheRequiredChecks(t *testing.T) {
	t.Parallel()
	conflicting := open(headA, "")
	conflicting.Mergeable = events.Conflicting
	cases := map[string]struct {
		off      bool
		state    events.PullState
		required string
		err      error
		typ      string
		reason   string
		asked    int
	}{
		"others still run":                  {state: open(headA, ""), required: "success", typ: flow.EventMergeDone, asked: 1},
		"others still run, off by default":  {off: true, state: open(headA, ""), required: "success", typ: flow.EventMergeRefused, reason: flow.RefusedChecksPending},
		"every check passed, off":           {off: true, state: open(headA, "success"), typ: flow.EventMergeDone},
		"a required one runs":               {state: open(headA, ""), typ: flow.EventMergeRefused, reason: flow.RefusedChecksPending, asked: 1},
		"a required one has not reported":   {state: open(headA, "success"), typ: flow.EventMergeRefused, reason: flow.RefusedChecksPending, asked: 1},
		"one that is not required failed":   {state: open(headA, "failure"), required: "success", typ: flow.EventMergeRefused, reason: flow.RefusedChecksFailed},
		"one failed between the reads":      {state: open(headA, ""), required: "failure", typ: flow.EventMergeRefused, reason: flow.RefusedChecksFailed, asked: 1},
		"a conflict":                        {state: conflicting, required: "success", typ: flow.EventMergeRefused, reason: flow.RefusedConflict},
		"another head":                      {state: open(headB, ""), required: "success", typ: flow.EventMergeRefused, reason: flow.RefusedHeadChanged},
		"the required checks were not read": {state: open(headA, ""), required: "success", err: errors.New("HTTP 502"), typ: flow.EventMergeFailed, asked: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			host := &stubHost{reads: []events.PullState{c.state}, required: c.required, requiredErr: c.err}
			m := approvedA
			m.requiredOnly = !c.off
			typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, m)
			if typ != c.typ || o.Reason != c.reason || host.requiredAsked != c.asked {
				t.Errorf("merge = %s %+v after %d reads of the required checks", typ, o, host.requiredAsked)
			}
			if merged := len(host.merged) == 1; merged != (c.typ == flow.EventMergeDone) {
				t.Errorf("merges %q", host.merged)
			}
		})
	}
}

// The read after a merge that failed must not say that checks are pending: no
// event would come for them, and the item would wait for its timer.
func TestAFailedMergeIsJudgedByTheRequiredChecksToo(t *testing.T) {
	t.Parallel()
	host := &stubHost{reads: []events.PullState{open(headA, "")}, required: "success", mergeErr: errors.New("HTTP 502")}
	m := approvedA
	m.requiredOnly = true
	typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, m)
	if typ != flow.EventMergeFailed || o.Error != "HTTP 502" {
		t.Errorf("merge = %s %+v, want the failure", typ, o)
	}
}

func TestAnItemIsMergedOnceItsRequiredChecksPassed(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]bool{"on": true, "off": false} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{RequiredChecksOnly: func(r string) bool { return on && r == repo }})
			e.approve(e.toReview(), headA)
			if e.step() != flow.StepMerge || len(e.host.Merges()) != 0 {
				t.Fatalf("before the checks: step %s, merges %+v", e.step(), e.host.Merges())
			}
			if err := e.host.PassRequired(e.ctx, repo, 12); err != nil {
				t.Fatal(err)
			}
			e.react()
			want, merges := flow.StepMerged, 1
			if !on {
				want, merges = flow.StepMerge, 0
			}
			if e.step() != want || len(e.host.Merges()) != merges {
				t.Errorf("step %s, merges %+v; want %s", e.step(), e.host.Merges(), want)
			}
			e.none()
			if !on {
				return
			}
			// What a check that was not waited for says later changes nothing.
			e.checks(events.ConclusionFailure)
			e.clock.Advance(2 * time.Hour)
			e.react()
			e.none()
			if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
				t.Errorf("after a late failure: step %s, merges %+v", e.step(), e.host.Merges())
			}
		})
	}
}
