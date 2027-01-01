// An update of partition itself that a person started in the web app, or the
// dispatcher by itself (docs/updating.md): its start and its end are events and there is no table.
// The process that updates outlives the dispatcher and writes the end; for one
// that ended without a word the dispatcher does.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Types of the events of an update of partition. They are of the dispatcher
// and of no item; their payload is a partitionUpdatePayload.
const (
	EventUpdateStarted = "update.started"
	EventUpdateEnded   = "update.ended"
)

type partitionUpdatePayload struct {
	// Update is the position of the start, only in an end.
	Update  int64  `json:"update,omitempty"`
	Version string `json:"version"`
	From    string `json:"from"`
	By      string `json:"by,omitempty"`
	Via     Via    `json:"via,omitempty"`
	// Result is protocol.UpdateDone or protocol.UpdateFailed, only in an end.
	Result string `json:"result,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// PartitionUpdate is the update that was started last; its ID is 0 when there
// was none.
type PartitionUpdate struct {
	ID int64
	// Version is the one to install, From the one the dispatcher had.
	Version, From, By string
	// Via is where the start came from.
	Via   Via
	Since time.Time
	// Result is empty while it goes on, else protocol.UpdateDone or
	// protocol.UpdateFailed, with the Reason.
	Result, Reason string
	Ended          time.Time
}

// Open reports whether the update goes on.
func (u PartitionUpdate) Open() bool { return u.ID != 0 && u.Result == "" }

// StartPartitionUpdate records the start of an update from one version to
// another. While one goes on nothing is recorded, started is false and the one
// that goes on is returned.
func (s *Store) StartPartitionUpdate(ctx context.Context, version, from, by string, via Via) (u PartitionUpdate, started bool, err error) {
	if !protocol.ValidVersion(version) || by == "" {
		return u, false, errors.New("store: an update of partition needs a version and who starts it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+updateLock+`)`); err != nil {
			return err
		}
		if u, err = lastPartitionUpdateTx(ctx, tx); err != nil || u.Open() {
			return err
		}
		// The start before it makes the key: of two of them only one is new.
		key := fmt.Sprintf("%s/%d", EventUpdateStarted, u.ID)
		now := utc(s.now())
		position, err := s.appendPartitionUpdate(ctx, tx, EventUpdateStarted, key,
			partitionUpdatePayload{Version: version, From: from, By: by, Via: via})
		if err != nil {
			return err
		}
		u, started = PartitionUpdate{ID: position, Version: version, From: from, By: by, Via: via, Since: now}, true
		return nil
	})
	if err != nil {
		return PartitionUpdate{}, false, fmt.Errorf("store: start an update of partition: %w", err)
	}
	return u, started, nil
}

// EndPartitionUpdate records how the update id ended: well with an empty
// failure. The first end holds; ended is false for a later one, and for an
// update that is not the last.
func (s *Store) EndPartitionUpdate(ctx context.Context, id int64, failure string) (ended bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+updateLock+`)`); err != nil {
			return err
		}
		u, err := lastPartitionUpdateTx(ctx, tx)
		if err != nil || u.ID != id || !u.Open() {
			return err
		}
		end := partitionUpdatePayload{Update: id, Version: u.Version, From: u.From, Result: protocol.UpdateDone, Reason: failure}
		if failure != "" {
			end.Result = protocol.UpdateFailed
		}
		// The end of one a person started names them in its start only.
		if u.Via == ViaDispatcher {
			end.By, end.Via = u.By, u.Via
		}
		ended = true
		_, err = s.appendPartitionUpdate(ctx, tx, EventUpdateEnded, fmt.Sprintf("%s/%d", EventUpdateEnded, id), end)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: end an update of partition: %w", err)
	}
	return ended, nil
}

// PartitionUpdateStarted reports whether an update to the version was ever
// started, whoever did and however it ended.
func (s *Store) PartitionUpdateStarted(ctx context.Context, version string) (started bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		// With both types, so that the index of them serves it.
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE type IN ('update.started', 'update.ended')
			AND source = 'dispatcher' AND type = 'update.started' AND payload->>'version' = $1)`, version).Scan(&started)
	})
	if err != nil {
		return false, fmt.Errorf("store: updates of partition to %s: %w", version, err)
	}
	return started, nil
}

// PartitionUpdate reads the update that was started last.
func (s *Store) PartitionUpdate(ctx context.Context) (PartitionUpdate, error) {
	var u PartitionUpdate
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) (err error) {
		u, err = lastPartitionUpdateTx(ctx, tx)
		return err
	})
	if err != nil {
		return PartitionUpdate{}, fmt.Errorf("store: update of partition: %w", err)
	}
	return u, nil
}

func lastPartitionUpdateTx(ctx context.Context, tx pgx.Tx) (PartitionUpdate, error) {
	// With both types in each query, so that the index of them serves it.
	const of = `FROM events WHERE type IN ('update.started', 'update.ended') AND source = 'dispatcher' AND type = `
	var u PartitionUpdate
	var data []byte
	var p partitionUpdatePayload
	err := tx.QueryRow(ctx, `SELECT position, created_at, `+payloadSince("events.payload", "events.position")+` `+of+`'update.started' ORDER BY position DESC LIMIT 1`).
		Scan(&u.ID, &u.Since, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return PartitionUpdate{}, nil
	}
	if err != nil {
		return PartitionUpdate{}, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return PartitionUpdate{}, err
	}
	u.Version, u.From, u.By, u.Via, u.Since = p.Version, p.From, p.By, p.Via, u.Since.UTC()
	err = tx.QueryRow(ctx, `SELECT created_at, payload `+of+`'update.ended' AND position > $1 ORDER BY position LIMIT 1`, u.ID).
		Scan(&u.Ended, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, nil
	}
	if err != nil {
		return PartitionUpdate{}, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return PartitionUpdate{}, err
	}
	u.Result, u.Reason, u.Ended = p.Result, p.Reason, u.Ended.UTC()
	return u, nil
}

func (s *Store) appendPartitionUpdate(ctx context.Context, tx pgx.Tx, typ, key string, p partitionUpdatePayload) (int64, error) {
	payload, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	position, _, err := s.appendEvent(ctx, tx, NewEvent{Source: SourceDispatcher, Key: key, Type: typ, Payload: payload})
	return position, err
}
