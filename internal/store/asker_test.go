package store

import (
	"errors"
	"slices"
	"testing"
)

// userState is everything a change of users writes.
func (e *env) userState() []string {
	e.t.Helper()
	return e.texts(`
		SELECT 'user ' || name || ' ' || coalesce(disabled_at::text, 'on') AS t FROM users
		UNION ALL SELECT 'grant ' || user_id || ' ' || repo FROM user_repos
		UNION ALL SELECT 'account ' || user_id || ' ' || sub FROM user_accounts
		UNION ALL SELECT 'login ' || user_id || ' ' || login FROM user_github_logins
		UNION ALL SELECT 'event ' || position || ' ' || type FROM events
		ORDER BY t`)
}

// writesNothing runs a change and fails when it ends otherwise than with want,
// nil for one that changes nothing, or when it wrote anything.
func (e *env) writesNothing(what string, want error, change func() error) {
	e.t.Helper()
	before := e.userState()
	if err := change(); !errors.Is(err, want) {
		e.t.Errorf("%s: %v, want %v", what, err, want)
	}
	if after := e.userState(); !slices.Equal(before, after) {
		e.t.Errorf("%s wrote: %q, before %q", what, after, before)
	}
}

func (e *env) userEvents() []string {
	e.t.Helper()
	return e.texts(`SELECT type || ' ' || payload::text AS t FROM events
		WHERE type IN ('user.created', 'user.granted', 'user.account_linked') ORDER BY position`)
}

func TestCreateGrantAndLinkWriteAnEvent(t *testing.T) {
	e := newEnv(t)
	for _, tt := range []struct {
		user string
		by   Asker
		who  string
	}{
		{"boss", OnServer(""), `"via": "server"`},
		{"alice", OnServer("boss"), `"by": "boss", "via": "server"`},
		{"carol", FromWeb("boss"), `"by": "boss", "via": "web"`},
	} {
		before := len(e.userEvents())
		for range 2 { // The second time changes nothing.
			err := e.store.CreateUser(e.ctx, tt.user, tt.by)
			if err != nil && !errors.Is(err, ErrExists) {
				t.Fatal(err)
			}
			if err := e.store.GrantRepo(e.ctx, tt.user, "acme/shop", tt.by); err != nil {
				t.Fatal(err)
			}
			if err := e.store.LinkAccount(e.ctx, tt.user, "sub-"+tt.user, tt.by); err != nil {
				t.Fatal(err)
			}
		}
		want := []string{
			`user.created {` + tt.who + `, "user": "` + tt.user + `"}`,
			`user.granted {` + tt.who + `, "repo": "acme/shop", "user": "` + tt.user + `"}`,
			`user.account_linked {` + tt.who + `, "user": "` + tt.user + `", "account": "sub-` + tt.user + `"}`,
		}
		if got := e.userEvents()[before:]; !slices.Equal(got, want) {
			t.Errorf("events %q, want %q", got, want)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE key LIKE 'users/%' AND source = 'dispatcher'`); n != 9 {
		t.Errorf("%d events with a key of their own, want 9", n)
	}
}

// A change and its event are one transaction.
func TestAChangeWhoseEventCannotBeWrittenIsNotMade(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	if _, err := e.pool.Exec(e.ctx, `ALTER TABLE events ADD CONSTRAINT no_more CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	before := e.userState()
	for what, err := range map[string]error{
		"create": e.store.CreateUser(e.ctx, "bob", OnServer("")),
		"grant":  e.store.GrantRepo(e.ctx, "alice", "acme/shop", OnServer("")),
		"link":   e.store.LinkAccount(e.ctx, "alice", "sub", OnServer("")),
	} {
		if err == nil {
			t.Errorf("%s succeeded", what)
		}
	}
	if after := e.userState(); !slices.Equal(before, after) {
		t.Errorf("state %q, before %q", after, before)
	}
}

func TestAWebWriteLinksOnlyAUserWhoHasNone(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice", "bob")
	web := FromWeb("boss")
	if err := e.store.LinkAccount(e.ctx, "alice", "a1", web); err != nil {
		t.Fatal(err)
	}
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", web))

	e.writesNothing("the account again", nil, func() error { return e.store.LinkAccount(e.ctx, "alice", "a1", web) })
	e.writesNothing("a further account", ErrOnServerOnly, func() error { return e.store.LinkAccount(e.ctx, "alice", "a2", web) })
	e.writesNothing("a moved account", ErrExists, func() error { return e.store.LinkAccount(e.ctx, "bob", "a1", web) })
	e.writesNothing("an unlinked account", ErrOnServerOnly, func() error { return e.store.UnlinkAccount(e.ctx, "alice", "a1", web) })

	e.writesNothing("the login again", nil, func() error {
		_, err := e.store.LinkGitHubLogin(e.ctx, "alice", "OctoCat", web)
		return err
	})
	e.writesNothing("a further login", ErrOnServerOnly, func() error {
		_, err := e.store.LinkGitHubLogin(e.ctx, "alice", "mona", web)
		return err
	})
	e.writesNothing("a moved login", ErrExists, func() error {
		_, err := e.store.LinkGitHubLogin(e.ctx, "bob", "octocat", web)
		return err
	})
	e.writesNothing("an unlinked login", ErrOnServerOnly, func() error {
		_, err := e.store.UnlinkGitHubLogin(e.ctx, "alice", "octocat", web)
		return err
	})
}

// Of two web writes that link the same user at once, one finds the other's.
func TestTwoWebLinksOfAUserAtOnceLeaveOne(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice")
	errs := make(chan error, 2)
	for _, sub := range []string{"a1", "a2"} {
		go func() { errs <- e.store.LinkAccount(e.ctx, "alice", sub, FromWeb("boss")) }()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrOnServerOnly) {
		t.Errorf("errors %v, %v", first, second)
	}
	if n := e.count(`SELECT count(*) FROM user_accounts`); n != 1 {
		t.Errorf("%d links", n)
	}
}

func TestAWebWriteIsRefusedForWhoMayNotAsk(t *testing.T) {
	e := newEnv(t)
	e.users("boss", "alice", "off")
	e.mustChange(true)(e.store.DisableUser(e.ctx, "off", FromWeb("boss")))

	e.writesNothing("switching off the own user", ErrOnServerOnly, func() error {
		_, err := e.store.DisableUser(e.ctx, "boss", FromWeb("boss"))
		return err
	})
	e.writesNothing("switching on", ErrOnServerOnly, func() error {
		_, err := e.store.EnableUser(e.ctx, "off", FromWeb("boss"))
		return err
	})
	e.writesNothing("switching off twice", nil, func() error {
		_, err := e.store.DisableUser(e.ctx, "off", FromWeb("boss"))
		return err
	})
	for who, want := range map[string]error{"off": ErrUserDisabled, "nobody": ErrNotFound, ByDispatcher: ErrNotFound} {
		by := FromWeb(who)
		e.writesNothing("create by "+who, want, func() error { return e.store.CreateUser(e.ctx, "new", by) })
		e.writesNothing("grant by "+who, want, func() error { return e.store.GrantRepo(e.ctx, "alice", "acme/shop", by) })
		e.writesNothing("link by "+who, want, func() error { return e.store.LinkAccount(e.ctx, "alice", "a1", by) })
		e.writesNothing("login by "+who, want, func() error {
			_, err := e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", by)
			return err
		})
		e.writesNothing("revoke by "+who, want, func() error {
			_, err := e.store.RevokeGrant(e.ctx, "alice", "acme/shop", by)
			return err
		})
		e.writesNothing("disable by "+who, want, func() error {
			_, err := e.store.DisableUser(e.ctx, "alice", by)
			return err
		})
	}
	// The zero value is a web write of nobody, not a command on server.
	for _, by := range []Asker{{}, FromWeb("")} {
		before := e.userState()
		if err := e.store.CreateUser(e.ctx, "new", by); err == nil {
			t.Error("a web write of nobody created a user")
		}
		if after := e.userState(); !slices.Equal(before, after) {
			t.Errorf("state %q, before %q", after, before)
		}
	}
	// On server a --by must name a user.
	e.writesNothing("create by an unknown user on server", ErrNotFound, func() error {
		return e.store.CreateUser(e.ctx, "new", OnServer("nobody"))
	})
}

func TestOfTwoWhoSwitchEachOtherOffAtOnceTheSecondIsRefused(t *testing.T) {
	e := newEnv(t)
	e.users("alice", "bob")
	for range 5 {
		errs := make(chan error, 2)
		for _, pair := range [][2]string{{"alice", "bob"}, {"bob", "alice"}} {
			go func() {
				_, err := e.store.DisableUser(e.ctx, pair[1], FromWeb(pair[0]))
				errs <- err
			}()
		}
		first, second := <-errs, <-errs
		if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrUserDisabled) {
			t.Fatalf("errors %v, %v", first, second)
		}
		if n := e.count(`SELECT count(*) FROM users WHERE disabled_at IS NULL`); n != 1 {
			t.Fatalf("%d users are on", n)
		}
		for _, name := range []string{"alice", "bob"} {
			if _, err := e.store.EnableUser(e.ctx, name, OnServer("alice")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestACommandOnServerKeepsWhatAWebWriteMayNot(t *testing.T) {
	e := newEnv(t)
	e.users("alice", "bob")
	server := OnServer("alice")
	for _, sub := range []string{"a1", "a2"} {
		if err := e.store.LinkAccount(e.ctx, "alice", sub, OnServer("")); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.store.UnlinkAccount(e.ctx, "alice", "a1", OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "bob", "a1", OnServer("")); err != nil { // moved
		t.Fatal(err)
	}
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", server))
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "mona", server))
	e.mustChange(true)(e.store.UnlinkGitHubLogin(e.ctx, "alice", "mona", server))
	e.mustChange(true)(e.store.DisableUser(e.ctx, "alice", server)) // the own user
	// A user who is switched off still makes changes on server.
	e.mustChange(true)(e.store.EnableUser(e.ctx, "alice", server))
}
