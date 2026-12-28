package dispatcher

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestALimitOfTheSlotsHoldsFromTheNextPull(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	token := e.worker("alice", "mac", 3, repo)
	read := e.readToken("alice", true)
	for n := 1; n <= 3; n++ {
		e.enqueueFor("alice", n)
	}
	limit := func(n int, until time.Time) {
		t.Helper()
		if _, err := e.store.LimitSlots(e.ctx, "alice", "mac", n, until, "alice"); err != nil {
			t.Fatal(err)
		}
	}

	limit(0, time.Time{})
	if job := e.pull(token, 3); job != nil {
		t.Fatalf("a limit of 0 gave %+v", job)
	}
	limit(1, e.clock.Now().Add(time.Hour))
	if e.pull(token, 3) == nil || e.pull(token, 2) != nil {
		t.Fatal("with a limit of 1 not exactly one job was given out")
	}
	state := e.state(read)
	w := state.Workers[0]
	if w.Slots != 3 || w.Used != 1 || w.Free != 0 || w.Limit == nil || *w.Limit != 1 || w.LimitUntil == nil {
		t.Errorf("worker %+v", w)
	}
	if len(state.WaitingJobs) != 2 || state.WaitingJobs[0].Reason != protocol.WaitSlotLimit {
		t.Errorf("waiting %+v", state.WaitingJobs)
	}

	e.clock.Advance(time.Hour)
	if w := e.state(read).Workers[0]; w.Limit != nil || w.LimitUntil != nil || w.Free != 2 {
		t.Errorf("after the end: %+v", w)
	}
}

func TestTheStateSaysWhyANumberOfSlotsHolds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour)
	out := readState(store.State{Workers: []store.WorkerState{
		{Name: "a", Slots: 2},
		{Name: "b", Slots: 2, Until: until},
		{Name: "c", Slots: 2, Limit: &store.SlotLimit{Slots: 9, Scheduled: true}, Until: until},
		{Name: "d", Slots: 2, Limit: &store.SlotLimit{Slots: 0, By: "alice"}},
	}}, now)
	for i, want := range []struct {
		by    string
		free  int
		until bool
	}{{protocol.SlotsByMaximum, 2, false}, {protocol.SlotsByMaximum, 2, true}, {protocol.SlotsBySchedule, 2, true}, {protocol.SlotsByHand, 0, false}} {
		w := out.Workers[i]
		if w.SlotsBy != want.by || w.Free != want.free || (w.SlotsUntil != nil) != want.until {
			t.Errorf("worker %s: %+v", w.Name, w)
		}
	}
	if *out.Workers[2].Limit != 2 {
		t.Errorf("a number above the maximum: %d", *out.Workers[2].Limit)
	}
}
