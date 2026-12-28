package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// readWaitingJobsTx returns the jobs of issues no worker has taken that the
// reader may see; users maps the repositories to their users, as JSON.
func readWaitingJobsTx(ctx context.Context, tx pgx.Tx, reader Reader, users any) ([]WaitingJob, error) {
	rows, err := tx.Query(ctx, `
		SELECT j.id, j.args->>'repo', (j.args->>'number')::integer, j.args->>'user',
			j.args->'session'->>'role', j.created_at,
			ARRAY(SELECT jsonb_array_elements_text(j.args->'needs'))
		FROM river_job j
		LEFT JOIN items i ON i.repo = j.args->>'repo' AND i.number = (j.args->>'number')::integer AND i.kind = 'issue'
		LEFT JOIN users u ON u.id = i.owner_user_id
		WHERE j.kind = $4 AND j.state = 'available' AND `+jobItemKind+` = 'issue'
			AND ($1 OR (j.args->>'user' = $2 AND coalesce(u.name, $3::jsonb ->> lower(j.args->>'repo')) = $2))
		ORDER BY j.id`, reader.All, reader.User, users, JobKind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitingJob, error) {
		var j WaitingJob
		err := row.Scan(&j.JobID, &j.Item.Repo, &j.Item.Number, &j.User, &j.Role, &j.Since, &j.Needs)
		return j, err
	})
}
