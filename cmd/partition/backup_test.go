package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// backupFile writes a partition.yaml with command as backup.command and
// returns its path.
func backupFile(t *testing.T, command string) string {
	t.Helper()
	// A directory of the file that is not the one of the test.
	path := filepath.Join(t.TempDir(), "partition.yaml")
	section := ""
	if command != "" {
		section = "backup: {command: " + strconv.Quote(command) + "}\n"
	}
	content := "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n" + section
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runDBBackup(path string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"db", "backup", "--config", path}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// backupEvents returns the events of the runs of backup.command in order, each
// as "<type> <payload without the duration>", and checks their keys, their
// durations and that none holds a marker.
func backupEvents(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT source, key, type, payload, item_repo IS NULL FROM events WHERE type LIKE 'backup.%' ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	run := ""
	for rows.Next() {
		var source, key, typ string
		var payload map[string]any
		var noItem bool
		if err := rows.Scan(&source, &key, &typ, &payload, &noItem); err != nil {
			t.Fatal(err)
		}
		if typ == store.EventBackupStarted {
			run = strings.TrimSuffix(key, "started")
		} else {
			if key != run+"finished" {
				t.Errorf("key %s after the start %s", key, run)
			}
			if ms, ok := payload["duration_ms"].(float64); !ok || ms < 0 {
				t.Errorf("duration of %v", payload)
			}
			delete(payload, "duration_ms")
		}
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if source != store.SourceDispatcher || !noItem || strings.Contains(string(data)+key, "SECRET") {
			t.Errorf("event %s %s %s, no item %t", source, key, data, noItem)
		}
		out = append(out, typ+" "+string(data))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const (
	startedEvent = "backup.started {}"
	doneEvent    = `backup.finished {"result":"done"}`
	failedEvent  = `backup.finished {"result":"failed"}`
)

// backupDatabase is a migrated database the command records in.
func backupDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	pool, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// wantEnded waits until the process whose id the file in dir holds is gone.
func wantEnded(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		// A zombie has ended; only its parent has not looked yet.
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		_, state, _ := strings.Cut(string(stat), ") ")
		if syscall.Kill(pid, 0) != nil || (err == nil && strings.HasPrefix(state, "Z")) {
			return
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("process %d of the command still runs", pid)
		}
	}
}

// Not parallel: it sets environment variables and changes the current directory.
func TestDBBackupNeedsACommandAndADatabase(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	for name, tc := range map[string]struct {
		args []string
		code int
		want string
	}{
		"an argument":    {[]string{"db", "backup", "now"}, 2, "usage: partition db backup"},
		"an unknown one": {[]string{"db", "backup", "--to", "x"}, 2, "-to"},
		"no file":        {[]string{"db", "backup", "--config", filepath.Join(t.TempDir(), "none.yaml")}, 1, "none.yaml"},
		"no key":         {[]string{"db", "backup", "--config", backupFile(t, "")}, 1, "has no backup.command"},
		"no database":    {[]string{"db", "backup", "--config", backupFile(t, "true")}, 1, envDatabaseURL + " is not set"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, &stdout, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%s: %d %q, want %d %q", name, code, stderr.String(), tc.code, tc.want)
		}
	}
	// Without --config the file of the current directory counts.
	path := backupFile(t, "")
	t.Chdir(filepath.Dir(path))
	var stdout, stderr bytes.Buffer
	if code := run([]string{"db", "backup"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "partition.yaml has no backup.command") {
		t.Errorf("%d %q", code, stderr.String())
	}
}

// Not parallel: it sets environment variables.
func TestDBBackupRunsTheCommandAndRecordsIt(t *testing.T) {
	pool := backupDatabase(t)

	path := backupFile(t, "echo SECRET-out; echo SECRET-err >&2; echo > dump; sleep 30 >/dev/null 2>&1 & echo $! > left")
	code, stdout, stderr := runDBBackup(path)
	if code != 0 || !strings.Contains(stdout, "SECRET-out") || !strings.Contains(stdout, "Backed up in") || !strings.Contains(stderr, "SECRET-err") {
		t.Fatalf("%d %q %q", code, stdout, stderr)
	}
	// In the directory of the file, and nothing of it goes on.
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "dump")); err != nil {
		t.Error(err)
	}
	wantEnded(t, filepath.Join(filepath.Dir(path), "left"))

	if code, _, stderr := runDBBackup(backupFile(t, ": SECRET; exit 3")); code != 3 || !strings.Contains(stderr, "exit status 3") {
		t.Errorf("a failing command: %d %q", code, stderr)
	}
	if code, _, stderr := runDBBackup(backupFile(t, "kill -KILL $$")); code != 128+int(syscall.SIGKILL) {
		t.Errorf("a command ended by a signal: %d %q", code, stderr)
	}

	want := []string{startedEvent, doneEvent, startedEvent, failedEvent, startedEvent, failedEvent}
	if got := backupEvents(t, pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
}

// Not parallel: it sets environment variables and the limit of a backup.
func TestDBBackupByHandHasALimitOfItsOwn(t *testing.T) {
	if backupByHandTimeout != time.Hour {
		t.Errorf("the limit by hand is %s", backupByHandTimeout)
	}
	pool := backupDatabase(t)
	defer func(before time.Duration) { backupByHandTimeout = before }(backupByHandTimeout)
	backupByHandTimeout = 300 * time.Millisecond

	path := backupFile(t, "sleep 30 & echo $! > child; wait")
	begin := time.Now()
	code, _, stderr := runDBBackup(path)
	if code != 1 || !strings.Contains(stderr, "did not end within") || time.Since(begin) > 10*time.Second {
		t.Errorf("%d %q after %s", code, stderr, time.Since(begin))
	}
	wantEnded(t, filepath.Join(filepath.Dir(path), "child"))
	want := []string{startedEvent, `backup.finished {"result":"failed","why":"timed_out"}`}
	if got := backupEvents(t, pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
}

// Not parallel: it sets environment variables and signals this process.
func TestAnInterruptedDBBackupIsRecorded(t *testing.T) {
	pool := backupDatabase(t)
	// The shell signals its parent, which is this test while db backup runs.
	path := backupFile(t, "sleep 30 & echo $! > child; kill -INT $PPID; wait")
	code, _, stderr := runDBBackup(path)
	if code != 1 || !strings.Contains(stderr, "was interrupted") {
		t.Errorf("%d %q", code, stderr)
	}
	wantEnded(t, filepath.Join(filepath.Dir(path), "child"))
	want := []string{startedEvent, `backup.finished {"result":"failed","why":"interrupted"}`}
	if got := backupEvents(t, pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
}

// refuseEvents makes the database refuse every new event of the type.
func refuseEvents(t *testing.T, pool *pgxpool.Pool, typ string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		CREATE OR REPLACE FUNCTION refuse_event() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'refused by the test'; END $$;
		CREATE TRIGGER refuse_event BEFORE INSERT ON events
			FOR EACH ROW WHEN (NEW.type = '`+typ+`') EXECUTE FUNCTION refuse_event()`); err != nil {
		t.Fatal(err)
	}
}

// Not parallel: it sets environment variables.
func TestDBBackupFailsWhenItCannotRecord(t *testing.T) {
	for typ, tc := range map[string]struct {
		command, want string
		code          int
		ran           bool
	}{
		store.EventBackupStarted:  {"echo > dump", "cannot be recorded, so it did not run", 1, false},
		store.EventBackupFinished: {"echo > dump", "the end of the backup cannot be recorded", 1, true},
		// The status stays that of the command.
		store.EventBackupFinished + " ": {"echo > dump; exit 4", "exit status 4; the end of the backup cannot be recorded", 4, true},
	} {
		t.Run(typ, func(t *testing.T) {
			pool := backupDatabase(t)
			refuseEvents(t, pool, strings.TrimSpace(typ))
			path := backupFile(t, tc.command)
			code, stdout, stderr := runDBBackup(path)
			if code != tc.code || !strings.Contains(stderr, tc.want) || strings.Contains(stdout, "Backed up") {
				t.Errorf("%d %q %q", code, stdout, stderr)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), "dump")); (err == nil) != tc.ran {
				t.Errorf("ran: %v", err)
			}
		})
	}
}

// The dispatcher takes warn_after from the setting backup.
func TestStatusWarnsOfAnOldBackupOfABuiltDispatcher(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "backup: {command: 'true'}\n",
		[]string{"settings", "backup", "--warn-after", "1ns", "--by", "owner"})
	d.serves(1)
	if code, _, stderr := d.run("db", "backup", "--config", d.config); code != 0 {
		t.Fatalf("db backup: %d %s", code, stderr)
	}
	code, token, stderr := d.run("token", "create-read", "owner")
	if code != 0 {
		t.Fatalf("token: %d %s", code, stderr)
	}
	code, stdout, errOut := runStatus(t, "https://"+d.addr, tokenFileWith(t, strings.TrimSpace(token)), d.print)
	if code != 0 || !strings.Contains(stdout, "WARNING: older than warn_after of settings backup") {
		t.Errorf("%d %q %q", code, stdout, errOut)
	}
	d.stop()
}
