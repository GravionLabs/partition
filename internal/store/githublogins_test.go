package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// logins returns the links as "login user", in order.
func (e *env) logins() []string {
	e.t.Helper()
	return e.texts(`SELECT g.login || ' ' || u.name AS t FROM user_github_logins g JOIN users u ON u.id = g.user_id ORDER BY 1`)
}

// loginEvents returns the events of the logins as "type payload".
func (e *env) loginEvents() []string {
	e.t.Helper()
	return e.texts(`SELECT type || ' ' || payload::text AS t FROM events WHERE type LIKE 'user.github%' ORDER BY position`)
}

func (e *env) texts(query string) []string {
	e.t.Helper()
	var raw []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT coalesce(jsonb_agg(t), '[]') FROM (`+query+`) q`).Scan(&raw); err != nil {
		e.t.Fatal(err)
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestAGitHubLoginBelongsToOneUserWithoutCase(t *testing.T) {
	e := newEnv(t)
	e.users("alice", "bob", "boss")

	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "Octo-Cat", OnServer("boss")))
	e.mustChange(false)(e.store.LinkGitHubLogin(e.ctx, "alice", "octo-cat", OnServer("boss")))
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "mona_acme", OnServer("boss")))
	changed, err := e.store.LinkGitHubLogin(e.ctx, "bob", "OCTO-CAT", OnServer("boss"))
	if changed || !errors.Is(err, ErrExists) || !strings.Contains(err.Error(), `user "alice"`) {
		t.Errorf("a second user: %v, %v", changed, err)
	}
	// The unlink of a link of another user is of one that is not there.
	e.mustChange(false)(e.store.UnlinkGitHubLogin(e.ctx, "bob", "octo-cat", OnServer("boss")))
	if got, want := e.logins(), []string{"mona_acme alice", "octo-cat alice"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}

	e.mustChange(true)(e.store.UnlinkGitHubLogin(e.ctx, "alice", "OCTO-cat", OnServer("boss")))
	e.mustChange(false)(e.store.UnlinkGitHubLogin(e.ctx, "alice", "octo-cat", OnServer("boss")))
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "bob", "octo-cat", OnServer("boss")))
	e.mustChange(true)(e.store.UnlinkGitHubLogin(e.ctx, "bob", "octo-cat", OnServer("boss")))
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "bob", "octo-cat", OnServer("boss")))

	want := []string{
		`user.github_linked {"by": "boss", "via": "server", "user": "alice", "login": "octo-cat"}`,
		`user.github_linked {"by": "boss", "via": "server", "user": "alice", "login": "mona_acme"}`,
		`user.github_unlinked {"by": "boss", "via": "server", "user": "alice", "login": "octo-cat"}`,
		`user.github_linked {"by": "boss", "via": "server", "user": "bob", "login": "octo-cat"}`,
		`user.github_unlinked {"by": "boss", "via": "server", "user": "bob", "login": "octo-cat"}`,
		`user.github_linked {"by": "boss", "via": "server", "user": "bob", "login": "octo-cat"}`,
	}
	if got := e.loginEvents(); !slices.Equal(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

func TestAGitHubLoginIsNotChangedForWhatIsUnknownOrNoLogin(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	for name, change := range map[string]func(context.Context, string, string, Asker) (bool, error){
		"link": e.store.LinkGitHubLogin, "unlink": e.store.UnlinkGitHubLogin,
	} {
		for _, who := range [][2]string{{"nobody", "alice"}, {"alice", "nobody"}} {
			if changed, err := change(e.ctx, who[0], "octocat", OnServer(who[1])); changed || !errors.Is(err, ErrNotFound) {
				t.Errorf("%s of %v: %v, %v", name, who, changed, err)
			}
		}
		if _, err := change(e.ctx, "alice", "octocat", OnServer("")); err == nil {
			t.Errorf("%s without who asks", name)
		}
		// The last is a Kelvin sign, which lowers to "k".
		for _, login := range []string{"", " ", "-cat", "_cat", "octo cat", "@octocat", "octo.cat", "app[bot]",
			"a/b", "octocat\n", "mona_", strings.Repeat("a", 40), "\u212A"} {
			if changed, err := change(e.ctx, "alice", login, OnServer("alice")); changed || err == nil || !strings.Contains(err.Error(), "no GitHub login") {
				t.Errorf("%s of %q: %v, %v", name, login, changed, err)
			}
		}
	}
	if got, events := e.logins(), e.loginEvents(); len(got)+len(events) != 0 {
		t.Errorf("links %q, events %q", got, events)
	}
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", strings.Repeat("a", 39), OnServer("alice")))
}

func TestAGitHubLoginAndItsEventAreOneTransaction(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	if _, err := e.pool.Exec(e.ctx, `ALTER TABLE events ADD CONSTRAINT refused CHECK (type NOT LIKE 'user.github%') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", OnServer("alice")); changed || err == nil {
		t.Errorf("link: %v, %v", changed, err)
	}
	if got := e.logins(); len(got) != 0 {
		t.Errorf("a link without its event: %q", got)
	}
	if _, err := e.pool.Exec(e.ctx, `ALTER TABLE events DROP CONSTRAINT refused`); err != nil {
		t.Fatal(err)
	}
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", OnServer("alice")))
	if _, err := e.pool.Exec(e.ctx, `ALTER TABLE events ADD CONSTRAINT refused CHECK (type NOT LIKE 'user.github%') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.store.UnlinkGitHubLogin(e.ctx, "alice", "octocat", OnServer("alice")); changed || err == nil {
		t.Errorf("unlink: %v, %v", changed, err)
	}
	if got := e.logins(); len(got) != 1 {
		t.Errorf("an unlink without its event: %q", got)
	}
}

func TestOneOfTwoUsersGetsAGitHubLoginLinkedAtTheSameTime(t *testing.T) {
	e := newEnv(t)
	e.users("alice", "bob")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, user := range []string{"alice", "bob"} {
		wg.Go(func() { _, errs[i] = e.store.LinkGitHubLogin(e.ctx, user, "octocat", OnServer(user)) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrExists) {
		t.Errorf("errors %v", errs)
	}
	if got, events := e.logins(), e.loginEvents(); len(got) != 1 || len(events) != 1 {
		t.Errorf("links %q, events %q", got, events)
	}
}

// The version before has every migration before this one. It takes the database
// as compatible, and its changes of the rights keep their keys, also the one
// that follows a link.
func TestTheVersionBeforeRunsWithTheGitHubLogins(t *testing.T) {
	e := newEnv(t)
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0025_" {
			continue
		}
		data, err := fs.ReadFile(migrations, "migrations/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		before["migrations/"+entry.Name()] = &fstest.MapFile{Data: data}
	}
	got, err := pending(e.ctx, e.pool, before, "0.13.0")
	if err != nil || len(got.Unknown)+len(got.Missing) != 0 || !slices.Equal(got.Compatible, []string{"store 25", "store 26"}) {
		t.Errorf("pending %+v, %v", got, err)
	}

	e.users("alice")
	e.mustChange(true)(e.store.LinkGitHubLogin(e.ctx, "alice", "octocat", OnServer("alice")))
	// "rights/alice/0" is the key the version before gives this change.
	e.mustChange(true)(e.store.DisableUser(e.ctx, "alice", OnServer("alice")))
	if keys := e.texts(`SELECT key AS t FROM events WHERE type = 'user.disabled'`); !slices.Equal(keys, []string{"rights/alice/0"}) {
		t.Errorf("keys %q", keys)
	}
}

// Nothing uses a link: without one a job is handed out as before, and no event
// of a GitHub login is in the log.
func TestAnInstanceWithoutAGitHubLoginBehavesAsBefore(t *testing.T) {
	e := newEnv(t)
	alice := e.worker("alice", "box", []string{"acme/shop"}, claude(1))
	e.enqueueFor("alice", "acme/shop", 1)
	if job, err := e.store.ClaimJob(e.ctx, alice.WorkerID, free(1)); err != nil || job == nil || job.Item.Number != 1 {
		t.Fatalf("claim: %+v, %v", job, err)
	}
	if got, events := e.logins(), e.loginEvents(); len(got)+len(events) != 0 {
		t.Errorf("links %q, events %q", got, events)
	}
}
