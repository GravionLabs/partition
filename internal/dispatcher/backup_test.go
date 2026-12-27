package dispatcher

import (
	"encoding/json"
	"github.com/GravionLabs/partition/internal/protocol"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

func TestTheStateSaysHowOldTheLastBackupIs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		warnAfter time.Duration
		tooOld    bool
	}{
		{"without warn_after", 0, false},
		{"below it", 3 * time.Hour, false},
		{"at it", 2 * time.Hour, false},
		{"above it", time.Hour, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := readOptions()
			e := newEnv(t, opts)
			if err := e.store.CreateUser(e.ctx, "owner", store.OnServer("")); err != nil {
				t.Fatal(err)
			}
			// Set while the dispatcher serves.
			if tc.warnAfter != 0 {
				value := json.RawMessage(`{"warn_after":"` + tc.warnAfter.String() + `"}`)
				if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, protocol.SettingBackup, value, "owner", nil); err != nil {
					t.Fatal(err)
				}
			}
			token := e.readToken("owner", false)
			if b := e.state(token).Backup; b == nil || b.At != nil || b.TooOld {
				t.Fatalf("without a backup: %+v", b)
			}
			at := e.clock.Now()
			data, err := json.Marshal(store.BackupResult{Result: store.BackupDone})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: store.SourceDispatcher,
				Key: "backup/a/finished", Type: store.EventBackupFinished, Payload: data}); err != nil {
				t.Fatal(err)
			}
			e.clock.Advance(2 * time.Hour)
			b := e.state(token).Backup
			if b == nil || b.At == nil || !b.At.Equal(at) || b.TooOld != tc.tooOld {
				t.Errorf("%+v, want at %s, too old %t", b, at, tc.tooOld)
			}
		})
	}
}
