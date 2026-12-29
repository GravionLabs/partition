package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const interruptedEvent = `backup.finished {"result":"failed","why":"interrupted"}`

// dailySection is a backup section of the file.
func dailySection(command string) string {
	return "backup: {command: '" + command + "'}\n"
}

// dueSetting are the arguments that set a time of the backup a minute ago.
func dueSetting() []string {
	at := time.Now().UTC().Add(-time.Minute).Format("15:04")
	return []string{"settings", "backup", "--at", at, "--time-zone", "UTC", "--by", "owner"}
}

// dailyService is the part of a dispatcher that starts the backup of the day.
func dailyService(t *testing.T, path string, stdout *lines) *dispatchService {
	t.Helper()
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	pool := backupDatabase(t)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return &dispatchService{
		files: &dispatchFiles{settings: settings}, store: &dispatchStore{Store: s, now: time.Now},
		logger: slog.New(slog.NewTextHandler(stdout, nil)), stdout: stdout,
	}
}

func TestNoBackupOfTheDayWithoutACommand(t *testing.T) {
	t.Parallel()
	var stdout bytes.Buffer
	// Without a store: it touches none.
	d := &dispatchService{files: &dispatchFiles{settings: &config.File{}}, stdout: &stdout}
	d.startDailyBackup(context.Background())()
	if stdout.Len() != 0 {
		t.Errorf("%q", stdout.String())
	}
}

// A time set while the dispatcher runs holds for the next backup.
// Not parallel: it sets environment variables.
func TestABackupTimeSetWhileItRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte(exchangeConfig+dailySection("echo ran >> ran")), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &lines{}
	d := dailyService(t, path, out)
	d.backupEvery = 20 * time.Millisecond
	ran(t, 0, []string{"user", "create", "owner"})
	stop := d.startDailyBackup(context.Background())
	defer stop()
	marker := filepath.Join(filepath.Dir(path), "ran")
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("it backed up without a time")
	}
	ran(t, 0, dueSetting(), "from the next backup on")
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no backup: %s", out)
		}
	}
}

// The backup of the day has the limit of db backup.
// Not parallel: it sets environment variables and the limit of a backup.
func TestTheBackupOfTheDayIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte(exchangeConfig+dailySection("sleep 30")), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func(before time.Duration) { backupByHandTimeout = before }(backupByHandTimeout)
	backupByHandTimeout = 300 * time.Millisecond
	out := &lines{}
	d := dailyService(t, path, out)
	ran(t, 0, []string{"user", "create", "owner"})
	ran(t, 0, dueSetting())
	stop := d.startDailyBackup(context.Background())
	defer stop()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), "did not end within"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no timeout: %s", out)
		}
	}
	if !strings.Contains(out.String(), "Backing up every day at") {
		t.Errorf("%s", out)
	}
}

// A built dispatcher backs up while it serves, and ends the run for an
// exchange before it migrates.
func TestAnExchangeEndsTheBackupOfTheDay(t *testing.T) {
	t.Parallel()
	// It runs until the file "quick" is there.
	d := startDispatcher(t, dailySection("test -e quick && exit 0; echo $$ > pid; sleep 60"), dueSetting())
	d.serves(1)
	pid := filepath.Join(d.dir, "pid")
	d.waitFor("the backup of the day", func() bool { data, err := os.ReadFile(pid); return err == nil && len(data) > 0 })
	d.serves(1)

	if code, _, stderr := d.run("db", "backup", "--config", d.config); code != 1 || !strings.Contains(stderr, "another backup of this database runs") {
		t.Errorf("db backup beside it: %d %q", code, stderr)
	}

	if err := os.WriteFile(filepath.Join(d.dir, "quick"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(t.TempDir(), "next")
	buildMigrating(t, next, "1.3.0", "-- compatible: no, a test\nCREATE TABLE exchange_test ();")
	d.ask(next)
	d.wantPIDFile("1.3.0")
	d.serves(2)
	wantEnded(t, pid)
	// The backup before the migration is a good one since the time of day, so
	// none is started again.
	time.Sleep(time.Second)
	want := []string{startedEvent, interruptedEvent, startedEvent, doneEvent}
	if got := backupEvents(t, d.pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
	d.stop()
}

func TestAClosedTerminalEndsTheBackupOfTheDay(t *testing.T) {
	t.Parallel()
	if signal.Ignored(syscall.SIGHUP) {
		t.Skip("SIGHUP is ignored here")
	}
	d := startDispatcher(t, dailySection("echo $$ > pid; sleep 60"), dueSetting())
	pid := filepath.Join(d.dir, "pid")
	d.waitFor("the backup of the day", func() bool { data, err := os.ReadFile(pid); return err == nil && len(data) > 0 })
	if err := d.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-d.ended:
		if err != nil || !strings.Contains(d.out.String(), "Stopped.") {
			t.Errorf("%v:\n%s", err, d.out)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the dispatcher did not stop:\n%s", d.out)
	}
	wantEnded(t, pid)
	want := []string{startedEvent, interruptedEvent}
	if got := backupEvents(t, d.pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s", strings.Join(got, "\n"))
	}
}

// An exchange with missing migrations waits for a backup by hand that runs.
// Not parallel: it sets environment variables.
func TestTheMigrationWaitsForABackupByHand(t *testing.T) {
	pool := backupDatabase(t)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	migrate := filepath.Join(dir, "partition")
	if err := os.WriteFile(migrate, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := &dispatcherExchange{path: migrate, dir: dir, backup: "echo > dump", store: s, pool: pool,
		logger: slog.New(slog.NewTextHandler(&lines{}, nil))}
	release, err := s.HoldBackup(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.prepare(context.Background(), &exchangePlan{missing: []string{"store 999"}, stopped: time.Now()})
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "dump")); !os.IsNotExist(err) {
		t.Errorf("it did not wait: %v", err)
	}
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("prepare did not end")
	}
	if _, err := os.Stat(filepath.Join(dir, "dump")); err != nil {
		t.Error(err)
	}
}
