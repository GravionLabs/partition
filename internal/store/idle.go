// The idle time of the instance (docs/watching.md#idle-instance): its two
// events and what the dispatcher asks about sessions to judge it.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The events of an idle time. They are of no item and no repository.
const (
	EventIdleStarted = "instance.idle_started"
	EventIdleEnded   = "instance.idle_ended"
)

// Idle is the payload of EventIdleStarted.
type Idle struct {
	// Since is when the quiet time began that made the instance idle.
	Since time.Time `json:"since"`
	// Session is the last lease before it, 0 without one. One message goes out
	// per value.
	Session int64 `json:"session"`
	// Repo and Number name what holds up the most.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// HoldsMost is the repository whose items hold up the most released
	// issues, empty when no item holds one up.
	HoldsMost string `json:"holds_most,omitempty"`
}

// SessionActivity says what runs or waits, of items of every kind.
type SessionActivity struct {
	// Busy says that a lease is live or a job waits for a worker.
	Busy bool
	// LastSession is the newest lease, 0 without one.
	LastSession int64
	// LastEnded is when the last session ended, zero without one.
	LastEnded time.Time
}

// SessionActivity reads what the dispatcher needs to say that nothing runs.
func (s *Store) SessionActivity(ctx context.Context) (SessionActivity, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var a SessionActivity
	var ended *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM leases WHERE released_at IS NULL)
				OR EXISTS (SELECT 1 FROM river_job WHERE kind = $1 AND state IN ('available', 'pending', 'retryable', 'scheduled')),
			(SELECT coalesce(max(id), 0) FROM leases),
			(SELECT max(released_at) FROM leases)`, JobKind).Scan(&a.Busy, &a.LastSession, &ended)
	if err != nil {
		return a, fmt.Errorf("store: session activity: %w", err)
	}
	if ended != nil {
		a.LastEnded = ended.UTC()
	}
	return a, nil
}

// OpenIdle returns the idle time that has begun and not ended, or nil. It
// looks through the log, so the dispatcher reads it once and keeps it.
func (s *Store) OpenIdle(ctx context.Context) (*Idle, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var typ string
	var payload []byte
	err := s.pool.QueryRow(ctx, `
		SELECT type, payload FROM events WHERE source = $1 AND item_repo IS NULL AND type IN ($2, $3)
		ORDER BY position DESC LIMIT 1`, SourceDispatcher, EventIdleStarted, EventIdleEnded).Scan(&typ, &payload)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && typ != EventIdleStarted) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: open idle time: %w", err)
	}
	var idle Idle
	if err := json.Unmarshal(payload, &idle); err != nil {
		return nil, fmt.Errorf("store: open idle time: %w", err)
	}
	return &idle, nil
}

// StartIdle records the begin of an idle time, once per begin.
func (s *Store) StartIdle(ctx context.Context, idle Idle) error {
	return s.appendIdle(ctx, EventIdleStarted, idle.Since, idle)
}

// EndIdle records the end of the idle time that began at since.
func (s *Store) EndIdle(ctx context.Context, since time.Time) error {
	return s.appendIdle(ctx, EventIdleEnded, since, struct {
		Since time.Time `json:"since"`
	}{since.UTC()})
}

func (s *Store) appendIdle(ctx context.Context, typ string, since time.Time, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		// The clock of an ended idle time may repeat in a test, never its begin
		// together with its type.
		_, _, err := s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: fmt.Sprintf("%s/%d", typ, since.UnixMicro()), Type: typ, Payload: payload,
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("store: idle time: %w", err)
	}
	return nil
}
