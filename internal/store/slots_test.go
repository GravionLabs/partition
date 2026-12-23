package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *env) limit(n int, until time.Time) {
	e.t.Helper()
	if _, err := e.store.LimitSlots(e.ctx, "owner", "mac", n, until, "alice"); err != nil {
		e.t.Fatal(err)
	}
}

func TestALimitOfTheSlotsIsCheckedAndReplaced(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{"o/r"}, claude(3))

	_, err := e.store.LimitSlots(e.ctx, "owner", "mac", 4, time.Time{}, "alice")
	if err == nil || !strings.Contains(err.Error(), "at most 3 slots") {
		t.Errorf("above the maximum: %v", err)
	}
	for _, name := range [][2]string{{"owner", "typo"}, {"nobody", "mac"}} {
		if _, err := e.store.LimitSlots(e.ctx, name[0], name[1], 1, time.Time{}, "alice"); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown worker %v: %v", name, err)
		}
	}
	if _, err := e.store.LimitSlots(e.ctx, "owner", "mac", -1, time.Time{}, "alice"); err == nil {
		t.Error("a negative limit was taken")
	}
	if _, err := e.store.LimitSlots(e.ctx, "owner", "mac", 1, start, "alice"); err == nil {
		t.Error("an end that is not in the future was taken")
	}
	if _, changed, err := e.store.UnlimitSlots(e.ctx, "owner", "mac", "alice"); err != nil || changed {
		t.Errorf("clear without a limit: changed %v, %v", changed, err)
	}

	e.limit(2, time.Time{})
	e.limit(1, time.Time{})
	got, err := e.store.WorkerSlots(e.ctx, "owner", "mac")
	if err != nil || got.Max != 3 || got.Limit == nil || got.Limit.Slots != 1 || got.Limit.By != "alice" || got.Allowed() != 1 {
		t.Fatalf("slots %+v, %v", got, err)
	}
	if got, changed, err := e.store.UnlimitSlots(e.ctx, "owner", "mac", "alice"); err != nil || !changed || got.Limit != nil {
		t.Errorf("clear: %+v, changed %v, %v", got, changed, err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, EventSlotsLimited, EventSlotsUnlimited); n != 3 {
		t.Errorf("%d events of limits, want 3", n)
	}
}

func TestALimitLowersWhatAWorkerIsGiven(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(3))
	for n := 1; n <= 4; n++ {
		e.enqueue("o/r", n)
	}
	running := []*ClaimedJob{e.claim(id, free(3)), e.claim(id, free(2))}

	// Running sessions go on; nothing new until fewer run than allowed.
	e.limit(1, time.Time{})
	for _, job := range running {
		if _, err := e.store.Heartbeat(e.ctx, id.WorkerID, job.LeaseRef); err != nil {
			t.Fatal(err)
		}
	}
	state := e.state()
	if state.WaitingJobs[0].Reason != protocol.WaitSlotLimit {
		t.Errorf("reason %s", state.WaitingJobs[0].Reason)
	}
	for i, job := range running {
		if got := e.claim(id, free(1)); got != nil {
			t.Fatalf("%d sessions run and %+v was given out", 2-i, got)
		}
		if err := e.store.Complete(e.ctx, id.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
			t.Fatal(err)
		}
	}
	if e.claim(id, free(3)) == nil || e.claim(id, free(2)) != nil {
		t.Error("with a limit of 1 not exactly one job was given out")
	}

	// A pull restricted to repositories, as of a share, keeps to the limit.
	if got := e.claim(id, Capabilities{FreeSlots: 2, Repos: []string{"o/r"}}); got != nil {
		t.Errorf("a restricted pull got %+v", got)
	}

	// A new store and a new registration are a restart of both.
	again, err := New(e.pool, Options{Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	if err := again.RegisterWorker(e.ctx, id.WorkerID, claude(3)); err != nil {
		t.Fatal(err)
	}
	if got, err := again.ClaimJob(e.ctx, id.WorkerID, free(2)); err != nil || got != nil {
		t.Errorf("after a restart: %+v, %v", got, err)
	}

	// The next pull sees the change.
	e.limit(2, time.Time{})
	if e.claim(id, free(2)) == nil {
		t.Error("a higher limit gave no job")
	}
}

func TestALimitOfZeroGivesNothingAndEndsAtItsTime(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", []string{"o/r"}, claude(2))
	e.enqueue("o/r", 1)
	until := start.Add(time.Hour)
	e.limit(0, until)

	e.clock.Advance(30 * time.Minute)
	if got := e.claim(id, free(2)); got != nil {
		t.Fatalf("a limit of 0 gave %+v", got)
	}
	state := e.state()
	w := state.Workers[0]
	if w.Limit == nil || w.Limit.Slots != 0 || !w.Limit.Until.Equal(until) || w.Slots != 2 {
		t.Errorf("worker %+v, limit %+v", w, w.Limit)
	}
	// It pulls, so it is seen and not silent.
	if w.LastSeen == nil || !w.LastSeen.Equal(e.clock.Now()) {
		t.Errorf("last seen %v", w.LastSeen)
	}
	if state.WaitingJobs[0].Reason != protocol.WaitSlotLimit {
		t.Errorf("reason %s", state.WaitingJobs[0].Reason)
	}

	e.clock.Advance(30 * time.Minute)
	if w := e.state().Workers[0]; w.Limit != nil {
		t.Errorf("the limit holds after its end: %+v", w.Limit)
	}
	if e.claim(id, free(2)) == nil {
		t.Error("no job after the end of the limit")
	}
}
