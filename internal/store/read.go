// The read side (amendment of ADR 0004, docs/read.md): the read token of a
// user, the state snapshot and the events in the order of their stream
// positions, each as far as the reader may see it.
//
// The state lists the tasks apart from the items (ADR 0006) and the releases
// (ADR 0008), and the items, the waiting jobs and the leases are those of issues
// only. No task is in the stream; the events of releases are.
//
// A change of a setting is in the stream for whom its scope is: that of a
// repository for its user, that of a worker for the worker's user, that of the
// instance only for a reader of all users.
//
// A user sees their own workers and items. The user of an item is the stored
// owner and, before it has one, the user of its repository, which the caller
// passes as repoUsers with repository names in lower case.
package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// readTokenPrefix marks a read token.
const readTokenPrefix = "ptr_"

// Reader is what a read token allows.
type Reader struct {
	UserID int64
	User   string
	// All lets the token read what belongs to every user.
	All bool
}

// CreateReadToken creates the read token of a user and returns it; it replaces
// an older one. Only its SHA-256 hash is stored.
func (s *Store) CreateReadToken(ctx context.Context, user string, all bool) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	token := readTokenPrefix + base64.RawURLEncoding.EncodeToString(secret)
	hash := hashToken(token)
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO read_tokens (user_id, token_hash, read_all)
		SELECT id, $2, $3 FROM users WHERE name = $1
		ON CONFLICT (user_id) DO UPDATE SET
			token_hash = excluded.token_hash, read_all = excluded.read_all, revoked_at = NULL`,
		user, hash[:], all)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", fmt.Errorf("user %q: %w", user, ErrNotFound)
	}
	return token, nil
}

// RevokeReadToken stops the read token of a user. Revoking twice is no error.
func (s *Store) RevokeReadToken(ctx context.Context, user string) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		UPDATE read_tokens t SET revoked_at = coalesce(t.revoked_at, $2)
		FROM users u WHERE u.id = t.user_id AND u.name = $1`, user, utc(s.now()))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("read token of user %q: %w", user, ErrNotFound)
	}
	return nil
}

// AuthenticateReader returns what a read token allows: ErrUnknownToken for a
// token that is no read token or was replaced, ErrRevokedToken for a revoked
// one and for one of a user who is switched off.
func (s *Store) AuthenticateReader(ctx context.Context, token string) (Reader, error) {
	hash := hashToken(token)
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var r Reader
	var revoked bool
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.name, t.read_all, t.revoked_at IS NOT NULL OR u.disabled_at IS NOT NULL
		FROM read_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = $1`, hash[:]).Scan(&r.UserID, &r.User, &r.All, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reader{}, ErrUnknownToken
	}
	if err != nil {
		return Reader{}, err
	}
	if revoked {
		return Reader{}, ErrRevokedToken
	}
	return r, nil
}

// State is a snapshot of what a reader sees, all read at one point.
type State struct {
	// Position is the last stream position the snapshot contains.
	Position    int64
	Workers     []WorkerState
	Items       []ItemState
	WaitingJobs []WaitingJob
	Leases      []LiveLease
	// Pauses are those of the instance and of the reader's repositories.
	Pauses Pauses
	// CostDay is nil without a limit for the cost of a day. Its Unknown are
	// those of the reader's repositories.
	CostDay *CostDay
	Tasks   []TaskState
	// Releases are the two newest of each repository, the newest of a
	// repository first: its open one, if any, and the last ended one are among
	// them.
	Releases []ReleaseRow
	// Priorities are those that are not normal, of the reader's repositories.
	Priorities []IssuePriority
	// RedBases are those of the reader's repositories, by repository.
	RedBases []RedBase
	// LastBackup is when the last good backup ended; nil when none is
	// recorded. It belongs to no repository: every reader gets it.
	LastBackup *time.Time
}

// RedBase is the base of a repository whose newest base event says it is red.
type RedBase struct {
	Repo, Branch, Commit string
	// Since is when the base was seen red.
	Since time.Time
	// URL is that of the first failed check; empty when it has none.
	URL string
}

// ReleaseRow is a release with its state as stored.
type ReleaseRow struct {
	Ref   ItemRef
	User  string
	Step  string
	State json.RawMessage
	// StepChangedAt is the time of the last change of its step; nil without
	// one. For an ended release it is when it ended.
	StepChangedAt *time.Time
}

// TaskState is a task with the session of it that waits or runs.
type TaskState struct {
	Ref  ItemRef
	User string
	Step string
	// Reason says why the task failed.
	Reason       string
	SessionsUsed int
	// OvertakenBy, DismissedBy and Settled are of a failed task only, see
	// readSettledTx.
	OvertakenBy int
	DismissedBy string
	Settled     string
	// Budget is that of the policy of the task; zero before it has one.
	Budget      int
	FlowName    string
	FlowVersion int
	// Waiting and Lease are nil without such a session.
	Waiting *WaitingJob
	Lease   *LiveLease
	// RequestedAt is nil without a request in the log, EndedAt for a task that
	// has not ended.
	RequestedAt, EndedAt *time.Time
	Wrote                []Written
}

// Written is an issue or pull request a task wrote.
type Written struct {
	// Type is "issue" or "pull".
	Type   string
	Number int
}

// WorkerState is a worker that is not revoked.
type WorkerState struct {
	id         int64
	User, Name string
	// UserDisabled says that the user of the worker is switched off.
	UserDisabled bool
	// Version is empty when the worker named none.
	Version string
	Tags    []string
	Slots   int
	Used    int
	// Limit is what holds below the maximum, by hand or by the schedule; nil
	// where the maximum counts.
	Limit *SlotLimit
	// Until is when what holds ends by itself; zero is never.
	Until    time.Time
	LastSeen *time.Time
	// AtLimit holds the accounts of the last pull whose limit is not over.
	AtLimit []protocol.Account
	// Applied is the revision of the settings the worker applies, nil when it
	// does not follow settings, and Revision the one that holds.
	Applied  *int64
	Revision int64
	MaxSlots int
	Refused  []protocol.RefusedSetting
	// KeptWorktrees and KeptBytes are those of the last registration, nil when
	// it named none.
	KeptWorktrees *int
	KeptBytes     *int64
	// Kept are those it named, in its order.
	Kept []KeptWorktree
}

// KeptWorktree is a kept worktree of a worker and the item of its lease.
type KeptWorktree struct {
	KeptLease
	// Item is nil when no lease of a worker of the same user is this one, or
	// the reader may not see its item.
	Item  *ItemRef
	Title string
	// Ended is protocol.EndedMerged, protocol.EndedClosed or empty.
	Ended string
}

// ItemState is an item the dispatcher has a state for.
type ItemState struct {
	Ref ItemRef
	// Title is that of the last acceptance; empty when it carried none.
	Title          string
	User           string
	Step           string
	HandoverReason string
	// HandoverCode is the code of that reason (flow.HandoverCodes); empty for a
	// handover recorded before there were codes.
	HandoverCode string
	// HandoverSince is when the item in the step handover was handed over; nil
	// for every other item.
	HandoverSince *time.Time
	// Inactive is one of the protocol.Inactive codes, or empty.
	Inactive     string
	SessionsUsed int
	// Budget is that of the policy of the item; zero before it has one.
	Budget      int
	Pull        int
	FlowName    string
	FlowVersion int
	// WaitsForRedBase says that the merge of the item waits for the red base
	// of its repository.
	WaitsForRedBase bool
}

// WaitingJob is a job no worker has taken.
type WaitingJob struct {
	JobID int64
	Item  ItemRef
	User  string
	Role  string
	Since time.Time
	Needs []string
	// Reason is one of the protocol.Wait codes.
	Reason string
	// Place is the turn of the job among those of its user a worker can take
	// once a slot is free, from 1; zero for a job that waits for another reason.
	Place int
	// Overlaps is the item in work, or at an earlier place, whose overlap put a
	// later job before this one; nil when none did or the reader may not see it.
	Overlaps *ItemRef
	// takeable says that a worker can take the job once it has a free slot.
	takeable bool
}

// Review is the verdict of one session of a role that reviews.
type Review struct {
	JobID  int64
	Time   time.Time
	Result protocol.VerdictResult
}

// itemVisible holds when the reader may see the item i, whose owner is u: with
// all ($1) or as its user ($2), by the map of repositories to users ($3).
const itemVisible = `($1 OR coalesce(u.name, $3::jsonb ->> lower(i.repo)) = $2)`

// SeesRepo says whether the reader sees what belongs to a repository and to no
// item: as its user, by the map of repositories to users, or because they see
// all.
func (r Reader) SeesRepo(repoUsers map[string]string, name string) bool {
	if r.All {
		return true
	}
	for repo, user := range repoUsers {
		if strings.EqualFold(repo, name) {
			return user == r.User
		}
	}
	return false
}

// VisibleItems returns the items the reader may see, by the rule of the state.
func (s *Store) VisibleItems(ctx context.Context, reader Reader, repoUsers map[string]string) (map[ItemRef]bool, error) {
	users, err := repoUsersJSON(repoUsers)
	if err != nil {
		return nil, err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT i.repo, i.number, i.kind FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
		WHERE i.kind = 'issue' AND `+itemVisible, reader.All, reader.User, users)
	if err != nil {
		return nil, fmt.Errorf("store: visible items: %w", err)
	}
	refs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ItemRef])
	if err != nil {
		return nil, fmt.Errorf("store: visible items: %w", err)
	}
	out := make(map[ItemRef]bool, len(refs))
	for _, ref := range refs {
		out[ref] = true
	}
	return out, nil
}

// Why an issue is in the intake: it is a proposal, or it has the accept label
// and the first check that fails.
const (
	IntakeProposal     = "proposal"
	IntakeSkipped      = "skip_label"
	IntakeNoMark       = "no_mark"
	IntakeMarkOutdated = "mark_outdated"
	IntakeBlocked      = "blocked"
	IntakeRequires     = "requires"
	IntakeKind         = "kind_refused"
)

// HeldIssue is an open issue with the accept label that is not accepted, as
// its last read found it.
type HeldIssue struct {
	Ref       ItemRef
	Title     string
	CreatedAt time.Time
	ReadAt    time.Time
	// Code is one of the Intake constants, never IntakeProposal.
	Code string
}

// UnreadableRepo is a repository whose last read by the reader of GitHub
// failed. It is kept in memory and no part of the store.
type UnreadableRepo struct {
	Repo string
	// Code is one of the protocol.Unreadable constants and Reason its sentence.
	Code, Reason string
	// Branch is the missing base branch, empty for another code.
	Branch string
	// Since is the first failure in a row.
	Since time.Time
}

// BlockedIssue is an issue with the accept label that only open blockers hold
// back, as the last read of GitHub found it. It is no item and no table holds
// it: the reader keeps it in memory.
type BlockedIssue struct {
	Ref   ItemRef
	Title string
	// Blockers are the open ones, each as owner/repo#n.
	Blockers []string
	ReadAt   time.Time
}

// LiveLease is a lease that is not released.
type LiveLease struct {
	JobID, LeaseID int64
	Item           ItemRef
	User, Worker   string
	Role           string
	Since          time.Time
	ExpiresAt      time.Time
}

// lastBackupTx returns when the last good backup ended, or nil. A failed one
// and a start without an end are none.
func lastBackupTx(ctx context.Context, tx pgx.Tx) (*time.Time, error) {
	// The type is written out, so that the partial index of it is used.
	var at time.Time
	err := tx.QueryRow(ctx, `
		SELECT created_at FROM events
		WHERE type = 'backup.finished' AND source = $1 AND item_repo IS NULL AND payload->>'result' = $2
		ORDER BY position DESC LIMIT 1`, SourceDispatcher, BackupDone).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("last backup: %w", err)
	}
	return &at, nil
}

// repoUsersJSON is the map of repositories to users as a query parameter.
func repoUsersJSON(repoUsers map[string]string) ([]byte, error) {
	lower := make(map[string]string, len(repoUsers))
	for repo, user := range repoUsers {
		lower[strings.ToLower(repo)] = user
	}
	return json.Marshal(lower)
}

// ReadState reads the snapshot in one read-only REPEATABLE READ transaction, so
// its parts and its position fit together. work tells which items are in work,
// as for a claim, so that the places of the waiting jobs are its order.
func (s *Store) ReadState(ctx context.Context, reader Reader, repoUsers map[string]string, work InWork) (State, error) {
	users, err := repoUsersJSON(repoUsers)
	if err != nil {
		return State{}, err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var state State
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) FROM event_stream`).Scan(&state.Position); err != nil {
			return err
		}
		now := utc(s.now())
		limits, err := slotLimitsTx(ctx, tx, now)
		if err != nil {
			return err
		}
		if state.LastBackup, err = lastBackupTx(ctx, tx); err != nil {
			return err
		}
		schedules, err := schedulesTx(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT u.name, w.name, w.tags, w.slots,
				(SELECT count(*) FROM leases l WHERE l.worker_id = w.id AND l.released_at IS NULL),
				w.last_seen, w.accounts_at_limit, w.version, w.id,
				w.applied_settings, coalesce(w.max_slots, 0), w.refused_settings, `+settingsRevision("u.name", "w.name")+`,
				u.disabled_at IS NOT NULL, w.kept_worktrees, w.kept_bytes
			FROM workers w JOIN users u ON u.id = w.user_id
			WHERE w.revoked_at IS NULL AND ($1 OR w.user_id = $2)
			ORDER BY u.name, w.name`, reader.All, reader.UserID)
		if err != nil {
			return err
		}
		state.Workers, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (WorkerState, error) {
			var w WorkerState
			var raw, refused []byte
			if err := row.Scan(&w.User, &w.Name, &w.Tags, &w.Slots, &w.Used, &w.LastSeen, &raw, &w.Version, &w.id,
				&w.Applied, &w.MaxSlots, &refused, &w.Revision, &w.UserDisabled,
				&w.KeptWorktrees, &w.KeptBytes); err != nil {
				return w, err
			}
			if refused != nil {
				if err := json.Unmarshal(refused, &w.Refused); err != nil {
					return w, fmt.Errorf("worker %s: %w", w.Name, err)
				}
			}
			schedule := schedules[WorkerName{w.User, w.Name}]
			w.Limit = holding(schedule, limits[w.id], now)
			w.Until = holdsUntil(schedule, w.Limit, w.Slots, now)
			var err error
			if w.AtLimit, err = stillAtLimit(raw, now); err != nil {
				return w, fmt.Errorf("worker %s: %w", w.Name, err)
			}
			return w, nil
		})
		if err != nil {
			return err
		}

		if err := readKeptTx(ctx, tx, reader, users, state.Workers); err != nil {
			return err
		}

		// The reason and its code are those of the last handover write of the item,
		// and the time of that write is since when an item in the step handover is
		// handed over.
		rows, err = tx.Query(ctx, `
			SELECT i.repo, i.number, coalesce(u.name, $3::jsonb ->> lower(i.repo), ''), i.step,
				coalesce(h.reason, ''), coalesce(h.code, ''),
				CASE WHEN i.step = 'handover' THEN h.created_at END,
				i.sessions_used,
				CASE WHEN jsonb_typeof(i.policy->'budget') = 'number' THEN (i.policy->>'budget')::bigint ELSE 0 END,
				CASE WHEN jsonb_typeof(i.state->'pull') = 'number' THEN (i.state->>'pull')::bigint ELSE 0 END,
				i.flow_name, i.flow_version,
				coalesce((SELECT e.payload->>'title' FROM events e
					WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $5 AND e.type = $6
					ORDER BY e.position DESC LIMIT 1), ''),
				CASE
					WHEN i.step = 'merged' THEN ''
					WHEN $3::jsonb <> '{}' AND NOT $3::jsonb ? lower(i.repo) THEN $8
					WHEN i.step = 'closed' THEN $9
					WHEN i.step = 'handover' AND (SELECT e.type FROM events e
						WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $5 AND e.type IN ($6, $10)
						ORDER BY e.position DESC LIMIT 1) = $10 THEN $9
					WHEN i.step = 'new' AND (SELECT e.type FROM events e
						WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $5 AND e.type IN ($6, $7)
						ORDER BY e.position DESC LIMIT 1) = $7 THEN $9
					ELSE ''
				END,
				-- The flow keeps this deadline as long as the merge waits for a red base.
				coalesce(i.step = 'merge' AND i.state ? 'base_deadline', false)
			FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
				LEFT JOIN LATERAL (SELECT e.payload->'action'->>'reason' AS reason,
						e.payload->'action'->>'code' AS code, e.created_at
					FROM events e
					WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $4
						AND e.type = 'tracker.write' AND e.payload->'action'->>'kind' = 'handover'
					ORDER BY e.position DESC LIMIT 1) h ON true
			WHERE i.kind = 'issue' AND `+itemVisible+`
			ORDER BY i.repo, i.number`, reader.All, reader.User, users, SourceDispatcher, SourceGitHub, EventItemAccepted,
			EventItemWithdrawn, protocol.InactiveRepo, protocol.InactiveWithdrawn,
			EventItemClosed)
		if err != nil {
			return err
		}
		state.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ItemState, error) {
			var i ItemState
			err := row.Scan(&i.Ref.Repo, &i.Ref.Number, &i.User, &i.Step, &i.HandoverReason, &i.HandoverCode, &i.HandoverSince,
				&i.SessionsUsed, &i.Budget, &i.Pull, &i.FlowName, &i.FlowVersion, &i.Title, &i.Inactive,
				&i.WaitsForRedBase)
			return i, err
		})
		if err != nil {
			return err
		}

		rows, err = tx.Query(ctx, `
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
			return err
		}
		state.WaitingJobs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitingJob, error) {
			var j WaitingJob
			err := row.Scan(&j.JobID, &j.Item.Repo, &j.Item.Number, &j.User, &j.Role, &j.Since, &j.Needs)
			return j, err
		})
		if err != nil {
			return err
		}
		pauses, err := pausesTx(ctx, tx)
		if err != nil {
			return err
		}
		day, err := s.costDayTx(ctx, tx, now)
		if err != nil {
			return err
		}
		costReached := day != nil && day.Reached()
		queue, err := s.queueTx(ctx, tx, work, pauses, costReached, now)
		if err != nil {
			return err
		}
		for i := range state.WaitingJobs {
			state.WaitingJobs[i].judge(queue)
		}
		// hidden says that a repository is none of the reader's.
		hidden := func(name string) bool { return !reader.SeesRepo(repoUsers, name) }
		state.Pauses = slices.DeleteFunc(slices.Clone(pauses), func(p Pause) bool { return p.Repo != "" && hidden(p.Repo) })
		if day != nil {
			day.Unknown = slices.DeleteFunc(day.Unknown, func(u UncostedSession) bool { return hidden(u.Repo) })
		}
		state.CostDay = day
		priorities, err := prioritiesTx(ctx, tx)
		if err != nil {
			return err
		}
		state.Priorities = slices.DeleteFunc(priorities, func(p IssuePriority) bool { return hidden(p.Ref.Repo) })
		for i, p := range state.Priorities {
			if p.RaisedBy != nil && hidden(p.RaisedBy.Repo) {
				state.Priorities[i].RaisedBy = nil
			}
		}

		rows, err = tx.Query(ctx, `
			SELECT l.job_id, l.id, l.item_repo, l.item_number, wu.name, w.name,
				j.args->'session'->>'role', l.leased_at, l.expires_at
			FROM leases l
			JOIN river_job j ON j.id = l.job_id
			JOIN workers w ON w.id = l.worker_id
			JOIN users wu ON wu.id = w.user_id
			LEFT JOIN items i ON i.repo = l.item_repo AND i.number = l.item_number AND i.kind = l.item_kind
			LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE l.released_at IS NULL AND l.item_kind = 'issue'
				AND ($1 OR (wu.name = $2 AND coalesce(u.name, $3::jsonb ->> lower(l.item_repo)) = $2))
			ORDER BY l.id`, reader.All, reader.User, users)
		if err != nil {
			return err
		}
		state.Leases, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (LiveLease, error) {
			var l LiveLease
			err := row.Scan(&l.JobID, &l.LeaseID, &l.Item.Repo, &l.Item.Number, &l.User, &l.Worker,
				&l.Role, &l.Since, &l.ExpiresAt)
			return l, err
		})
		if err != nil {
			return err
		}
		state.Tasks, err = s.readTasksTx(ctx, tx, reader, users, queue)
		if err != nil {
			return err
		}
		hideUnseenOverlaps(&state)
		state.RedBases, err = readRedBasesTx(ctx, tx, reader, repoUsers)
		if err != nil {
			return err
		}
		markRedBaseWaits(&state)
		state.Releases, err = readReleasesTx(ctx, tx, reader, users)
		return err
	})
	if err != nil {
		return State{}, fmt.Errorf("store: read state: %w", err)
	}
	return state, nil
}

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
			coalesce(x.title, ''), coalesce(x.ended, '')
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
	_, err = pgx.ForEachRow(rows, []any{&id, &k.JobID, &k.LeaseID, &item.Repo, &item.Number, &item.Kind, &k.Title, &k.Ended}, func() error {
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

// The type of the event of a merge taken back, events.ItemReverted: that
// package imports this one.
const eventItemReverted = "item.reverted"

// The types of the events of a base, events.BaseRed and events.BaseGreen: that
// package imports this one.
const (
	eventBaseRed   = "base.red"
	eventBaseGreen = "base.green"
)

// readRedBasesTx reads which bases of the reader's repositories are red: the
// newest base event of each says it, as LatestPerSubject finds it at subject 0.
func readRedBasesTx(ctx context.Context, tx pgx.Tx, reader Reader, repoUsers map[string]string) ([]RedBase, error) {
	var repos []string
	for repo, user := range repoUsers {
		if reader.All || user == reader.User {
			repos = append(repos, repo)
		}
	}
	slices.Sort(repos)
	rows, err := tx.Query(ctx, `
		SELECT r.repo, e.payload->>'branch', e.payload->>'commit', e.created_at,
			coalesce(e.payload->'failed_checks'->0->>'url', '')
		FROM unnest($1::text[]) WITH ORDINALITY r(repo, nth)
		CROSS JOIN LATERAL (
			SELECT type, payload, created_at FROM events
			WHERE source = $2 AND item_repo IS NULL AND type IN ($3, $4) AND starts_with(key, r.repo || '#0/')
			ORDER BY position DESC LIMIT 1
		) e
		WHERE e.type = $3
		ORDER BY r.nth`, repos, SourceGitHub, eventBaseRed, eventBaseGreen)
	if err != nil {
		return nil, fmt.Errorf("red bases: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RedBase])
}

// markRedBaseWaits keeps the wait of an item only while the base of its
// repository is red: after base.green the merge is asked for again later.
func markRedBaseWaits(state *State) {
	for n := range state.Items {
		i := &state.Items[n]
		i.WaitsForRedBase = i.WaitsForRedBase && i.Inactive == "" &&
			slices.ContainsFunc(state.RedBases, func(b RedBase) bool { return strings.EqualFold(b.Repo, i.Ref.Repo) })
	}
}

// hideUnseenOverlaps leaves out the name of an overlapped item the reader may
// not see: every issue it may see is among the items of the state.
func hideUnseenOverlaps(state *State) {
	seen := make(map[ItemRef]bool, len(state.Items))
	for _, i := range state.Items {
		seen[i.Ref] = true
	}
	hide := func(j *WaitingJob) {
		if j != nil && j.Overlaps != nil && !seen[*j.Overlaps] {
			j.Overlaps = nil
		}
	}
	for i := range state.WaitingJobs {
		hide(&state.WaitingJobs[i])
	}
	for _, t := range state.Tasks {
		hide(t.Waiting)
	}
}

// readReleasesTx reads the releases the reader may see, by the rules of the
// items. Numbers grow with each start of a repository and only one release of it
// is open, so two of each are enough.
func readReleasesTx(ctx context.Context, tx pgx.Tx, reader Reader, users []byte) ([]ReleaseRow, error) {
	rows, err := tx.Query(ctx, `
		SELECT repo, number, kind, user_name, step, state,
			(SELECT e.created_at FROM events e
				WHERE e.item_repo = r.repo AND e.item_number = r.number AND e.item_kind = r.kind AND e.source = $5
					AND e.type = 'item.step_changed'
				ORDER BY e.position DESC LIMIT 1)
		FROM (
			SELECT i.repo, i.number, i.kind, coalesce(u.name, $3::jsonb ->> lower(i.repo), '') AS user_name, i.step, i.state,
				row_number() OVER (PARTITION BY lower(i.repo) ORDER BY i.number DESC) AS nth
			FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE i.kind = $4 AND `+itemVisible+`
		) r
		WHERE nth <= 2
		ORDER BY lower(repo), number DESC`, reader.All, reader.User, users, KindRelease, SourceDispatcher)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ReleaseRow, error) {
		var r ReleaseRow
		var state []byte
		err := row.Scan(&r.Ref.Repo, &r.Ref.Number, &r.Ref.Kind, &r.User, &r.Step, &state, &r.StepChangedAt)
		r.State = state
		return r, err
	})
}

// readTasksTx reads the tasks the reader may see, by the rules of the items.
func (s *Store) readTasksTx(ctx context.Context, tx pgx.Tx, reader Reader, users []byte, queue map[int64]WaitingJob) ([]TaskState, error) {
	rows, err := tx.Query(ctx, `
		SELECT i.repo, i.number, i.kind, coalesce(u.name, $3::jsonb ->> lower(i.repo), ''), i.step,
			coalesce((SELECT e.payload->>'reason' FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $4
					AND e.type = 'item.step_changed'
				ORDER BY e.position DESC LIMIT 1), ''),
			i.sessions_used,
			CASE WHEN jsonb_typeof(i.policy->'budget') = 'number' THEN (i.policy->>'budget')::bigint ELSE 0 END,
			i.flow_name, i.flow_version,
			(SELECT e.created_at FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $4
					AND e.type = 'task.requested'
				ORDER BY e.position LIMIT 1),
			CASE WHEN i.step IN ('done', 'failed', 'dropped') THEN (SELECT e.created_at FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $4
					AND e.type = 'item.step_changed'
				ORDER BY e.position DESC LIMIT 1) END
		FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
		WHERE i.kind = 'task' AND `+itemVisible+`
		ORDER BY i.number`, reader.All, reader.User, users, SourceDispatcher)
	if err != nil {
		return nil, err
	}
	tasks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (TaskState, error) {
		var t TaskState
		err := row.Scan(&t.Ref.Repo, &t.Ref.Number, &t.Ref.Kind, &t.User, &t.Step, &t.Reason, &t.SessionsUsed,
			&t.Budget, &t.FlowName, &t.FlowVersion, &t.RequestedAt, &t.EndedAt)
		return t, err
	})
	if err != nil || len(tasks) == 0 {
		return tasks, err
	}
	byNumber := map[int]*TaskState{}
	for i := range tasks {
		byNumber[tasks[i].Ref.Number] = &tasks[i]
	}

	if err := readSettledTx(ctx, tx, byNumber); err != nil {
		return nil, err
	}
	if err := readWrittenTx(ctx, tx, byNumber); err != nil {
		return nil, err
	}

	// A session is shown to whom an item's session would be shown.
	rows, err = tx.Query(ctx, `
		SELECT j.id, j.args->>'repo', (j.args->>'number')::integer, j.args->>'user', j.args->'session'->>'role', j.created_at,
			ARRAY(SELECT jsonb_array_elements_text(j.args->'needs'))
		FROM river_job j
		WHERE j.kind = $3 AND j.state = 'available' AND `+jobItemKind+` = 'task' AND ($1 OR j.args->>'user' = $2)
		ORDER BY j.id`, reader.All, reader.User, JobKind)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitingJob, error) {
		j := WaitingJob{Item: ItemRef{Kind: KindTask}}
		err := row.Scan(&j.JobID, &j.Item.Repo, &j.Item.Number, &j.User, &j.Role, &j.Since, &j.Needs)
		return j, err
	})
	if err != nil {
		return nil, err
	}
	for i, job := range jobs {
		jobs[i].judge(queue)
		if t := byNumber[job.Item.Number]; t != nil {
			t.Waiting = &jobs[i]
		}
	}

	rows, err = tx.Query(ctx, `
		SELECT l.job_id, l.id, l.item_number, wu.name, w.name, j.args->'session'->>'role', l.leased_at, l.expires_at
		FROM leases l
		JOIN river_job j ON j.id = l.job_id
		JOIN workers w ON w.id = l.worker_id
		JOIN users wu ON wu.id = w.user_id
		WHERE l.released_at IS NULL AND l.item_kind = 'task' AND ($1 OR wu.name = $2)
		ORDER BY l.id`, reader.All, reader.User)
	if err != nil {
		return nil, err
	}
	leases, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LiveLease, error) {
		l := LiveLease{Item: ItemRef{Kind: KindTask}}
		err := row.Scan(&l.JobID, &l.LeaseID, &l.Item.Number, &l.User, &l.Worker, &l.Role, &l.Since, &l.ExpiresAt)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	for i, lease := range leases {
		if t := byNumber[lease.Item.Number]; t != nil {
			t.Lease = &leases[i]
		}
	}
	return tasks, nil
}

// readWrittenTx adds to the tasks, by their number, the issues and pull
// requests the log names as written by them (docs/read.md, "Tasks"). All are of
// the repository of their task, so who sees the task sees them. A plan, refine
// or candidate task that is not done wrote nothing.
func readWrittenTx(ctx context.Context, tx pgx.Tx, tasks map[int]*TaskState) error {
	numbers := slices.Collect(maps.Keys(tasks))
	// Task numbers are one sequence, so a number names one task.
	rows, err := tx.Query(ctx, `
		WITH t AS (SELECT repo, kind, number, step, flow_name FROM items WHERE kind = 'task' AND number = ANY($1))
		SELECT t.number, 'issue' AS type, (e.payload->>'issue')::integer AS written
		FROM events e JOIN t ON t.number = substring(e.payload->>'entry' from '^task-([0-9]+)/')::integer
			AND lower(t.repo) = lower(e.payload->>'repo')
		WHERE e.source = $2 AND e.type = 'proposal.written'
		UNION
		SELECT t.number, 'issue', (e.payload->'plan'->>'issue')::integer
		FROM events e JOIN t ON t.number = (e.payload->'task'->>'Number')::integer
			AND lower(t.repo) = lower(e.payload->'task'->>'Repo')
		WHERE e.source = $2 AND e.type = 'plan.started' AND t.step = 'done'
		UNION
		SELECT t.number, 'issue', (e.payload->>'issue')::integer
		FROM events e JOIN t ON lower(e.payload->>'task') = lower(t.repo) || '#task-' || t.number
		WHERE e.source = $2 AND e.type = 'refine.ended' AND t.step = 'done'
		UNION
		SELECT t.number, 'pull', (e.payload->'result'->>'number')::integer
		FROM t JOIN events e ON e.item_repo = t.repo AND e.item_kind = t.kind AND e.item_number = t.number
		WHERE t.flow_name = 'sync' AND e.type = $3 AND e.payload->>'outcome' = 'succeeded'
			AND jsonb_typeof(e.payload->'result'->'number') = 'number'
		UNION
		SELECT t.number, 'issue', (f.payload->>'issue')::integer
		FROM t
		JOIN events r ON r.item_repo = t.repo AND r.item_kind = t.kind AND r.item_number = t.number
			AND r.source = $2 AND r.type = 'task.requested'
		-- The cause of a test is release-<release>/<candidate>/<attempt>.
		JOIN events f ON f.item_repo = t.repo AND f.item_kind = 'release'
			AND f.item_number = substring(r.payload->>'cause' from '^release-([0-9]+)/')::integer
			AND f.payload->>'candidate' = split_part(r.payload->>'cause', '/', 2)
		WHERE t.flow_name = 'candidate' AND t.step = 'done' AND f.source = $2 AND f.type = 'release.fault_recorded'
		ORDER BY 1, 2, 3`, numbers, SourceDispatcher, EventJobResult)
	if err != nil {
		return err
	}
	var number int
	var typ string
	// Nil for a record that names none.
	var written *int
	_, err = pgx.ForEachRow(rows, []any{&number, &typ, &written}, func() error {
		if t := tasks[number]; t != nil && written != nil && *written > 0 {
			t.Wrote = append(t.Wrote, Written{Type: typ, Number: *written})
		}
		return nil
	})
	return err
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
			// Evidence may have any shape: what cannot be read is left out.
			var result struct {
				Verdict  string             `json:"verdict"`
				Commit   string             `json:"commit"`
				Findings []protocol.Finding `json:"findings"`
				Evidence json.RawMessage    `json:"evidence"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				return r, fmt.Errorf("result of job %d: %w", r.JobID, err)
			}
			r.Result = protocol.VerdictResult{Verdict: result.Verdict, Commit: result.Commit, Findings: result.Findings,
				Evidence: readEvidence(result.Evidence)}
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

// StreamEnd returns the last stream position, 0 for an empty log.
func (s *Store) StreamEnd(ctx context.Context) (int64, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var end int64
	if err := s.pool.QueryRow(ctx, `SELECT coalesce(max(position), 0) FROM event_stream`).Scan(&end); err != nil {
		return 0, fmt.Errorf("store: stream end: %w", err)
	}
	return end, nil
}

// StreamEvent is an event at its stream position. Event.Position is the
// position in the log, which stays inside the dispatcher.
type StreamEvent struct {
	Stream int64
	Event
	// WorkerUser and Worker name the worker of a session event; empty for any
	// other.
	WorkerUser, Worker string
	// Lease and Job are those a session event was sent under; zero for any
	// other.
	Lease, Job int64
	// Role is the role of the session of a job.leased event.
	Role string
}

// ReadStream returns up to limit events the reader may see after a stream
// position, in the order of the positions, and the position to go on from: that
// of the last event when the batch is full, else the end of the stream, so
// events the reader may not see are not looked at again. The rows are read
// before it returns; no transaction or connection stays open.
func (s *Store) ReadStream(ctx context.Context, reader Reader, repoUsers map[string]string, after int64, limit int) ([]StreamEvent, int64, error) {
	// Every position up to the end is committed: they become visible in order.
	end, err := s.StreamEnd(ctx)
	if err != nil || end <= after {
		return nil, after, err
	}
	return s.readEvents(ctx, reader, repoUsers, nil, after, end, limit)
}

// ItemVisible checks that the reader may see the item: ErrNotFound for one it
// may not see, as for one that does not exist.
func (s *Store) ItemVisible(ctx context.Context, reader Reader, repoUsers map[string]string, item ItemRef) error {
	users, err := repoUsersJSON(repoUsers)
	if err != nil {
		return err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var visible bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE i.repo = $4 AND i.number = $5 AND i.kind = $6 AND `+itemVisible+`)`,
		reader.All, reader.User, users, item.Repo, item.Number, item.Kind).Scan(&visible); err != nil {
		return fmt.Errorf("store: item %s: %w", item, err)
	}
	if !visible {
		return fmt.Errorf("item %s: %w", item, ErrNotFound)
	}
	return nil
}

// ReadItemEvents is ReadStream for the events of one item, up to the position
// end, which the caller took from StreamEnd. The position it returns is the one
// to go on from, for the next part and for the stream.
func (s *Store) ReadItemEvents(ctx context.Context, reader Reader, repoUsers map[string]string, item ItemRef, after, end int64, limit int) ([]StreamEvent, int64, error) {
	if end <= after {
		return nil, after, nil
	}
	return s.readEvents(ctx, reader, repoUsers, &item, after, end, limit)
}

func (s *Store) readEvents(ctx context.Context, reader Reader, repoUsers map[string]string, item *ItemRef, after, end int64, limit int) ([]StreamEvent, int64, error) {
	users, err := repoUsersJSON(repoUsers)
	if err != nil {
		return nil, after, err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var itemRepo *string
	var itemNumber *int
	// Without an item the events of tasks are left out and those of releases
	// are in.
	kind := KindIssue
	if item != nil {
		itemRepo, itemNumber, kind = &item.Repo, &item.Number, item.Kind
	}
	// A reader without All sees no event without an item, none of an item of
	// another user and none that names a worker of another user: the worker of
	// a session event, of a lease taken, lost or refused. Of the events without
	// an item it sees the changes of settings of its repositories and workers.
	rows, err := s.pool.Query(ctx, `
		SELECT s.position, e.position, e.source, e.key, e.type, e.item_repo, e.item_number, e.item_kind, e.payload, e.created_at,
			coalesce(wu.name, ''), coalesce(w.name, ''), coalesce(l.id, 0), coalesce(l.job_id, 0),
			coalesce(j.args->'session'->>'role', '')
		FROM event_stream s
		JOIN events e ON e.position = s.event_position
		LEFT JOIN leases l ON l.id = CASE WHEN starts_with(e.source, 'worker:') AND e.key ~ '^[0-9]{1,18}/'
			THEN split_part(e.key, '/', 1)::bigint END
		LEFT JOIN workers w ON w.id = l.worker_id
		LEFT JOIN users wu ON wu.id = w.user_id
		LEFT JOIN river_job j ON j.id = CASE WHEN e.source = $7 AND e.type = $9 AND e.payload->>'job' ~ '^[0-9]{1,18}$'
			THEN (e.payload->>'job')::bigint END
		LEFT JOIN items i ON i.repo = e.item_repo AND i.number = e.item_number AND i.kind = e.item_kind
		LEFT JOIN users iu ON iu.id = i.owner_user_id
		WHERE s.position > $1 AND s.position <= $2
			AND (e.item_kind = $12 OR ($10::text IS NULL AND e.item_kind = $13)) AND ($10::text IS NULL OR (e.item_repo = $10 AND e.item_number = $11)) AND ($3
			OR (e.source = $7 AND e.type = $14 AND $10::text IS NULL
				-- A removed repository is in no map: the value says whose it was.
				AND coalesce($6::jsonb ->> lower(e.payload->>'repo'), e.payload->>'user',
					e.payload->'new'->>'user', e.payload->'old'->>'user') = $4)
			OR (
			e.item_repo IS NOT NULL
			AND coalesce(iu.name, $6::jsonb ->> lower(e.item_repo)) = $4
			AND (NOT starts_with(e.source, 'worker:') OR coalesce(wu.name = $4, false))
			AND (e.source <> $7 OR (
				(e.type <> 'job.leased' OR coalesce(e.payload->>'user' = $4, false))
				AND (e.payload->>'worker_id' IS NULL OR EXISTS (
					SELECT 1 FROM workers x WHERE x.id::text = e.payload->>'worker_id' AND x.user_id = $5))))))
		ORDER BY s.position
		LIMIT $8`, after, end, reader.All, reader.User, reader.UserID, users, SourceDispatcher, limit,
		EventJobLeased, itemRepo, itemNumber, kind, KindRelease, EventSettingChanged)
	if err != nil {
		return nil, after, fmt.Errorf("store: read stream: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StreamEvent, error) {
		var ev StreamEvent
		var repo *string
		var number *int
		var kind Kind
		var payload []byte
		err := row.Scan(&ev.Stream, &ev.Position, &ev.Source, &ev.Key, &ev.Type, &repo, &number, &kind, &payload, &ev.Time,
			&ev.WorkerUser, &ev.Worker, &ev.Lease, &ev.Job, &ev.Role)
		if repo != nil && number != nil {
			ev.Item = &ItemRef{Repo: *repo, Number: *number, Kind: kind}
		}
		ev.Payload = payload
		return ev, err
	})
	if err != nil {
		return nil, after, fmt.Errorf("store: read stream: %w", err)
	}
	if len(events) == limit {
		return events, events[len(events)-1].Stream, nil
	}
	return events, end, nil
}
