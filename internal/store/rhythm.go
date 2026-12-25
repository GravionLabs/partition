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
	// Started is when the task was requested.
	Started time.Time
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
		SELECT i.repo, i.number, i.step, coalesce(e.payload->>'cause', ''), e.created_at, (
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
		err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Step, &t.Cause, &t.Started, &at)
		t.Started = t.Started.UTC()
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

// IssueSessionEnded says whether a session of an issue of the repository ended
// at or after since, and with findings whether a review among them had a
// finding. The repository is compared without case.
func (s *Store) IssueSessionEnded(ctx context.Context, repo string, since time.Time, findings bool) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var found bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM events WHERE source = $1 AND item_kind = $2 AND lower(item_repo) = lower($3)
			AND created_at >= $4 AND type IN ($5, $6)
			AND (NOT $7 OR (type = $5 AND payload #>> '{result,verdict}' IS NOT NULL
				AND payload #> '{result,findings,0}' IS NOT NULL)))`,
		SourceDispatcher, KindIssue, repo, utc(since), EventJobResult, EventJobLeaseLost, findings).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("store: ended sessions of a repository: %w", err)
	}
	return found, nil
}
