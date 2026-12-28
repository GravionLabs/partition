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

// behindConflict is a bench with a conflict of item 7 in docs/a.md and an
// approved item 8 that changes the files.
func behindConflict(t *testing.T, files ...string) *trainBench {
	t.Helper()
	b := newTrainBench(t, 0)
	b.approved(7, 12, headA, "docs/a.md")
	b.check(b.host.Conflict(repo, 12, true))
	item := b.m.items[ref(7)]
	item.Step = flow.StepFix
	b.m.items[ref(7)] = item
	b.m.write(store.SourceDispatcher, flow.EventConflictSession, ptr(ref(7)), map[string]int{"pull": 12})
	b.approved(8, 13, headB, files...)
	b.ask(8, 13, headB)
	b.check(b.pass())
	return b
}

func TestAMergeWithoutASharedFileDoesNotWait(t *testing.T) {
	t.Parallel()
	behindConflict(t, "docs/c.md").wantMerged(13)
}

func TestTheWaitForAConflictEnds(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(b *trainBench){
		"after half an hour": func(b *trainBench) { b.m.clock.Advance(30 * time.Minute) },
		"with a handover": func(b *trainBench) {
			item := b.m.items[ref(7)]
			item.Step = flow.StepHandover
			b.m.items[ref(7)] = item
		},
		"with a withdrawal": func(b *trainBench) {
			b.m.write(events.SourceGitHub, events.ItemWithdrawn, ptr(ref(7)), struct{}{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := behindConflict(t, "docs/a.md")
			b.settle()
			b.wantMerged()
			end(b)
			b.check(b.pass())
			b.wantMerged(13)
		})
	}
}

// It is refused at once, whoever goes first.
func TestAMergeThatWasTakenBackWaitsForNone(t *testing.T) {
	t.Parallel()
	b := behindConflict(t, "docs/a.md")
	b.m.write(events.SourceGitHub, events.ItemWithdrawn, ptr(ref(8)), struct{}{})
	b.check(b.pass())
	b.wantMerged()
	b.wantOutcomes(8, "refused withdrawn")
}

func TestAMergeThatWaitsIsReadAgainAfterTwoMinutes(t *testing.T) {
	t.Parallel()
	b := behindConflict(t, "docs/a.md")
	reads := b.host.Reads()
	b.m.clock.Advance(mergeWaitRead - time.Second)
	b.check(b.pass())
	if got := b.host.Reads(); got != reads {
		t.Errorf("%d reads while it waits", got-reads)
	}
	b.m.clock.Advance(time.Second)
	b.check(b.pass())
	if b.host.Reads() == reads {
		t.Error("no read after two minutes")
	}
	b.wantMerged()
}

func TestFilesThatCannotBeReadHoldNothingBack(t *testing.T) {
	t.Parallel()
	b := behindConflict(t, "docs/a.md")
	first := []store.ConflictedItem{{Item: ref(7), Pull: 12}}
	waits := func() bool { return b.order().waitsFor(t.Context(), "k", repo, 13, events.PullState{}, first) != nil }
	if !waits() {
		t.Fatal("no wait for a shared file")
	}
	b.host.FailFiles(errors.New("HTTP 502"))
	if waits() {
		t.Error("it waits although the files cannot be read")
	}
}

// The first conflict decides, so no two items wait for each other.
func TestWhoseMergeGoesFirst(t *testing.T) {
	t.Parallel()
	now := start.Add(time.Hour)
	at := func(number int, ago time.Duration) store.ConflictedItem {
		return store.ConflictedItem{Item: ref(number), Last: now.Add(-ago)}
	}
	all := []store.ConflictedItem{at(7, time.Minute), at(8, 30*time.Minute), at(9, 29*time.Minute)}
	for number, want := range map[int][]int{7: nil, 8: {7}, 9: {7}, 10: {7, 9}} {
		var got []int
		for _, c := range mergedBefore(all, ref(number), now) {
			got = append(got, c.Item.Number)
		}
		if !slices.Equal(got, want) {
			t.Errorf("before item %d: %v, want %v", number, got, want)
		}
	}
}
