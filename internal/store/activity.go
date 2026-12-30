// What the spans of GET /v1/activity are built from. What was open at the start
// of the period needs events from before it, so only those of what can have
// been open are read, never the whole log.

package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// ActivityQuery names what ReadActivity reads.
type ActivityQuery struct {
	Reader    Reader
	RepoUsers map[string]string
	// Repo limits the items and bases to one repository, empty for every one.
	// The idle times are of the instance and are always read.
	Repo  string
	Since time.Time
	// ReleaseWaits are the steps in which a release waits for a person.
	ReleaseWaits []string
}

const eventColumns = `e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at`

// ReadActivity reads, in the order of the log, the events of the red bases,
// idle times, handovers and waiting releases that were open at q.Since or came
// after it, of what the reader may see. Items of replay runs are left out.
func (s *Store) ReadActivity(ctx context.Context, q ActivityQuery) ([]Event, error) {
	users, err := repoUsersJSON(q.RepoUsers)
	if err != nil {
		return nil, err
	}
	// The repositories of the reader, as for the red bases of the state.
	repos := []string{}
	for repo, user := range q.RepoUsers {
		if (q.Reader.All || user == q.Reader.User) && (q.Repo == "" || repo == q.Repo) {
			repos = append(repos, repo)
		}
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("store: activity: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var out []Event
	read := func(sql string, args ...any) error {
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return fmt.Errorf("store: activity: %w", err)
		}
		found, err := pgx.CollectRows(rows, scanEvent)
		if err != nil {
			return fmt.Errorf("store: activity: %w", err)
		}
		out = append(out, found...)
		return nil
	}
	since := utc(q.Since)

	// The first red of a phase that was open at since.
	if err := read(`
		SELECT `+eventColumns+` FROM unnest($1::text[]) r(repo)
		CROSS JOIN LATERAL (
			SELECT * FROM events f
			WHERE f.source = $2 AND f.item_repo IS NULL AND f.type = $3 AND starts_with(f.key, r.repo || '#0/')
				AND f.created_at < $5 AND f.position > coalesce((
					SELECT g.position FROM events g
					WHERE g.source = $2 AND g.item_repo IS NULL AND g.type = $4 AND starts_with(g.key, r.repo || '#0/')
						AND g.created_at < $5
					ORDER BY g.position DESC LIMIT 1), 0)
			ORDER BY f.position LIMIT 1
		) e`, repos, SourceGitHub, eventBaseRed, eventBaseGreen, since); err != nil {
		return nil, err
	}
	if err := read(`
		SELECT `+eventColumns+` FROM events e
		WHERE e.source = $1 AND e.item_repo IS NULL AND e.type IN ($2, $3) AND e.payload->>'repo' = ANY($4)
			AND e.created_at >= $5`, SourceGitHub, eventBaseRed, eventBaseGreen, repos, since); err != nil {
		return nil, err
	}
	// The last idle event before since, and those after it.
	if err := read(`
		(SELECT `+eventColumns+` FROM events e
			WHERE e.source = $1 AND e.item_repo IS NULL AND e.type IN ($2, $3) AND e.created_at < $4
			ORDER BY e.position DESC LIMIT 1)
		UNION ALL
		SELECT `+eventColumns+` FROM events e
			WHERE e.source = $1 AND e.item_repo IS NULL AND e.type IN ($2, $3) AND e.created_at >= $4`,
		SourceDispatcher, EventIdleStarted, EventIdleEnded, since); err != nil {
		return nil, err
	}
	// What waited at since still waits now or has changed its step since.
	if err := read(`
		WITH candidates AS (
			SELECT repo, number, kind FROM items
			WHERE kind = 'issue' AND step = 'handover' OR kind = $5 AND step = ANY($6)
			UNION
			SELECT item_repo, item_number, item_kind FROM events
			WHERE created_at >= $4 AND item_repo IS NOT NULL AND type = 'item.step_changed'
				AND (item_kind = $5 OR item_kind = 'issue' AND (payload->>'from' = 'handover' OR payload->>'to' = 'handover'))
		)
		SELECT `+eventColumns+` FROM candidates c
		JOIN items i ON i.repo = c.repo AND i.number = c.number AND i.kind = c.kind
		LEFT JOIN users u ON u.id = i.owner_user_id
		JOIN events e ON e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind
		WHERE `+itemVisible+` AND ($7 = '' OR i.repo = $7)
			AND `+withoutReplays(false, "i.repo", "i.number", "i.kind")+`
			AND (e.type = 'item.step_changed' OR i.kind = 'issue' AND e.type IN ($8, $9, $10))`,
		q.Reader.All, q.Reader.User, users, since, KindRelease, q.ReleaseWaits, q.Repo,
		EventItemAccepted, EventItemWithdrawn, EventItemClosed); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b Event) int { return int(a.Position - b.Position) })
	return out, nil
}
