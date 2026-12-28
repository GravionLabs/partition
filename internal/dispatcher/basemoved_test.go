package dispatcher

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// waiting brings item number to the merge step with an approved headA whose
// checks still run.
func (e *reactEnv) waiting(number, pull int, files ...string) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(number)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	job := e.take()
	if err := e.host.Push(e.ctx, ref(number), pull, headA, "agent/"+strconv.Itoa(number)+"-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, pull, files...); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+headA+`"}`)
	e.react()
	e.approve(e.take(), headA)
	if step := e.itemState(number).Step; step != flow.StepMerge {
		e.t.Fatalf("item %d in step %s, want merge", number, step)
	}
}

// mergedByHand is what the reader appends for a pull request of no item that a
// person merged.
func (e *reactEnv) mergedByHand(pull int, base string) {
	e.t.Helper()
	body, err := json.Marshal(events.Pull{Pull: pull, BaseRef: base})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.MergedKey(repo, pull), Type: events.PullMerged, Payload: body,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) deadline(number int) time.Time {
	e.t.Helper()
	var st struct {
		Deadline time.Time `json:"deadline"`
	}
	if err := json.Unmarshal(e.itemState(number).State, &st); err != nil {
		e.t.Fatal(err)
	}
	return st.Deadline
}

func TestAMergeByAnotherHandReadsEveryWaitingItemAndSolvesItsConflict(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	e.waiting(7, 12)
	e.waiting(8, 13)
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	reads, deadline := e.host.Reads(), e.deadline(8)
	e.clock.Advance(10 * time.Minute)
	e.mergedByHand(99, "main")
	e.react()
	e.react()
	if got := e.host.Reads() - reads; got != 2 {
		t.Errorf("%d reads, want one for each waiting item", got)
	}
	solve := e.take()
	if solve.Session.Role != "fix" || e.itemState(7).Step != flow.StepFix || e.events(flow.EventConflictSession) != 1 ||
		e.itemState(7).SessionsUsed != 1 {
		t.Fatalf("session %+v, item %+v, %d conflict events", solve.Session, e.itemState(7), e.events(flow.EventConflictSession))
	}
	// Item 8 has no conflict: nothing changes for it.
	e.none()
	if e.itemState(8).Step != flow.StepMerge || !e.deadline(8).Equal(deadline) || e.itemState(8).SessionsUsed != 1 {
		t.Errorf("item 8: %+v, deadline %v, was %v", e.itemState(8), e.deadline(8), deadline)
	}
	// The checks of the old head end later.
	if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionFailure); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	e.none()
	if e.itemState(7).Step != flow.StepFix || e.events(flow.EventConflictSession) != 1 || len(e.host.Merges()) != 0 {
		t.Errorf("after the checks: %+v, %d conflict events, %+v", e.itemState(7), e.events(flow.EventConflictSession), e.host.Merges())
	}
	// The deadline of item 8 still holds.
	e.clock.Advance(50 * time.Minute)
	e.react()
	e.react()
	if step := e.itemState(8).Step; step == flow.StepMerge {
		t.Errorf("item 8 still in %s after its old deadline", step)
	}
}

func TestAMergeOfTheDispatcherReadsTheWaitingItems(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	e.waiting(7, 12)
	e.waiting(8, 13)
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Checks(e.ctx, repo, 13, events.ConclusionSuccess); err != nil {
		t.Fatal(err)
	}
	e.react()
	if got := e.mergedPulls(); !slices.Equal(got, []int{13}) {
		t.Fatalf("merged %v", got)
	}
	e.react()
	if e.itemState(7).Step != flow.StepFix {
		t.Fatalf("item 7: %+v", e.itemState(7))
	}
	// The reader sees the same merge later: it is no new one.
	reads := e.host.Reads()
	e.mergedByHand(13, "main")
	e.react()
	if e.host.Reads() != reads || e.events(flow.EventBaseMoved) != 1 {
		t.Errorf("%d reads and %d notes", e.host.Reads()-reads, e.events(flow.EventBaseMoved))
	}
}

func TestSeveralMergesGiveOneReadAndUnknownIsNoConflict(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{ConflictPause: time.Millisecond})
	e.waiting(7, 12)
	deadline := e.deadline(7)
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	e.host.UnknownConflicts(100)
	reads := e.host.Reads()
	e.mergedByHand(98, "main")
	e.mergedByHand(99, "main")
	for range 3 {
		e.react()
	}
	if got := e.host.Reads() - reads; got != conflictReads {
		t.Errorf("%d reads, want the %d of one answer", got, conflictReads)
	}
	e.none()
	if e.itemState(7).Step != flow.StepMerge || !e.deadline(7).Equal(deadline) || e.events(flow.EventBaseMoved) != 1 {
		t.Errorf("item %+v, %d notes", e.itemState(7), e.events(flow.EventBaseMoved))
	}
	// The item still waits for its checks, and goes on with them.
	e.host.UnknownConflicts(0)
	if err := e.host.Conflict(repo, 12, false); err != nil {
		t.Fatal(err)
	}
	e.checks(events.ConclusionSuccess)
	if e.step() != flow.StepMerged {
		t.Errorf("step %s", e.step())
	}
}

func TestAMoveOfTheBaseCallsNothingWithoutAWaitingItem(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.toReview()
	reads := e.host.Reads()
	e.mergedByHand(99, "main")
	e.react()
	if e.host.Reads() != reads || e.events(flow.EventBaseMoved) != 0 {
		t.Errorf("%d reads, %d notes", e.host.Reads()-reads, e.events(flow.EventBaseMoved))
	}
}

func TestAMergeIntoAnotherBranchMovesNoBase(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.waiting(7, 12)
	reads := e.host.Reads()
	e.mergedByHand(99, "other")
	e.react()
	if e.host.Reads() != reads || e.events(flow.EventBaseMoved) != 0 {
		t.Errorf("%d reads, %d notes", e.host.Reads()-reads, e.events(flow.EventBaseMoved))
	}
}

func TestAnItemOfAnEarlierVersionIsNotReadWhenTheBaseMoves(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{Route: func(string, []string) (string, int, flow.Policy, error) {
		return "default", 15, flow.DefaultPolicy("owner", "main"), nil
	}})
	e.waiting(7, 12)
	reads := e.host.Reads()
	e.mergedByHand(99, "main")
	e.react()
	if e.host.Reads() != reads || e.events(flow.EventBaseMoved) != 0 {
		t.Errorf("%d reads, %d notes", e.host.Reads()-reads, e.events(flow.EventBaseMoved))
	}
}

func TestAPausedRepositoryIsReadOnceThePauseEnds(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.waiting(7, 12)
	if _, _, err := e.store.Pause(e.ctx, repo, "", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	reads := e.host.Reads()
	e.mergedByHand(99, "main")
	e.react()
	if e.host.Reads() != reads || e.step() != flow.StepMerge {
		t.Fatalf("paused: %d reads, step %s", e.host.Reads()-reads, e.step())
	}
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if e.step() != flow.StepFix {
		t.Errorf("after the pause: step %s", e.step())
	}
}

func TestAWithdrawnItemIsNotReadWhenTheBaseMoves(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.waiting(7, 12)
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	if err := e.tracker.Withdraw(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	reads := e.host.Reads()
	e.mergedByHand(99, "main")
	e.react()
	e.none()
	if e.host.Reads() != reads || e.step() != flow.StepHandover {
		t.Errorf("%d reads, step %s", e.host.Reads()-reads, e.step())
	}
}

func TestAConflictFoundWhenTheBaseMovesGoesFirst(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	e.waiting(7, 12, "docs/a.md")
	if err := e.host.Conflict(repo, 12, true); err != nil {
		t.Fatal(err)
	}
	e.mergedByHand(99, "main")
	e.react()
	e.take()
	e.approve(e.approved(8, 13, "docs/a.md"), headA)
	e.react()
	if got := e.mergedPulls(); len(got) != 0 || e.events(events.MergeWaits) != 1 {
		t.Errorf("merged %v, %d waits", got, e.events(events.MergeWaits))
	}
}
