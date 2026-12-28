package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// closeIssue appends what the reader writes when a person closes the issue of
// item 7: the withdrawal of a standing acceptance and item.closed.
func (e *reactEnv) closeIssue(at int) {
	e.t.Helper()
	e.withdraw()
	e.closed(at)
}

func (e *reactEnv) closed(at int) {
	e.t.Helper()
	payload, _ := json.Marshal(events.Closed{Number: 7, Reason: "completed"})
	item := ref(7)
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.IssueClosedKey(repo, 7, time.Unix(int64(at), 0)),
		Type: events.ItemClosed, Item: &item, Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

// onVersion puts item 7 on a version of the default flow before it starts.
func (e *reactEnv) onVersion(version int) {
	e.t.Helper()
	e.put(store.Item{Ref: ref(7), FlowName: "default", FlowVersion: version, Step: flow.StepNew})
}

func (e *reactEnv) labeled() bool { return slices.Contains(e.tracker.Labels(ref(7)), "agent:handover") }

func (e *reactEnv) comments() int {
	n := 0
	for _, w := range e.tracker.Writes() {
		if w.Kind == fake.WriteHandover || w.Kind == fake.WriteClose {
			n++
		}
	}
	return n
}

// handedOver brings item 7 on the version to a handover with a pull request
// and no session in flight.
func handedOver(t *testing.T, version int) *reactEnv {
	t.Helper()
	e := newReactEnv(t, repairOff())
	if version != 0 {
		e.onVersion(version)
	}
	review := e.toReview()
	e.finish(review, `{"verdict":"unknown"}`)
	e.react()
	if e.step() != flow.StepHandover || !e.labeled() {
		t.Fatalf("step %s, want a handover with its label", e.step())
	}
	return e
}

var versions = []int{1, 3, 0} // 0 is the latest

func forVersions(t *testing.T, run func(t *testing.T, version int)) {
	for _, v := range versions {
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) { run(t, v) })
	}
}

func TestClosingTheIssueOfAHandedOverItemEndsIt(t *testing.T) {
	t.Parallel()
	forVersions(t, func(t *testing.T, v int) {
		e := handedOver(t, v)
		written := e.comments()
		e.closeIssue(1)
		e.react()
		e.react()
		if e.step() != flow.StepClosed || e.labeled() || e.comments() != written {
			t.Errorf("step %s, labeled %v, %d comments", e.step(), e.labeled(), e.comments()-written)
		}
		if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'to' = $2`, flow.EventStepChanged, flow.StepClosed); n != 1 {
			t.Errorf("%d step changes to closed, want 1", n)
		}
		e.none()
	})
}

func TestAnOpenIssueThatWasOnlyChangedStaysHandedOver(t *testing.T) {
	t.Parallel()
	e := handedOver(t, 0)
	e.withdraw()
	e.react()
	if e.step() != flow.StepHandover || !e.labeled() {
		t.Errorf("step %s, labeled %v", e.step(), e.labeled())
	}
}

func TestASessionInFlightIsWaitedForAndItsResultChangesNothing(t *testing.T) {
	t.Parallel()
	forVersions(t, func(t *testing.T, v int) {
		e := newReactEnv(t, repairOff())
		if v != 0 {
			e.onVersion(v)
		}
		review := e.toReview()
		// Its pull request is closed during the review: a handover.
		if err := e.host.Close(e.ctx, repo, 12); err != nil {
			t.Fatal(err)
		}
		e.react()
		if e.step() != flow.StepHandover {
			t.Skipf("step %s: this version waits for the session", e.step())
		}
		e.closeIssue(1)
		e.react()
		if e.step() != flow.StepHandover {
			t.Fatalf("step %s with a session in flight", e.step())
		}
		e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
		e.react()
		if e.step() != flow.StepClosed || e.labeled() || len(e.host.Merges()) != 0 {
			t.Errorf("step %s, labeled %v, merges %v", e.step(), e.labeled(), e.host.Merges())
		}
		e.none()
	})
}

func TestAClosedIssueDoesNotMoveAnItemInAnotherStep(t *testing.T) {
	t.Parallel()
	// v1 and v3 go on with their work; v3 ends it once it is handed over.
	e := newReactEnv(t, repairOff())
	e.onVersion(3)
	review := e.toReview()
	e.closeIssue(1)
	e.react()
	if e.step() != flow.StepReview {
		t.Fatalf("step %s, want review", e.step())
	}
	e.finish(review, `{"verdict":"unknown"}`)
	e.react()
	if e.step() != flow.StepClosed || e.labeled() {
		t.Errorf("step %s, labeled %v", e.step(), e.labeled())
	}
}

func TestAReopenedIssueStartsTheItemAnew(t *testing.T) {
	t.Parallel()
	forVersions(t, func(t *testing.T, v int) {
		e := handedOver(t, v)
		e.closeIssue(1)
		e.react()
		e.acceptAgain(7)
		e.react()
		job := e.take()
		want := flow.RoleReview
		if v == 1 {
			want = flow.RoleImplement
		}
		if job.Session.Role != want || e.labeled() {
			t.Errorf("session %s, labeled %v; want %s", job.Session.Role, e.labeled(), want)
		}
		if used := e.itemState(7).SessionsUsed; used > 1 {
			t.Errorf("%d sessions used, want a new budget", used)
		}
		e.none()
	})
}

// The close and the new acceptance reach the loop together.
func TestAClosedAndReopenedIssueIsProcessedInOrder(t *testing.T) {
	t.Parallel()
	forVersions(t, func(t *testing.T, v int) {
		e := handedOver(t, v)
		e.closeIssue(1)
		e.acceptAgain(7)
		e.react()
		if e.take(); e.step() == flow.StepClosed || e.step() == flow.StepHandover {
			t.Errorf("step %s, want it started anew", e.step())
		}
		e.none()
	})
}

func TestAReacceptedIssueWaitsForTheSessionInFlight(t *testing.T) {
	t.Parallel()
	forVersions(t, func(t *testing.T, v int) {
		e := newReactEnv(t, repairOff())
		if v != 0 {
			e.onVersion(v)
		}
		review := e.toReview()
		if err := e.host.Close(e.ctx, repo, 12); err != nil {
			t.Fatal(err)
		}
		e.react()
		if e.step() != flow.StepHandover {
			t.Skipf("step %s: this version waits for the session", e.step())
		}
		e.closeIssue(1)
		e.acceptAgain(7)
		e.react()
		e.none()
		e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
		e.react()
		if job := e.take(); job.Session.Role != flow.RoleImplement || len(e.host.Merges()) != 0 {
			t.Errorf("session %s, merges %v", job.Session.Role, e.host.Merges())
		}
		e.none()
	})
}

func TestAMergeByAPersonEndsTheItemInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, v := range []int{3, 0} {
		for _, mergeFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("v%d merge first %v", v, mergeFirst), func(t *testing.T) {
				e := handedOver(t, v)
				merge := func() {
					if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
						t.Fatal(err)
					}
					e.react()
				}
				shut := func() { e.closeIssue(1); e.react() }
				if mergeFirst {
					merge()
					shut()
				} else {
					shut()
					merge()
				}
				e.react()
				if e.step() != flow.StepMerged || e.labeled() {
					t.Errorf("step %s, labeled %v", e.step(), e.labeled())
				}
			})
		}
	}
}

func TestAFailedRemovalOfTheLabelIsTriedAgainByTime(t *testing.T) {
	t.Parallel()
	e := handedOver(t, 0)
	e.tracker.Fail(errors.New("GitHub is down"))
	e.closeIssue(1)
	for range 3 {
		e.react()
	}
	if e.step() != flow.StepClosed || !e.labeled() {
		t.Fatalf("step %s, labeled %v", e.step(), e.labeled())
	}
	e.tracker.Fail(nil)
	e.clock.Advance(2 * closeRetryMax)
	e.react()
	e.react()
	if e.step() != flow.StepClosed || e.labeled() {
		t.Errorf("step %s, labeled %v", e.step(), e.labeled())
	}
}

func TestClosedItemsAreWatchedNoLonger(t *testing.T) {
	t.Parallel()
	e := handedOver(t, 0)
	watched := func() []int {
		got, err := e.store.WatchedItems(e.ctx, repo)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := watched(); !slices.Equal(got, []int{7}) {
		t.Errorf("watched %v", got)
	}
	e.closeIssue(1)
	e.react()
	if got := watched(); len(got) != 0 {
		t.Errorf("watched %v after the close", got)
	}
}

func (e *reactEnv) put(item store.Item) {
	e.t.Helper()
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, item)
	}); err != nil {
		e.t.Fatal(err)
	}
}
