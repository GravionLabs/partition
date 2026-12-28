package dispatcher

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/GravionLabs/partition/internal/protocol"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store"
)

// backups is a fake backup.command that records its runs as the real one does.
type backups struct {
	e *env

	mu   sync.Mutex
	runs []string // the key prefixes
	// fails makes the next runs fail, why is why they do, notRun not start.
	fails  int
	why    string
	notRun int
}

func (b *backups) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.runs)
}

func (b *backups) run(_ context.Context, keyPrefix string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.notRun > 0 {
		b.notRun--
		return ErrBackupNotRun
	}
	b.runs = append(b.runs, keyPrefix)
	result := store.BackupResult{Result: store.BackupDone}
	var err error
	if b.fails > 0 {
		b.fails--
		result = store.BackupResult{Result: store.BackupFailed, Why: b.why}
		err = errors.New("exit status 3: no disk")
	}
	b.e.finishedBackup(keyPrefix+rand.Text()+"/finished", result)
	return err
}

func (e *env) finishedBackup(key string, result store.BackupResult) {
	e.t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		e.t.Error(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: store.SourceDispatcher,
		Key: key, Type: store.EventBackupFinished, Payload: data}); err != nil {
		e.t.Error(err)
	}
}

// dailyBackup is at 09:00 UTC; the clock of the test starts at 10:00.
func dailyBackup(e *env, b *backups) DailyBackup {
	times := protocol.BackupTimes{At: "09:00", TimeZone: "UTC"}
	return DailyBackup{
		Store: e.store, LastDue: func(_ context.Context, now time.Time) (time.Time, error) {
			return config.LastBackupDue(times, now), nil
		}, Backup: b.run, Now: e.clock.Now,
		Logger: slog.New(slog.NewTextHandler(e.log, nil)), Every: time.Millisecond,
	}
}

// backingUp starts the loop and returns how to stop it.
func backingUp(d DailyBackup) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.Run(ctx)
	}()
	return func() { cancel(); <-done }
}

func wantRuns(t *testing.T, b *backups, n int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); b.count() < n && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	// Long enough for many passes of the loop: none runs one more.
	time.Sleep(150 * time.Millisecond)
	if got := b.count(); got != n {
		t.Fatalf("%d runs, want %d", got, n)
	}
}

func TestTheDailyBackupRunsOnceADay(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	b := &backups{e: e}
	// Down at 09:00: it runs after the start, once.
	stop := backingUp(dailyBackup(e, b))
	wantRuns(t, b, 1)
	stop()
	// Also not after another start.
	stop = backingUp(dailyBackup(e, b))
	defer stop()
	wantRuns(t, b, 1)
	e.clock.Advance(22 * time.Hour) // 08:00 of the next day
	wantRuns(t, b, 1)
	e.clock.Advance(time.Hour)
	wantRuns(t, b, 2)
}

func TestAGoodBackupSinceTheDueTimeIsEnough(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		before time.Duration // how long before the start at 10:00 it ended
		runs   int
	}{
		"ended since":  {30 * time.Minute, 0},
		"ended before": {2 * time.Hour, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, Options{})
			b := &backups{e: e}
			e.clock.Advance(-tc.before)
			e.finishedBackup("backup/a/finished", store.BackupResult{Result: store.BackupDone})
			e.clock.Advance(tc.before)
			defer backingUp(dailyBackup(e, b))()
			wantRuns(t, b, tc.runs)
		})
	}
}

func TestAFailedDailyBackupWaitsForTheNextDay(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	b := &backups{e: e, fails: 1}
	stop := backingUp(dailyBackup(e, b))
	wantRuns(t, b, 1)
	stop()
	if len(e.log.lines("level=ERROR", "the backup of the day failed", "no disk")) != 1 {
		t.Errorf("log: %s", e.log)
	}
	defer backingUp(dailyBackup(e, b))()
	wantRuns(t, b, 1)
	e.clock.Advance(24 * time.Hour)
	wantRuns(t, b, 2)
}

// What failed by hand, or was ended with the dispatcher, is not the run of the
// day.
func TestARunThatIsNotTheOneOfTheDayDoesNotCount(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.finishedBackup("backup/a/finished", store.BackupResult{Result: store.BackupFailed})
	b := &backups{e: e, fails: 1, why: store.BackupInterrupted}
	stop := backingUp(dailyBackup(e, b))
	wantRuns(t, b, 1)
	stop()
	defer backingUp(dailyBackup(e, b))()
	wantRuns(t, b, 2)
}

func TestAPauseDoesNotHoldTheDailyBackupBack(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	if err := e.store.CreateUser(e.ctx, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.Pause(e.ctx, "", "a test", "owner"); err != nil {
		t.Fatal(err)
	}
	b := &backups{e: e}
	defer backingUp(dailyBackup(e, b))()
	wantRuns(t, b, 1)
}

func TestTheDailyBackupWaitsForAnotherRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	release, err := e.store.HoldBackup(e.ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	b := &backups{e: e, notRun: 2}
	defer backingUp(dailyBackup(e, b))()
	wantRuns(t, b, 0)
	b.mu.Lock()
	if b.notRun != 2 {
		t.Error("the command was asked for beside another run")
	}
	b.mu.Unlock()
	release()
	// And a run that could not start is tried again.
	wantRuns(t, b, 1)
}
