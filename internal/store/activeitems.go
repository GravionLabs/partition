package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ActiveItem is an item of any kind with an event in a time, with the flow it
// is on when it is read.
type ActiveItem struct {
	Repo        string
	Flow        string
	FlowVersion int
}

// ActiveItems returns the items, tasks and releases with an event from since to
// until (excluded), of every repository, without those of replay runs.
func (s *Store) ActiveItems(ctx context.Context, since, until time.Time) ([]ActiveItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT i.repo, i.flow_name, i.flow_version FROM items i
		WHERE EXISTS (SELECT 1 FROM events e
			WHERE e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number
				AND e.created_at >= $1 AND e.created_at < $2)
			AND `+withoutReplays(false, "i.repo", "i.number", "i.kind"), since, until)
	if err != nil {
		return nil, fmt.Errorf("store: active items: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ActiveItem])
	if err != nil {
		return nil, fmt.Errorf("store: active items: %w", err)
	}
	return out, nil
}
