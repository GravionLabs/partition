package dispatcher

import (
	"net/http"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestARemovalReachesTheWorkerWhenItComesBackAndIsAnEvent(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	admin := e.access("owner", "boss")
	token := e.token("owner", "away", repo)
	register := func() protocol.RegisterResponse {
		t.Helper()
		var resp protocol.RegisterResponse
		status := e.call(protocol.PathRegister, token,
			`{"protocol_version":1,"name":"away","tags":[],"harnesses":[{"harness":"claude","accounts":["a"]}],"slots":1,`+
				`"kept_worktrees":1,"kept_bytes":5,"kept":[{"job":"job-7","lease":"lease-9"}]}`, &resp)
		if status != http.StatusOK || !resp.Accepted {
			t.Fatalf("%d %+v", status, resp)
		}
		return resp
	}
	register()
	body := `{"user":"owner","worker":"away","job":"job-7","lease":"lease-9"}`
	before := e.events()
	status, out := e.write(e.access("owner", "hand"), protocol.PathKeptRemove, body)
	e.outcome("an operator", status, out, http.StatusForbidden, protocol.RefusedNoRight, before)
	status, out = e.write(admin, protocol.PathKeptRemove, `{"user":"owner","worker":"away","all_safe":true}`)
	e.outcome("nothing safe", status, out, http.StatusNotFound, protocol.RefusedNoKept, before)
	status, out = e.write(admin, protocol.PathKeptRemove, `{"user":"owner","worker":"away"}`)
	e.outcome("nothing named", status, out, http.StatusBadRequest, protocol.RefusedInvalid, before)
	if status, out = e.write(admin, protocol.PathKeptRemove, body); status != http.StatusOK {
		t.Fatalf("%d %s", status, out)
	}

	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	waiting := func() bool {
		for _, w := range e.state(read).Workers {
			for _, k := range w.Kept {
				if w.Name == "away" {
					return k.Waiting
				}
			}
		}
		t.Fatal("the kept worktree is not in the state")
		return false
	}
	if !waiting() {
		t.Error("the page is not told that the removal waits")
	}
	want := []protocol.KeptLease{{Job: "job-7", Lease: "lease-9"}}
	if got := register().RemoveKept; !slices.Equal(got, want) {
		t.Errorf("register carries %+v", got)
	}
	var pulled protocol.PullResponse
	e.call(protocol.PathPull, token, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{}}, &pulled)
	if !slices.Equal(pulled.RemoveKept, want) {
		t.Errorf("pull carries %+v", pulled.RemoveKept)
	}

	var answer protocol.KeptRemovedResponse
	report := &protocol.KeptRemovedRequest{Header: header, Results: []protocol.KeptResult{{
		KeptLease: want[0], Outcome: protocol.KeptOutcomeRefused, Reason: "It runs.",
	}}}
	if status := e.call(protocol.PathKeptRemoved, token, report, &answer); status != http.StatusOK {
		t.Fatalf("%d", status)
	}
	if waiting() || register().RemoveKept != nil {
		t.Error("an answered removal still waits")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventKeptRefused); n != 1 {
		t.Errorf("%d refusal events", n)
	}
}
