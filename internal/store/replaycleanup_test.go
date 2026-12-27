package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStoppingAReplayRunTakesItsJobsAndLeases(t *testing.T) {
	e := newEnv(t)
	w := replayRun(e, 5)
	job := e.claim(w, free(3))

	if err := e.store.StopReplayBy(e.ctx, "a", "owner"); err != nil {
		t.Fatal(err)
	}
	if reason := e.stopReason(); reason != "stopped by owner" {
		t.Errorf("reason %q", reason)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE finalized_at IS NULL`); n != 0 {
		t.Errorf("%d jobs left", n)
	}
	if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, job.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("heartbeat: %v", err)
	}
	// The late result of the stopped session is refused.
	if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: "succeeded"}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("result: %v", err)
	}
	e.enqueue("o/r", 2)
	if next := e.claim(w, free(3)); next != nil {
		t.Errorf("a session follows: %+v", next)
	}

	run, _, err := e.store.RunningReplay(e.ctx)
	if err != nil || run != nil {
		t.Fatalf("%+v, %v", run, err)
	}
	ended := ReplayRun{Name: "a", Repo: "o/r"}
	quiet := func() bool {
		t.Helper()
		ok, err := e.store.ReplayQuiet(e.ctx, ended)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if quiet() {
		t.Error("quiet while the worker may not know")
	}
	e.clock.Advance(DefaultLeaseDuration + time.Second)
	if !quiet() {
		t.Error("not quiet after the time of a lease")
	}

	err = e.store.StopReplayBy(e.ctx, "a", "owner")
	if err == nil || !strings.Contains(err.Error(), "it is stopped (stopped by owner)") {
		t.Errorf("a second stop: %v", err)
	}
	if err := e.store.StopReplayBy(e.ctx, "b", "owner"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown run: %v", err)
	}
}

func TestTheCleanUpOfAReplayRunIsRecorded(t *testing.T) {
	e := newEnv(t)
	replayRun(e, 5)
	if err := e.store.StopReplayBy(e.ctx, "a", "owner"); err != nil {
		t.Fatal(err)
	}
	uncleaned := func() []ReplayStatus {
		t.Helper()
		runs, err := e.store.UncleanedReplays(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return runs
	}
	if err := e.store.SetReplayCleanup(e.ctx, "a", "away"); err != nil {
		t.Fatal(err)
	}
	if runs := uncleaned(); len(runs) != 1 || runs[0].CleanupError != "away" || runs[0].Cleaned {
		t.Errorf("%+v", runs)
	}
	if err := e.store.SetReplayCleaned(e.ctx, "a", 2); err != nil {
		t.Fatal(err)
	}
	if err := e.store.SetReplayCleanup(e.ctx, "a", ""); err != nil {
		t.Fatal(err)
	}
	run, err := e.store.Replay(e.ctx, "a")
	if err != nil || !run.Cleaned || run.CleanupError != "" || run.Items[0].Cleaned || !run.Items[1].Cleaned || len(uncleaned()) != 0 {
		t.Errorf("%+v, %v", run, err)
	}
}
