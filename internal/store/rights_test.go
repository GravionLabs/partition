package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// waiting returns the reason of each waiting job by its number.
func (e *env) waiting() map[int]string {
	e.t.Helper()
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[int]string{}
	for _, j := range state.WaitingJobs {
		out[j.Item.Number] = j.Reason
	}
	return out
}

func (e *env) mustChange(want bool) func(bool, error) {
	e.t.Helper()
	return func(changed bool, err error) {
		e.t.Helper()
		if err != nil || changed != want {
			e.t.Fatalf("changed %v, %v; want %v", changed, err, want)
		}
	}
}

func (e *env) noJob(worker int64) {
	e.t.Helper()
	if job, err := e.store.ClaimJob(e.ctx, worker, free(1)); err != nil || job != nil {
		e.t.Fatalf("claim: %+v, %v; want no job", job, err)
	}
}

func TestNoJobOfARevokedRepositoryIsHandedOut(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop", "acme/site"}, claude(2))
	e.enqueueFor("alice", "acme/shop", 1)
	e.mustChange(true)(e.store.RevokeGrant(e.ctx, "alice", "Acme/Shop", OnServer("alice")))
	e.noJob(alice.WorkerID)
	if got := e.waiting()[1]; got != protocol.WaitNotGranted {
		t.Errorf("reason %q, want %q", got, protocol.WaitNotGranted)
	}
	e.enqueueFor("alice", "acme/site", 2)
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil || job.Item.Number != 2 {
		t.Errorf("the other repository: %+v, %v", job, err)
	}
}

func TestNoJobOfAUserWhoIsSwitchedOffIsHandedOut(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(1))
	e.enqueueFor("alice", "acme/shop", 1)
	e.mustChange(true)(e.store.DisableUser(e.ctx, "alice", OnServer("alice")))
	e.noJob(alice.WorkerID)
	if got := e.waiting()[1]; got != protocol.WaitUserDisabled {
		t.Errorf("reason %q, want %q", got, protocol.WaitUserDisabled)
	}
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil || len(state.Workers) != 1 || !state.Workers[0].UserDisabled {
		t.Errorf("workers %+v, %v", state.Workers, err)
	}
	e.mustChange(true)(e.store.EnableUser(e.ctx, "alice", OnServer("alice")))
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil {
		t.Errorf("switched on again: %+v, %v", job, err)
	}
}

// A switch off and a revoke wait for a claim that is under way, so none leases
// a job after they returned.
func TestARightIsNotTakenAwayBeforeAClaimUnderWayHasEnded(t *testing.T) {
	changes := map[string]func(*env) (bool, error){
		"disable": func(e *env) (bool, error) { return e.store.DisableUser(e.ctx, "alice", OnServer("alice")) },
		"revoke": func(e *env) (bool, error) {
			return e.store.RevokeGrant(e.ctx, "alice", "acme/shop", OnServer("alice"))
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			alice := e.worker("alice", "box", []string{"acme/shop"}, claude(1))
			e.enqueueFor("alice", "acme/shop", 1)
			done := make(chan error, 1)
			e.store.claimFault = func(context.Context, Tx) error {
				go func() {
					_, err := change(e)
					done <- err
				}()
				select {
				case err := <-done:
					t.Errorf("returned during a claim: %v", err)
					done <- err
				case <-time.After(300 * time.Millisecond):
				}
				return nil
			}
			if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil {
				t.Fatalf("claim: %+v, %v", job, err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTheTokensAndAccountsOfAUserHoldAgainAfterEnable(t *testing.T) {
	e := newEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice", OnServer("")); err != nil {
		t.Fatal(err)
	}
	box, err := e.store.CreateToken(e.ctx, "alice", "box")
	if err != nil {
		t.Fatal(err)
	}
	old, err := e.store.CreateToken(e.ctx, "alice", "old")
	if err != nil {
		t.Fatal(err)
	}
	read, err := e.store.CreateReadToken(e.ctx, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "s1", OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RevokeToken(e.ctx, "alice", "old"); err != nil {
		t.Fatal(err)
	}

	e.mustChange(true)(e.store.DisableUser(e.ctx, "alice", OnServer("alice")))
	if id, err := e.store.Authenticate(e.ctx, box); err != nil || !id.Disabled {
		t.Errorf("worker token: %+v, %v", id, err)
	}
	if _, err := e.store.AuthenticateReader(e.ctx, read); !errors.Is(err, ErrRevokedToken) {
		t.Errorf("read token: %v", err)
	}
	if _, err := e.store.AccountReader(e.ctx, "s1", true); !errors.Is(err, ErrUserDisabled) {
		t.Errorf("account: %v", err)
	}

	e.mustChange(true)(e.store.EnableUser(e.ctx, "alice", OnServer("alice")))
	if id, err := e.store.Authenticate(e.ctx, box); err != nil || id.Disabled {
		t.Errorf("worker token: %+v, %v", id, err)
	}
	if _, err := e.store.AuthenticateReader(e.ctx, read); err != nil {
		t.Errorf("read token: %v", err)
	}
	if _, err := e.store.AccountReader(e.ctx, "s1", false); err != nil {
		t.Errorf("account: %v", err)
	}
	if _, err := e.store.Authenticate(e.ctx, old); !errors.Is(err, ErrRevokedToken) {
		t.Errorf("the token revoked by itself: %v", err)
	}
}

func TestEachChangeOfARightWritesOneEvent(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"alice", "boss"} {
		if err := e.store.CreateUser(e.ctx, name, OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.store.GrantRepo(e.ctx, "alice", "acme/shop", OnServer("")); err != nil {
		t.Fatal(err)
	}
	events := func() []string {
		t.Helper()
		var raw []byte
		if err := e.pool.QueryRow(e.ctx, `
			SELECT coalesce(jsonb_agg(type || ' ' || payload::text ORDER BY position), '[]') FROM events
			WHERE type IN ('user.grant_revoked', 'user.disabled', 'user.enabled')`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var out []string
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	is := func(got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Errorf("error %v, want %v", got, want)
		}
	}

	_, err := e.store.RevokeGrant(e.ctx, "nobody", "acme/shop", OnServer("boss"))
	is(err, ErrNotFound)
	_, err = e.store.RevokeGrant(e.ctx, "alice", "acme/site", OnServer("boss"))
	is(err, ErrNotFound)
	_, err = e.store.DisableUser(e.ctx, "nobody", OnServer("boss"))
	is(err, ErrNotFound)
	_, err = e.store.DisableUser(e.ctx, "alice", OnServer("nobody"))
	is(err, ErrNotFound)
	_, err = e.store.EnableUser(e.ctx, "nobody", OnServer("boss"))
	is(err, ErrNotFound)
	e.mustChange(false)(e.store.EnableUser(e.ctx, "alice", OnServer("boss")))
	if got := events(); len(got) != 0 {
		t.Fatalf("events %q", got)
	}

	// Twice each, and then the round again: every change has its own event.
	for round := range 2 {
		if round == 1 {
			if err := e.store.GrantRepo(e.ctx, "alice", "acme/shop", OnServer("")); err != nil {
				t.Fatal(err)
			}
		}
		e.mustChange(true)(e.store.RevokeGrant(e.ctx, "alice", "acme/shop", OnServer("boss")))
		e.mustChange(false)(e.store.RevokeGrant(e.ctx, "alice", "acme/shop", OnServer("boss")))
		e.mustChange(true)(e.store.DisableUser(e.ctx, "alice", OnServer("boss")))
		e.mustChange(false)(e.store.DisableUser(e.ctx, "alice", OnServer("boss")))
		e.mustChange(true)(e.store.EnableUser(e.ctx, "alice", OnServer("boss")))
		e.mustChange(false)(e.store.EnableUser(e.ctx, "alice", OnServer("boss")))
	}
	want := []string{
		`user.grant_revoked {"by": "boss", "via": "server", "repo": "acme/shop", "user": "alice"}`,
		`user.disabled {"by": "boss", "via": "server", "user": "alice"}`,
		`user.enabled {"by": "boss", "via": "server", "user": "alice"}`,
	}
	got := events()
	if len(got) != 6 {
		t.Fatalf("events %q", got)
	}
	for i, ev := range got {
		if ev != want[i%3] {
			t.Errorf("event %d: %s, want %s", i, ev, want[i%3])
		}
	}
}
