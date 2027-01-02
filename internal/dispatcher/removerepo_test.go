package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func TestOnlyAnAdminRemovesARepositoryAndItIsAddedAgainFromRevisionZero(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	// One without items.
	const repo = "acme/shop"
	admin, operator := e.access("guest", "boss"), e.access("owner", "hand")
	added := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))

	// Also the user of the repository does not remove it.
	for _, token := range []string{operator, e.access("owner")} {
		e.refused(token, repoChange(repo, added.Revision, "null"), http.StatusForbidden, "no_right")
	}
	e.refused(admin, repoChange(repo, added.Revision-1, "null"), http.StatusConflict, "changed_since")

	removed := e.changed(admin, repoChange(strings.ToUpper(repo), added.Revision, "null"))
	if removed.Revision != 0 || string(removed.Value) != "null" {
		t.Errorf("removed: %+v", removed)
	}
	if _, held := e.stored(repo); held {
		t.Fatal("still held")
	}
	// The version before reads no null: there is no row.
	if n := e.count(`SELECT count(*) FROM settings WHERE repo <> ''`); n != 0 {
		t.Errorf("%d rows of the repository", n)
	}
	if seen := e.seen(admin); len(seen) != 0 {
		t.Errorf("seen: %v", seen)
	}
	before := e.settingEvents()
	e.changed(admin, repoChange(repo, 0, "null"))
	if n := e.settingEvents(); n != before {
		t.Errorf("removing what is gone wrote %d events", n-before)
	}

	// Its former user still reads that it was removed.
	events, _, err := e.store.ReadStream(e.ctx, e.reader("owner"), nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ev := range events {
		if ev.Type == store.EventSettingChanged {
			seen++
		}
	}
	if seen != 2 {
		t.Errorf("its former user sees %d changes of it, want 2", seen)
	}

	e.refused(admin, repoChange(repo, 0, repoValue(t, "owner", map[string]any{"on": true})), http.StatusBadRequest, "invalid_value")
	again := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	if r, held := e.stored(repo); !held || !r.Off || again.Revision <= added.Revision {
		t.Errorf("added again: %+v %v %+v", r, held, again)
	}
}

// reader is what a person without the right to read all sees.
func (e *webEnv) reader(user string) store.Reader {
	e.t.Helper()
	token, err := e.store.CreateReadToken(e.ctx, user, false)
	if err != nil {
		e.t.Fatal(err)
	}
	reader, err := e.store.AuthenticateReader(e.ctx, token)
	if err != nil {
		e.t.Fatal(err)
	}
	return reader
}

// storeRepository puts a repository of user into the store.
func storeRepository(t *testing.T, s *store.Store, r config.Repo, by string) {
	t.Helper()
	set, err := RepositorySetting(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSetting(context.Background(), set.Scope, set.Name, set.Value, by, nil); err != nil {
		t.Fatal(err)
	}
}

func TestARepositoryWithOpenWorkIsNotRemoved(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.token("owner", "mac", repo)
	off := config.Repo{Repo: repo, Base: "main", User: "owner", Off: true}
	storeRepository(t, e.store, off, "owner")
	remove := func() error { return RemoveRepository(e.ctx, e.store, repo, "owner") }
	refused := func(want string) {
		t.Helper()
		before := e.count(`SELECT count(*) FROM events`)
		var value refusedValue
		if err := remove(); !errors.As(err, &value) || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
		if n := e.count(`SELECT count(*) FROM events`); n != before {
			t.Errorf("a refused removal wrote %d events", n-before)
		}
		if n := e.count(`SELECT count(*) FROM settings WHERE repo <> ''`); n != 1 {
			t.Errorf("a refused removal left %d rows", n)
		}
	}
	put := func(kind store.Kind, number int, step string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: store.ItemRef{Repo: repo, Number: number, Kind: kind},
				FlowName: "default", FlowVersion: latestDefault, Step: step})
		}); err != nil {
			t.Fatal(err)
		}
	}

	on := off
	on.Off = false
	storeRepository(t, e.store, on, "owner")
	refused("it is switched on")
	storeRepository(t, e.store, off, "owner")

	// An acceptance no flow has seen yet.
	if err := fake.NewTracker(e.store).Accept(e.ctx, store.ItemRef{Repo: repo, Number: 3}); err != nil {
		t.Fatal(err)
	}
	refused("item 3 is in work")
	put(store.KindIssue, 3, flow.StepMerged)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.MarkProcessed(ctx, tx, store.ItemRef{Repo: repo, Number: 3, Kind: store.KindIssue}, 1<<40)
	}); err != nil {
		t.Fatal(err)
	}

	for _, open := range []struct {
		kind  store.Kind
		step  string
		ended string
		want  string
	}{
		{store.KindIssue, flow.StepImplement, flow.StepClosed, "item 4 is in work"},
		{store.KindIssue, flow.StepHandover, flow.StepDone, "item 4 is in work"},
		{store.KindTask, flow.StepNew, flow.StepDropped, "task 4 is in work"},
		{store.KindRelease, flow.StepNew, flow.StepReleased, "release 4 is in work"},
	} {
		put(open.kind, 4, open.step)
		refused(open.want)
		put(open.kind, 4, open.ended)
	}

	if err := remove(); err != nil {
		t.Fatal(err)
	}
	if err := remove(); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
}

// A handover is open until its issue is closed.
func TestAHandedOverItemWithItsIssueClosedDoesNotKeepItsRepository(t *testing.T) {
	t.Parallel()
	e := handedOver(t, 0)
	storeRepository(t, e.store, config.Repo{Repo: repo, Base: "main", User: "owner", Off: true}, "owner")
	if err := RemoveRepository(e.ctx, e.store, repo, "owner"); err == nil || !strings.Contains(err.Error(), "item 7 is in work") {
		t.Fatalf("handed over: %v", err)
	}
	e.closeIssue(1)
	e.react()
	e.react()
	if err := RemoveRepository(e.ctx, e.store, repo, "owner"); err != nil {
		t.Errorf("handed over and closed: %v", err)
	}
}

func TestTheHistoryOfARemovedRepositoryStaysAndTheDispatcherGoesOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.token("owner", "mac", repo)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	content := "flows:\n  default: {flow: default}\nroutes:\n  - {repo: " + repo + ", policy: default}\n  - {policy: default}\n" +
		"repositories: {" + repo + ": {required_checks_only: true}}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	r := config.Repo{Repo: repo, Base: "main", User: "owner"}
	storeRepository(t, e.store, r, "owner")
	log := &strings.Builder{}
	stored, err := NewStoredRepositories(e.ctx, e.store, file, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	reactor, err := NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now,
		Repositories: func() ReactorRepositories { return stored.Current() }}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	item := store.ItemRef{Repo: repo, Number: 7, Kind: store.KindIssue}
	if err := fake.NewTracker(e.store).Accept(e.ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := reactor.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		if err := e.store.DropJobTx(ctx, tx, item); err != nil {
			return err
		}
		held, err := e.store.GetItemTx(ctx, tx, item)
		if err != nil {
			return err
		}
		held.Step = flow.StepMerged
		return e.store.PutItem(ctx, tx, held)
	}); err != nil {
		t.Fatal(err)
	}

	token, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := e.store.AuthenticateReader(e.ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	since := start.Add(-24 * time.Hour)
	read := func() (report.Totals, int) {
		t.Helper()
		users := stored.Current().Users()
		totals, err := report.ReadTotals(e.ctx, e.store, reader, users, since, start.Add(24*time.Hour), "")
		if err != nil {
			t.Fatal(err)
		}
		events, _, err := e.store.ReadItemEvents(e.ctx, reader, users, item, 0, 1<<40, 100)
		if err != nil {
			t.Fatal(err)
		}
		return totals, len(events)
	}
	off := r
	off.Off = true
	storeRepository(t, e.store, off, "owner")
	totals, events := read()
	if events == 0 {
		t.Fatal("no events of the item")
	}
	if strings.Contains(log.String(), "does not hold") {
		t.Fatalf("warned before the removal: %s", log)
	}

	if err := RemoveRepository(e.ctx, e.store, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	after, left := read()
	if left != events || !reflect.DeepEqual(after, totals) {
		t.Errorf("after the removal %d events and %+v, before %d and %+v", left, after, events, totals)
	}
	if held, err := e.store.GetItem(e.ctx, item); err != nil || held.Step != flow.StepMerged {
		t.Errorf("the merged item: %+v %v", held, err)
	}
	for _, want := range []string{"routes[0] names " + repo, "repositories names " + repo} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no warning %q in %s", want, log)
		}
	}
	if err := reactor.ProcessAll(e.ctx); err != nil {
		t.Error(err)
	}
}
