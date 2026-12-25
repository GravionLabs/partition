package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// NotifyChannel is the channel AppendEvent notifies with the position of a
// new event once its transaction commits.
const NotifyChannel = "partition_events"

// SourceDispatcher is the source of the events the dispatcher writes itself.
const SourceDispatcher = "dispatcher"

// SourceGitHub and EventItemAccepted name the event of an acceptance, which the
// read side takes the title of an item from. Package events writes it.
const (
	SourceGitHub      = "github"
	EventItemAccepted = "item.accepted"
	// EventItemWithdrawn takes the acceptance before it back.
	EventItemWithdrawn = "item.withdrawn"
	// EventItemClosed says that the issue of an item is closed.
	EventItemClosed = "item.closed"
)

// EventDefectReported and EventDefectWithdrawn name the events of a bug issue,
// which a report reads over all time. Package events writes them.
const (
	EventDefectReported  = "defect.reported"
	EventDefectWithdrawn = "defect.withdrawn"
)

// WorkerSource is the source of the session events a worker delivers:
// worker:<user>/<worker>.
func WorkerSource(user, worker string) string { return "worker:" + user + "/" + worker }

// Types of the events the store writes itself.
const (
	EventJobLeased        = "job.leased"
	EventJobResult        = "job.result"
	EventJobResultRefused = "job.result_refused"
	EventJobLeaseLost     = "job.lease_lost"
	EventJobDropped       = "job.dropped"
)

// Types of the events that record versions, both of no item: every start of a
// dispatcher and every change of the version of a worker, to read figures
// against.
const (
	EventDispatcherStarted = "dispatcher.started"
	EventWorkerVersion     = "worker.version"
)

// DispatcherStart is the payload of EventDispatcherStarted.
type DispatcherStart struct {
	Version string `json:"version"`
	// ReleaseRepos are the repositories with a release section; partition
	// release start reads them.
	ReleaseRepos []string `json:"release_repos,omitempty"`
}

// Types of the events of a run of backup.command, both of no item. A run
// writes EventBackupStarted and, however it ends, EventBackupFinished with a
// BackupResult. Neither holds the command or its output.
const (
	EventBackupStarted  = "backup.started"
	EventBackupFinished = "backup.finished"
)

// Results of a backup, and why one failed other than by its command.
const (
	BackupDone        = "done"
	BackupFailed      = "failed"
	BackupTimedOut    = "timed_out"
	BackupInterrupted = "interrupted"
)

// BackupResult is the payload of EventBackupFinished.
type BackupResult struct {
	// Result is BackupDone or BackupFailed.
	Result string `json:"result"`
	// Why is BackupTimedOut or BackupInterrupted; empty otherwise.
	Why        string `json:"why,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

// Types of the events of a timer. The dispatcher appends EventTimerSet with
// the time ("at") and the key of its EventTimerFired ("fired_key") in the
// payload, and EventTimerFired with that key once the time has passed.
const (
	EventTimerSet   = "timer.set"
	EventTimerFired = "timer.fired"
)

// Types of the events that only measure: the quota a worker read during a
// session and the calls the dispatcher counted. They wake nobody, and no flow
// decides on them.
const (
	EventQuota       = "partition.quota"
	EventGitHubCalls = "github.calls"
)

// NewEvent is an event to append. Item is nil for an event of no item.
type NewEvent struct {
	Source  string
	Key     string
	Type    string
	Item    *ItemRef
	Payload json.RawMessage
}

// Event is a stored event.
type Event struct {
	Position int64
	Source   string
	Key      string
	Type     string
	Item     *ItemRef
	Payload  json.RawMessage
	Time     time.Time
}

// AppendEvent stores an event once. A second append with the same source and
// key stores nothing and returns the position of the first with duplicate
// true. A new event notifies NotifyChannel after the commit.
func (s *Store) AppendEvent(ctx context.Context, ev NewEvent) (position int64, duplicate bool, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		position, duplicate, err = s.appendEvent(ctx, tx, ev)
		return err
	})
	return position, duplicate, err
}

// AppendEventTx is AppendEvent in the caller's transaction. The notification
// goes out when the caller commits.
func (s *Store) AppendEventTx(ctx context.Context, tx Tx, ev NewEvent) (position int64, duplicate bool, err error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return s.appendEvent(ctx, tx, ev)
}

func (s *Store) appendEvent(ctx context.Context, tx pgx.Tx, ev NewEvent) (int64, bool, error) {
	if ev.Source == "" || ev.Key == "" || ev.Type == "" {
		return 0, false, errors.New("store: an event needs a source, a key and a type")
	}
	payload := ev.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) {
		return 0, false, errors.New("store: the payload of an event is not JSON")
	}
	var repo *string
	var number *int
	kind := KindIssue
	if ev.Item != nil {
		repo, number, kind = &ev.Item.Repo, &ev.Item.Number, ev.Item.Kind
	}
	// The one event that brings an item of a repository into the store.
	if ev.Source == SourceGitHub && ev.Type == EventItemAccepted && ev.Item != nil {
		if err := s.refuseRemoved(ctx, tx, ev.Item.Repo); err != nil {
			return 0, false, err
		}
	}
	var position int64
	err := tx.QueryRow(ctx, `
		INSERT INTO events (source, key, type, item_repo, item_number, item_kind, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (source, key) DO NOTHING
		RETURNING position`,
		ev.Source, ev.Key, ev.Type, repo, number, kind, []byte(payload), utc(s.now())).Scan(&position)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT position FROM events WHERE source = $1 AND key = $2`, ev.Source, ev.Key).Scan(&position)
		if err != nil {
			return 0, false, fmt.Errorf("store: event %s/%s: %w", ev.Source, ev.Key, err)
		}
		return position, true, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: append event: %w", err)
	}
	if ev.Type == EventQuota || ev.Type == EventGitHubCalls {
		return position, false, nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, strconv.FormatInt(position, 10)); err != nil {
		return 0, false, err
	}
	return position, false, nil
}

// LatestPerSubject reads the keys that start with <repo>#<n>/ and returns for
// each n the last event of the source among the types.
func (s *Store) LatestPerSubject(ctx context.Context, source, repo string, types ...string) (map[int]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	prefix := repo + "#"
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (subject) subject, position, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM (
			SELECT substring(substr(key, length($2::text) + 1) FROM '^([0-9]+)/') AS subject, *
			FROM events
			WHERE source = $1 AND starts_with(key, $2::text) AND type = ANY($3::text[])
		) e
		WHERE subject IS NOT NULL
		ORDER BY subject, position DESC`, source, prefix, types)
	if err != nil {
		return nil, fmt.Errorf("store: latest events: %w", err)
	}
	defer rows.Close()
	latest := map[int]Event{}
	for rows.Next() {
		var ev Event
		var subject string
		var itemRepo *string
		var number *int
		var kind Kind
		var payload []byte
		if err := rows.Scan(&subject, &ev.Position, &ev.Key, &ev.Type, &itemRepo, &number, &kind, &payload, &ev.Time); err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(subject)
		if err != nil {
			return nil, fmt.Errorf("store: key %q: %w", ev.Key, err)
		}
		if itemRepo != nil && number != nil {
			ev.Item = &ItemRef{Repo: *itemRepo, Number: *number, Kind: kind}
		}
		ev.Source, ev.Payload = source, payload
		latest[n] = ev
	}
	return latest, rows.Err()
}

// EventByKey returns the event of the source with the key, or nil.
func (s *Store) EventByKey(ctx context.Context, source, key string) (*Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events WHERE source = $1 AND key = $2`, source, key)
	if err != nil {
		return nil, fmt.Errorf("store: event %s/%s: %w", source, key, err)
	}
	events, err := pgx.CollectRows(rows, scanEvent)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}

// RepoEventsSince returns the events of no item of the source and type that
// were stored at since or later, in order.
func (s *Store) RepoEventsSince(ctx context.Context, source, typ string, since time.Time) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events WHERE source = $1 AND type = $2 AND item_repo IS NULL AND created_at >= $3
		ORDER BY position`, source, typ, utc(since))
	if err != nil {
		return nil, fmt.Errorf("store: repository events: %w", err)
	}
	return pgx.CollectRows(rows, scanEvent)
}

// DueTimers returns the EventTimerSet events of the dispatcher whose time is
// not after now and whose EventTimerFired is not in the log, in order. Its
// fixed key makes a fired timer one event, however often it is appended.
func (s *Store) DueTimers(ctx context.Context, now time.Time) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events t
		WHERE t.type = $1 AND t.source = $2 AND (t.payload->>'at')::timestamptz <= $3
			AND NOT EXISTS (SELECT 1 FROM events f WHERE f.source = $2 AND f.key = t.payload->>'fired_key')
		ORDER BY position`, EventTimerSet, SourceDispatcher, utc(now))
	if err != nil {
		return nil, fmt.Errorf("store: due timers: %w", err)
	}
	return pgx.CollectRows(rows, scanEvent)
}

// OpenRequests returns the items with an event of the type from the
// dispatcher that has no outcome yet: no event of the dispatcher whose key is
// one of the prefixes followed by the key of the request.
func (s *Store) OpenRequests(ctx context.Context, typ string, outcomePrefixes ...string) ([]ItemRef, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT r.item_repo, r.item_number, r.item_kind
		FROM events r
		WHERE r.type = $1 AND r.source = $2 AND r.item_repo IS NOT NULL
			AND NOT EXISTS (
				SELECT 1 FROM events o, unnest($3::text[]) AS p(prefix)
				WHERE o.source = $2 AND o.key = p.prefix || r.key)
		ORDER BY 1, 2`, typ, SourceDispatcher, outcomePrefixes)
	if err != nil {
		return nil, fmt.Errorf("store: open requests: %w", err)
	}
	return pgx.CollectRows(rows, scanRef)
}

// OpenWrites returns the items with an event of the type from the dispatcher
// whose action has the kind and that is not done: no event of the dispatcher
// whose key is the prefix followed by the key of the request.
func (s *Store) OpenWrites(ctx context.Context, typ, kind, donePrefix string) ([]ItemRef, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT r.item_repo, r.item_number, r.item_kind
		FROM events r
		WHERE r.type = $1 AND r.source = $2 AND r.item_repo IS NOT NULL
			AND r.payload->'action'->>'kind' = $3
			AND NOT EXISTS (SELECT 1 FROM events o WHERE o.source = $2 AND o.key = $4::text || r.key)
		ORDER BY 1, 2`, typ, SourceDispatcher, kind, donePrefix)
	if err != nil {
		return nil, fmt.Errorf("store: open writes: %w", err)
	}
	return pgx.CollectRows(rows, scanRef)
}

func scanRef(row pgx.CollectableRow) (ItemRef, error) {
	var ref ItemRef
	err := row.Scan(&ref.Repo, &ref.Number, &ref.Kind)
	return ref, err
}

// OpenRecords returns the events of the dispatcher of the type and of no item
// that have no outcome yet: no event of the dispatcher whose key is the prefix
// followed by theirs. In order.
func (s *Store) OpenRecords(ctx context.Context, typ, outcomePrefix string) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events r
		WHERE r.type = $1 AND r.source = $2 AND r.item_repo IS NULL
			AND NOT EXISTS (SELECT 1 FROM events o WHERE o.source = $2 AND o.key = $3::text || r.key)
		ORDER BY position`, typ, SourceDispatcher, outcomePrefix)
	if err != nil {
		return nil, fmt.Errorf("store: open records: %w", err)
	}
	return pgx.CollectRows(rows, scanEvent)
}

// EventsAfter returns the events of an item after a position, in order.
func (s *Store) EventsAfter(ctx context.Context, item ItemRef, position int64) ([]Event, error) {
	return s.eventsAfter(ctx, s.pool, item, position)
}

// EventsAfterTx is EventsAfter in the caller's transaction.
func (s *Store) EventsAfterTx(ctx context.Context, tx Tx, item ItemRef, position int64) ([]Event, error) {
	return s.eventsAfter(ctx, tx, item, position)
}

func (s *Store) eventsAfter(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, item ItemRef, position int64) ([]Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := q.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE item_repo = $1 AND item_number = $2 AND item_kind = $4 AND position > $3
		ORDER BY position`, item.Repo, item.Number, position, item.Kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanEvent)
}

// NextEventTx returns the first event of an item after a position in the
// caller's transaction, or nil.
func (s *Store) NextEventTx(ctx context.Context, tx Tx, item ItemRef, position int64) (*Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE item_repo = $1 AND item_number = $2 AND item_kind = $4 AND position > $3
		ORDER BY position LIMIT 1`, item.Repo, item.Number, position, item.Kind)
	if err != nil {
		return nil, err
	}
	events, err := pgx.CollectRows(rows, scanEvent)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}

// LastNamedTx returns the last event of the dispatcher among the types with the
// name in its payload, of any item of a repository, or nil. It takes a lock on
// the name in the repository until the caller's transaction ends, so what the
// caller appends for it is decided by one transaction at a time.
func (s *Store) LastNamedTx(ctx context.Context, tx Tx, repo, name string, types ...string) (*Event, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "name:"+repo+"/"+name); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT position, source, key, type, item_repo, item_number, item_kind, payload, created_at
		FROM events
		WHERE item_repo = $1 AND source = $2 AND type = ANY($3) AND payload->>'name' = $4
		ORDER BY position DESC LIMIT 1`, repo, SourceDispatcher, types, name)
	if err != nil {
		return nil, fmt.Errorf("store: last event of %q: %w", name, err)
	}
	events, err := pgx.CollectRows(rows, scanEvent)
	if err != nil || len(events) == 0 {
		return nil, err
	}
	return &events[0], nil
}

func scanEvent(row pgx.CollectableRow) (Event, error) {
	var ev Event
	var repo *string
	var number *int
	var kind Kind
	var payload []byte
	if err := row.Scan(&ev.Position, &ev.Source, &ev.Key, &ev.Type, &repo, &number, &kind, &payload, &ev.Time); err != nil {
		return Event{}, err
	}
	if repo != nil && number != nil {
		ev.Item = &ItemRef{Repo: *repo, Number: *number, Kind: kind}
	}
	ev.Payload = payload
	return ev, nil
}

// Listen waits for notifications of NotifyChannel on a connection of its own
// and calls wake once it listens and after each notification, until ctx ends
// or the connection fails. A caller sweeps as well: a notification sent while
// no one listened is lost.
func (s *Store) Listen(ctx context.Context, wake func()) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("store: listen: %w", err)
	}
	// The connection leaves the pool: it is in LISTEN state.
	pg := conn.Hijack()
	defer pg.Close(context.Background())
	if _, err := pg.Exec(ctx, "LISTEN "+NotifyChannel); err != nil {
		return fmt.Errorf("store: listen: %w", err)
	}
	wake()
	for {
		if _, err := pg.WaitForNotification(ctx); err != nil {
			return fmt.Errorf("store: listen: %w", err)
		}
		wake()
	}
}
