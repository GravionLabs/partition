package store

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheSettingsOfAWorkerHaveARevision(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice", "bob")
	own := SettingScope{User: "alice", Worker: "laptop"}
	read := func() WorkerSettings {
		t.Helper()
		got, err := e.store.WorkerSettings(e.ctx, "alice", "laptop")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got.Revision != 0 || got.Defaults != nil || got.Own != nil {
		t.Fatalf("without settings %+v", got)
	}
	last := int64(0)
	changes := func(what string) WorkerSettings {
		t.Helper()
		got := read()
		if got.Revision <= last {
			t.Errorf("%s: revision %d after %d", what, got.Revision, last)
		}
		last = got.Revision
		return got
	}
	e.set(SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":2}`, "alice")
	if got := changes("defaults"); string(got.Defaults) != `{"slots": 2}` || got.Own != nil {
		t.Errorf("%+v", got)
	}
	e.set(own, protocol.SettingWorker, `{"slots":3}`, "alice")
	if got := changes("own"); string(got.Own) != `{"slots": 3}` {
		t.Errorf("%+v", got)
	}
	// Those of others and other settings change nothing.
	e.set(SettingScope{User: "bob", Worker: "laptop"}, protocol.SettingWorker, `{"slots":4}`, "bob")
	e.set(own, "schedule", `null`, "alice")
	e.set(SettingScope{}, "daily_cost_limit", `{"usd":1}`, "alice")
	if got := read(); got.Revision != last {
		t.Errorf("revision %d, want %d", got.Revision, last)
	}
	if err := e.store.RemoveSetting(e.ctx, own, protocol.SettingWorker, "alice", nil); err != nil {
		t.Fatal(err)
	}
	if got := changes("removal"); got.Own != nil {
		t.Errorf("%+v", got)
	}
}

func TestARegistrationKeepsWhatTheWorkerSaysAboutSettings(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	id := e.worker("alice", "laptop", nil, Registration{Slots: 2})
	state := func() WorkerState {
		t.Helper()
		got, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
		if err != nil || len(got.Workers) != 1 {
			t.Fatalf("%+v, %v", got.Workers, err)
		}
		return got.Workers[0]
	}
	if w := state(); w.Applied != nil || w.MaxSlots != 0 || w.Refused != nil {
		t.Errorf("an older worker: %+v", w)
	}
	revision := int64(5)
	refused := []protocol.RefusedSetting{{Key: "slots", Reason: "too many"}}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, Registration{Slots: 2, Revision: &revision, MaxSlots: 4, Refused: refused}); err != nil {
		t.Fatal(err)
	}
	w := state()
	raw, _ := json.Marshal(w.Refused)
	if w.Applied == nil || *w.Applied != 5 || w.MaxSlots != 4 || string(raw) != `[{"key":"slots","reason":"too many"}]` {
		t.Errorf("a follower: %+v", w)
	}
	// What the next registration leaves out is none, and without a revision
	// the rest does not count.
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, Registration{Slots: 2, MaxSlots: 4, Refused: refused}); err != nil {
		t.Fatal(err)
	}
	if w := state(); w.Applied != nil || w.MaxSlots != 0 || w.Refused != nil {
		t.Errorf("after an older worker: %+v", w)
	}
}
