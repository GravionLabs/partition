package dispatcher

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// A merge of a person closes the issue, whatever step the item was in.
func TestAMergeByAPersonClosesTheIssueInEveryStep(t *testing.T) {
	t.Parallel()
	push := func(e *reactEnv) *store.ClaimedJob {
		e.t.Helper()
		if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
			e.t.Fatal(err)
		}
		e.react()
		job := e.take()
		if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
			e.t.Fatal(err)
		}
		e.react()
		return job
	}
	for name, c := range map[string]struct {
		step   string
		arrive func(e *reactEnv)
	}{
		"implement": {flow.StepImplement, func(e *reactEnv) { push(e) }},
		"review":    {flow.StepReview, func(e *reactEnv) { e.toReview() }},
		"fix": {flow.StepFix, func(e *reactEnv) {
			review := e.toReview()
			e.finish(review, `{"verdict":"changes","commit":"`+headA+`","findings":[{"file":"a.go","line":1,"severity":"blocking","text":"wrong"}],`+evidence+`}`)
			e.react()
		}},
		"merge": {flow.StepMerge, func(e *reactEnv) { e.approve(e.toReview(), headA) }},
		"handover": {flow.StepHandover, func(e *reactEnv) {
			e.finish(e.toReview(), `{"verdict":"unknown"}`)
			e.react()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var woken []string
			opts := repairOff()
			opts.CloseIssues = func(string) bool { return true }
			opts.Closed = func(r string) { woken = append(woken, r) }
			e := newReactEnv(t, opts)
			c.arrive(e)
			if e.step() != c.step || len(e.closes()) != 0 {
				t.Fatalf("step %s, closes %q; want %s and none", e.step(), e.closes(), c.step)
			}
			e.mergeByHand()
			e.react()
			if got := e.closes(); !slices.Equal(got, []string{ref(7).String() + " #12"}) || !slices.Equal(woken, []string{repo}) {
				t.Errorf("step %s, closes %q, woken %q", e.step(), got, woken)
			}
		})
	}
}

// appendMerge puts an event of the merge of a pull request of item 7 in the
// log, as GitHub or as the dispatcher.
func (e *reactEnv) appendMerge(source, key string, pull int, base string) {
	e.t.Helper()
	typ := events.PullMerged
	if source == store.SourceDispatcher {
		typ = flow.EventMergeDone
	}
	payload, err := json.Marshal(map[string]any{"pull": pull, "head": headA, "head_ref": "agent/7-delivery", "base_ref": base})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: source, Key: key, Type: typ, Item: new(ref(7)), Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) closesAsked() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'action'->>'kind' = 'close'`, events.TrackerWrite)
}

func TestTheCloseIsAskedOncePerMerge(t *testing.T) {
	t.Parallel()
	for name, order := range map[string][]string{
		"GitHub first":     {events.SourceGitHub, store.SourceDispatcher},
		"dispatcher first": {store.SourceDispatcher, events.SourceGitHub},
	} {
		t.Run(name, func(t *testing.T) {
			e, woken := closing(t)
			e.approve(e.toReview(), headA)
			e.appendMerge(order[0], "first", 12, "main")
			e.react()
			// The second sight of the merge comes to a loop started anew.
			again, err := NewReactor(ReactorOptions{
				Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")), Tracker: e.tracker, CodeHost: e.host,
				Now: e.clock.Now, CloseIssues: func(string) bool { return true },
			}, RoutineOptions{})
			if err != nil {
				t.Fatal(err)
			}
			e.reactor = again
			e.appendMerge(order[1], "second", 12, "main")
			e.react()
			e.react()
			if n := e.closesAsked(); n != 1 || len(e.closes()) != 1 || len(*woken) != 1 {
				t.Errorf("%d closes asked, closes %q, woken %q; want one of each", n, e.closes(), *woken)
			}
		})
	}
}

func TestAMergeThatIsNotTheItemsIntoTheBaseClosesNothing(t *testing.T) {
	t.Parallel()
	for name, merge := range map[string]struct {
		pull int
		base string
	}{"another pull request": {13, "main"}, "another base": {12, "other"}} {
		for _, source := range []string{events.SourceGitHub, store.SourceDispatcher} {
			t.Run(name+" "+source, func(t *testing.T) {
				e, _ := closing(t)
				e.toReview()
				e.appendMerge(source, "merge", merge.pull, merge.base)
				e.react()
				if n := e.closesAsked(); n != 0 {
					t.Errorf("%d closes asked", n)
				}
			})
		}
	}
}

// A dispatcher that finds the pull request merged into another branch reads
// that with it.
func TestTheMergeReadsTheBaseOfThePullRequest(t *testing.T) {
	t.Parallel()
	state := events.PullState{State: events.StateMerged, Head: headA, BaseRef: "other"}
	typ, o := (merger{host: &stubHost{reads: []events.PullState{state}}}).merge(t.Context(), ref(7), approvedA)
	if typ != flow.EventMergeDone || o.BaseRef != "other" || o.Commit != "" {
		t.Errorf("merge = %s %+v", typ, o)
	}
}

// A person who reopens the issue keeps it open, and so does a revert: the old
// merge is seen again and asks nothing.
func TestAnOldMergeDoesNotCloseTheIssueAgain(t *testing.T) {
	t.Parallel()
	for name, reverted := range map[string]bool{"reopened": false, "reverted": true} {
		t.Run(name, func(t *testing.T) {
			e, _ := closing(t)
			e.merge7()
			if reverted {
				payload, err := json.Marshal(events.Reverted{Pull: 12})
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
					Source: store.SourceDispatcher, Key: "reverted", Type: events.ItemReverted, Item: new(ref(7)), Payload: payload,
				}); err != nil {
					t.Fatal(err)
				}
				e.react()
			}
			e.appendMerge(events.SourceGitHub, "again", 12, "main")
			e.react()
			if n := e.closesAsked(); n != 1 {
				t.Errorf("%d closes asked, want the first only", n)
			}
		})
	}
}

// The merge was done before the setting, or before the update that asks for
// this close: what is in the log and seen again asks nothing.
func TestAMergeSeenBeforeClosesNothingLater(t *testing.T) {
	t.Parallel()
	on := false
	e := newReactEnv(t, ReactorOptions{CloseIssues: func(string) bool { return on }})
	e.approve(e.toReview(), headA)
	e.mergeByHand()
	on = true
	e.appendMerge(store.SourceDispatcher, "later", 12, "main")
	e.react()
	if n := e.closesAsked(); n != 0 || len(e.closes()) != 0 {
		t.Errorf("%d closes asked, closes %q", n, e.closes())
	}
}
