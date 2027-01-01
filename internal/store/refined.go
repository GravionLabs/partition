package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// RefineResult is the result of a refine task as far as it says whether an
// issue is refined, without its texts.
type RefineResult struct {
	Position   int64
	Input      string
	Verdict    string
	TextSHA256 string
	At         time.Time
}

// RefineResults returns the results of the refine tasks of a repository, in
// order. flowName, requested and done are those of RefinedTexts. A result of
// the verdict closed refined nothing and is left out.
func (s *Store) RefineResults(ctx context.Context, repo, flowName, requested, done, closed string) ([]RefineResult, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT res.position, req.payload->>'input', COALESCE(res.payload->'result'->>'verdict', ''),
			res.payload->'result'->>'text_sha256', res.created_at
		FROM items i
		JOIN events req ON req.item_repo = i.repo AND req.item_kind = i.kind AND req.item_number = i.number AND req.type = $4
		JOIN events res ON res.item_repo = i.repo AND res.item_kind = i.kind AND res.item_number = i.number AND res.type = $6
		WHERE lower(i.repo) = lower($1) AND i.kind = $2 AND i.flow_name = $3 AND i.step = $5
			AND req.payload->>'input' IS NOT NULL AND res.payload->'result'->>'text_sha256' IS NOT NULL
			AND res.payload->'result'->>'verdict' IS DISTINCT FROM $7
		ORDER BY res.position`, repo, KindTask, flowName, requested, done, EventJobResult, closed)
	if err != nil {
		return nil, fmt.Errorf("store: refine results: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RefineResult])
}

// RefineRecord is what an event of a refine run says about a write to an
// issue, without the texts. Number is the issue of a part, zero for none.
type RefineRecord struct {
	Position   int64
	Type       string
	Run        int
	Issue      int
	Number     int
	Reason     string
	Started    bool
	TextSHA256 string
	At         time.Time
}

// RefineRecords returns the events of the types that name the repository, in
// order. The hash is that of the text written: after_sha256 of a write,
// text_sha256 of a part.
func (s *Store) RefineRecords(ctx context.Context, source, repo string, types ...string) ([]RefineRecord, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, type, COALESCE((payload->>'run')::integer, 0), COALESCE((payload->>'issue')::integer, 0),
			COALESCE((payload->>'number')::integer, 0), COALESCE(payload->>'reason', ''),
			COALESCE((payload->>'started')::boolean, false),
			COALESCE(payload->>'after_sha256', payload->>'text_sha256', ''), created_at
		FROM events
		WHERE source = $1 AND type = ANY($2) AND item_repo IS NULL AND lower(payload->>'repo') = lower($3)
		ORDER BY position`, source, types, repo)
	if err != nil {
		return nil, fmt.Errorf("store: refine records: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RefineRecord])
}

// PayloadAt returns the payload of the event at the position.
func (s *Store) PayloadAt(ctx context.Context, position int64) ([]byte, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var payload []byte
	if err := s.pool.QueryRow(ctx, `SELECT payload FROM events WHERE position = $1`, position).Scan(&payload); err != nil {
		return nil, fmt.Errorf("store: event %d: %w", position, err)
	}
	return payload, nil
}
