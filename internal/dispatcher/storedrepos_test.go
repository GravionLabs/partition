package dispatcher

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestARunningDispatcherFollowsTheRepositoriesOfTheStore(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.token("owner", "mac", repo)
	e.token("guest", "server", repo)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  default: {flow: default}\nroutes:\n  - {policy: default}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := NewStoredRepositories(e.ctx, e.store, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	reactor, err := NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now,
		Repositories: func() ReactorRepositories { return stored.Current() }}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	change := func(edit func(r *config.Repo)) {
		t.Helper()
		_, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error { edit(r); return nil })
		if err != nil {
			t.Fatal(err)
		}
	}
	accept := func(number int) flow.Policy {
		t.Helper()
		if err := fake.NewTracker(e.store).Accept(e.ctx, store.ItemRef{Repo: repo, Number: number}); err != nil {
			t.Fatal(err)
		}
		if err := reactor.ProcessAll(e.ctx); err != nil {
			t.Fatal(err)
		}
		return policyOf(e, number)
	}

	change(func(r *config.Repo) { r.Base, r.User = "release/next", "owner" })
	if set := stored.Current(); set.Accepting(repo) || len(set.Repositories()) != 1 {
		t.Fatalf("a new repository: %+v", set.Repos)
	}
	before := stored.Current()
	if stored.Current() != before {
		t.Error("an unchanged store gives a new state")
	}
	change(func(r *config.Repo) { r.Off = false })
	if !stored.Current().Accepting(repo) {
		t.Fatal("switched on, not accepting")
	}
	if p := accept(7); p.User != "owner" || p.Base != "release/next" {
		t.Fatalf("policy %+v", p)
	}

	// A refused change writes nothing.
	events := e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed'`)
	_, _, err = ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error { r.Base = ""; return nil })
	if err == nil || !strings.Contains(err.Error(), "base: is required") {
		t.Errorf("err = %v", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed'`); n != events {
		t.Errorf("%d events after a refused change, had %d", n, events)
	}

	// A name that is not ASCII is not looked up: the lookup would take it for
	// repo, and the store for another repository.
	_, _, err = ChangeRepository(e.ctx, e.store, strings.Replace(repo, "s", "\u017f", 1), "owner",
		func(*config.Repo, bool) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "is not a repository") {
		t.Errorf("err = %v", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed'`); n != events {
		t.Errorf("%d events after a refused name, had %d", n, events)
	}

	// The item keeps the user and base of its acceptance.
	change(func(r *config.Repo) { r.Base, r.User = "main", "guest" })
	if p := accept(8); p.User != "guest" || p.Base != "main" {
		t.Errorf("a new item: %+v", p)
	}
	if p := policyOf(e, 7); p.User != "owner" || p.Base != "release/next" {
		t.Errorf("the item of before: %+v", p)
	}

	change(func(r *config.Repo) { r.Off = true })
	set := stored.Current()
	if set.Accepting(repo) || len(set.Starts()) != 0 {
		t.Errorf("switched off: %+v", set.Repos)
	}
	if _, err := set.TaskPolicy(repo, flow.KindObserve); !errors.Is(err, flow.ErrRepoNotConfigured) {
		t.Errorf("a task of a repository that is off: %v", err)
	}
	// Its items in work are still known with their repository.
	if _, ok := set.Name(repo); !ok {
		t.Error("the repository is gone")
	}
}

func policyOf(e *env, number int) flow.Policy {
	e.t.Helper()
	var data []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT policy FROM items WHERE repo = $1 AND number = $2`, repo, number).Scan(&data); err != nil {
		e.t.Fatal(err)
	}
	var p flow.Policy
	if err := json.Unmarshal(data, &p); err != nil {
		e.t.Fatal(err)
	}
	return p
}
