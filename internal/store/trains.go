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

// SaveTrain stores the merge train of a base together with the events of the
// step that led there, in one transaction: a train never says something the log
// does not. An event that is there already by its key is stored once.
func (s *Store) SaveTrain(ctx context.Context, t TrainRow, news []NewEvent) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		for _, ev := range news {
			if _, _, err := s.appendEvent(ctx, tx, ev); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO trains (repo, base, data) VALUES ($1, $2, $3)
			ON CONFLICT (repo, base) DO UPDATE SET data = EXCLUDED.data`, t.Repo, t.Base, []byte(t.Data))
		if err != nil {
			return fmt.Errorf("store: save train of %s %s: %w", t.Repo, t.Base, err)
		}
		return nil
	})
}
