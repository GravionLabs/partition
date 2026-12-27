package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

const night = `{"time_zone":"UTC","schedule":[{"days":["mon"],"from":"22:00","to":"06:00","slots":1}]}`

func (e *env) user(user string) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, user, OnServer("")); err != nil && !errors.Is(err, ErrExists) {
		e.t.Fatal(err)
	}
}

func (e *env) eventsOf(typ string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, typ)
}

func TestAWorkerIsAddedOnceAndItsNameIsUsedAgainAfterARemoval(t *testing.T) {
	e := newEnv(t)
	e.user("alice")
	if _, err := e.store.AddWorker(e.ctx, "nobody", "box", "alice", ViaWeb); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown user: %v", err)
	}
	first, err := e.store.AddWorker(e.ctx, "alice", "box", "alice", ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.store.Authenticate(e.ctx, first)
	if err != nil || id.Worker != "box" || id.User != "alice" {
		t.Fatalf("%+v %v", id, err)
	}
	if _, err := e.store.AddWorker(e.ctx, "alice", "box", "alice", ViaWeb); !errors.Is(err, ErrExists) {
		t.Fatalf("the name again: %v", err)
	}
	if _, err := e.store.Authenticate(e.ctx, first); err != nil {
		t.Fatalf("a refused addition replaced the token: %v", err)
	}
	revision := int64(1)
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, Registration{
		Tags: []string{"gpu"}, Slots: 3, Version: "1.0.0",
		Revision: &revision, MaxSlots: 4, Refused: []protocol.RefusedSetting{{Key: "slots", Reason: "too many"}},
	}); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice", ViaWeb); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
	}
	if _, err := e.store.Authenticate(e.ctx, first); !errors.Is(err, ErrRevokedToken) {
		t.Fatalf("after the removal: %v", err)
	}
	second, err := e.store.AddWorker(e.ctx, "alice", "box", "alice", ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Authenticate(e.ctx, first); !errors.Is(err, ErrUnknownToken) {
		t.Errorf("the old token: %v", err)
	}
	if _, err := e.store.Authenticate(e.ctx, second); err != nil {
		t.Errorf("the new token: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE last_seen IS NULL AND tags = '{}' AND version = '' AND slots = 3`); n != 1 {
		t.Error("what the removed worker announced is kept, or its slots are not")
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE applied_settings IS NULL AND max_slots IS NULL AND refused_settings IS NULL`); n != 1 {
		t.Error("what the removed worker said about its settings is kept")
	}
	if added, removed := e.eventsOf(EventWorkerAdded), e.eventsOf(EventWorkerRemoved); added != 2 || removed != 1 {
		t.Errorf("%d added, %d removed", added, removed)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type LIKE 'worker.%' AND payload->>'by' = 'alice'
		AND payload->>'worker' = 'box' AND type <> 'worker.version'`); n != 3 {
		t.Errorf("%d events name the person", n)
	}
}

func TestANewTokenIsOfAWorkerThatIsNotRemoved(t *testing.T) {
	e := newEnv(t)
	e.user("alice")
	if _, err := e.store.ReplaceToken(e.ctx, "alice", "box", "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no worker: %v", err)
	}
	old, err := e.store.AddWorker(e.ctx, "alice", "box", "alice")
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.store.ReplaceToken(e.ctx, "alice", "box", "alice", ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Authenticate(e.ctx, old); !errors.Is(err, ErrUnknownToken) {
		t.Errorf("the old token: %v", err)
	}
	if _, err := e.store.Authenticate(e.ctx, token); err != nil {
		t.Errorf("the new token: %v", err)
	}
	if err := e.store.RevokeToken(e.ctx, "alice", "box"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceToken(e.ctx, "alice", "box", "alice"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a revoked worker: %v", err)
	}
	if n := e.eventsOf(EventWorkerTokenReplaced); n != 1 {
		t.Errorf("%d events of a new token", n)
	}
}

func TestARemovalTakesTheScheduleTheSettingsAndTheLimitAndKeepsTheHistory(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "box", []string{"o/r"}, claude(2))
	scope := SettingScope{User: "alice", Worker: "box"}
	for _, name := range []string{"schedule", protocol.SettingWorker} {
		if _, err := e.store.SetSetting(e.ctx, scope, name, []byte(night), "alice", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.store.LimitSlots(e.ctx, "alice", "box", 1, time.Time{}, "alice"); err != nil {
		t.Fatal(err)
	}
	e.enqueueFor("alice", "o/r", 1)
	if e.claim(id, Capabilities{FreeSlots: 1}) == nil {
		t.Fatal("no job")
	}
	before := e.count(`SELECT count(*) FROM events`)

	var running *RunningError
	if _, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice", ViaWeb); !errors.As(err, &running) ||
		len(running.Sessions) != 1 || running.Sessions[0].Item.Repo != "o/r" || running.Sessions[0].Item.Number != 1 ||
		running.Sessions[0].Role == "" {
		t.Fatalf("with a running session: %v %+v", err, running)
	}
	if n := e.count(`SELECT count(*) FROM events`); n != before {
		t.Errorf("a refused removal wrote %d events", n-before)
	}
	if n := e.count(`SELECT count(*) FROM settings`); n != 2 {
		t.Errorf("a refused removal left %d settings", n)
	}

	e.clock.Advance(24 * time.Hour)
	if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	history := e.count(`SELECT count(*) FROM events`)
	if changed, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice", ViaWeb); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
	}
	if n := e.count(`SELECT count(*) FROM settings`); n != 0 {
		t.Errorf("%d settings are left", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'setting.changed' AND payload ? 'removed'`); n != 2 {
		t.Errorf("%d events of removed settings", n)
	}
	if n := e.eventsOf(EventSlotsUnlimited); n != 1 {
		t.Errorf("%d events of the limit", n)
	}
	// Two settings, the limit and the worker.
	if n := e.count(`SELECT count(*) FROM events`); n != history+4 {
		t.Errorf("%d events, want %d", n, history+4)
	}
	if n := e.count(`SELECT count(*) FROM leases`); n != 1 {
		t.Errorf("the history of its leases: %d", n)
	}

	// Once more there is nothing to do.
	if changed, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice"); err != nil || changed {
		t.Errorf("twice: %v %v", changed, err)
	}
	if n := e.count(`SELECT count(*) FROM events`); n != history+4 {
		t.Errorf("a removal twice wrote %d events", n-history-4)
	}
	// The same name starts without the limit.
	if _, err := e.store.AddWorker(e.ctx, "alice", "box", "alice"); err != nil {
		t.Fatal(err)
	}
	if slots, err := e.store.WorkerSlots(e.ctx, "alice", "box"); err != nil || slots.Limit != nil {
		t.Errorf("%+v %v", slots, err)
	}
}

func TestARevokedWorkerWithAScheduleCanBeRemoved(t *testing.T) {
	e := newEnv(t)
	e.worker("alice", "old", nil, claude(1))
	if _, err := e.store.SetSetting(e.ctx, SettingScope{User: "alice", Worker: "old"}, "schedule", []byte(night), "alice", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RevokeToken(e.ctx, "alice", "old"); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.store.RemoveWorker(e.ctx, "alice", "old", "alice"); err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if n := e.count(`SELECT count(*) FROM settings`); n != 0 {
		t.Errorf("%d settings", n)
	}
	if _, err := e.store.RemoveWorker(e.ctx, "alice", "none", "alice"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown worker: %v", err)
	}
}

func TestNoWorkerIsChangedWithoutItsEvent(t *testing.T) {
	e := newEnv(t)
	e.user("alice")
	token, err := e.store.AddWorker(e.ctx, "alice", "box", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `
		CREATE FUNCTION no_workers() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$;
		CREATE TRIGGER no_workers BEFORE INSERT ON events FOR EACH ROW
			WHEN (NEW.type LIKE 'worker.%') EXECUTE FUNCTION no_workers()`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.AddWorker(e.ctx, "alice", "new", "alice"); err == nil {
		t.Error("added without its event")
	}
	if _, err := e.store.ReplaceToken(e.ctx, "alice", "box", "alice"); err == nil {
		t.Error("a new token without its event")
	}
	if _, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice"); err == nil {
		t.Error("removed without its event")
	}
	if n := e.count(`SELECT count(*) FROM workers`); n != 1 {
		t.Errorf("%d workers", n)
	}
	if _, err := e.store.Authenticate(e.ctx, token); err != nil {
		t.Errorf("the token: %v", err)
	}
}

func TestARemovalWaitsForAClaimAndSeesItsLease(t *testing.T) {
	e := newEnv(t)
	id := e.worker("alice", "box", []string{"o/r"}, claude(1))
	e.enqueueFor("alice", "o/r", 1)
	removed := make(chan error, 1)
	e.store.claimFault = func(context.Context, pgx.Tx) error {
		go func() {
			_, err := e.store.RemoveWorker(e.ctx, "alice", "box", "alice")
			removed <- err
		}()
		select {
		case err := <-removed:
			t.Errorf("the removal did not wait for the claim: %v", err)
			removed <- err
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	}
	if e.claim(id, Capabilities{FreeSlots: 1}) == nil {
		t.Fatal("no job")
	}
	var running *RunningError
	if err := <-removed; !errors.As(err, &running) {
		t.Errorf("after the claim: %v", err)
	}
}
