// The kept worktrees of the state (docs/read.md#kept-worktrees).

package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/GravionLabs/partition/internal/protocol"
)

// readKeptTx reads the items of the kept worktrees of the workers. A lease
// counts only for a worker of the user who held it, so no registration names
// the items of another user; several workers of a user may share clones.
//
// An item ended with its issue closed when it is in the step closed or done (a
// report, whose issue the dispatcher closed), or was never to go on (handover,
// or new and taken back) and the last of acceptance, close of its issue and a
// merge taken back, which opens the issue again, is the close.
func readKeptTx(ctx context.Context, tx pgx.Tx, reader Reader, users []byte, workers []WorkerState) error {
	ids := make([]int64, len(workers))
	at := make(map[int64]*WorkerState, len(workers))
	for i := range workers {
		ids[i], at[workers[i].id] = workers[i].id, &workers[i]
	}
	rows, err := tx.Query(ctx, `
		SELECT w.id, k.job, k.lease, coalesce(x.repo, ''), coalesce(x.number, 0), coalesce(x.kind, 'issue'),
			coalesce(x.title, ''), coalesce(x.ended, ''),
			EXISTS (SELECT 1 FROM kept_removals r WHERE r.worker_id = w.id AND r.job_id = k.job AND r.lease_id = k.lease)
		FROM workers w
		CROSS JOIN LATERAL ROWS FROM (jsonb_to_recordset(w.kept_leases) AS (job bigint, lease bigint))
			WITH ORDINALITY k(job, lease, nth)
		LEFT JOIN LATERAL (
			SELECT l.item_repo AS repo, l.item_number AS number, l.item_kind AS kind,
				(SELECT e.payload->>'title' FROM events e
					WHERE e.item_repo = l.item_repo AND e.item_number = l.item_number AND e.item_kind = l.item_kind
						AND e.source = $5 AND e.type = $6
					ORDER BY e.position DESC LIMIT 1) AS title,
				CASE
					WHEN l.item_kind <> 'issue' THEN ''
					WHEN i.step = 'merged' THEN $8
					WHEN i.step IN ('closed', 'done') THEN $9
					WHEN i.step IN ('handover', 'new') AND (SELECT e.type FROM events e
						WHERE e.item_repo = l.item_repo AND e.item_number = l.item_number AND e.item_kind = l.item_kind
							AND (e.source = $5 AND e.type IN ($6, $7) OR e.source = $10 AND e.type = $11)
						ORDER BY e.position DESC LIMIT 1) = $7 THEN $9
					ELSE ''
				END AS ended
			FROM leases l
			JOIN workers lw ON lw.id = l.worker_id
			LEFT JOIN items i ON i.repo = l.item_repo AND i.number = l.item_number AND i.kind = l.item_kind
			LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE l.id = k.lease AND l.job_id = k.job AND lw.user_id = w.user_id
				AND ($1 OR coalesce(u.name, $3::jsonb ->> lower(l.item_repo)) = $2)
		) x ON true
		WHERE w.id = ANY($4)
		ORDER BY w.id, k.nth`, reader.All, reader.User, users, ids, SourceGitHub, EventItemAccepted,
		EventItemClosed, protocol.EndedMerged, protocol.EndedClosed, SourceDispatcher, eventItemReverted)
	if err != nil {
		return err
	}
	var id int64
	var k KeptWorktree
	var item ItemRef
	_, err = pgx.ForEachRow(rows, []any{&id, &k.JobID, &k.LeaseID, &item.Repo, &item.Number, &item.Kind, &k.Title, &k.Ended, &k.Waiting}, func() error {
		kept := k
		if item.Repo != "" {
			ref := item
			kept.Item = &ref
		}
		at[id].Kept = append(at[id].Kept, kept)
		return nil
	})
	return err
}
