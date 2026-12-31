package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// restored closes the store and returns one on a copy of its database, as a
// restore of a backup made now gives it, and one that goes on with the first.
func (e *env) restored() (restored, goesOn *env) {
	e.t.Helper()
	url := e.pool.Config().ConnString()
	e.pool.Close()
	restored, goesOn = openEnv(e.t, storetest.Copy(e.t, url)), openEnv(e.t, url)
	restored.clock, goesOn.clock = e.clock, e.clock
	restored.store.now, goesOn.store.now = e.clock.Now, e.clock.Now
	return restored, goesOn
}

// lost fails unless every call of the worker with the lease is refused.
func (e *env) lost(name string, w Identity, ref LeaseRef) {
	e.t.Helper()
	_, beat := e.store.Heartbeat(e.ctx, w.WorkerID, ref)
	_, events := e.store.AppendSessionEvents(e.ctx, w.WorkerID, ref,
		[]SessionEvent{{ID: "1", Event: json.RawMessage(`{"type":"run.started"}`)}})
	for call, err := range map[string]error{
		"Heartbeat": beat, "AppendSessionEvents": events,
		"CheckLease": e.store.CheckLease(e.ctx, w.WorkerID, ref),
		"Complete":   e.store.Complete(e.ctx, w.WorkerID, ref, Completion{Outcome: protocol.OutcomeSucceeded}),
	} {
		if !errors.Is(err, ErrLeaseLost) {
			e.t.Errorf("%s: %s = %v, want ErrLeaseLost", name, call, err)
		}
	}
}

func TestALeaseGivenOutSinceTheBackupIsLostAlsoWhenItsNumberIsGivenOutAgain(t *testing.T) {
	first := newEnv(t)
	w := first.worker("owner", "mac", []string{repo}, claude(2))
	restored, goesOn := first.restored()

	goesOn.enqueue(repo, 1)
	old := goesOn.claim(w, free(1))
	restored.enqueue(repo, 2)
	again := restored.claim(w, free(1))
	if old == nil || again == nil || old.LeaseRef.LeaseID != again.LeaseRef.LeaseID {
		t.Fatalf("leases %+v and %+v, want one number twice", old, again)
	}

	restored.lost("the lease since the backup", w, old.LeaseRef)
	if _, err := restored.store.Lease(restored.ctx, w.WorkerID, old.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Lease = %v, want ErrLeaseLost", err)
	}
	// The session that has the number now goes on.
	if err := restored.store.Complete(restored.ctx, w.WorkerID, again.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
		t.Errorf("Complete of the new lease: %v", err)
	}
}

func TestALeaseInTheBackupIsLostAndNotSparedAfterTheRestore(t *testing.T) {
	first := newEnv(t)
	w := first.worker("owner", "mac", []string{repo}, claude(2))
	first.enqueue(repo, 1)
	job := first.claim(w, free(1))
	if _, err := first.store.ExpireLeases(first.ctx, first.clock.Now()); err != nil {
		t.Fatal(err)
	}
	restored, goesOn := first.restored()

	// Before it expires, too.
	restored.lost("the lease of the backup", w, job.LeaseRef)

	first.clock.Advance(10 * time.Minute)
	now := first.clock.Now()
	if n, err := restored.store.SpareLeases(restored.ctx, now); err != nil || n != 0 {
		t.Errorf("spared after the restore: %d, %v; want none", n, err)
	}
	if jobs, err := restored.store.ExpireLeases(restored.ctx, now); err != nil || !slices.Equal(jobs, []int64{job.JobID}) {
		t.Errorf("expired after the restore: %v, %v; want job %d", jobs, err, job.JobID)
	}

	// The same start without a restore spares it, and its session goes on.
	if n, err := goesOn.store.SpareLeases(goesOn.ctx, now); err != nil || n != 1 {
		t.Errorf("spared without a restore: %d, %v; want 1", n, err)
	}
	if _, err := goesOn.store.Heartbeat(goesOn.ctx, w.WorkerID, job.LeaseRef); err != nil {
		t.Errorf("Heartbeat without a restore: %v", err)
	}
}

// The protocol takes a fencing token from 1 to 2^53 - 1.
func TestAFencingTokenIsRandomAndFitsANumberOfJSON(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	var tokens []int64
	for number := range 20 {
		e.enqueue(repo, number+1)
		tokens = append(tokens, e.claim(w, free(1)).LeaseRef.FencingToken)
	}
	if low, high := slices.Min(tokens), slices.Max(tokens); low < 1 || high > 9007199254740991 {
		t.Errorf("tokens from %d to %d", low, high)
	}
	if slices.IsSorted(tokens) {
		t.Errorf("the tokens grow as those of a sequence: %v", tokens)
	}
}
