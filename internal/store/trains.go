package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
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
	return readTrainsTx(ctx, s.pool)
}

func readTrainsTx(ctx context.Context, q querier) ([]TrainRow, error) {
	rows, err := q.Query(ctx, `SELECT repo, base, data FROM trains ORDER BY repo, base`)
	if err != nil {
		return nil, fmt.Errorf("store: trains: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (TrainRow, error) {
		var t TrainRow
		var data []byte
		err := row.Scan(&t.Repo, &t.Base, &data)
		t.Data = data
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: trains: %w", err)
	}
	return out, nil
}

// readReleasesAndTrainsTx reads the releases and the merge trains of the state.
func readReleasesAndTrainsTx(ctx context.Context, tx pgx.Tx, reader Reader, users []byte, state *State) (err error) {
	if state.Releases, err = readReleasesTx(ctx, tx, reader, users); err != nil {
		return err
	}
	state.Trains, err = readTrainsTx(ctx, tx)
	return err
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
