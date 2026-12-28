// The sessions and jobs of Records.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// sessionRecords reads Records.Sessions.
func sessionRecords(ctx context.Context, tx pgx.Tx, replays bool, since, until time.Time, repo string) ([]SessionRecord, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.id, l.job_id, l.item_repo, l.item_number, l.item_kind, u.name || '/' || w.name,
			coalesce(j.args->'session'->>'role', ''), coalesce(j.args->'session'->>'tier', ''), l.leased_at, l.released_at,
			EXISTS (SELECT 1 FROM events x WHERE x.source = $4 AND x.key = 'lease_lost/' || l.id),
			coalesce(r.payload->>'outcome', ''), r.payload->'usage'
		FROM leases l
		JOIN workers w ON w.id = l.worker_id
		JOIN users u ON u.id = w.user_id
		JOIN river_job j ON j.id = l.job_id
		LEFT JOIN events r ON r.source = $4 AND r.created_at < $2 AND r.key = CASE l.release
			WHEN 'expired' THEN 'result_refused/' || l.id || '/' || l.fencing_token || '/' || l.worker_id
			ELSE 'result/' || l.id END
		WHERE l.leased_at < $2 AND (l.released_at IS NULL OR l.released_at >= $1) AND ($3 = '' OR l.item_repo = $3)
			AND `+withoutReplays(replays, "l.item_repo", "l.item_number", "l.item_kind")+`
		ORDER BY l.id`, since, until, repo, SourceDispatcher)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SessionRecord, error) {
		var r SessionRecord
		var usage []byte
		if err := row.Scan(&r.Lease, &r.Job, &r.Item.Repo, &r.Item.Number, &r.Item.Kind, &r.Worker, &r.Role, &r.Tier, &r.LeasedAt, &r.ReleasedAt,
			&r.Expired, &r.Outcome, &usage); err != nil {
			return r, err
		}
		if len(usage) > 0 {
			if err := json.Unmarshal(usage, &r.Usage); err != nil {
				return r, fmt.Errorf("the usage of lease %d: %w", r.Lease, err)
			}
		}
		return r, nil
	})
}

// jobRecords reads Records.Jobs and returns the ids of the jobs with them.
func jobRecords(ctx context.Context, tx pgx.Tx, replays bool, since, until time.Time, repo string,
	types []string) (map[ItemRef][]JobRecord, []int64, error) {
	// The first session of an item can have ended before the period.
	rows, err := tx.Query(ctx, `
		SELECT j.args->>'repo', (j.args->>'number')::integer, coalesce(j.args->'session'->>'role', ''),
			j.created_at, l.leased_at, l.released_at, j.finalized_at, j.id
		FROM river_job j LEFT JOIN leases l ON l.job_id = j.id
		WHERE j.kind = $5 AND `+jobItemKind+` = 'issue' AND coalesce(l.leased_at, j.created_at) < $2
			AND ($3 = '' OR j.args->>'repo' = $3) AND (j.args->>'repo', (j.args->>'number')::integer) IN (
				SELECT item_repo, item_number FROM events
				WHERE created_at >= $1 AND created_at < $2 AND type = ANY($4) AND item_repo IS NOT NULL AND item_kind = 'issue'
					AND `+withoutReplays(replays, "events.item_repo", "events.item_number", "events.item_kind")+`
			)
		ORDER BY l.leased_at, j.id`, since, until, repo, types, JobKind)
	if err != nil {
		return nil, nil, err
	}
	var item ItemRef
	var job JobRecord
	jobs := map[ItemRef][]JobRecord{}
	var ids []int64
	_, err = pgx.ForEachRow(rows,
		[]any{&item.Repo, &item.Number, &job.Role, &job.CreatedAt, &job.LeasedAt, &job.ReleasedAt, &job.FinalizedAt, &job.ID},
		func() error {
			jobs[item] = append(jobs[item], job)
			ids = append(ids, job.ID)
			return nil
		})
	return jobs, ids, err
}
