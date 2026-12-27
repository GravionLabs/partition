package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// TrainRow is the stored merge train of a base.
type TrainRow struct {
	Repo, Base string
	Data       json.RawMessage
}

// Trains returns the stored merge trains, ordered by repository and base.
func (s *Store) Trains(ctx context.Context) ([]TrainRow, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT repo, base, data FROM trains ORDER BY repo, base`)
	if err != nil {
		return nil, fmt.Errorf("store: trains: %w", err)
	}
	defer rows.Close()
	var out []TrainRow
	for rows.Next() {
		var t TrainRow
		var data []byte
		if err := rows.Scan(&t.Repo, &t.Base, &data); err != nil {
			return nil, fmt.Errorf("store: trains: %w", err)
		}
		t.Data = data
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveTrainTx stores the merge train of a base in the caller's transaction, so
// that it changes together with the events that say so.
func (s *Store) SaveTrainTx(ctx context.Context, tx Tx, t TrainRow) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := tx.Exec(ctx, `INSERT INTO trains (repo, base, data) VALUES ($1, $2, $3)
		ON CONFLICT (repo, base) DO UPDATE SET data = EXCLUDED.data`, t.Repo, t.Base, []byte(t.Data))
	if err != nil {
		return fmt.Errorf("store: save train of %s %s: %w", t.Repo, t.Base, err)
	}
	return nil
}
