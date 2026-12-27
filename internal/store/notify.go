// The messages to the owner (docs/watching.md#notifications): the cases there
// are to tell and which of them were told.

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// NotifyCase is one thing to tell the owner about an item.
type NotifyCase struct {
	Key     string
	Reason  string
	Item    ItemRef
	Created time.Time
	// Questions is that of a case of a collecting issue.
	Questions int
	// Branch is that of a case of a base.
	Branch string
}

// NotifyScan says what CollectNotifications looks for.
type NotifyScan struct {
	Now time.Time
	// HandoverSince leaves out older handovers, for example those of a time in
	// which no address was set.
	HandoverSince time.Time
	// SilentBefore makes a worker last seen before it silent; zero looks for
	// no silent worker.
	SilentBefore time.Time
	// The reason codes of the cases.
	Handover, Silent, Back string
	// ReleaseConflict is that of a release pull request whose conflict a person
	// has to look at, SyncStopped the type of the event that says so.
	ReleaseConflict, SyncStopped string
	// Refinement is that of a collecting issue of a refine run, RefineShown
	// the type of the event that says it was written.
	Refinement, RefineShown string
	// SecretScanning is that of new secret scanning alerts of a repository,
	// SecretsOpen the type of the event that records them. Its case has the
	// number 0: it is of no issue.
	SecretScanning, SecretsOpen string
	// Idle is that of an idle time (EventIdleStarted).
	Idle string
	// BaseRed and BaseGreen are the reasons of a red phase of a base and of its
	// end. A phase is told once it began at or before RedBefore and lasts;
	// its end only when its beginning was told.
	BaseRed, BaseGreen string
	RedBefore          time.Time
	// Reverted is that of a merge the dispatcher took back, RevertDone the
	// type of the event that says so; RevertAsks is that of a revert a person
	// has to go on with, RevertAsked its type.
	Reverted, RevertDone, RevertAsks, RevertAsked string
}

// CollectNotifications adds the new cases in one transaction, each once: the
// handovers since the last call, the workers that fell silent with a live
// lease or a job waiting for them, and those silent ones that are back. The
// first call starts at the end of the log.
func (s *Store) CollectNotifications(ctx context.Context, scan NotifyScan) error {
	now := utc(scan.Now)
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var end int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) FROM event_stream`).Scan(&end); err != nil {
			return err
		}
		var after int64
		err := tx.QueryRow(ctx, `SELECT stream_position FROM notify_position FOR UPDATE`).Scan(&after)
		if errors.Is(err, pgx.ErrNoRows) {
			after = end
		} else if err != nil {
			return err
		}
		if err := collectHandovers(ctx, tx, scan, after, end); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'conflict/' || e.position, $1, e.payload->>'repo', (e.payload->>'pull')::integer, $2
			FROM event_stream s JOIN events e ON e.position = s.event_position
			WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.source = $6 AND e.type = $7
			ORDER BY s.position
			ON CONFLICT (key) DO NOTHING`,
			scan.ReleaseConflict, now, after, end, utc(scan.HandoverSince), SourceDispatcher, scan.SyncStopped); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'refinement/' || e.position, $1, e.payload->>'repo', (e.payload->>'collecting')::integer, $2
			FROM event_stream s JOIN events e ON e.position = s.event_position
			WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.source = $6 AND e.type = $7
				AND e.payload->>'first' = 'true'
			ORDER BY s.position
			ON CONFLICT (key) DO NOTHING`,
			scan.Refinement, now, after, end, utc(scan.HandoverSince), SourceDispatcher, scan.RefineShown); err != nil {
			return err
		}
		if err := collectRecorded(ctx, tx, scan, after, end); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'basered/' || e.position, $1, e.payload->>'repo', 0, $2
			FROM events e
			WHERE e.source = $3 AND e.type = $4 AND e.item_repo IS NULL AND e.created_at <= $5
				AND NOT EXISTS (SELECT 1 FROM events g WHERE g.source = $3 AND g.type = $6 AND g.item_repo IS NULL
					AND g.payload->>'repo' = e.payload->>'repo' AND g.position > e.position)
			ORDER BY e.position
			ON CONFLICT (key) DO NOTHING`,
			scan.BaseRed, now, SourceGitHub, eventBaseRed, utc(scan.RedBefore), eventBaseGreen); err != nil {
			return err
		}
		// A case with a message was told.
		if _, err := tx.Exec(ctx, `
			WITH told AS MATERIALIZED (
				SELECT substr(key, length('basered/') + 1)::bigint AS position, repo
				FROM notify_cases WHERE key LIKE 'basered/%' AND message IS NOT NULL)
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'basegreen/' || t.position, $1, t.repo, 0, $2
			FROM told t
			WHERE EXISTS (SELECT 1 FROM events g WHERE g.source = $3 AND g.type = $4 AND g.item_repo IS NULL
				AND g.payload->>'repo' = t.repo AND g.position > t.position)
			ON CONFLICT (key) DO NOTHING`,
			scan.BaseGreen, now, SourceGitHub, eventBaseGreen); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_position (stream_position) VALUES ($1)
			ON CONFLICT (only_row) DO UPDATE SET stream_position = excluded.stream_position`, end); err != nil {
			return err
		}
		// The key holds when the worker was last seen, so one silence is one
		// case. The item is that of its lease, else of the oldest job that
		// waits for it, of issues only: a message links to an issue.
		if !scan.SilentBefore.IsZero() {
			if _, err := tx.Exec(ctx, `
				INSERT INTO notify_cases (key, reason, repo, number, worker_id, seen_at, created_at)
				SELECT 'silent/' || w.id || '/' || (extract(epoch FROM w.last_seen) * 1000000)::bigint,
					$1, i.repo, i.number, w.id, w.last_seen, $2
				FROM workers w
				JOIN users wu ON wu.id = w.user_id
				CROSS JOIN LATERAL (
					SELECT repo, number FROM (
						SELECT 0 AS rank, l.id, l.item_repo AS repo, l.item_number AS number
						FROM leases l WHERE l.worker_id = w.id AND l.released_at IS NULL AND l.item_kind = 'issue'
						UNION ALL
						SELECT 1, j.id, j.args->>'repo', (j.args->>'number')::integer
						FROM river_job j
						WHERE j.kind = $4 AND j.state = 'available' AND j.args->>'user' = wu.name
							AND `+jobItemKind+` = 'issue'
							AND `+repoGranted("w.user_id")+` AND `+needsMet("w.tags")+`
							AND `+harnessRegistered("w.harnesses")+`
					) c ORDER BY rank, id LIMIT 1
				) i
				WHERE w.revoked_at IS NULL AND w.last_seen < $3
				ON CONFLICT (key) DO NOTHING`,
				scan.Silent, now, utc(scan.SilentBefore), JobKind); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'back/' || substr(c.key, length('silent/') + 1), $1, c.repo, c.number, $2
			FROM notify_cases c JOIN workers w ON w.id = c.worker_id
			WHERE w.revoked_at IS NULL AND w.last_seen > c.seen_at
			ON CONFLICT (key) DO NOTHING`, scan.Back, now)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: collect notifications: %w", err)
	}
	return nil
}

// collectHandovers adds the cases of the items handed over between the
// positions; one of a replay run is told to nobody.
func collectHandovers(ctx context.Context, tx pgx.Tx, scan NotifyScan, after, end int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO notify_cases (key, reason, repo, number, created_at)
		SELECT 'handover/' || e.position, $1, e.item_repo, e.item_number, $2
		FROM event_stream s JOIN events e ON e.position = s.event_position
		WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.item_repo IS NOT NULL AND e.item_kind = 'issue'
			AND e.source = $6 AND e.type = 'tracker.write' AND e.payload->'action'->>'kind' = 'handover'
			AND NOT `+ofReplay("e.item_repo", "e.item_number")+`
		ORDER BY s.position
		ON CONFLICT (key) DO NOTHING`,
		scan.Handover, utc(scan.Now), after, end, utc(scan.HandoverSince), SourceDispatcher)
	return err
}

// collectRecorded adds the cases of what the dispatcher recorded between the
// positions: secret scanning alerts, reverts of a red base and idle times.
func collectRecorded(ctx context.Context, tx Tx, scan NotifyScan, after, end int64) error {
	now := utc(scan.Now)
	if _, err := tx.Exec(ctx, `
		INSERT INTO notify_cases (key, reason, repo, number, created_at)
		SELECT 'secrets/' || e.position, $1, e.payload->>'repo', 0, $2
		FROM event_stream s JOIN events e ON e.position = s.event_position
		WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.source = $6 AND e.type = $7
			AND e.payload->'new' > '0'::jsonb
		ORDER BY s.position
		ON CONFLICT (key) DO NOTHING`,
		scan.SecretScanning, now, after, end, utc(scan.HandoverSince), SourceDispatcher, scan.SecretsOpen); err != nil {
		return err
	}
	for _, told := range [][2]string{{scan.Reverted, scan.RevertDone}, {scan.RevertAsks, scan.RevertAsked}} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_cases (key, reason, repo, number, created_at)
			SELECT 'revert/' || e.position, $1, e.payload->>'repo', coalesce((e.payload->>'number')::integer, 0), $2
			FROM event_stream s JOIN events e ON e.position = s.event_position
			WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.source = $6 AND e.type = $7
			ORDER BY s.position
			ON CONFLICT (key) DO NOTHING`,
			told[0], now, after, end, utc(scan.HandoverSince), SourceDispatcher, told[1]); err != nil {
			return err
		}
	}
	// One message per idle time, and the next one only after a session: the
	// key names the last session before it.
	if _, err := tx.Exec(ctx, `
		INSERT INTO notify_cases (key, reason, repo, number, created_at)
		SELECT 'idle/' || (e.payload->>'session'), $1, e.payload->>'repo', (e.payload->>'number')::integer, $2
		FROM event_stream s JOIN events e ON e.position = s.event_position
		WHERE s.position > $3 AND s.position <= $4 AND e.created_at >= $5 AND e.source = $6 AND e.type = $7
			AND e.payload->>'repo' <> ''
		ORDER BY s.position
		ON CONFLICT (key) DO NOTHING`,
		scan.Idle, now, after, end, utc(scan.HandoverSince), SourceDispatcher, EventIdleStarted); err != nil {
		return err
	}
	return nil
}

// OpenNotifications returns the cases not yet told or dropped, the oldest
// first.
func (s *Store) OpenNotifications(ctx context.Context) ([]NotifyCase, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT c.key, c.reason, c.repo, c.number, c.created_at, coalesce((
			SELECT (e.payload->>'questions')::integer FROM events e
			WHERE e.position = CASE WHEN c.key LIKE 'refinement/%' THEN substr(c.key, length('refinement/') + 1)::bigint END), 0),
			coalesce((
			SELECT e.payload->>'branch' FROM events e
			WHERE e.position = CASE WHEN c.key LIKE 'basered/%' THEN substr(c.key, length('basered/') + 1)::bigint
				WHEN c.key LIKE 'basegreen/%' THEN substr(c.key, length('basegreen/') + 1)::bigint END), '')
		FROM notify_cases c WHERE c.done_at IS NULL ORDER BY c.created_at, c.key`)
	if err != nil {
		return nil, fmt.Errorf("store: open notifications: %w", err)
	}
	cases, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (NotifyCase, error) {
		var c NotifyCase
		err := row.Scan(&c.Key, &c.Reason, &c.Item.Repo, &c.Item.Number, &c.Created, &c.Questions, &c.Branch)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: open notifications: %w", err)
	}
	return cases, nil
}

// SentNotifications returns how many messages were sent after since and
// whether one of them was a summary.
func (s *Store) SentNotifications(ctx context.Context, since time.Time) (messages int, summary bool, err error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, `
		SELECT count(DISTINCT message), coalesce(bool_or(summary), false)
		FROM notify_cases WHERE done_at > $1 AND message IS NOT NULL`, utc(since)).Scan(&messages, &summary)
	if err != nil {
		return 0, false, fmt.Errorf("store: sent notifications: %w", err)
	}
	return messages, summary, nil
}

// NotificationsSent marks the cases as told by one message.
func (s *Store) NotificationsSent(ctx context.Context, keys []string, message string, summary bool, at time.Time) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := s.pool.Exec(ctx, `
		UPDATE notify_cases SET done_at = $2, message = $3, summary = $4 WHERE key = ANY($1)`,
		keys, utc(at), message, summary); err != nil {
		return fmt.Errorf("store: notifications sent: %w", err)
	}
	return nil
}

// DropNotifications ends the open cases made at or before createdBy without a
// message and returns them.
func (s *Store) DropNotifications(ctx context.Context, createdBy, at time.Time) ([]NotifyCase, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		UPDATE notify_cases SET done_at = $2 WHERE done_at IS NULL AND created_at <= $1
		RETURNING key, reason, repo, number, created_at`, utc(createdBy), utc(at))
	if err != nil {
		return nil, fmt.Errorf("store: drop notifications: %w", err)
	}
	cases, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (NotifyCase, error) {
		var c NotifyCase
		err := row.Scan(&c.Key, &c.Reason, &c.Item.Repo, &c.Item.Number, &c.Created)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: drop notifications: %w", err)
	}
	return cases, nil
}
