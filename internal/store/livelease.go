package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// liveLease is a lease row locked for an update.
type liveLease struct {
	id     int64
	jobID  int64
	item   ItemRef
	expiry time.Time
}

// lockLive locks a lease of a worker and checks that it still holds: the
// token is the lease's, this database gave it out and not the one a backup was
// made of, it is not released and not expired. Anything else is ErrLeaseLost,
// also a lease of another worker.
func lockLive(ctx context.Context, tx pgx.Tx, workerID int64, ref LeaseRef, now time.Time) (liveLease, error) {
	var l liveLease
	var owner, token int64
	var released, restored bool
	err := tx.QueryRow(ctx, `
		SELECT id, job_id, worker_id, item_repo, item_number, item_kind, fencing_token, expires_at,
			released_at IS NOT NULL, database_id <> current_database_id()
		FROM leases WHERE id = $1 FOR UPDATE`, ref.LeaseID).
		Scan(&l.id, &l.jobID, &owner, &l.item.Repo, &l.item.Number, &l.item.Kind, &token, &l.expiry, &released, &restored)
	if errors.Is(err, pgx.ErrNoRows) {
		return liveLease{}, ErrLeaseLost
	}
	if err != nil {
		return liveLease{}, err
	}
	if owner != workerID || token != ref.FencingToken || released || restored || !now.Before(l.expiry) {
		return liveLease{}, ErrLeaseLost
	}
	return l, nil
}

// CheckLease says whether a lease of the worker still holds; ErrLeaseLost says
// that it does not.
func (s *Store) CheckLease(ctx context.Context, workerID int64, ref LeaseRef) error {
	now := utc(s.now())
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		_, err := lockLive(ctx, tx, workerID, ref, now)
		return err
	})
}
