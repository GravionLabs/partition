package store

import (
	"context"
	"encoding/json"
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
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT payload->'new', `+nameSince("events.payload->>'by'", "events.position")+`, created_at FROM events
		WHERE type = 'setting.changed' AND source = $1
		  AND NOT payload ?| array['repo', 'user', 'worker'] AND payload->>'name' = $2
		ORDER BY position`, SourceDispatcher, name)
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
