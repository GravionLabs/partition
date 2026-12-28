package dispatcher

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// approved brings item number to a review of its pull request with green checks
// and these files, and returns the claimed review.
func (e *reactEnv) approved(number, pull int, files ...string) *store.ClaimedJob {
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
	if err := e.host.Checks(e.ctx, repo, pull, events.ConclusionSuccess); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	return e.take()
}

// conflicted brings the item to the session that solves the conflict of its
// approved pull request and returns that session.
func (e *reactEnv) conflicted(number, pull int, files ...string) *store.ClaimedJob {
	e.t.Helper()
	review := e.approved(number, pull, files...)
	if err := e.host.Conflict(repo, pull, true); err != nil {
		e.t.Fatal(err)
	}
	e.approve(review, headA)
	if step := e.itemState(number).Step; step != flow.StepFix {
		e.t.Fatalf("item %d in step %s, want the fix of its conflict", number, step)
	}
	return e.take()
}

// solved ends the session of a conflict and the review of its solution.
func (e *reactEnv) solved(fix *store.ClaimedJob, number, pull int) {
	e.t.Helper()
	if err := e.host.Conflict(repo, pull, false); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.Push(e.ctx, ref(number), pull, headB, "agent/"+strconv.Itoa(number)+"-delivery"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(fix, `{"branch":"agent/`+strconv.Itoa(number)+`-delivery","head_commit":"`+headB+`"}`)
	e.react()
	if err := e.host.Checks(e.ctx, repo, pull, events.ConclusionSuccess); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	e.approve(e.take(), headB)
	e.react()
}

func (e *reactEnv) mergedPulls() []int {
	var out []int
	for _, m := range e.host.Merges() {
		out = append(out, m.Pull)
	}
	return out
}

// moreSlots lets the worker hold the sessions of two items.
func (e *reactEnv) moreSlots() {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `UPDATE workers SET slots = 5`); err != nil {
		e.t.Fatal(err)
	}
}

func TestAMergeOfTheSameFileWaitsForTheItemWithTheConflict(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	fix := e.conflicted(7, 12, "docs/a.md", "docs/b.md")
	e.approve(e.approved(8, 13, "docs/b.md", "docs/c.md"), headA)
	e.react()
	if got := e.mergedPulls(); len(got) != 0 || e.itemState(8).Step != flow.StepMerge {
		t.Fatalf("merged %v, item 8 in %s; want it to wait", got, e.itemState(8).Step)
	}
	if n := e.events(events.MergeWaits); n != 1 {
		t.Errorf("%d events of the wait, want 1", n)
	}
	// While it waits, nothing is read again for two minutes.
	reads := e.host.Reads()
	e.react()
	e.react()
	if got := e.host.Reads(); got != reads {
		t.Errorf("%d reads while it waits", got-reads)
	}
	// The session of the conflict goes on meanwhile.
	for range 2 {
		e.clock.Advance(mergeWaitRead / 2)
		if _, err := e.store.Heartbeat(e.ctx, e.worker, fix.LeaseRef); err != nil {
			t.Fatal(err)
		}
	}
	e.react()
	if got := e.host.Reads(); got == reads || e.events(events.MergeWaits) != 1 {
		t.Errorf("%d reads after two minutes, %d events", got-reads, e.events(events.MergeWaits))
	}
	e.solved(fix, 7, 12)
	e.react()
	if got := e.mergedPulls(); !slices.Equal(got, []int{12, 13}) || e.itemState(8).Step != flow.StepMerged {
		t.Errorf("merged %v, item 8 in %s; want 12, then 13", got, e.itemState(8).Step)
	}
	if n := len(e.handovers()); n != 0 {
		t.Errorf("handovers %q", e.handovers())
	}
}

func TestAMergeWithoutASharedFileDoesNotWait(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	e.conflicted(7, 12, "docs/a.md")
	e.approve(e.approved(8, 13, "docs/c.md"), headA)
	e.react()
	if got := e.mergedPulls(); !slices.Equal(got, []int{13}) || e.events(events.MergeWaits) != 0 {
		t.Errorf("merged %v with %d waits, want 13 at once", got, e.events(events.MergeWaits))
	}
}

func TestTheWaitForAConflictEnds(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(e *reactEnv, fix *store.ClaimedJob){
		"after half an hour": func(e *reactEnv, _ *store.ClaimedJob) { e.clock.Advance(conflictFirst) },
		"with a handover": func(e *reactEnv, _ *store.ClaimedJob) {
			if err := e.takeOver("owner"); err != nil {
				e.t.Fatal(err)
			}
		},
		"with a withdrawal": func(e *reactEnv, _ *store.ClaimedJob) { e.withdraw() },
	} {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.moreSlots()
			fix := e.conflicted(7, 12, "docs/a.md")
			e.approve(e.approved(8, 13, "docs/a.md"), headA)
			if got := e.mergedPulls(); len(got) != 0 {
				t.Fatalf("merged %v, want none", got)
			}
			end(e, fix)
			e.react()
			e.react()
			if got := e.mergedPulls(); !slices.Equal(got, []int{13}) {
				t.Errorf("merged %v, want 13", got)
			}
		})
	}
}

// The first conflict decides, so the two never wait for each other.
func TestOfTwoItemsWithAConflictTheLaterOneWaits(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.moreSlots()
	first := e.conflicted(7, 12, "docs/a.md")
	e.clock.Advance(time.Minute)
	second := e.conflicted(8, 13, "docs/a.md")
	e.solved(second, 8, 13)
	if got := e.mergedPulls(); len(got) != 0 {
		t.Fatalf("merged %v, want none", got)
	}
	e.solved(first, 7, 12)
	e.react()
	if got := e.mergedPulls(); !slices.Equal(got, []int{12, 13}) {
		t.Errorf("merged %v, want 12, then 13", got)
	}
}

func TestFilesThatCannotBeReadHoldNothingBack(t *testing.T) {
	t.Parallel()
	first := []store.ConflictedItem{{Item: ref(7), Pull: 12}}
	e := newReactEnv(t, ReactorOptions{})
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "a"); err != nil {
		t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, 12, "docs/a.md"); err != nil {
		t.Fatal(err)
	}
	waits := func() bool {
		return e.reactor.waitsFor(e.ctx, "k", repo, 12, events.PullState{}, first) != nil
	}
	if !waits() {
		t.Fatal("no wait for a shared file")
	}
	e.host.FailFiles(errors.New("HTTP 502"))
	if waits() {
		t.Error("it waits although the files cannot be read")
	}
}
