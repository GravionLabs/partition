package store

import (
	"errors"
	"testing"
)

func TestAccountsAreLinkedToOneUser(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"alice", "bob"} {
		if err := e.store.CreateUser(e.ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	is := func(got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Errorf("error %v, want %v", got, want)
		}
	}
	user := func(sub, want string) {
		t.Helper()
		got, err := e.store.AccountUser(e.ctx, sub)
		if got != want || (want == "") != errors.Is(err, ErrNotFound) {
			t.Errorf("account %s: user %q %v, want %q", sub, got, err, want)
		}
	}

	user("s1", "")
	is(e.store.LinkAccount(e.ctx, "alice", "s1"), nil)
	is(e.store.LinkAccount(e.ctx, "alice", "s1"), nil)
	is(e.store.LinkAccount(e.ctx, "alice", "s2"), nil)
	is(e.store.LinkAccount(e.ctx, "bob", "s1"), ErrExists)
	is(e.store.LinkAccount(e.ctx, "nobody", "s3"), ErrNotFound)
	user("s1", "alice")
	user("s2", "alice")
	user("s3", "")
	is(e.store.UnlinkAccount(e.ctx, "bob", "s1"), ErrNotFound)
	is(e.store.UnlinkAccount(e.ctx, "alice", "s1"), nil)
	is(e.store.UnlinkAccount(e.ctx, "alice", "s1"), ErrNotFound)
	user("s1", "")
	is(e.store.LinkAccount(e.ctx, "bob", "s1"), nil)
	user("s1", "bob")
}
