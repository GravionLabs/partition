// An update of the instance (docs/updating.md): the version a person asked for
// and the worker whose turn it is are stored, so a dispatcher that starts goes
// on where the one before stopped. What the next step is, is decided by the
// caller; here it is read and written.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Types of the events of an update of the instance. They are of the dispatcher
// and of no item; their payload is an updatePayload.
const (
	EventUpdateRequested = "update.requested"
	// EventUpdateAsked says that a worker got its turn.
	EventUpdateAsked   = "update.asked"
	EventUpdateStopped = "update.stopped"
)

type updatePayload struct {
	Version string `json:"version"`
	By      string `json:"by,omitempty"`
	Via     Via    `json:"via,omitempty"`
	User    string `json:"user,omitempty"`
	Worker  string `json:"worker,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// updateLock is the advisory lock of the updates: a request and a step never
// overlap.
const updateLock = `hashtextextended('partition/instance-update', 0)`

// InstanceUpdate is the update that was asked for last; its Version is empty
// when there was none.
type InstanceUpdate struct {
	id          int64
	Version, By string
	Since       time.Time
	UpdateStep
	// TurnSince is when the turn began.
	TurnSince time.Time
	// Before is the update before this one when that one stopped, else nil.
	Before *StoppedUpdate
	// Workers are those with a token, by user and name.
	Workers []UpdateWorker
}

// StoppedUpdate is an update that stopped and was followed by another one.
type StoppedUpdate struct {
	Version, By string
	Since       time.Time
	// User and Worker name the one it stopped at.
	User, Worker string
	Reason       string
}

// UpdateStep is where an update stands.
type UpdateStep struct {
	// Turn is the id of the worker that is asked for the version, or of the one
	// the update stopped at; 0 for none.
	Turn int64
	// Stopped says why the update stopped, empty while it goes on.
	Stopped string
}

// UpdateWorker is what an update knows of a worker.
type UpdateWorker struct {
	ID         int64
	User, Name string
	// Version is empty when the worker named none.
	Version string
	// UserDisabled says that the user of the worker is switched off.
	UserDisabled bool
	// Follows is nil for a worker that does not know a wanted version.
	Follows *bool
	Refused *protocol.RefusedVersion
	// Asked says that the worker had its turn in this update.
	Asked    bool
	LastSeen *time.Time
	// Sessions are, for the worker whose turn it is, those that ran since.
	Sessions []SessionTime
}

// SessionTime is when a session ran; To is nil while it runs.
type SessionTime struct {
	From time.Time  `json:"from"`
	To   *time.Time `json:"to"`
}

// RequestUpdate stores the version the workers are to go on as. The same
// version again goes on where the update stands, and changed is false, unless
// the update stopped: then it begins anew, and each worker may be asked again.
func (s *Store) RequestUpdate(ctx context.Context, version, by string, via ...Via) (changed bool, err error) {
	if !protocol.ValidVersion(version) {
		return false, errors.New("store: an update needs a version")
	}
	if by == "" {
		return false, errors.New("store: an update needs who asks for it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+updateLock+`)`); err != nil {
			return err
		}
		held, err := lastUpdateTx(ctx, tx)
		if err != nil {
			return err
		}
		if changed = held.Version != version || held.Stopped != ""; !changed {
			return nil
		}
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO instance_updates (version, requested_by, requested_at) VALUES ($1, $2, $3) RETURNING id`,
			version, by, utc(s.now())).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE workers SET asked_version = '', refused_version = NULL
			WHERE asked_version <> '' OR refused_version IS NOT NULL`); err != nil {
			return err
		}
		return s.appendUpdate(ctx, tx, EventUpdateRequested, updateKey(id), updatePayload{Version: version, By: by, Via: viaOf(via)})
	})
	if err != nil {
		return false, fmt.Errorf("store: request an update: %w", err)
	}
	return changed, nil
}

// InstanceUpdate reads the update that was asked for last and the workers,
// these also before the first update.
func (s *Store) InstanceUpdate(ctx context.Context) (InstanceUpdate, error) {
	var u InstanceUpdate
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) (err error) {
		if u, err = lastUpdateTx(ctx, tx); err != nil {
			return err
		}
		if u.Before, err = stoppedBeforeTx(ctx, tx, u.id); err != nil {
			return err
		}
		u.Workers, err = updateWorkersTx(ctx, tx, u)
		return err
	})
	if err != nil {
		return InstanceUpdate{}, fmt.Errorf("store: update of the instance: %w", err)
	}
	return u, nil
}

// AdvanceUpdate stores the step next returns for the update that goes on, and
// returns the update with it; changed is false when it stands where it stood.
// next is not called without such an update.
func (s *Store) AdvanceUpdate(ctx context.Context, next func(InstanceUpdate) UpdateStep) (u InstanceUpdate, changed bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+updateLock+`)`); err != nil {
			return err
		}
		var err error
		if u, err = lastUpdateTx(ctx, tx); err != nil || u.Version == "" || u.Stopped != "" {
			return err
		}
		if u.Workers, err = updateWorkersTx(ctx, tx, u); err != nil {
			return err
		}
		step := next(u)
		if changed = step != u.UpdateStep; !changed {
			return nil
		}
		return s.storeStep(ctx, tx, &u, step)
	})
	if err != nil {
		return InstanceUpdate{}, false, fmt.Errorf("store: advance the update: %w", err)
	}
	return u, changed, nil
}

func (s *Store) storeStep(ctx context.Context, tx pgx.Tx, u *InstanceUpdate, step UpdateStep) error {
	if step.Turn != u.Turn {
		u.TurnSince = utc(s.now())
	}
	u.UpdateStep = step
	if _, err := tx.Exec(ctx, `
		UPDATE instance_updates SET worker_id = nullif($2::bigint, 0), stopped = $3,
			turn_since = CASE WHEN $2::bigint <> 0 THEN $4::timestamptz END
		WHERE id = $1`, u.id, step.Turn, step.Stopped, u.TurnSince); err != nil {
		return err
	}
	if step.Turn == 0 {
		return nil
	}
	at := updatePayload{Version: u.Version, Reason: step.Stopped}
	for _, w := range u.Workers {
		if w.ID == step.Turn {
			at.User, at.Worker = w.User, w.Name
		}
	}
	if step.Stopped != "" {
		return s.appendUpdate(ctx, tx, EventUpdateStopped, updateKey(u.id), at)
	}
	// What it refused before its turn is no answer to this one.
	if _, err := tx.Exec(ctx, `UPDATE workers SET asked_version = $2, refused_version = NULL WHERE id = $1`, step.Turn, u.Version); err != nil {
		return err
	}
	// A worker may get another turn in the same update.
	key := fmt.Sprintf("%d/%d/%d", u.id, step.Turn, u.TurnSince.UnixMicro())
	return s.appendUpdate(ctx, tx, EventUpdateAsked, key, at)
}

func updateKey(id int64) string { return strconv.FormatInt(id, 10) }

// WantedVersion returns the version a worker is asked for, empty for none.
func (s *Store) WantedVersion(ctx context.Context, workerID int64) (string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var version string
	err := s.pool.QueryRow(ctx, `
		SELECT version FROM (SELECT * FROM instance_updates ORDER BY id DESC LIMIT 1) u
		WHERE worker_id = $1 AND stopped = ''`, workerID).Scan(&version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("store: wanted version: %w", err)
	}
	return version, nil
}

func lastUpdateTx(ctx context.Context, tx pgx.Tx) (InstanceUpdate, error) {
	var u InstanceUpdate
	var since *time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, version, requested_by, requested_at, coalesce(worker_id, 0), turn_since, stopped
		FROM instance_updates ORDER BY id DESC LIMIT 1`).
		Scan(&u.id, &u.Version, &u.By, &u.Since, &u.Turn, &since, &u.Stopped)
	if errors.Is(err, pgx.ErrNoRows) {
		return InstanceUpdate{}, nil
	}
	if since != nil {
		u.TurnSince = since.UTC()
	}
	u.Since = u.Since.UTC()
	return u, err
}

// stoppedBeforeTx reads the update before that of the id, nil unless it stopped.
func stoppedBeforeTx(ctx context.Context, tx pgx.Tx, id int64) (*StoppedUpdate, error) {
	var u StoppedUpdate
	err := tx.QueryRow(ctx, `
		SELECT i.version, i.requested_by, i.requested_at, coalesce(u.name, ''), coalesce(w.name, ''), i.stopped
		FROM (SELECT * FROM instance_updates WHERE id < $1 ORDER BY id DESC LIMIT 1) i
		LEFT JOIN workers w ON w.id = i.worker_id LEFT JOIN users u ON u.id = w.user_id
		WHERE i.stopped <> ''`, id).Scan(&u.Version, &u.By, &u.Since, &u.User, &u.Worker, &u.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Since = u.Since.UTC()
	return &u, nil
}

// updateWorkersTx reads what the update u knows of the workers.
func updateWorkersTx(ctx context.Context, tx pgx.Tx, u InstanceUpdate) ([]UpdateWorker, error) {
	rows, err := tx.Query(ctx, `
		SELECT w.id, u.name, w.name, w.version, u.disabled_at IS NOT NULL, w.follows_version, w.refused_version,
			w.asked_version = $1, w.last_seen,
			CASE WHEN w.id = $2 THEN (
				SELECT jsonb_agg(jsonb_build_object('from', l.leased_at, 'to', l.released_at) ORDER BY l.leased_at)
				FROM leases l WHERE l.worker_id = w.id AND (l.released_at IS NULL OR l.released_at >= $3)) END
		FROM workers w JOIN users u ON u.id = w.user_id
		WHERE w.revoked_at IS NULL ORDER BY u.name, w.name`, u.Version, u.Turn, u.TurnSince)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (UpdateWorker, error) {
		var w UpdateWorker
		var refused, sessions []byte
		if err := row.Scan(&w.ID, &w.User, &w.Name, &w.Version, &w.UserDisabled, &w.Follows, &refused, &w.Asked,
			&w.LastSeen, &sessions); err != nil {
			return w, err
		}
		if refused != nil {
			if err := json.Unmarshal(refused, &w.Refused); err != nil {
				return w, fmt.Errorf("worker %s: %w", w.Name, err)
			}
		}
		if sessions != nil {
			if err := json.Unmarshal(sessions, &w.Sessions); err != nil {
				return w, fmt.Errorf("worker %s: %w", w.Name, err)
			}
		}
		return w, nil
	})
}

func (s *Store) appendUpdate(ctx context.Context, tx pgx.Tx, typ, key string, p updatePayload) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: typ + "/" + key, Type: typ, Payload: payload,
	})
	return err
}
