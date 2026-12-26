package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// MergeAsker is an issue in a step that asked for a merge.
type MergeAsker struct {
	Item ItemRef
	// Since is the position of its last request for a merge or, when later,
	// of the last note that the base moved.
	Since int64
}

// MergeAskers returns the issues in the step that have an event of one of the
// two types from the dispatcher: the request for a merge and the note that the
// base moved.
func (s *Store) MergeAskers(ctx context.Context, step, asked, noted string) ([]MergeAsker, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT i.repo, i.number, i.kind, a.since
		FROM items i
		CROSS JOIN LATERAL (
			SELECT max(e.position) AS since FROM events e
			WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
				AND e.type IN ($2, $3) AND e.source = $4) a
		WHERE i.kind = 'issue' AND i.step = $1 AND a.since IS NOT NULL
		ORDER BY i.repo, i.number`, step, asked, noted, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: merge askers: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MergeAsker, error) {
		var a MergeAsker
		err := row.Scan(&a.Item.Repo, &a.Item.Number, &a.Item.Kind, &a.Since)
		return a, err
	})
}

// MergedPull is a pull request the log says is merged.
type MergedPull struct {
	Pull int
	// BaseRef is the branch it went into; empty when no event names it.
	BaseRef string
}

// MergesSince returns the pull requests of the repository whose first event of
// the merge is after the position, the latest first. Two sources say that a
// pull request is merged, and each is given with its type: the code host, whose
// events are found by their key, which starts with <repo>#, and the
// dispatcher, whose events are of an item of the repository.
func (s *Store) MergesSince(ctx context.Context, repo string, position int64, hostSource, hostType, ownType string) ([]MergedPull, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT (e.payload->>'pull')::integer AS pull, coalesce(max(e.payload->>'base_ref'), '')
		FROM events e
		WHERE (e.source = $2 AND e.type = $3 AND starts_with(e.key, $1 || '#'))
			OR (e.source = $4 AND e.type = $5 AND e.item_repo = $1)
		GROUP BY pull
		HAVING min(e.position) > $6
		ORDER BY min(e.position) DESC`, repo, hostSource, hostType, SourceDispatcher, ownType, position)
	if err != nil {
		return nil, fmt.Errorf("store: merges: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MergedPull, error) {
		var m MergedPull
		err := row.Scan(&m.Pull, &m.BaseRef)
		return m, err
	})
}
