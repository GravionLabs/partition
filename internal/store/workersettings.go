package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GravionLabs/partition/internal/protocol"
)

// settingsRevision is the SQL of the revision of the settings of one worker:
// the position of the last event of a change of the defaults or of its own
// settings, also of a removal, and 0 without one. user and worker are SQL
// expressions.
func settingsRevision(user, worker string) string {
	return `(SELECT coalesce(max(r.position), 0) FROM events r
		WHERE r.type = 'setting.changed' AND r.source = '` + SourceDispatcher + `'
		  AND (r.payload->>'name' = '` + protocol.SettingWorkerDefaults + `' AND NOT r.payload ? 'user' AND NOT r.payload ? 'repo'
			OR r.payload->>'name' = '` + protocol.SettingWorker + `' AND r.payload->>'worker' = ` + worker + `
				AND ` + nameSince("r.payload->>'user'", "r.position") + ` = ` + user + `))`
}

// WorkerSettings are what the store holds for one worker. A nil value is not
// set.
type WorkerSettings struct {
	Defaults, Own json.RawMessage
	Revision      int64
}

// WorkerSettings reads the defaults of the workers, the settings of one worker
// and their revision, all as of one moment.
func (s *Store) WorkerSettings(ctx context.Context, user, worker string) (WorkerSettings, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var defaults, own []byte
	var out WorkerSettings
	err := s.pool.QueryRow(ctx, `SELECT
		(SELECT value FROM settings WHERE repo = '' AND worker = '' AND name = $3),
		(SELECT value FROM settings WHERE repo = '' AND user_name = $1 AND worker = $2 AND name = $4),
		`+settingsRevision("$1", "$2"),
		user, worker, protocol.SettingWorkerDefaults, protocol.SettingWorker).Scan(&defaults, &own, &out.Revision)
	if err != nil {
		return WorkerSettings{}, fmt.Errorf("store: settings of worker %s/%s: %w", user, worker, err)
	}
	out.Defaults, out.Own = defaults, own
	return out, nil
}
