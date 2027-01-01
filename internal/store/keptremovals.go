// The removals of kept worktrees (docs/worker.md#kept-branches): what a person
// asked a worker for, what is safe to remove, and what the worker did. Their
// events are of no item.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// The events of the removals of kept worktrees.
const (
	EventKeptRemovalRequested = "worker.kept_removal_requested"
	EventKeptRemoved          = "worker.kept_removed"
	EventKeptRefused          = "worker.kept_refused"
)

type keptPayload struct {
	User     string `json:"user"`
	Worker   string `json:"worker"`
	WorkerID string `json:"worker_id"`
	Job      string `json:"job"`
	Lease    string `json:"lease"`
	// By is who asked; empty when the worker removed a safe one by itself.
	By     string `json:"by,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// KeptResult is what a worker said about one removal.
type KeptResult struct {
	KeptLease
	Removed bool
	Reason  string
}

// keptOf are the kept worktrees of the last registration of a worker, with
// their items.
func keptOf(ctx context.Context, tx pgx.Tx, workerID int64) ([]KeptWorktree, error) {
	workers := []WorkerState{{id: workerID}}
	if err := readKeptTx(ctx, tx, Reader{All: true}, []byte(`{}`), workers); err != nil {
		return nil, err
	}
	return workers[0].Kept, nil
}

// RequestKeptRemoval records that by wants the worker to remove the kept
// worktree one, or with nil every one that is safe to remove, and returns how
// many removals are new. A worker that is unknown, removed or revoked, and one
// that keeps none of these, is ErrNotFound.
func (s *Store) RequestKeptRemoval(ctx context.Context, user, worker, by string, one *KeptLease) (int, error) {
	asked := 0
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			SELECT w.id FROM workers w JOIN users u ON u.id = w.user_id
			WHERE u.name = $1 AND w.name = $2 AND w.revoked_at IS NULL
			FOR UPDATE OF w`, user, worker).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("worker %q of user %q: %w", worker, user, ErrNotFound)
		}
		if err != nil {
			return err
		}
		kept, err := keptOf(ctx, tx, id)
		if err != nil {
			return err
		}
		kept = slices.DeleteFunc(kept, func(k KeptWorktree) bool {
			if one == nil {
				return k.Ended == ""
			}
			return k.KeptLease != *one
		})
		if len(kept) == 0 {
			return fmt.Errorf("a kept worktree of worker %q of user %q: %w", worker, user, ErrNotFound)
		}
		for _, k := range kept {
			var request int64
			err := tx.QueryRow(ctx, `
				INSERT INTO kept_removals (worker_id, job_id, lease_id, requested_by, requested_at)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (worker_id, job_id, lease_id) DO NOTHING
				RETURNING id`, id, k.JobID, k.LeaseID, by, utc(s.now())).Scan(&request)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			asked++
			if err := s.appendKept(ctx, tx, EventKeptRemovalRequested, fmt.Sprintf("kept/%d/requested", request),
				keptPayloadOf(user, worker, id, k.KeptLease, by, "")); err != nil {
				return err
			}
		}
		return nil
	})
	return asked, err
}

// KeptOrders returns the removals that wait for the worker and the kept
// worktrees of it that are safe to remove.
func (s *Store) KeptOrders(ctx context.Context, workerID int64) (requested, safe []KeptLease, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT job_id, lease_id FROM kept_removals WHERE worker_id = $1 ORDER BY id LIMIT 1000`, workerID)
		if err != nil {
			return err
		}
		requested, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (KeptLease, error) {
			var k KeptLease
			err := row.Scan(&k.JobID, &k.LeaseID)
			return k, err
		})
		if err != nil {
			return err
		}
		kept, err := keptOf(ctx, tx, workerID)
		for _, k := range kept {
			if k.Ended != "" {
				safe = append(safe, k.KeptLease)
			}
		}
		return err
	})
	return requested, safe, err
}

// ReportKeptRemovals ends the requests the worker answered and appends what
// became of each removal, once for each request and once for each worktree the
// worker removed by itself.
func (s *Store) ReportKeptRemovals(ctx context.Context, workerID int64, user, worker string, results []KeptResult) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		for _, r := range results {
			typ := EventKeptRefused
			if r.Removed {
				typ = EventKeptRemoved
			}
			var request int64
			var by string
			err := tx.QueryRow(ctx, `
				DELETE FROM kept_removals WHERE worker_id = $1 AND job_id = $2 AND lease_id = $3
				RETURNING id, requested_by`, workerID, r.JobID, r.LeaseID).Scan(&request, &by)
			var key string
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				key = fmt.Sprintf("kept/%d/%d/%d/%s", workerID, r.JobID, r.LeaseID, typ)
			case err != nil:
				return err
			default:
				key = fmt.Sprintf("kept/%d/answered", request)
			}
			if err := s.appendKept(ctx, tx, typ, key,
				keptPayloadOf(user, worker, workerID, r.KeptLease, by, r.Reason)); err != nil {
				return err
			}
		}
		return nil
	})
}

func keptPayloadOf(user, worker string, id int64, k KeptLease, by, reason string) keptPayload {
	return keptPayload{
		User: user, Worker: worker, WorkerID: strconv.FormatInt(id, 10),
		Job: "job-" + strconv.FormatInt(k.JobID, 10), Lease: "lease-" + strconv.FormatInt(k.LeaseID, 10),
		By: by, Reason: reason,
	}
}

func (s *Store) appendKept(ctx context.Context, tx pgx.Tx, typ, key string, p keptPayload) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{Source: SourceDispatcher, Key: key, Type: typ, Payload: payload})
	return err
}
