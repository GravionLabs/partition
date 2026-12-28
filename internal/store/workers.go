// A person adds and removes workers on the web listener (docs/read.md). Each
// change and its event are one transaction: there is no token without its
// event and no event for a token that was not made.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Types of the events of the workers. They are of the dispatcher and of no
// item; their payload is a workerPayload.
const (
	EventWorkerAdded         = "worker.added"
	EventWorkerTokenReplaced = "worker.token_replaced"
	EventWorkerRemoved       = "worker.removed"
)

type workerPayload struct {
	User     string `json:"user"`
	Worker   string `json:"worker"`
	WorkerID string `json:"worker_id"`
	By       string `json:"by"`
	Via      Via    `json:"via,omitempty"`
}

// RunningSession is a live lease of a worker.
type RunningSession struct {
	Item ItemRef
	Role string
}

// RunningError refuses the removal of a worker with running sessions.
type RunningError struct{ Sessions []RunningSession }

func (e *RunningError) Error() string {
	return fmt.Sprintf("store: the worker runs %d sessions", len(e.Sessions))
}

// AddWorker makes a worker of a user with a new token and returns the token,
// of which only the hash is stored. The name of a worker that was removed, or
// whose token was revoked, is used again; that of any other is ErrExists. An
// unknown user is ErrNotFound.
func (s *Store) AddWorker(ctx context.Context, user, worker, by string, via ...Via) (string, error) {
	if worker == "" {
		return "", errors.New("store: a worker needs a name")
	}
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	err = s.workerChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE name = $1`, user).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("user %q: %w", user, ErrNotFound)
		}
		if err != nil {
			return err
		}
		// What the worker announced before is forgotten: a new one that was
		// never seen is not a silent one. Its slots stay, the figures of the
		// past are measured against them.
		var id int64
		err = tx.QueryRow(ctx, `
			INSERT INTO workers (user_id, name, token_hash) VALUES ($1, $2, $3)
			ON CONFLICT (user_id, name) DO UPDATE SET token_hash = excluded.token_hash, revoked_at = NULL,
				tags = '{}', harnesses = '[]', accounts_at_limit = '[]', version = '', last_seen = NULL,
				applied_settings = NULL, max_slots = NULL, refused_settings = NULL,
				follows_version = NULL, refused_version = NULL, asked_version = '',
				kept_worktrees = NULL, kept_bytes = NULL, kept_leases = NULL
			WHERE workers.revoked_at IS NOT NULL
			RETURNING id`, userID, worker, hash[:]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("worker %q of user %q: %w", worker, user, ErrExists)
		}
		if err != nil {
			return err
		}
		return s.appendWorker(ctx, tx, EventWorkerAdded, id, user, worker, by, viaOf(via))
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// ReplaceToken gives a worker a new token and returns it; the old one stops
// working, so a running worker ends. A worker that is unknown, removed or
// revoked is ErrNotFound.
func (s *Store) ReplaceToken(ctx context.Context, user, worker, by string, via ...Via) (string, error) {
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	err = s.workerChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			UPDATE workers w SET token_hash = $3
			FROM users u WHERE u.id = w.user_id AND u.name = $1 AND w.name = $2 AND w.revoked_at IS NULL
			RETURNING w.id`, user, worker, hash[:]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("worker %q of user %q: %w", worker, user, ErrNotFound)
		}
		if err != nil {
			return err
		}
		return s.appendWorker(ctx, tx, EventWorkerTokenReplaced, id, user, worker, by, viaOf(via))
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// RemoveWorker revokes the token of a worker and takes away its settings, its
// schedule among them, and a limit set by hand. Its events and leases stay. A
// worker with a live lease is refused with a *RunningError. changed is false
// when there was nothing left to take away.
func (s *Store) RemoveWorker(ctx context.Context, user, worker, by string, via ...Via) (changed bool, err error) {
	err = s.workerChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		changed = false
		// The claim locks the same row, so no job is leased between the check
		// for running sessions and the revocation.
		var id int64
		var revoked bool
		err := tx.QueryRow(ctx, `
			SELECT w.id, w.revoked_at IS NOT NULL FROM workers w JOIN users u ON u.id = w.user_id
			WHERE u.name = $1 AND w.name = $2 FOR UPDATE OF w`, user, worker).Scan(&id, &revoked)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("worker %q of user %q: %w", worker, user, ErrNotFound)
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT l.item_repo, l.item_number, l.item_kind, coalesce(j.args->'session'->>'role', '')
			FROM leases l LEFT JOIN river_job j ON j.id = l.job_id
			WHERE l.worker_id = $1 AND l.released_at IS NULL ORDER BY l.id`, id)
		if err != nil {
			return err
		}
		running, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (RunningSession, error) {
			var r RunningSession
			err := row.Scan(&r.Item.Repo, &r.Item.Number, &r.Item.Kind, &r.Role)
			return r, err
		})
		if err != nil {
			return err
		}
		if len(running) != 0 {
			return &RunningError{Sessions: running}
		}

		settings, err := s.removeWorkerSettings(ctx, tx, user, worker, by)
		if err != nil {
			return err
		}
		limits, err := slotLimitsTx(ctx, tx, utc(s.now()))
		if err != nil {
			return err
		}
		// A new worker of the name is the same row: the limit must not be left
		// for it.
		limited := limits[id] != nil
		if limited {
			if err := s.appendSlots(ctx, tx, EventSlotsUnlimited,
				slotsPayload{User: user, Worker: worker, WorkerID: id, By: by, Via: viaOf(via)}); err != nil {
				return err
			}
		}
		if revoked && settings == 0 && !limited {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE workers SET revoked_at = coalesce(revoked_at, $2) WHERE id = $1`, id, utc(s.now())); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM notify_cases WHERE worker_id = $1`, id); err != nil {
			return err
		}
		changed = true
		return s.appendWorker(ctx, tx, EventWorkerRemoved, id, user, worker, by, viaOf(via))
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// workerChange runs one change of a worker in a transaction. It takes the lock
// of the settings first, so a change of a schedule of the worker comes before
// or after it.
func (s *Store) workerChange(ctx context.Context, by string, change func(context.Context, pgx.Tx) error) error {
	if by == "" {
		return errors.New("store: a change of a worker needs who asks for it")
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		return change(ctx, tx)
	})
}

// removeWorkerSettings removes every setting of the worker, each with its
// event, and returns how many there were.
func (s *Store) removeWorkerSettings(ctx context.Context, tx pgx.Tx, user, worker, by string) (int, error) {
	rows, err := tx.Query(ctx, `
		DELETE FROM settings WHERE user_name = $1 AND worker = $2 RETURNING name, value`, user, worker)
	if err != nil {
		return 0, err
	}
	removed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (settingPayload, error) {
		p := settingPayload{User: user, Worker: worker, New: json.RawMessage("null"), Removed: true, By: by}
		var old []byte
		err := row.Scan(&p.Name, &old)
		p.Old = old
		return p, err
	})
	if err != nil {
		return 0, err
	}
	for _, p := range removed {
		if err := s.appendSetting(ctx, tx, p); err != nil {
			return 0, err
		}
	}
	return len(removed), nil
}

// appendWorker appends the event of a change of a worker. The caller holds the
// lock of the settings, which makes the last position of these events stable.
func (s *Store) appendWorker(ctx context.Context, tx pgx.Tx, typ string, id int64, user, worker, by string, via Via) error {
	payload, err := json.Marshal(workerPayload{
		User: user, Worker: worker, WorkerID: strconv.FormatInt(id, 10), By: by, Via: via,
	})
	if err != nil {
		return err
	}
	var last int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(position), 0) FROM events WHERE type = ANY($1)`,
		[]string{EventWorkerAdded, EventWorkerTokenReplaced, EventWorkerRemoved}).Scan(&last); err != nil {
		return err
	}
	_, duplicate, err := s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: fmt.Sprintf("worker/%d/%d", id, last), Type: typ, Payload: payload,
	})
	if err == nil && duplicate {
		err = errors.New("store: the event of the worker is in the log already")
	}
	return err
}
