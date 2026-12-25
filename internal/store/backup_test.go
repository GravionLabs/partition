package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTheStateNamesTheLastGoodBackup(t *testing.T) {
	e := newEnv(t)
	event := func(key, typ string, payload any) {
		t.Helper()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceDispatcher, Key: key, Type: typ, Payload: data}); err != nil {
			t.Fatal(err)
		}
	}
	// A reader without All gets it too: it belongs to no repository.
	want := func(what string, at time.Time) {
		t.Helper()
		state, err := e.store.ReadState(e.ctx, Reader{User: "someone"}, nil, InWork{})
		if err != nil {
			t.Fatal(err)
		}
		switch got := state.LastBackup; {
		case at.IsZero() && got != nil:
			t.Errorf("%s: %s, want none", what, got)
		case !at.IsZero() && (got == nil || !got.Equal(at)):
			t.Errorf("%s: %v, want %s", what, got, at)
		}
	}
	want("an empty log", time.Time{})
	event("backup/a/started", EventBackupStarted, struct{}{})
	want("a start without an end", time.Time{})
	event("backup/a/finished", EventBackupFinished, BackupResult{Result: BackupFailed})
	want("a failed backup", time.Time{})
	e.clock.Advance(time.Hour)
	good := e.clock.Now()
	event("backup/b/finished", EventBackupFinished, BackupResult{Result: BackupDone})
	want("a good backup", good)
	e.clock.Advance(time.Hour)
	event("backup/c/started", EventBackupStarted, struct{}{})
	event("backup/c/finished", EventBackupFinished, BackupResult{Result: BackupFailed, Why: BackupTimedOut})
	event("backup/d/started", EventBackupStarted, struct{}{})
	want("a failure and a start after it", good)
}
