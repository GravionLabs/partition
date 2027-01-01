package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SettingChange is one change of a setting.
type SettingChange struct {
	// Value is JSON null after a removal.
	Value json.RawMessage
	By    string
	At    time.Time
}

// InstanceSettingHistory returns the changes of a setting of the instance, the
// oldest first.
func (s *Store) InstanceSettingHistory(ctx context.Context, name string) ([]SettingChange, error) {
	return s.SettingHistory(ctx, SettingScope{}, name)
}

// SettingHistory returns the changes of a setting of the instance or, with a
// user and a worker, of that worker, the oldest first.
func (s *Store) SettingHistory(ctx context.Context, scope SettingScope, name string) ([]SettingChange, error) {
	if err := scope.valid(); err != nil {
		return nil, err
	}
	if scope.Repo != "" {
		return nil, errors.New("store: the history of a setting of a repository is RepoSettingHistory")
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT payload->'new', `+nameSince("events.payload->>'by'", "events.position")+`, created_at FROM events
		WHERE type = 'setting.changed' AND source = $1 AND NOT payload ? 'repo'
		  AND coalesce(`+nameSince("events.payload->>'user'", "events.position")+`, '') = $2
		  AND coalesce(payload->>'worker', '') = $3 AND payload->>'name' = $4
		ORDER BY position`, SourceDispatcher, scope.User, scope.Worker, name)
	if err != nil {
		return nil, fmt.Errorf("store: changes of %s: %w", name, err)
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SettingChange, error) {
		var c SettingChange
		var value []byte
		err := row.Scan(&value, &c.By, &c.At)
		c.Value, c.At = value, c.At.UTC()
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: changes of %s: %w", name, err)
	}
	return changes, nil
}
