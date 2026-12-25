package store

import (
	"testing"
)

func TestARegistrationKeepsTheLastReportOfTheKeptWorktrees(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("alice")
	id := e.worker("alice", "laptop", nil, Registration{Slots: 1})
	// report is what the state says, -1 for a figure it does not have.
	report := func() [2]int64 {
		t.Helper()
		got, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
		if err != nil || len(got.Workers) != 1 {
			t.Fatalf("%+v, %v", got.Workers, err)
		}
		out := [2]int64{-1, -1}
		if n := got.Workers[0].KeptWorktrees; n != nil {
			out[0] = int64(*n)
		}
		if n := got.Workers[0].KeptBytes; n != nil {
			out[1] = *n
		}
		return out
	}
	register := func(worktrees *int, bytes *int64) {
		t.Helper()
		if err := e.store.RegisterWorker(e.ctx, id.WorkerID,
			Registration{Slots: 1, KeptWorktrees: worktrees, KeptBytes: bytes}); err != nil {
			t.Fatal(err)
		}
	}
	two, none, bytes, zero := 2, 0, int64(5_000_000_000), int64(0)
	absent := [2]int64{-1, -1}
	want := func(what string, w [2]int64) {
		t.Helper()
		if got := report(); got != w {
			t.Errorf("%s: %v, want %v", what, got, w)
		}
	}

	want("a worker that did not report", absent)
	register(&two, &bytes)
	want("a report", [2]int64{2, bytes})
	register(&none, &zero)
	want("nothing kept", [2]int64{0, 0})
	register(&two, &bytes)
	register(nil, nil)
	want("a registration without the fields", absent)
	register(&two, nil)
	want("one figure alone", absent)
	negative := -1
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID,
		Registration{Slots: 1, KeptWorktrees: &negative, KeptBytes: &bytes}); err == nil {
		t.Error("a negative number is stored")
	}

	// A new token of a worker that stays keeps its report, one for a removed
	// worker starts without.
	register(&two, &bytes)
	if _, err := e.store.CreateToken(e.ctx, "alice", "laptop"); err != nil {
		t.Fatal(err)
	}
	want("a new token", [2]int64{2, bytes})
	if _, err := e.store.RemoveWorker(e.ctx, "alice", "laptop", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AddWorker(e.ctx, "alice", "laptop", "alice"); err != nil {
		t.Fatal(err)
	}
	want("added again", absent)
	register(&two, &bytes)
	if err := e.store.RevokeToken(e.ctx, "alice", "laptop"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateToken(e.ctx, "alice", "laptop"); err != nil {
		t.Fatal(err)
	}
	want("a token for a revoked worker", absent)
}
