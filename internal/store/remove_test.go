package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

var shop = SettingScope{Repo: "acme/Shop"}

func (e *env) remove(scope SettingScope, check SettingCheck) error {
	return e.store.RemoveSetting(e.ctx, scope, "repository", "alice", check)
}

func (e *env) revision(scope SettingScope) int64 {
	e.t.Helper()
	var revision int64
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) (err error) {
		revision, err = e.store.SettingRevisionTx(ctx, tx, scope, "repository")
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
	return revision
}

func TestARemovedSettingLeavesItsEventsAndNoRow(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	if err := e.remove(shop, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("never held: %v", err)
	}
	e.set(shop, "repository", `{"on":false}`, "alice")
	refused := errors.New("no")
	if err := e.remove(shop, func(context.Context, Tx, json.RawMessage) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("a refusing check: %v", err)
	}
	if len(e.settings()) != 1 || len(e.settingEvents()) != 1 {
		t.Fatalf("a refused removal wrote: %v %v", e.settings(), e.settingEvents())
	}

	if err := e.remove(SettingScope{Repo: "ACME/shop"}, nil); err != nil {
		t.Fatal(err)
	}
	events := e.settingEvents()
	if len(e.settings()) != 0 || len(events) != 2 {
		t.Fatalf("%v %v", e.settings(), events)
	}
	last := events[1]
	old, _ := last["old"].(map[string]any)
	if last["repo"] != shop.Repo || last["by"] != "alice" || last["new"] != nil || last["removed"] != true || old["on"] != false {
		t.Errorf("event %v", last)
	}
	if r := e.revision(shop); r != 0 {
		t.Errorf("revision %d after the removal", r)
	}
	if err := e.store.RebuildSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.settings(); len(got) != 0 {
		t.Errorf("rebuilt: %v", got)
	}

	// Added again, also in another spelling, it keeps the one of its items.
	e.set(SettingScope{Repo: "acme/shop"}, "repository", `{"on":false}`, "alice")
	if got := e.settings(); len(got) != 1 || got[0].Scope.Repo != shop.Repo {
		t.Errorf("added again: %v", got)
	}
	if e.revision(shop) == 0 {
		t.Error("no revision after it was added again")
	}
	if err := e.store.RebuildSettings(e.ctx); err != nil || len(e.settings()) != 1 {
		t.Errorf("rebuilt: %v %v", e.settings(), err)
	}
}

// newWork tries each way new work of a repository comes into the store.
func (e *env) newWork(repo string, number int) map[string]error {
	_, _, accepted := e.store.AppendEvent(e.ctx, NewEvent{
		Source: SourceGitHub, Key: "accept/" + repo + string(rune('0'+number)), Type: EventItemAccepted,
		Item: &ItemRef{Repo: repo, Number: number, Kind: KindIssue},
	})
	_, _, task := e.store.StartTask(e.ctx, NewTask{Repo: repo, Flow: "observe", Version: 1,
		Requested: "task.requested", StepNew: "new", Ended: []string{"done"}})
	_, _, release := e.store.StartRelease(e.ctx, NewRelease{Repo: repo, Flow: "release", Version: 1,
		Requested: "release.requested", StepNew: "new", Ended: []string{"released"}})
	return map[string]error{"acceptance": accepted, "task": task, "release": release}
}

func TestARemovedRepositoryGetsNoNewWork(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	e.set(shop, "repository", `{"on":false}`, "alice")
	if err := e.remove(shop, nil); err != nil {
		t.Fatal(err)
	}
	for what, err := range e.newWork("acme/shop", 1) {
		if !errors.Is(err, ErrRemoved) {
			t.Errorf("%s: %v, want ErrRemoved", what, err)
		}
	}
	e.set(shop, "repository", `{"on":false}`, "alice")
	for what, err := range e.newWork(shop.Repo, 2) {
		if err != nil {
			t.Errorf("%s after it was added again: %v", what, err)
		}
	}
}

// An item accepted while its repository is removed comes after the removal.
func TestAnAcceptanceWaitsForTheRemoval(t *testing.T) {
	e := newEnv(t)
	e.users("alice")
	e.set(shop, "repository", `{"on":false}`, "alice")
	accepted := make(chan error, 1)
	err := e.remove(shop, func(context.Context, Tx, json.RawMessage) error {
		go func() {
			_, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceGitHub, Key: "accept/1", Type: EventItemAccepted,
				Item: &ItemRef{Repo: shop.Repo, Number: 1, Kind: KindIssue}})
			accepted <- err
		}()
		select {
		case err := <-accepted:
			t.Errorf("accepted during the check: %v", err)
			accepted <- err
		case <-time.After(200 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-accepted; !errors.Is(err, ErrRemoved) {
		t.Errorf("accepted after the removal: %v", err)
	}
}
