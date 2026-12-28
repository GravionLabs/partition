package dispatcher

import (
	"net/http"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheStateNamesTheKeptWorktreesAWorkerRegistered(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	register := func(fields string) protocol.ReadWorker {
		t.Helper()
		status, body := e.post(protocol.PathRegister, token,
			`{"protocol_version":1,"name":"box","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1`+fields+`}`)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		workers := e.state(read).Workers
		if len(workers) != 1 {
			t.Fatalf("%+v", workers)
		}
		return workers[0]
	}
	if w := register(`,"kept_worktrees":3,"kept_bytes":4096`); w.KeptWorktrees == nil || *w.KeptWorktrees != 3 ||
		w.KeptBytes == nil || *w.KeptBytes != 4096 {
		t.Errorf("a report: %+v", w)
	}
	if w := register(`,"kept_worktrees":0,"kept_bytes":0`); w.KeptWorktrees == nil || *w.KeptWorktrees != 0 ||
		w.KeptBytes == nil || *w.KeptBytes != 0 {
		t.Errorf("nothing kept: %+v", w)
	}
	if w := register(``); w.KeptWorktrees != nil || w.KeptBytes != nil {
		t.Errorf("no report: %+v", w)
	}
}

func TestTheStateNamesTheJobAndLeaseOfAKeptWorktree(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	status, body := e.post(protocol.PathRegister, token,
		`{"protocol_version":1,"name":"box","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1,`+
			`"kept_worktrees":1,"kept_bytes":5,"kept":[{"job":"job-7","lease":"lease-9"}]}`)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	got := e.state(read).Workers[0].Kept
	if want := []protocol.ReadKept{{Job: "job-7", Lease: "lease-9"}}; !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestTheStateCarriesThePreconditionsAWorkerRegistered(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	register := func(fields string) protocol.ReadWorker {
		t.Helper()
		status, body := e.post(protocol.PathRegister, token,
			`{"protocol_version":1,"name":"box","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1`+fields+`}`)
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		return e.state(read).Workers[0]
	}
	got := register(`,"preconditions":[{"check":"login_not_admin","result":"no","reason":"ann is an admin of o/r"}]`)
	want := []protocol.Precondition{{Check: protocol.PreconditionLogin, Result: protocol.HoldsNo, Reason: "ann is an admin of o/r"}}
	if !slices.Equal(got.Preconditions, want) {
		t.Errorf("%+v, want %+v", got.Preconditions, want)
	}
	// What a registration leaves out is none.
	if w := register(``); w.Preconditions != nil {
		t.Errorf("no report: %+v", w.Preconditions)
	}
}
