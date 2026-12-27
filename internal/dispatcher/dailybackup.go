// The backup the dispatcher starts once a day by its own clock, at the time of
// the setting backup.
// What was run is in the event log, so that it holds after a stop.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// dailyBackupEvery is how often the loop looks whether the backup is due.
const dailyBackupEvery = 30 * time.Second

// ErrBackupNotRun is what DailyBackup.Backup wraps when the command did not
// start, so that it is tried again.
var ErrBackupNotRun = errors.New("it did not run")

// DailyBackup runs the backup once a day.
type DailyBackup struct {
	Store *store.Store
	// LastDue is the last time of day of the backup that is not after now, zero
	// while none is to be made.
	LastDue func(ctx context.Context, now time.Time) (time.Time, error)
	// Backup runs backup.command and records the run with events whose keys
	// start with keyPrefix. It ends with ctx.
	Backup func(ctx context.Context, keyPrefix string) error
	// Now is the clock; nil is that of the machine.
	Now    func() time.Time
	Logger *slog.Logger
	// Every is how often it looks; zero is every 30 s.
	Every time.Duration
}

// dailyBackupKey starts the keys of the events of the backup of a due time.
func dailyBackupKey(due time.Time) string {
	return "backup/daily/" + strconv.FormatInt(due.Unix(), 10) + "/"
}

// Run starts the backup when it is due, at once when the last time of day has
// passed without one, until ctx ends. It returns when no backup of it runs.
func (b DailyBackup) Run(ctx context.Context) {
	if b.Now == nil {
		b.Now = time.Now
	}
	if b.Every <= 0 {
		b.Every = dailyBackupEvery
	}
	// done is the last due time that needs no run any more.
	var done time.Time
	for ctx.Err() == nil {
		due, err := b.LastDue(ctx, b.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			b.Logger.Warn("the time of the backup of the day is not read", "error", err)
		case err == nil && !due.IsZero() && !due.Equal(done):
			settled, err := b.runDue(ctx, due)
			switch {
			case settled:
				done = due
			case err != nil && ctx.Err() == nil:
				b.Logger.Warn("the backup of the day is tried again", "error", err)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(b.Every):
		}
	}
}

// runDue runs the backup of due unless the log says that it needs none.
// settled says that due needs no further look.
func (b DailyBackup) runDue(ctx context.Context, due time.Time) (settled bool, err error) {
	// Held also while the log is read, so that a run that ends meanwhile is
	// seen.
	release, err := b.Store.HoldBackup(ctx, false)
	if errors.Is(err, store.ErrBackupRunning) {
		// Its end says whether this one is still needed.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer release()
	needed, err := b.needed(ctx, due)
	if err != nil || !needed {
		return err == nil, err
	}
	begin := time.Now()
	err = b.Backup(ctx, dailyBackupKey(due))
	switch {
	case errors.Is(err, ErrBackupNotRun):
		return false, err
	case err != nil && ctx.Err() != nil:
		b.Logger.Info("the backup of the day was ended with the dispatcher, it runs again after the start", "error", err)
	case err != nil:
		b.Logger.Error("the backup of the day failed, the next one is in a day", "error", err)
	default:
		b.Logger.Info("backed up", "duration", time.Since(begin).Round(time.Millisecond))
	}
	return true, nil
}

// needed says whether no good backup ended since due, of whoever, and the one
// of due did not fail. One that was interrupted did not fail: it was ended.
func (b DailyBackup) needed(ctx context.Context, due time.Time) (bool, error) {
	finished, err := b.Store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventBackupFinished, due)
	if err != nil {
		return false, err
	}
	for _, ev := range finished {
		var result store.BackupResult
		if err := json.Unmarshal(ev.Payload, &result); err != nil {
			return false, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if result.Result == store.BackupDone {
			return false, nil
		}
		if strings.HasPrefix(ev.Key, dailyBackupKey(due)) && result.Why != store.BackupInterrupted {
			return false, nil
		}
	}
	return true, nil
}
