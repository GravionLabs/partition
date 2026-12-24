package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (e *env) cancelJobs(number int) {
	e.t.Helper()
	ref := ItemRef{Repo: "o/r", Number: number}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.CancelJobsTx(ctx, tx, ref) }); err != nil {
		e.t.Fatal(err)
	}
}

func TestCancelJobsEndsWaitingAndRunningJobsOfTheItem(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{"o/r"}, claude(2))
	running := e.enqueue("o/r", 1)
	job := e.claim(w, free(2))
	waiting := e.enqueue("o/r", 1)
	other := e.enqueue("o/r", 2)
	e.cancelJobs(1)

	for id, want := range map[int64]string{running: "cancelled", waiting: "cancelled", other: "available"} {
		if got := e.jobState(id); got != want {
			t.Errorf("job %d is %s, want %s", id, got, want)
		}
	}
	if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, job.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Heartbeat = %v", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventJobDropped); n != 2 {
		t.Errorf("%d job.dropped, want 2", n)
	}
	// A lease that was taken back is not a lost one.
	got, err := e.store.Records(e.ctx, e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Hour), "", nil, "", nil, nil, ReviewQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got.Sessions {
		if s.Expired {
			t.Errorf("session %+v counts as lost", s)
		}
	}
}

// A claim that is under way when the jobs are cancelled ends without a lease
// that still holds.
func TestCancelJobsAlsoEndsAClaimUnderWay(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{"o/r"}, claude(1))
	id := e.enqueue("o/r", 1)
	claiming, goOn := make(chan struct{}), make(chan struct{})
	e.store.claimFault = func(context.Context, Tx) error {
		close(claiming)
		<-goOn
		return nil
	}
	claimed := make(chan error, 1)
	go func() {
		_, err := e.store.ClaimJob(e.ctx, w.WorkerID, free(1))
		claimed <- err
	}()
	<-claiming
	done := make(chan error, 1)
	go func() {
		ref := ItemRef{Repo: "o/r", Number: 1}
		done <- e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error { return e.store.CancelJobsTx(ctx, tx, ref) })
	}()
	select {
	case err := <-done:
		t.Errorf("CancelJobsTx = %v before the claim ended, want it to wait", err)
	case <-time.After(200 * time.Millisecond):
	}
	close(goOn)
	if err := <-claimed; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 0 {
		t.Errorf("%d live leases", n)
	}
	if got := e.jobState(id); got != "cancelled" {
		t.Errorf("job is %s", got)
	}
}
