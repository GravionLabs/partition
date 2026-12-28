package store

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// RefinedTexts returns, for the issues of a repository that a task of the flow
// refined, the hash of the title and text its latest result read. flowName is
// that of the flow, requested the type of the event that starts its task, done
// the step of one that gave a result. A result of the verdict closed refined
// nothing and does not count.
func (s *Store) RefinedTexts(ctx context.Context, repo, flowName, requested, done, closed string) (map[string]string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT req.payload->>'input', res.payload->'result'->>'text_sha256' FROM items i
		JOIN events req ON req.item_repo = i.repo AND req.item_kind = i.kind AND req.item_number = i.number AND req.type = $4
		JOIN events res ON res.item_repo = i.repo AND res.item_kind = i.kind AND res.item_number = i.number AND res.type = $6
		WHERE lower(i.repo) = lower($1) AND i.kind = $2 AND i.flow_name = $3 AND i.step = $5
			AND req.payload->>'input' IS NOT NULL AND res.payload->'result'->>'text_sha256' IS NOT NULL
			AND res.payload->'result'->>'verdict' IS DISTINCT FROM $7
		ORDER BY res.position`, repo, KindTask, flowName, requested, done, EventJobResult, closed)
	if err != nil {
		return nil, err
	}
	texts := map[string]string{}
	var input, hash string
	_, err = pgx.ForEachRow(rows, []any{&input, &hash}, func() error {
		texts[input] = hash
		return nil
	})
	return texts, err
}

// RefineRunEvents returns the events of no item of the types that name the run
// of the repository, in order.
func (s *Store) RefineRunEvents(ctx context.Context, source, repo string, run int, types ...string) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $1 AND type = ANY($2) AND item_repo IS NULL
			AND lower(payload->>'repo') = lower($3) AND payload->>'run' = $4
		ORDER BY position`, source, types, repo, strconv.Itoa(run))
	if err != nil {
		return nil, fmt.Errorf("store: refine run events: %w", err)
	}
	return pgx.CollectRows(rows, scanEvent)
}

// CollectingIssues returns the numbers of the collecting issues of the refine
// runs of a repository that are not closed. listed and closed are the types of
// the events of source that record the collecting issue and the end of a run.
func (s *Store) CollectingIssues(ctx context.Context, source, repo, listed, closed string) ([]int, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT (l.payload->>'collecting')::integer FROM events l
		WHERE l.source = $1 AND l.type = $3 AND l.item_repo IS NULL AND lower(l.payload->>'repo') = lower($2)
			AND NOT EXISTS (SELECT 1 FROM events c WHERE c.source = $1 AND c.type = $4 AND c.item_repo IS NULL
				AND lower(c.payload->>'repo') = lower($2) AND c.payload->>'run' = l.payload->>'run')
		ORDER BY l.position`, source, repo, listed, closed)
	if err != nil {
		return nil, fmt.Errorf("store: collecting issues: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}
