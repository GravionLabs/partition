package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// LastTaskStarted returns when the newest task of the flow and repository that
// is in the step was requested, and false when there is none. The repository
// is compared without case.
func (s *Store) LastTaskStarted(ctx context.Context, repo, flow, step, requested string) (time.Time, bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var at time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT e.created_at FROM items i
		JOIN events e ON e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.type = $5
		WHERE i.kind = $1 AND lower(i.repo) = lower($2) AND i.flow_name = $3 AND i.step = $4
		ORDER BY e.position DESC LIMIT 1`, KindTask, repo, flow, step, requested).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: last task: %w", err)
	}
	return at, true, nil
}

// IssueEvents returns the events of the types of every issue of the
// repository, in order. The repository is compared without case.
func (s *Store) IssueEvents(ctx context.Context, repo string, types ...string) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE lower(item_repo) = lower($1) AND item_kind = $2 AND type = ANY($3::text[])
		ORDER BY position`, repo, KindIssue, types)
	if err != nil {
		return nil, fmt.Errorf("store: issue events: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanEvent)
	if err != nil {
		return nil, fmt.Errorf("store: issue events: %w", err)
	}
	return out, nil
}

// HasWorkerWithTags reports whether a worker of a user of the repository has
// every one of the tags. Whether it runs now does not count.
func (s *Store) HasWorkerWithTags(ctx context.Context, repo string, tags []string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if tags == nil {
		tags = []string{}
	}
	var found bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM workers w JOIN user_repos r ON r.user_id = w.user_id
			WHERE w.revoked_at IS NULL AND lower(r.repo) = lower($1) AND $2::text[] <@ w.tags)`, repo, tags).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("store: workers with tags: %w", err)
	}
	return found, nil
}
