package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// SessionRecord is a lease with what its session reported.
type SessionRecord struct {
	Lease int64
	Job   int64
	Item  ItemRef
	// Worker is <user>/<worker>.
	Worker string
	Role   string
	// Tier is that of the job of the lease.
	Tier     string
	LeasedAt time.Time
	// ReleasedAt is nil while the lease is live. Expired says that it was
	// lost.
	ReleasedAt *time.Time
	Expired    bool
	// Outcome is empty until there is a result. The usage of a result that
	// was refused is reported as well: the session ran.
	Outcome protocol.Outcome
	Usage   *protocol.Usage
}

// WorkerRecord is a worker and the slots it registered last.
type WorkerRecord struct {
	// Worker is <user>/<worker>.
	Worker string
	Slots  int
	User   string
	// Revoked says that the worker may not sign in any more.
	Revoked bool
}

// ItemFlow is the flow and version an item is on.
type ItemFlow struct {
	Name    string
	Version int
}

// ReviewQuery names what Records reads for the findings of the reviews.
type ReviewQuery struct {
	// Review and Implement are the roles of the sessions that review and that
	// open the pull request.
	Review, Implement string
	// PullTypes are the types of the events that name the pull request of an
	// item in "pull".
	PullTypes []string
}

// ReviewEvent is an event of an item that was reviewed.
type ReviewEvent struct {
	Event
	// Role is that of the session of a job.result event, else empty.
	Role string
}

// JobRecord is a job of an item: when it was asked for, when a worker took it
// and when its lease ended.
type JobRecord struct {
	ID        int64
	Role      string
	CreatedAt time.Time
	// LeasedAt is nil when no worker took the job, ReleasedAt while its lease
	// is live or it has none.
	LeasedAt, ReleasedAt *time.Time
	// FinalizedAt is when the job ended, nil while it waits or runs.
	FinalizedAt *time.Time
}

// dispatcherRepoTypes are events.RedRepairReleased, RedRepairWithdrawn,
// TrainCreated, TrainPassed and TrainFailed, which are read with the repository events.
var dispatcherRepoTypes = []string{"red_repair.released", "red_repair.withdrawn", "train.created", "train.passed", "train.failed"}

// Records are what a report over a period reads, in one snapshot.
type Records struct {
	// Jobs are those of each issue with an event of the period, also from
	// before it: the leased ones first, by the time of the lease.
	Jobs map[ItemRef][]JobRecord
	// Sessions are the leases that were live at some time of the period, of
	// issues and tasks: a task takes a slot like any other. All else but
	// TaskEvents counts issues only.
	Sessions []SessionRecord
	Workers  []WorkerRecord
	// Flows are those of every stored issue as of now, also after the period.
	Flows map[ItemRef]ItemFlow
	// Events are those of the asked types of every item that was active in
	// the period, from its first event to the end of the period.
	Events []Event
	// Reviews are, of every issue with a review that gave a verdict in the
	// period, from its first event to the end of the period: the successful
	// results of its review and implement sessions and the events that name its
	// pull request.
	Reviews []ReviewEvent
	// Conflicts are the job.result events of the period, of issues and tasks,
	// whose result names files that conflicted.
	Conflicts []Event
	// Releases are those requested before the end of the period.
	Releases []ReleaseRecord
	// TaskEvents are the requests and step changes of every task that was
	// active in the period, from its first one to the end of the period.
	TaskEvents []Event
	// RepoEvents are those of the asked types of no item, from the first one
	// to the end of the period: they name their repository in "repo".
	RepoEvents []Event
	// Defects are the reports and withdrawals of bug issues up to now, also
	// after the period: a fault counts for the period its cause was merged in.
	Defects []Event
	// JobWaits are the reasons recorded for the Jobs, in the order of the log, and
	// WaitGaps the times in which the queue was not judged.
	JobWaits []JobWaiting
	WaitGaps []WaitGap
	// Idle are the events of the idle times of the instance, from the first
	// one to the end of the period.
	Idle []Event
	// CauseEvents are the events of the asked types of every item a bug issue
	// named as a cause, over all time.
	CauseEvents []Event
	// Counts are the events of the period by source and type, of all items and
	// of none.
	Counts []EventCount
	// RefusedLost are the results of the period that were refused because
	// their lease was lost.
	RefusedLost int
	// Waits are, for each session that started in the period and that an event
	// of GitHub caused, the time from that event, as it was read, to the lease.
	Waits []time.Duration
	// Calls are the call counts the dispatcher recorded from the start of the
	// period on that began before its end.
	Calls []Event
	// Readings are the quota windows the workers saw in the period.
	Readings []QuotaWindow
}

// ReleaseRecord is a release with its log as far as a report reads it.
type ReleaseRecord struct {
	Ref ItemRef
	// Owner is the user the release belongs to, empty when it names none.
	Owner string
	// State is that of now, also after the period.
	State json.RawMessage
	// Events are its requests and step changes to the end of the period.
	Events []Event
}

// EventCount counts the events of one source and type.
type EventCount struct {
	Source string `json:"source"`
	Type   string `json:"type"`
	Count  int    `json:"count"`
}

// QuotaWindow is what the workers read of one window of a quota of the login.
type QuotaWindow struct {
	// Quota is core or graphql.
	Quota string
	// Reset is when the window ends.
	Reset time.Time
	// Used is the greatest use read, Limit the greatest limit.
	Used, Limit int
	// Last is when the last reading of the window arrived.
	Last time.Time
}

// Records reads the sessions of a period and the events of the items that
// were active in it: that had a session, or an event of one of the types. The
// end is excluded; an empty repo means every repository. The events of no item
// are those of repoSource with one of repoTypes. A task was active when it had
// a session or an event of taskTypes, which also are the events read of a
// release.
func (s *Store) Records(ctx context.Context, since, until time.Time, repo string, types []string,
	repoSource string, repoTypes, taskTypes []string, reviews ReviewQuery) (Records, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var out Records
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, fmt.Errorf("store: records: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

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
		ORDER BY l.id`, since, until, repo, SourceDispatcher)
	if err != nil {
		return out, fmt.Errorf("store: records: sessions: %w", err)
	}
	out.Sessions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (SessionRecord, error) {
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
	if err != nil {
		return out, fmt.Errorf("store: records: sessions: %w", err)
	}

	// The first session of an item can have ended before the period.
	rows, err = tx.Query(ctx, `
		SELECT j.args->>'repo', (j.args->>'number')::integer, coalesce(j.args->'session'->>'role', ''),
			j.created_at, l.leased_at, l.released_at, j.finalized_at, j.id
		FROM river_job j LEFT JOIN leases l ON l.job_id = j.id
		WHERE j.kind = $5 AND `+jobItemKind+` = 'issue' AND coalesce(l.leased_at, j.created_at) < $2
			AND ($3 = '' OR j.args->>'repo' = $3) AND (j.args->>'repo', (j.args->>'number')::integer) IN (
				SELECT item_repo, item_number FROM events
				WHERE created_at >= $1 AND created_at < $2 AND type = ANY($4) AND item_repo IS NOT NULL AND item_kind = 'issue'
			)
		ORDER BY l.leased_at, j.id`, since, until, repo, types, JobKind)
	if err != nil {
		return out, fmt.Errorf("store: records: jobs: %w", err)
	}
	var item ItemRef
	var job JobRecord
	out.Jobs = map[ItemRef][]JobRecord{}
	var jobIDs []int64
	if _, err := pgx.ForEachRow(rows,
		[]any{&item.Repo, &item.Number, &job.Role, &job.CreatedAt, &job.LeasedAt, &job.ReleasedAt, &job.FinalizedAt, &job.ID},
		func() error {
			out.Jobs[item] = append(out.Jobs[item], job)
			jobIDs = append(jobIDs, job.ID)
			return nil
		}); err != nil {
		return out, fmt.Errorf("store: records: jobs: %w", err)
	}

	if out.JobWaits, out.WaitGaps, err = waitRecordsTx(ctx, tx, jobIDs, s.now()); err != nil {
		return out, fmt.Errorf("store: records: waits: %w", err)
	}

	rows, err = tx.Query(ctx, `SELECT u.name || '/' || w.name, w.slots, u.name, w.revoked_at IS NOT NULL FROM workers w JOIN users u ON u.id = w.user_id ORDER BY 1`)
	if err != nil {
		return out, fmt.Errorf("store: records: workers: %w", err)
	}
	if out.Workers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[WorkerRecord]); err != nil {
		return out, fmt.Errorf("store: records: workers: %w", err)
	}

	rows, err = tx.Query(ctx, `
		SELECT repo, number, flow_name, flow_version FROM items WHERE kind = 'issue' AND ($1 = '' OR repo = $1)`, repo)
	if err != nil {
		return out, fmt.Errorf("store: records: flows: %w", err)
	}
	var stored ItemRef
	var on ItemFlow
	out.Flows = map[ItemRef]ItemFlow{}
	if _, err := pgx.ForEachRow(rows, []any{&stored.Repo, &stored.Number, &on.Name, &on.Version}, func() error {
		out.Flows[stored] = on
		return nil
	}); err != nil {
		return out, fmt.Errorf("store: records: flows: %w", err)
	}

	rows, err = tx.Query(ctx, `
		WITH active AS (
			SELECT item_repo, item_number FROM leases
			WHERE leased_at < $2 AND (released_at IS NULL OR released_at >= $1) AND item_kind = 'issue'
			UNION
			SELECT item_repo, item_number FROM events
			WHERE created_at >= $1 AND created_at < $2 AND type = ANY($4) AND item_repo IS NOT NULL AND item_kind = 'issue'
		)
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at
		FROM events e JOIN active a ON a.item_repo = e.item_repo AND a.item_number = e.item_number
		WHERE e.item_kind = 'issue' AND e.created_at < $2 AND e.type = ANY($4) AND ($3 = '' OR e.item_repo = $3)
		ORDER BY e.position`, since, until, repo, types)
	if err != nil {
		return out, fmt.Errorf("store: records: events: %w", err)
	}
	if out.Events, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: events: %w", err)
	}
	rows, err = tx.Query(ctx, `
		WITH active AS (
			SELECT item_repo, item_number FROM leases
			WHERE leased_at < $2 AND (released_at IS NULL OR released_at >= $1) AND item_kind = 'task'
			UNION
			SELECT item_repo, item_number FROM events
			WHERE created_at >= $1 AND created_at < $2 AND source = $4 AND type = ANY($5) AND item_kind = 'task'
		)
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at
		FROM events e JOIN active a ON a.item_repo = e.item_repo AND a.item_number = e.item_number
		WHERE e.item_kind = 'task' AND e.created_at < $2 AND e.source = $4 AND e.type = ANY($5) AND ($3 = '' OR e.item_repo = $3)
		ORDER BY e.position`, since, until, repo, SourceDispatcher, taskTypes)
	if err != nil {
		return out, fmt.Errorf("store: records: task events: %w", err)
	}
	if out.TaskEvents, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: task events: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE (source = $3 AND type = ANY($4) OR source = $5 AND type = ANY($6)) AND item_repo IS NULL AND created_at < $1
			AND ($2 = '' OR payload->>'repo' = $2)
		ORDER BY position`, until, repo, repoSource, repoTypes, SourceDispatcher, dispatcherRepoTypes)
	if err != nil {
		return out, fmt.Errorf("store: records: repository events: %w", err)
	}
	if out.RepoEvents, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: repository events: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $2 AND type IN ($3, $4) AND item_repo IS NULL AND created_at < $1
		ORDER BY position`, until, SourceDispatcher, EventIdleStarted, EventIdleEnded)
	if err != nil {
		return out, fmt.Errorf("store: records: idle times: %w", err)
	}
	if out.Idle, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: idle times: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $2 AND type = ANY($3) AND item_repo IS NULL AND ($1 = '' OR payload->>'repo' = $1)
		ORDER BY position`, repo, SourceGitHub, []string{EventDefectReported, EventDefectWithdrawn})
	if err != nil {
		return out, fmt.Errorf("store: records: defects: %w", err)
	}
	if out.Defects, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: defects: %w", err)
	}
	rows, err = tx.Query(ctx, `
		WITH causes AS (
			SELECT DISTINCT payload->>'repo' AS repo, (payload->>'item')::bigint AS number
			FROM events
			WHERE source = $3 AND type = $4 AND payload ? 'item' AND ($1 = '' OR payload->>'repo' = $1)
		)
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at
		FROM events e JOIN causes c ON c.repo = e.item_repo AND c.number = e.item_number
		WHERE e.item_kind = 'issue' AND e.type = ANY($2)
		ORDER BY e.position`, repo, types, SourceGitHub, EventDefectReported)
	if err != nil {
		return out, fmt.Errorf("store: records: causes: %w", err)
	}
	if out.CauseEvents, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: causes: %w", err)
	}
	if out.Reviews, err = reviewEvents(ctx, tx, since, until, repo, reviews); err != nil {
		return out, fmt.Errorf("store: records: reviews: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $4 AND type = $5 AND created_at >= $1 AND created_at < $2 AND item_repo IS NOT NULL
			AND ($3 = '' OR item_repo = $3) AND payload->'result' ? 'conflict_files'
		ORDER BY position`, since, until, repo, SourceDispatcher, EventJobResult)
	if err != nil {
		return out, fmt.Errorf("store: records: conflicts: %w", err)
	}
	if out.Conflicts, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return out, fmt.Errorf("store: records: conflicts: %w", err)
	}
	if out.Releases, err = releaseRecords(ctx, tx, until, repo, taskTypes); err != nil {
		return out, fmt.Errorf("store: records: releases: %w", err)
	}
	if err := figures(ctx, tx, &out, since, until, repo); err != nil {
		return out, fmt.Errorf("store: records: %w", err)
	}
	return out, nil
}

// reviewEvents reads the events of Records.Reviews.
func reviewEvents(ctx context.Context, tx pgx.Tx, since, until time.Time, repo string, q ReviewQuery) ([]ReviewEvent, error) {
	rows, err := tx.Query(ctx, `
		WITH reviewed AS (
			SELECT DISTINCT e.item_repo, e.item_number
			FROM events e JOIN river_job j ON j.id = (e.payload->>'job')::bigint
			WHERE e.source = $4 AND e.type = $5 AND e.item_kind = 'issue' AND e.created_at >= $1 AND e.created_at < $2
				AND ($3 = '' OR e.item_repo = $3) AND e.payload->>'outcome' = $6
				AND e.payload->'result'->>'verdict' IS NOT NULL AND j.args->'session'->>'role' = $7
		)
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at,
			coalesce(j.args->'session'->>'role', '')
		FROM events e
		JOIN reviewed a ON a.item_repo = e.item_repo AND a.item_number = e.item_number
		LEFT JOIN river_job j ON e.type = $5 AND j.id = (e.payload->>'job')::bigint
		WHERE e.item_kind = 'issue' AND e.created_at < $2 AND (e.type = ANY($9) OR (e.source = $4 AND e.type = $5
			AND e.payload->>'outcome' = $6 AND j.args->'session'->>'role' IN ($7, $8)))
		ORDER BY e.position`, since, until, repo, SourceDispatcher, EventJobResult, protocol.OutcomeSucceeded,
		q.Review, q.Implement, q.PullTypes)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ReviewEvent, error) {
		var r ReviewEvent
		var err error
		r.Event, err = scanEvent(extraColumn{row, &r.Role})
		return r, err
	})
}

// extraColumn scans one column after those of an event.
type extraColumn struct {
	pgx.CollectableRow
	last any
}

func (e extraColumn) Scan(dest ...any) error { return e.CollectableRow.Scan(append(dest, e.last)...) }

// releaseRecords reads the releases with an event of one of the types before
// until.
func releaseRecords(ctx context.Context, tx pgx.Tx, until time.Time, repo string, types []string) ([]ReleaseRecord, error) {
	rows, err := tx.Query(ctx, `
		SELECT e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at
		FROM events e
		WHERE e.item_kind = $4 AND e.source = $3 AND e.type = ANY($5) AND e.created_at < $1 AND ($2 = '' OR e.item_repo = $2)
		ORDER BY e.item_repo, e.item_number, e.position`, until, repo, SourceDispatcher, KindRelease, types)
	if err != nil {
		return nil, err
	}
	events, err := pgx.CollectRows(rows, scanEvent)
	if err != nil {
		return nil, err
	}
	var out []ReleaseRecord
	for _, ev := range events {
		if len(out) == 0 || out[len(out)-1].Ref != *ev.Item {
			out = append(out, ReleaseRecord{Ref: *ev.Item})
		}
		out[len(out)-1].Events = append(out[len(out)-1].Events, ev)
	}
	for i, r := range out {
		var state []byte
		err := tx.QueryRow(ctx, `SELECT i.state, coalesce(u.name, '') FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE i.repo = $1 AND i.number = $2 AND i.kind = $3`,
			r.Ref.Repo, r.Ref.Number, KindRelease).Scan(&state, &out[i].Owner)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		out[i].State = state
	}
	return out, nil
}

// causeKey finds, in the key of an event of the dispatcher, the position of the
// event it follows from: the events of a flow, its requests to read or merge
// and their answers, and its claims name it. A timer does not: what it causes
// was waited for.
const causeKey = `^(?:(?:answer|merged|refused|failed)/)?(?:flow|read|merge|claim)/[^#]+#[0-9]+/([0-9]+)(?:/|$)`

// figures reads what a report counts over all events of a period.
func figures(ctx context.Context, tx pgx.Tx, out *Records, since, until time.Time, repo string) error {
	rows, err := tx.Query(ctx, `
		SELECT source, type, count(*) FROM events
		WHERE created_at >= $1 AND created_at < $2 AND item_kind = 'issue' AND ($3 = '' OR item_repo = $3 OR payload->>'repo' = $3)
		GROUP BY source, type
		ORDER BY source COLLATE "C", type COLLATE "C"`, since, until, repo)
	if err != nil {
		return fmt.Errorf("event counts: %w", err)
	}
	if out.Counts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[EventCount]); err != nil {
		return fmt.Errorf("event counts: %w", err)
	}

	err = tx.QueryRow(ctx, `
		SELECT count(*) FROM events e
		JOIN leases l ON l.id = (e.payload->>'lease')::bigint AND l.fencing_token = (e.payload->>'fencing_token')::bigint
			AND l.worker_id = (e.payload->>'worker_id')::bigint AND l.release = 'expired'
			AND EXISTS (SELECT 1 FROM events x WHERE x.source = $4 AND x.key = 'lease_lost/' || l.id)
		WHERE e.source = $4 AND e.type = $5 AND e.created_at >= $1 AND e.created_at < $2
			AND l.item_kind = 'issue' AND ($3 = '' OR l.item_repo = $3)`,
		since, until, repo, SourceDispatcher, EventJobResultRefused).Scan(&out.RefusedLost)
	if err != nil {
		return fmt.Errorf("refused results: %w", err)
	}

	// A chain of causes is followed back to the first event of GitHub.
	rows, err = tx.Query(ctx, `
		WITH RECURSIVE chain (lease, leased_at, position, depth) AS (
			SELECT l.id, l.leased_at, (j.args->>'cause')::bigint, 0
			FROM leases l JOIN river_job j ON j.id = l.job_id
			WHERE l.leased_at >= $1 AND l.leased_at < $2 AND l.item_kind = 'issue' AND ($3 = '' OR l.item_repo = $3)
			UNION ALL
			SELECT c.lease, c.leased_at, substring(e.key FROM $5)::bigint, c.depth + 1
			FROM chain c JOIN events e ON e.position = c.position
			WHERE e.source = $4 AND substring(e.key FROM $5) IS NOT NULL AND c.depth < 16
		)
		SELECT c.leased_at, e.created_at FROM chain c JOIN events e ON e.position = c.position
		WHERE e.source = 'github'
		ORDER BY c.lease`, since, until, repo, SourceDispatcher, causeKey)
	if err != nil {
		return fmt.Errorf("waits: %w", err)
	}
	out.Waits, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (time.Duration, error) {
		var leased, read time.Time
		err := row.Scan(&leased, &read)
		return leased.Sub(read), err
	})
	if err != nil {
		return fmt.Errorf("waits: %w", err)
	}

	// A record covers the time before it, so one after the period can hold
	// calls of it.
	rows, err = tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE source = $3 AND type = $4 AND created_at >= $1 AND (payload->>'since')::timestamptz < $2
		ORDER BY position`, since, until, SourceDispatcher, EventGitHubCalls)
	if err != nil {
		return fmt.Errorf("calls: %w", err)
	}
	if out.Calls, err = pgx.CollectRows(rows, scanEvent); err != nil {
		return fmt.Errorf("calls: %w", err)
	}

	// A quota nothing was used of has no window yet: GitHub then answers with
	// a reset that moves with each question.
	rows, err = tx.Query(ctx, `
		SELECT q.name, to_timestamp((e.payload->'partition'->q.name->>'reset')::bigint),
			max((e.payload->'partition'->q.name->>'used')::integer),
			max((e.payload->'partition'->q.name->>'limit')::integer), max(e.created_at)
		FROM events e CROSS JOIN (VALUES ('core'), ('graphql')) q(name)
		WHERE e.type = $3 AND starts_with(e.source, 'worker:') AND e.created_at >= $1 AND e.created_at < $2
			AND jsonb_typeof(e.payload->'partition'->q.name->'used') = 'number'
			AND jsonb_typeof(e.payload->'partition'->q.name->'limit') = 'number'
			AND jsonb_typeof(e.payload->'partition'->q.name->'reset') = 'number'
			AND (e.payload->'partition'->q.name->>'used')::numeric > 0
		GROUP BY 1, 2
		ORDER BY 1, 2`, since, until, EventQuota)
	if err != nil {
		return fmt.Errorf("quota: %w", err)
	}
	if out.Readings, err = pgx.CollectRows(rows, pgx.RowToStructByPos[QuotaWindow]); err != nil {
		return fmt.Errorf("quota: %w", err)
	}
	return nil
}
