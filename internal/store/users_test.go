package store

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestUsersAndGrants(t *testing.T) {
	e := newEnv(t)
	if err := e.store.CreateUser(e.ctx, "owner", OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateUser(e.ctx, "owner", OnServer("")); !errors.Is(err, ErrExists) {
		t.Errorf("second CreateUser = %v, want ErrExists", err)
	}
	if err := e.store.CreateUser(e.ctx, "", OnServer("")); err == nil {
		t.Error("CreateUser without a name succeeded")
	}
	if err := e.store.GrantRepo(e.ctx, "owner", "GravionLabs/partition", OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.GrantRepo(e.ctx, "owner", "GravionLabs/partition", OnServer("")); err != nil {
		t.Errorf("second grant = %v, want no error", err)
	}
	if n := e.count(`SELECT count(*) FROM user_repos`); n != 1 {
		t.Errorf("grants = %d, want 1", n)
	}
	for _, c := range []struct {
		user, repo string
		want       bool
	}{
		{"owner", "GravionLabs/partition", true}, {"owner", "GravionLabs/other", false}, {"nobody", "GravionLabs/partition", false},
	} {
		if got, err := e.store.Granted(e.ctx, c.user, c.repo); err != nil || got != c.want {
			t.Errorf("Granted(%s, %s) = %v, %v, want %v", c.user, c.repo, got, err, c.want)
		}
	}
	if err := e.store.GrantRepo(e.ctx, "nobody", "GravionLabs/partition", OnServer("")); !errors.Is(err, ErrNotFound) {
		t.Errorf("grant to an unknown user = %v, want ErrNotFound", err)
	}
	for _, repo := range []string{"", "partition", "a/b/c", "a/ b"} {
		if err := e.store.GrantRepo(e.ctx, "owner", repo, OnServer("")); err == nil {
			t.Errorf("grant of %q succeeded", repo)
		}
	}
}

func TestTokensStoreOnlyTheirHash(t *testing.T) {
	e := newEnv(t)
	if err := e.store.CreateUser(e.ctx, "owner", OnServer("")); err != nil {
		t.Fatal(err)
	}
	token, err := e.store.CreateToken(e.ctx, "owner", "mac")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, "ptn_") || len(token) < 40 {
		t.Errorf("token %q is not a ptn_ token of 32 random bytes", token)
	}
	var stored []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT token_hash FROM workers WHERE name = 'mac'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(token))
	if !bytes.Equal(stored, want[:]) {
		t.Error("the stored hash is not the SHA-256 of the token")
	}
	if n := e.count(`SELECT count(*) FROM workers w WHERE position($1 in w::text) > 0`, token); n != 0 {
		t.Error("the token is stored in plain")
	}

	id, err := e.store.Authenticate(e.ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if id.User != "owner" || id.Worker != "mac" {
		t.Errorf("identity = %+v", id)
	}
	if _, err := e.store.Authenticate(e.ctx, "ptn_unknown"); !errors.Is(err, ErrUnknownToken) {
		t.Errorf("unknown token = %v, want ErrUnknownToken", err)
	}
	if _, err := e.store.CreateToken(e.ctx, "nobody", "mac"); !errors.Is(err, ErrNotFound) {
		t.Errorf("token of an unknown user = %v, want ErrNotFound", err)
	}
}

func TestRevokeAndRenewAToken(t *testing.T) {
	e := newEnv(t)
	if err := e.store.CreateUser(e.ctx, "owner", OnServer("")); err != nil {
		t.Fatal(err)
	}
	old, err := e.store.CreateToken(e.ctx, "owner", "mac")
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.store.Authenticate(e.ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.RevokeToken(e.ctx, "owner", "mac"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RevokeToken(e.ctx, "owner", "mac"); err != nil {
		t.Errorf("second revoke = %v, want no error", err)
	}
	if _, err := e.store.Authenticate(e.ctx, old); !errors.Is(err, ErrRevokedToken) {
		t.Errorf("revoked token = %v, want ErrRevokedToken", err)
	}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, claude(1)); !errors.Is(err, ErrRevokedToken) {
		t.Errorf("register of a revoked worker = %v, want ErrRevokedToken", err)
	}
	if _, err := e.store.ClaimJob(e.ctx, id.WorkerID, free(1)); !errors.Is(err, ErrRevokedToken) {
		t.Errorf("claim of a revoked worker = %v, want ErrRevokedToken", err)
	}
	if err := e.store.RevokeToken(e.ctx, "owner", "server"); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoke of an unknown worker = %v, want ErrNotFound", err)
	}

	renewed, err := e.store.CreateToken(e.ctx, "owner", "mac")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Authenticate(e.ctx, old); !errors.Is(err, ErrUnknownToken) {
		t.Errorf("replaced token = %v, want ErrUnknownToken", err)
	}
	again, err := e.store.Authenticate(e.ctx, renewed)
	if err != nil {
		t.Fatal(err)
	}
	if again.WorkerID != id.WorkerID {
		t.Errorf("renewed token names worker %d, want the same worker %d", again.WorkerID, id.WorkerID)
	}
}

// Registrations at the same time record a change of the version once.
func TestRegisterWorkerRecordsAVersionChangeOnce(t *testing.T) {
	e := newEnv(t)
	id := e.worker("owner", "mac", nil, claude(1))
	reg := claude(1)
	reg.Version = "0.3.0"
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if err := e.store.RegisterWorker(e.ctx, id.WorkerID, reg); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, EventWorkerVersion); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}
	reg.Version = "1\n"
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, reg); err == nil {
		t.Error("a version with a control character was stored")
	}
}
