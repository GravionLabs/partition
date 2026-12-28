// The settings of the instance that hold the limits of the kinds of task and the
// times of the backup (ADR 0018). Each read asks the store, so a change applies
// to a running dispatcher.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// EventBackupConfigured records whether the partition.yaml of the dispatcher has
// a backup.command, never the command, so that the setting of the backup can say
// that no backup runs.
const EventBackupConfigured = "backup_command.configured"

type backupConfigured struct {
	Command bool `json:"command"`
}

// settingsStore reads the settings.
type settingsStore interface {
	Settings(ctx context.Context) ([]store.Setting, error)
}

// instanceSetting returns the value of a setting of the instance, nil without
// one.
func instanceSetting(ctx context.Context, s settingsStore, name string) (json.RawMessage, error) {
	all, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	for _, set := range all {
		if set.Scope == (store.SettingScope{}) && set.Name == name {
			return set.Value, nil
		}
	}
	return nil, nil
}

// StoredBackupTimes are the times of the backup the store holds.
func StoredBackupTimes(ctx context.Context, s *store.Store) (protocol.BackupTimes, error) {
	value, err := instanceSetting(ctx, s, protocol.SettingBackup)
	if err != nil || value == nil {
		return protocol.BackupTimes{}, err
	}
	times, err := config.ParseBackupTimes(value)
	if err != nil {
		return protocol.BackupTimes{}, fmt.Errorf("setting %s: %w", protocol.SettingBackup, err)
	}
	if times == nil {
		return protocol.BackupTimes{}, nil
	}
	return *times, nil
}

// readBackup is the last good backup as the state names it. It is too old when
// it ended longer ago than warn_after of the setting backup; without one of
// either nothing is.
func readBackup(ctx context.Context, s *store.Store, last *time.Time, now time.Time) (*protocol.ReadBackup, error) {
	if last == nil {
		return &protocol.ReadBackup{}, nil
	}
	times, err := StoredBackupTimes(ctx, s)
	if err != nil {
		return nil, err
	}
	var warnAfter time.Duration
	if times.WarnAfter != "" {
		if warnAfter, err = time.ParseDuration(times.WarnAfter); err != nil {
			return nil, fmt.Errorf("setting %s: %w", protocol.SettingBackup, err)
		}
	}
	at := last.UTC()
	return &protocol.ReadBackup{At: &at, TooOld: warnAfter > 0 && now.Sub(at) > warnAfter}, nil
}

// RecordBackupCommand writes to the log whether there is a backup.command, when
// that differs from what holds.
func RecordBackupCommand(ctx context.Context, s *store.Store, configured bool) error {
	held, position, err := lastBackupCommand(ctx, s)
	if err != nil || held != nil && *held == configured {
		return err
	}
	payload, err := json.Marshal(backupConfigured{Command: configured})
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "backup-configured/" + strconv.FormatInt(position, 10),
		Type: EventBackupConfigured, Payload: payload,
	})
	return err
}

// BackupCommandConfigured says whether the dispatcher that started last has a
// backup.command; nil before one said so.
func BackupCommandConfigured(ctx context.Context, s *store.Store) (*bool, error) {
	configured, _, err := lastBackupCommand(ctx, s)
	return configured, err
}

func lastBackupCommand(ctx context.Context, s *store.Store) (*bool, int64, error) {
	all, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventBackupConfigured, time.Time{})
	if err != nil || len(all) == 0 {
		return nil, 0, err
	}
	last := all[len(all)-1]
	var p backupConfigured
	if err := json.Unmarshal(last.Payload, &p); err != nil {
		return nil, 0, fmt.Errorf("event %d: %w", last.Position, err)
	}
	return &p.Command, last.Position, nil
}
