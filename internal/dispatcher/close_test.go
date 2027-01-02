package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// closing is a reaction loop that closes the issues it merged and records the
// repositories it wakes the reader for.
func closing(t *testing.T) (*reactEnv, *[]string) {
	t.Helper()
	var woken []string
	e := newReactEnv(t, ReactorOptions{
		CloseIssues: func(r string) bool { return r == repo },
		Closed:      func(r string) { woken = append(woken, r) },
	})
	return e, &woken
}

// merge7 delivers item 7 with pull request 12 up to its merge.
func (e *reactEnv) merge7() {
	e.t.Helper()
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
	if e.step() != flow.StepMerged {
		e.t.Fatalf("step %s, want merged", e.step())
	}
}

func (e *reactEnv) closes() []string {
	var out []string
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteClose {
			out = append(out, w.Item.String()+" "+w.Text)
		}
	}
	return out
}

func (e *reactEnv) closeFailures() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = 'close'`, events.TrackerWriteFailed)
}

func TestAMergeClosesTheIssueOnceAndWakesTheReader(t *testing.T) {
	t.Parallel()
	e, woken := closing(t)
	e.merge7()
	want := []string{ref(7).String() + " #12"}
	if got := e.closes(); !slices.Equal(got, want) || !slices.Equal(*woken, []string{repo}) {
		t.Fatalf("closes %q, woken %q", got, *woken)
	}
	// The reader sees the closed issue; the merged item ignores it.
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.WithdrawalOf(events.AcceptedKey(repo, 7, "fake-7")), Type: events.ItemWithdrawn, Item: new(ref(7)),
	}); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(2 * time.Hour)
	e.react()
	e.react()
	if got := e.closes(); !slices.Equal(got, want) || len(*woken) != 1 || e.step() != flow.StepMerged {
		t.Errorf("after the withdrawal: closes %q, woken %q, step %s", got, *woken, e.step())
	}
	e.none()
}

func TestWithoutTheSettingAMergeClosesNothing(t *testing.T) {
	t.Parallel()
	for name, of := range map[string]func(string) bool{"default": nil, "another repository": func(r string) bool { return r != repo }} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{CloseIssues: of, Closed: func(string) { t.Error("the reader was woken") }})
			e.merge7()
			if got := e.closes(); len(got) != 0 {
				t.Errorf("closes %q", got)
			}
		})
	}
}

// A pull request that names the issue is merged before the issue is accepted,
// as a partial one or before the issue was opened again: the event waits for
// the acceptance and closes nothing then.
func TestAMergeFromBeforeTheAcceptanceClosesNothing(t *testing.T) {
	t.Parallel()
	e, woken := closing(t)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: "merged-before-acceptance", Type: events.PullMerged, Item: new(ref(7)),
		Payload: []byte(`{"pull":12,"base_ref":"main"}`),
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.accept()
	e.react()
	if got := e.closes(); len(got) != 0 || len(*woken) != 0 || e.step() != flow.StepImplement {
		t.Errorf("closes %q, woken %q, step %s", got, *woken, e.step())
	}
}

// A person merges while the dispatcher waits for the checks: its read finds
// the pull request merged and names no commit of its own. Here the log has that
// outcome only, not the event of GitHub.
func TestAMergeFoundDoneClosesTheIssue(t *testing.T) {
	t.Parallel()
	e, woken := closing(t)
	e.approve(e.toReview(), headA)
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.reactor.host = &stubHost{reads: []events.PullState{{State: events.StateMerged, Head: headA, BaseRef: "main"}}}
	e.react()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND NOT payload ? 'commit'`, flow.EventMergeDone); e.step() != flow.StepMerged || n != 1 {
		t.Fatalf("step %s, %d merges done without a commit", e.step(), n)
	}
	if got := e.closes(); !slices.Equal(got, []string{ref(7).String() + " #12"}) || len(*woken) != 1 {
		t.Errorf("closes %q, woken %q", got, *woken)
	}
}

func TestAnIssueClosedAlreadyIsLeftAlone(t *testing.T) {
	t.Parallel()
	e, _ := closing(t)
	e.tracker.CloseByHand(ref(7))
	e.merge7()
	if got := e.closes(); len(got) != 0 {
		t.Errorf("closes %q", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'kind' = 'close'`, events.TrackerWriteDone); n != 1 {
		t.Errorf("%d closes recorded as done, want 1", n)
	}
}

// A merged item may get no further event, so a failed close is tried again by
// time, never by the events of its own failures.
func TestAFailedCloseIsTriedAgainByTimeAndNotInALoop(t *testing.T) {
	t.Parallel()
	e, woken := closing(t)
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.tracker.Fail(errors.New("GitHub is down"))
	e.approve(review, headA)
	for range 3 {
		e.react()
	}
	if n := e.closeFailures(); n != 1 || len(*woken) != 0 {
		t.Fatalf("%d failures before the wait is over, woken %q; want 1 and none", n, *woken)
	}
	e.clock.Advance(closeRetry)
	for range 3 {
		e.react()
	}
	if n := e.closeFailures(); n != 2 {
		t.Fatalf("%d failures after one wait, want 2", n)
	}
	e.tracker.Fail(nil)
	e.clock.Advance(closeRetry)
	e.react()
	if got := e.closes(); len(got) != 0 {
		t.Errorf("the second wait is as short as the first: %q", got)
	}
	e.clock.Advance(closeRetry)
	e.react()
	e.react()
	if got := e.closes(); len(got) != 1 || len(*woken) != 1 {
		t.Errorf("closes %q, woken %q; want one of each", got, *woken)
	}
}

// stopTracker ends the process, as a panic of the call, before the close is
// recorded.
type stopTracker struct{ *fake.Tracker }

func (stopTracker) Close(context.Context, store.ItemRef, int) error { panic("killed") }

func TestACloseCutOffByAStopIsDoneAfterTheRestart(t *testing.T) {
	t.Parallel()
	e, woken := closing(t)
	review := e.toReview()
	e.checks(events.ConclusionSuccess)
	e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	e.reactor.tracker = stopTracker{e.tracker}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the close did not happen")
			}
		}()
		_ = e.reactor.ProcessAll(e.ctx)
	}()
	again, err := NewReactor(ReactorOptions{
		Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")), Tracker: e.tracker, CodeHost: e.host,
		Now: e.clock.Now, Closed: func(r string) { *woken = append(*woken, r) },
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	e.reactor = again
	e.react()
	e.react()
	if got := e.closes(); len(got) != 1 || len(*woken) != 1 || len(e.host.Merges()) != 1 {
		t.Errorf("closes %q, woken %q, merges %+v; want one of each", got, *woken, e.host.Merges())
	}
}

// Item 8 waited only for item 7: it is accepted by the read right after the
// close, and its session is there without another reconcile.
func TestAnItemThatWaitedForTheMergedOneStartsAtOnce(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.reactor.closeIssues = func(string) bool { return true }
	wake := make(chan string, 1)
	e.reactor.closed = func(r string) { wake <- r }
	e.tracker.Block(ref(8), ref(7))
	if err := e.tracker.Read(e.ctx, repo); err != nil {
		t.Fatal(err)
	}
	e.merge7()
	if got := e.item(8); len(got) != 0 {
		t.Fatalf("item 8 before the read: %v", types(got))
	}
	if err := e.tracker.Read(e.ctx, <-wake); err != nil {
		t.Fatal(err)
	}
	e.react()
	if job := e.take(); job.Item != ref(8) || job.Session.Role != flow.RoleImplement {
		t.Errorf("next session %+v", job)
	}
	var merged, closed, accepted int64
	for _, ev := range append(e.item(7), e.item(8)...) {
		switch {
		case ev.Type == flow.EventMergeDone:
			merged = ev.Position
		case ev.Type == events.TrackerWriteDone && strings.HasSuffix(ev.Key, "/"+writeClose):
			closed = ev.Position
		case ev.Type == events.ItemAccepted && *ev.Item == ref(8):
			accepted = ev.Position
		}
	}
	if merged == 0 || merged >= closed || closed >= accepted {
		t.Errorf("merged at %d, closed at %d, accepted at %d; want this order", merged, closed, accepted)
	}
}
