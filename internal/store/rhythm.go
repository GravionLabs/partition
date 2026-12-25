package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// FlowTask is a task of a flow with the cause of its request and the time of
// its last change of step, which for one that has ended is its end.
type FlowTask struct {
	Ref   ItemRef
	Step  string
	Cause string
	// Changed is zero before the first change.
	Changed time.Time
}

// FlowTasks returns the tasks of a flow in every repository, the oldest first.
// requested is the type of the event that started them, changed that of a
// change of step.
func (s *Store) FlowTasks(ctx context.Context, flowName, requested, changed string) ([]FlowTask, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT i.repo, i.number, i.step, coalesce(e.payload->>'cause', ''), (
			SELECT max(c.created_at) FROM events c WHERE c.item_repo = i.repo AND c.item_kind = i.kind
				AND c.item_number = i.number AND c.type = $4)
		FROM items i
		JOIN events e ON e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number AND e.type = $3
		WHERE i.kind = $1 AND i.flow_name = $2
		ORDER BY i.number`, KindTask, flowName, requested, changed)
	if err != nil {
		return nil, fmt.Errorf("store: tasks of a flow: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (FlowTask, error) {
		t := FlowTask{Ref: ItemRef{Kind: KindTask}}
		var at *time.Time
		err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Step, &t.Cause, &at)
		if at != nil {
			t.Changed = at.UTC()
		}
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: tasks of a flow: %w", err)
	}
	return out, nil
}
