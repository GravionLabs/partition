// What the watching session (ADR 0009) needs of the log: the runs of a kind of
// task and their known cost, the sessions that did not end well and the
// repositories of the events a report names.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// TaskRun is one task of a kind in a repository.
type TaskRun struct {
	Ref     ItemRef
	Step    string
	Started time.Time
	// Cause is that of its request.
	Cause string
	// CostUSD is the known cost of all its sessions, RecentUSD that of the
	// sessions that ended at or after the asked time.
	CostUSD   float64
	RecentUSD float64
}

// TaskRunsTx returns the tasks of a flow in a repository, the newest first.
// requested is the type of the event that started them. A session whose cost
// is not known counts nothing.
func (s *Store) TaskRunsTx(ctx context.Context, tx Tx, repo, flowName, requested string, since time.Time) ([]TaskRun, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		SELECT i.repo, i.number, i.step, e.created_at, coalesce(e.payload->>'cause', ''),
			coalesce(sum((r.payload->'usage'->>'cost_usd')::numeric), 0)::float8,
			coalesce(sum((r.payload->'usage'->>'cost_usd')::numeric) FILTER (WHERE l.released_at >= $6), 0)::float8
		FROM items i
		JOIN events e ON e.item_repo = i.repo AND e.item_kind = i.kind AND e.item_number = i.number AND e.type = $4
		LEFT JOIN leases l ON l.item_repo = i.repo AND l.item_kind = i.kind AND l.item_number = i.number
		LEFT JOIN events r ON r.source = $5 AND r.key = CASE l.release
			WHEN 'expired' THEN 'result_refused/' || l.id || '/' || l.fencing_token || '/' || l.worker_id
			ELSE 'result/' || l.id END
		WHERE lower(i.repo) = lower($1) AND i.kind = $2 AND i.flow_name = $3
		GROUP BY i.repo, i.number, i.step, e.created_at, e.position, e.payload
		ORDER BY e.position DESC`, repo, KindTask, flowName, requested, SourceDispatcher, utc(since))
	if err != nil {
		return nil, fmt.Errorf("store: task runs: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (TaskRun, error) {
		t := TaskRun{Ref: ItemRef{Kind: KindTask}}
		err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Step, &t.Started, &t.Cause, &t.CostUSD, &t.RecentUSD)
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: task runs: %w", err)
	}
	return out, nil
}

// FailedSession is a session that ended as failed or whose lease was lost.
type FailedSession struct {
	// Position is that of the job.result or job.lease_lost in the log, Type
	// which of the two.
	Position int64
	Type     string
	Item     ItemRef
	Role     string
	Time     time.Time
	// Summary is that of the result; a lost lease has none.
	Summary string
}

// FailedSessions returns the failed sessions of the issues and tasks of a
// repository since a time, in order. The repository is compared without case.
func (s *Store) FailedSessions(ctx context.Context, repo string, since time.Time) ([]FailedSession, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT e.position, e.type, e.item_repo, e.item_number, e.item_kind,
			coalesce(j.args->'session'->>'role', ''), e.created_at, coalesce(e.payload->>'summary', '')
		FROM events e
		LEFT JOIN leases l ON l.id = (e.payload->>'lease')::bigint
		LEFT JOIN river_job j ON j.id = l.job_id
		WHERE e.source = $1 AND lower(e.item_repo) = lower($2) AND e.created_at >= $3
			AND (e.type = $4 OR (e.type = $5 AND e.payload->>'outcome' = 'failed'))
		ORDER BY e.position`, SourceDispatcher, repo, utc(since), EventJobLeaseLost, EventJobResult)
	if err != nil {
		return nil, fmt.Errorf("store: failed sessions: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (FailedSession, error) {
		var f FailedSession
		err := row.Scan(&f.Position, &f.Type, &f.Item.Repo, &f.Item.Number, &f.Item.Kind, &f.Role, &f.Time, &f.Summary)
		return f, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: failed sessions: %w", err)
	}
	return out, nil
}

// ConflictResult is a result of a session that names files that conflicted.
type ConflictResult struct {
	Position int64
	Item     ItemRef
	Time     time.Time
	Result   json.RawMessage
}

// ConflictResults returns those of the issues and tasks of a repository since a
// time, in order, without those of replay runs. The repository is compared
// without case.
func (s *Store) ConflictResults(ctx context.Context, repo string, since time.Time) ([]ConflictResult, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, item_repo, item_number, item_kind, created_at, payload->'result'
		FROM events
		WHERE source = $1 AND type = $2 AND lower(item_repo) = lower($3) AND created_at >= $4
			AND payload->'result' ? 'conflict_files'
			AND `+withoutReplays(false, "events.item_repo", "events.item_number", "events.item_kind")+`
		ORDER BY position`, SourceDispatcher, EventJobResult, repo, utc(since))
	if err != nil {
		return nil, fmt.Errorf("store: conflict results: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ConflictResult, error) {
		var c ConflictResult
		err := row.Scan(&c.Position, &c.Item.Repo, &c.Item.Number, &c.Item.Kind, &c.Time, &c.Result)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: conflict results: %w", err)
	}
	return out, nil
}

// ReposOfPositionsTx returns the repository of each of the positions that is in the
// log: that of its item, else the one its payload names, else empty for an
// event of the instance. The begin of an idle time is of the instance: the
// repository its payload names is only that of what held up the most.
func (s *Store) ReposOfPositionsTx(ctx context.Context, tx Tx, positions []int64) (map[int64]string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		SELECT position, coalesce(item_repo, CASE WHEN source = $2 AND type = $3 THEN '' ELSE payload->>'repo' END, '')
		FROM events WHERE position = ANY($1)`, positions, SourceDispatcher, EventIdleStarted)
	if err != nil {
		return nil, fmt.Errorf("store: repositories of events: %w", err)
	}
	out := map[int64]string{}
	var position int64
	var repo string
	if _, err := pgx.ForEachRow(rows, []any{&position, &repo}, func() error {
		out[position] = repo
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: repositories of events: %w", err)
	}
	return out, nil
}

// CanonicalRepo returns the repository as a user was granted it, else as it is.
func (s *Store) CanonicalRepo(ctx context.Context, repo string) (string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var found string
	err := s.pool.QueryRow(ctx, `
		SELECT coalesce((SELECT repo FROM user_repos WHERE lower(repo) = lower($1) ORDER BY repo = $1 DESC, repo LIMIT 1), $1)`,
		repo).Scan(&found)
	if err != nil {
		return "", fmt.Errorf("store: repository: %w", err)
	}
	return found, nil
}
