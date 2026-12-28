package store

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestAnUpdateIsStoredStepByStep(t *testing.T) {
	e := newEnv(t)
	next := func(step UpdateStep) func(InstanceUpdate) UpdateStep {
		return func(InstanceUpdate) UpdateStep { return step }
	}
	if _, changed, err := e.store.AdvanceUpdate(e.ctx, func(InstanceUpdate) UpdateStep {
		t.Error("a step was asked for without an update")
		return UpdateStep{Turn: 1}
	}); err != nil || changed {
		t.Fatalf("without an update: %v, %v", changed, err)
	}
	if u, err := e.store.InstanceUpdate(e.ctx); err != nil || u.Version != "" || u.Before != nil || len(u.Workers) != 0 {
		t.Errorf("before the first update: %+v, %v", u, err)
	}
	follows := true
	reg := claude(1)
	reg.Version, reg.FollowsVersion = "1.0.0", &follows
	reg.RefusedVersion = &protocol.RefusedVersion{Version: "1.1.0", Reason: "no network"}
	w := e.worker("owner", "mac", []string{repo}, reg)
	e.enqueue(repo, 1)
	lease := e.claim(w, free(1))

	if u, err := e.store.InstanceUpdate(e.ctx); err != nil || len(u.Workers) != 1 || u.Workers[0].Version != "1.0.0" {
		t.Errorf("the workers before the first update: %+v, %v", u, err)
	}
	if changed, err := e.store.RequestUpdate(e.ctx, "1.1.0", "alice"); err != nil || !changed {
		t.Fatalf("request: %v, %v", changed, err)
	}
	u, changed, err := e.store.AdvanceUpdate(e.ctx, next(UpdateStep{Turn: w.WorkerID}))
	if err != nil || !changed || u.By != "alice" || u.Turn != w.WorkerID {
		t.Fatalf("turn: %+v, %v, %v", u, changed, err)
	}
	began := e.clock.Now()
	if v, err := e.store.WantedVersion(e.ctx, w.WorkerID); err != nil || v != "1.1.0" {
		t.Errorf("wanted %q, %v", v, err)
	}
	if v, err := e.store.WantedVersion(e.ctx, w.WorkerID+1); err != nil || v != "" {
		t.Errorf("another worker is asked for %q, %v", v, err)
	}

	// The same command again, and the same step, change nothing.
	e.clock.Advance(time.Minute)
	if changed, err := e.store.RequestUpdate(e.ctx, "1.1.0", "bob"); err != nil || changed {
		t.Errorf("the same request: %v, %v", changed, err)
	}
	if _, changed, err := e.store.AdvanceUpdate(e.ctx, next(UpdateStep{Turn: w.WorkerID})); err != nil || changed {
		t.Errorf("the same step: %v, %v", changed, err)
	}
	u, err = e.store.InstanceUpdate(e.ctx)
	if err != nil || !u.TurnSince.Equal(began) || len(u.Workers) != 1 {
		t.Fatalf("update %+v, %v", u, err)
	}
	if got := u.Workers[0]; !got.Asked || got.Refused != nil || got.Follows == nil || !*got.Follows ||
		len(got.Sessions) != 1 || got.Sessions[0].To != nil || lease == nil {
		t.Errorf("worker %+v", got)
	}

	if _, _, err := e.store.AdvanceUpdate(e.ctx, next(UpdateStep{Turn: w.WorkerID, Stopped: "why"})); err != nil {
		t.Fatal(err)
	}
	if v, err := e.store.WantedVersion(e.ctx, w.WorkerID); err != nil || v != "" {
		t.Errorf("a stopped update asks for %q, %v", v, err)
	}
	if changed, err := e.store.RequestUpdate(e.ctx, "1.1.0", "carol", ViaWeb); err != nil || !changed {
		t.Errorf("after the stop: %v, %v", changed, err)
	}
	if u, err = e.store.InstanceUpdate(e.ctx); err != nil || u.Turn != 0 || u.Stopped != "" || u.Workers[0].Asked {
		t.Errorf("begun anew: %+v, %v", u, err)
	}
	if b := u.Before; b == nil || b.Version != "1.1.0" || b.By != "alice" || b.User != "owner" || b.Worker != "mac" || b.Reason != "why" {
		t.Errorf("the one before: %+v", b)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'update.requested' AND payload->>'by' = 'carol' AND payload->>'via' = 'web'`); n != 1 {
		t.Errorf("%d requests through the web, want 1", n)
	}
	// Each turn is an event, also a second one of the same worker.
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'update.asked' AND payload->>'worker' = 'mac' AND payload->>'user' = 'owner'`); n != 1 {
		t.Errorf("%d turns in the log, want 1", n)
	}
	for _, step := range []UpdateStep{{Turn: w.WorkerID}, {}, {Turn: w.WorkerID}} {
		e.clock.Advance(time.Minute)
		if _, changed, err := e.store.AdvanceUpdate(e.ctx, next(step)); err != nil || !changed {
			t.Errorf("step %+v: %v, %v", step, changed, err)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'update.asked'`); n != 3 {
		t.Errorf("%d turns in the log, want 3", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'update.requested'`); n != 2 {
		t.Errorf("%d requests in the log, want 2", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'update.stopped' AND payload->>'worker' = 'mac' AND payload->>'reason' = 'why'`); n != 1 {
		t.Errorf("%d stops in the log, want 1", n)
	}
}

func TestAnUpdateNeedsAVersionAndAPerson(t *testing.T) {
	e := newEnv(t)
	for _, args := range [][2]string{{"", "alice"}, {"1.1.0\n", "alice"}, {"1.1.0", ""}} {
		if _, err := e.store.RequestUpdate(e.ctx, args[0], args[1]); err == nil {
			t.Errorf("%q by %q was taken", args[0], args[1])
		}
	}
	if u, err := e.store.InstanceUpdate(e.ctx); err != nil || u.Version != "" {
		t.Errorf("stored %+v, %v", u, err)
	}
}
