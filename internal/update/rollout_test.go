package update

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// After a migration the version before is put back only when it was found to
// run on the migrated database.
func TestPutBackAfterAMigration(t *testing.T) {
	script := func(v string) []byte { return []byte("#!/bin/sh\necho 'partition " + v + "'\n") }
	for name, tc := range map[string]struct {
		runsOn string
		back   bool
	}{
		"compatible":                   {"1.0.0", true},
		"not compatible":               {"", false},
		"found by another old version": {"0.9.0", false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "partition")
			for file, v := range map[string]string{path: "1.1.0", path + ".previous": "1.0.0"} {
				if err := os.WriteFile(file, script(v), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			r := &Rollout{Updater: &Updater{Path: path}, Target: "1.1.0", Out: &out, migrated: &restart.State{
				Migrations: []string{"store 13"}, RunsOn: tc.runsOn, Backup: "dump it", Config: "partition.yaml"}}
			err := r.putBack(context.Background(), &process{before: "1.0.0"})
			want := "1.1.0"
			if tc.back {
				want = "1.0.0"
				if err != nil || !strings.Contains(out.String(), "no backup is restored") {
					t.Errorf("%v, %q", err, out.String())
				}
			} else if err == nil || !strings.Contains(err.Error(), "dump it") {
				t.Errorf("%v, want the backup named", err)
			}
			r.Unattended = true
			if err := r.putBack(context.Background(), &process{before: "1.0.0"}); !tc.back && (err == nil || strings.Contains(err.Error(), "dump it") || !strings.Contains(err.Error(), "backup.command of partition.yaml")) {
				t.Errorf("without a person: %v, want no command, which may hold a password", err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != string(script(want)) {
				t.Errorf("binary %q, %v; want %s", got, err, want)
			}
		})
	}
}

// A worker with a helper is waited for as before, and it is said that new jobs
// are taken meanwhile.
func TestAWaitingWorkerSaysThatNewWorkGoesOn(t *testing.T) {
	for newWork, want := range map[string]string{
		"1.1.0": "waiting for 2 sessions to end; partition 1.1.0 takes new jobs meanwhile (",
		"":      "waiting for 2 sessions to end (",
	} {
		file := filepath.Join(t.TempDir(), "worker.pid")
		if err := restart.WritePIDFile(file, "1.0.0"); err != nil {
			t.Fatal(err)
		}
		if err := restart.Report(file, restart.State{Phase: restart.PhaseWaiting, Sessions: 2, NewWork: newWork}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		r := &Rollout{Target: "1.1.0", Out: &out}
		if got := r.wait(ctx, &process{pidFile: file, pid: os.Getpid()}, 0); got != interrupted || !strings.Contains(out.String(), want) {
			t.Errorf("outcome %d, %q", got, out.String())
		}
		cancel()
	}
}
