// The events the dispatcher sends to the viewer: read in the order of their
// stream positions, so none is passed over because of the order of commits,
// and the position of the last one sent.

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ViewerPosition returns the stream position up to which the events were sent
// to the viewer, 0 before the first.
func (s *Store) ViewerPosition(ctx context.Context) (int64, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var position int64
	err := s.pool.QueryRow(ctx, `SELECT stream_position FROM viewer_position`).Scan(&position)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: viewer position: %w", err)
	}
	return position, nil
}

// SetViewerPosition stores the stream position up to which the events were
// sent to the viewer.
func (s *Store) SetViewerPosition(ctx context.Context, position int64) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO viewer_position (stream_position) VALUES ($1)
		ON CONFLICT (only_row) DO UPDATE SET stream_position = excluded.stream_position`, position); err != nil {
		return fmt.Errorf("store: viewer position: %w", err)
	}
	return nil
}

// ViewerEvents returns up to limit events after a stream position that were
// stored at since or later, in the order of the stream positions, and the
// position to go on from: that of the last event when the batch is full, else
// the end of the stream. The rows are read before it returns; no transaction
// or connection stays open.
func (s *Store) ViewerEvents(ctx context.Context, after int64, since time.Time, limit int) ([]StreamEvent, int64, error) {
	// Every position up to the end is committed: they become visible in order.
	end, err := s.StreamEnd(ctx)
	if err != nil || end <= after {
		return nil, after, err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT s.position, e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at
		FROM event_stream s JOIN events e ON e.position = s.event_position
		WHERE s.position > $1 AND s.position <= $2 AND e.created_at >= $3
		ORDER BY s.position
		LIMIT $4`, after, end, utc(since), limit)
	if err != nil {
		return nil, after, fmt.Errorf("store: viewer events: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StreamEvent, error) {
		var ev StreamEvent
		var repo *string
		var number *int
		var kind Kind
		var payload []byte
		err := row.Scan(&ev.Stream, &ev.Position, &ev.Source, &ev.Key, &ev.Type, &repo, &number, &kind, &payload, &ev.Time)
		if repo != nil && number != nil {
			ev.Item = &ItemRef{Repo: *repo, Number: *number, Kind: kind}
		}
		ev.Payload = payload
		return ev, err
	})
	if err != nil {
		return nil, after, fmt.Errorf("store: viewer events: %w", err)
	}
	if len(events) == limit {
		return events, events[len(events)-1].Stream, nil
	}
	return events, end, nil
}
