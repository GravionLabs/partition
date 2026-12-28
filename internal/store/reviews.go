package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Review is the verdict of one session of a role that reviews.
type Review struct {
	JobID  int64
	Time   time.Time
	Result protocol.VerdictResult
}

// ReadReviews returns the results of the succeeded sessions of the role for one
// item, the oldest first. An item the reader may not see is ErrNotFound, as one
// that does not exist.
func (s *Store) ReadReviews(ctx context.Context, reader Reader, repoUsers map[string]string, item ItemRef, role string) ([]Review, error) {
	users, err := repoUsersJSON(repoUsers)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var reviews []Review
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var visible bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
				WHERE i.repo = $4 AND i.number = $5 AND i.kind = $6 AND `+itemVisible+`)`,
			reader.All, reader.User, users, item.Repo, item.Number, item.Kind).Scan(&visible); err != nil {
			return err
		}
		if !visible {
			return fmt.Errorf("item %s: %w", item, ErrNotFound)
		}
		rows, err := tx.Query(ctx, `
			SELECT j.id, e.created_at, e.payload->'result'
			FROM events e
			JOIN river_job j ON j.id = (e.payload->>'job')::bigint
			WHERE e.item_repo = $1 AND e.item_number = $2 AND e.item_kind = $7 AND e.source = $3 AND e.type = $4
				AND e.payload->>'outcome' = $5 AND j.args->'session'->>'role' = $6
				AND e.payload->'result'->>'verdict' IS NOT NULL
			ORDER BY e.position`,
			item.Repo, item.Number, SourceDispatcher, EventJobResult, protocol.OutcomeSucceeded, role, item.Kind)
		if err != nil {
			return err
		}
		reviews, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Review, error) {
			var r Review
			var raw []byte
			if err := row.Scan(&r.JobID, &r.Time, &raw); err != nil {
				return r, err
			}
			// Evidence and notes may have any shape: what cannot be read is left out.
			var result struct {
				Verdict  string             `json:"verdict"`
				Commit   string             `json:"commit"`
				Findings []protocol.Finding `json:"findings"`
				Evidence json.RawMessage    `json:"evidence"`
				Notes    protocol.Notes     `json:"notes"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return r, fmt.Errorf("result of job %d: %w", r.JobID, err)
			}
			r.Result = protocol.VerdictResult{Verdict: result.Verdict, Commit: result.Commit, Findings: result.Findings,
				Evidence: readEvidence(result.Evidence), Notes: result.Notes}
			return r, nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("store: read reviews: %w", err)
	}
	return reviews, nil
}

// readEvidence returns the entries of a stored evidence that name a criterion
// and say whether it is met. A result is stored whatever shape its evidence
// has, so anything else is left out.
func readEvidence(raw json.RawMessage) []protocol.Evidence {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	var out []protocol.Evidence
	for _, entry := range entries {
		var e struct {
			protocol.Evidence
			Met *bool `json:"met"`
		}
		if json.Unmarshal(entry, &e) != nil || e.Criterion == "" || e.Met == nil {
			continue
		}
		e.Evidence.Met = *e.Met
		out = append(out, e.Evidence)
	}
	return out
}
