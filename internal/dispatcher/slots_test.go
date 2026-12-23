package dispatcher

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestALimitOfTheSlotsHoldsFromTheNextPull(t *testing.T) {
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
