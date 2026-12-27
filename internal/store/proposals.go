// What the proposals of the dispatcher (ADR 0009) need of the log: the reports
// of the watching session, the events they rest on and the open proposals.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// TaskEventsSince returns the events of a type of the tasks of a repository
// that the dispatcher stored at since or later, in order. The repository is
// compared without case.
func (s *Store) TaskEventsSince(ctx context.Context, repo, typ string, since time.Time) ([]Event, error) {
	return s.itemEventsSince(ctx, repo, KindTask, typ, since)
}

// IssueEventsSince is TaskEventsSince for the issues of a repository.
func (s *Store) IssueEventsSince(ctx context.Context, repo, typ string, since time.Time) ([]Event, error) {
	return s.itemEventsSince(ctx, repo, KindIssue, typ, since)
}

func (s *Store) itemEventsSince(ctx context.Context, repo string, kind Kind, typ string, since time.Time) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $1 AND type = $2 AND lower(item_repo) = lower($3) AND item_kind = $4 AND created_at >= $5
		ORDER BY position`, SourceDispatcher, typ, repo, kind, utc(since))
	if err != nil {
		return nil, fmt.Errorf("store: %s events: %w", kind, err)
	}
	return pgx.CollectRows(rows, scanEvent)
}

// Evidence is an event a report rests on.
type Evidence struct {
	Position int64
	Source   string
	Key      string
	Type     string
	// Item is nil for an event of no item, Flow empty then.
	Item *ItemRef
	Flow string
	// Role is that of the last session of the item up to the event, empty
	// without one.
	Role    string
	Time    time.Time
	Payload json.RawMessage
}

// EvidenceAt returns the events at the positions, in order. A position that is
// not in the log has none.
func (s *Store) EvidenceAt(ctx context.Context, positions []int64) ([]Evidence, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind,
			coalesce(i.flow_name, ''),
			coalesce((
				SELECT j.args->'session'->>'role'
				FROM events r
				JOIN leases l ON l.id = (r.payload->>'lease')::bigint
				JOIN river_job j ON j.id = l.job_id
				WHERE r.item_repo = e.item_repo AND r.item_kind = e.item_kind AND r.item_number = e.item_number
					AND r.source = $2 AND r.type IN ($3, $4) AND r.position <= e.position
				ORDER BY r.position DESC LIMIT 1), ''),
			e.created_at, e.payload
		FROM events e
		LEFT JOIN items i ON i.repo = e.item_repo AND i.kind = e.item_kind AND i.number = e.item_number
		WHERE e.position = ANY($1)
		ORDER BY e.position`, positions, SourceDispatcher, EventJobResult, EventJobLeaseLost)
	if err != nil {
		return nil, fmt.Errorf("store: evidence: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Evidence, error) {
		var e Evidence
		var repo *string
		var number *int
		var kind Kind
		var payload []byte
		err := row.Scan(&e.Position, &e.Source, &e.Key, &e.Type, &repo, &number, &kind, &e.Flow, &e.Role, &e.Time, &payload)
		if repo != nil && number != nil {
			e.Item = &ItemRef{Repo: *repo, Number: *number, Kind: kind}
		}
		e.Payload = payload
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: evidence: %w", err)
	}
	return out, nil
}

// OpenProposalsTx counts the proposals of a repository that are open: of each
// issue the log names, the last event among the types says so. written has the
// repository and the issue in its payload and means open, unless the payload of
// state says open: false. An issue written for an entry that starts with one of
// except does not count. The repository is compared without case.
func (s *Store) OpenProposalsTx(ctx context.Context, tx Tx, repo, written, state string, except ...string) (int, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var n int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT DISTINCT ON (payload->>'issue') payload->>'issue' AS issue, payload->>'open' AS open
			FROM events
			WHERE source = $1 AND item_repo IS NULL AND type IN ($3, $4) AND lower(payload->>'repo') = lower($2)
			ORDER BY payload->>'issue', position DESC
		) latest WHERE open IS DISTINCT FROM 'false' AND NOT EXISTS (
			SELECT 1 FROM events w
			WHERE w.source = $1 AND w.item_repo IS NULL AND w.type = $3 AND lower(w.payload->>'repo') = lower($2)
				AND w.payload->>'issue' = latest.issue
				AND EXISTS (SELECT 1 FROM unnest($5::text[]) AS e(prefix) WHERE starts_with(w.payload->>'entry', e.prefix))
		)`, SourceDispatcher, repo, written, state, except).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: open proposals: %w", err)
	}
	return n, nil
}

// OpenProposalRepos returns the repositories with a proposal that is open, as
// OpenProposalsTx counts them, each once whatever its case.
func (s *Store) OpenProposalRepos(ctx context.Context, written, state string) ([]string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT min(repo) FROM (
			SELECT DISTINCT ON (lower(payload->>'repo'), payload->>'issue') payload->>'repo' AS repo, payload->>'open' AS open
			FROM events
			WHERE source = $1 AND item_repo IS NULL AND type IN ($2, $3)
			ORDER BY lower(payload->>'repo'), payload->>'issue', position DESC
		) latest WHERE open IS DISTINCT FROM 'false'
		GROUP BY lower(repo) ORDER BY lower(repo)`, SourceDispatcher, written, state)
	if err != nil {
		return nil, fmt.Errorf("store: repositories with open proposals: %w", err)
	}
	repos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("store: repositories with open proposals: %w", err)
	}
	return repos, nil
}
