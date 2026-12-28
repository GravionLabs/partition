package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ConflictedItem is an item in work a session solved a conflict of, or does.
type ConflictedItem struct {
	Item ItemRef
	// Pull is the pull request of the last conflict.
	Pull int
	// First is the position of its first conflict since it was accepted, Last
	// the time of its last one.
	First int64
	Last  time.Time
}

// ConflictedItems returns the issues of the repository that are in work and
// have an event of the type conflict from the dispatcher since they were last
// accepted, the earliest first conflict first.
func (s *Store) ConflictedItems(ctx context.Context, repo, conflict string, work InWork) ([]ConflictedItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	ended := work.Ended
	if ended == nil {
		ended = []string{}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT i.repo, i.number, i.kind, c.first, c.last, c.pull
		FROM items i
		CROSS JOIN LATERAL (
			SELECT e.type, e.position FROM events e
			WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.type IN ($3, $4)
			ORDER BY e.position DESC LIMIT 1) a
		CROSS JOIN LATERAL (
			SELECT min(e.position) AS first, max(e.created_at) AS last,
				(array_agg((e.payload->>'pull')::integer ORDER BY e.position DESC))[1] AS pull
			FROM events e
			WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
				AND e.type = $5 AND e.source = $6 AND e.position > a.position) c
		WHERE i.kind = 'issue' AND i.repo = $1 AND i.step <> ALL($2) AND a.type = $3 AND c.pull IS NOT NULL
			AND i.flow_version >= coalesce(($7::jsonb->>i.flow_name)::integer, 0)
		ORDER BY c.first`,
		repo, ended, work.Accepted, work.Withdrawn, conflict, SourceDispatcher, work.Oldest)
	if err != nil {
		return nil, fmt.Errorf("store: conflicted items: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ConflictedItem, error) {
		var c ConflictedItem
		err := row.Scan(&c.Item.Repo, &c.Item.Number, &c.Item.Kind, &c.First, &c.Last, &c.Pull)
		return c, err
	})
}
