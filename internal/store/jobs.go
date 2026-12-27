package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// JobKind is the River kind of a session job.
const JobKind = "partition_session"

// claimAttempts bounds the retries of a claim that lost a race for an item.
const claimAttempts = 5

// SessionArgs are the River arguments of a session job.
type SessionArgs struct {
	User   string `json:"user"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// ItemKind is the kind of the item; a job without it is an issue's.
	ItemKind Kind `json:"item_kind,omitempty"`
	// Needs are the tags a worker must have, from the needs:<tag> labels.
	Needs   []string         `json:"needs"`
	Session protocol.Session `json:"session"`
	// Waiting is JobSpec.Waiting; a job without it has none.
	Waiting int `json:"waiting,omitempty"`
	// Paths is JobSpec.Paths.
	Paths []string `json:"paths,omitempty"`
	// Cause is JobSpec.Cause.
	Cause int64 `json:"cause,omitempty"`
	// PromptVersion is JobSpec.PromptVersion.
	PromptVersion int64 `json:"prompt_version,omitempty"`
}

// Kind implements river.JobArgs.
func (SessionArgs) Kind() string { return JobKind }

// JobSpec is a session job to enqueue.
type JobSpec struct {
	User    string
	Item    ItemRef
	Needs   []string
	Session protocol.Session
	// Priority orders the jobs a worker may take, from 1, the first, to 4;
	// zero is 1.
	Priority int
	// Waiting is how many issues wait for the item. Of the jobs of one
	// priority the one with the most is taken first, then the oldest.
	Waiting int
	// Paths are the files the item plans to change. A job whose paths overlap
	// those of items in work is taken after one that overlaps less.
	Paths []string
	// Cause is the position of the event the flow decided on when it asked for
	// the job; zero when it is not known.
	Cause int64
	// PromptVersion is the version of the stored prompt the session got; zero
	// for a default or a file. It is no part of the session a worker gets.
	PromptVersion int64
}

// waitingLongest is the time in the queue from which on a job goes before every
// newer one of its priority that overlaps as much, whatever waits for it.
const waitingLongest = time.Hour

// overlapLongest is the time in the queue from which on the overlap of a job
// no longer counts, so that none waits for ever. It is well above
// waitingLongest: in a long queue nearly every job waits for an hour.
const overlapLongest = 6 * time.Hour

// EnqueueJob adds a session job in the caller's transaction and returns its
// id. The session's repo and item are set from the item; the item of a task is
// task-<n>.
func (s *Store) EnqueueJob(ctx context.Context, tx Tx, spec JobSpec) (int64, error) {
	if spec.User == "" || !repoPattern.MatchString(spec.Item.Repo) {
		return 0, errors.New("store: a job needs a user and an item in an owner/name repository")
	}
	needs := spec.Needs
	if needs == nil {
		needs = []string{}
	}
	session := spec.Session
	session.Repo = spec.Item.Repo
	session.Item = spec.Item.Name()
	ctx, cancel := s.bound(ctx)
	defer cancel()
	res, err := s.river.InsertTx(ctx, tx, SessionArgs{
		User: spec.User, Repo: spec.Item.Repo, Number: spec.Item.Number, ItemKind: spec.Item.Kind, Needs: needs, Session: session,
		Waiting: spec.Waiting, Paths: spec.Paths, Cause: spec.Cause,
		PromptVersion: spec.PromptVersion,
	}, &river.InsertOpts{Priority: spec.Priority})
	if err != nil {
		return 0, fmt.Errorf("store: enqueue: %w", err)
	}
	// The time a job waits is measured with the clock of its leases, not with
	// that of the database.
	if _, err := tx.Exec(ctx, `UPDATE river_job SET created_at = $2 WHERE id = $1`, res.Job.ID, utc(s.now())); err != nil {
		return 0, fmt.Errorf("store: enqueue: %w", err)
	}
	return res.Job.ID, nil
}

// taskPriority is the priority of the session of a task, agedTaskPriority the
// one it is ordered by once it waited for waitingLongest: it then stays behind
// fixes and reviews, and no newer implement session passes it (ADR 0006).
const (
	taskPriority     = 4
	agedTaskPriority = 3
)

// The session that tries a release candidate, a job of a task with the role
// candidateRole, is ordered by candidatePriority, ahead of every priority of a
// job: an open release waits for it.
const (
	candidateRole     = "candidate"
	candidatePriority = 0
)

// jobItemKind is the kind of the item of the job j, as the database names it.
const jobItemKind = `coalesce(j.args->>'item_kind', 'issue')`

// jobOfItem holds when j is a job of the item with the repository $2, the
// number $3 and the kind $4.
const jobOfItem = `j.kind = $1 AND j.args->>'repo' = $2 AND (j.args->>'number')::integer = $3 AND ` + jobItemKind + ` = $4`

// jobItemLeased holds when the item of j has a live lease.
const jobItemLeased = `EXISTS (
	SELECT 1 FROM leases l WHERE l.released_at IS NULL AND l.item_repo = j.args->>'repo'
		AND l.item_number = (j.args->>'number')::integer AND l.item_kind = ` + jobItemKind + `)`

// The rules that keep a job j from a worker. The claim and the reason of a
// waiting job (waiting.go) share them, with usableHarnesses and hasFreeSlot.

// repoGranted holds when the repository of j is granted to the user.
func repoGranted(userID string) string {
	return `j.args->>'repo' IN (SELECT repo FROM user_repos WHERE user_id = ` + userID + `)`
}

// needsMet holds when a worker with the tags has every tag j needs.
func needsMet(tags string) string {
	return `ARRAY(SELECT jsonb_array_elements_text(j.args->'needs')) <@ ` + tags
}

// hasFreeSlot reports whether a worker with that many live leases takes one
// more.
func hasFreeSlot(live, slots int) bool { return live < slots }

// Capabilities is what a worker reports when it asks for a job.
type Capabilities struct {
	FreeSlots int
	Accounts  []protocol.Account
	// Work tells which items are in work and how many may be. The zero value
	// compares no paths and has no limit.
	Work InWork
	// Repos restricts the claim to jobs of these repositories, compared
	// without case; nil is every repository.
	Repos []string
}

// HasOpenJobTx reports whether a job of the item waits or runs, in the
// caller's transaction.
func (s *Store) HasOpenJobTx(ctx context.Context, tx Tx, item ItemRef) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var open bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM river_job j WHERE j.finalized_at IS NULL AND `+jobOfItem+`)`,
		JobKind, item.Repo, item.Number, item.Kind).Scan(&open)
	return open, err
}

// DropJobTx cancels the jobs of the item no worker has taken yet and appends
// job.dropped for each, in the caller's transaction. A job that is leased, or is
// being leased at the same time, is left alone: its result or lost lease is
// still to come.
func (s *Store) DropJobTx(ctx context.Context, tx Tx, item ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		UPDATE river_job j SET state = 'cancelled', finalized_at = $5
		WHERE j.state = 'available' AND `+jobOfItem+`
		RETURNING j.id`, JobKind, item.Repo, item.Number, item.Kind, utc(s.now()))
	if err != nil {
		return fmt.Errorf("store: drop jobs: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return fmt.Errorf("store: drop jobs: %w", err)
	}
	for _, id := range ids {
		if err := s.appendDropped(ctx, tx, item, id, 0); err != nil {
			return err
		}
	}
	return nil
}

// CancelJobsTx ends every job of the item, waiting or running, in the caller's
// transaction: its lease is released as expired, so whatever its worker sends
// from then on is refused, the job is cancelled and job.dropped is appended for
// it. The caller holds the item's lock, so no job is enqueued meanwhile.
func (s *Store) CancelJobsTx(ctx context.Context, tx Tx, item ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	now := utc(s.now())
	const ofItem = `released_at IS NULL AND item_repo = $1 AND item_number = $2 AND item_kind = $3`
	// The lease first, as a result and the expiry take the locks.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM leases WHERE `+ofItem+` FOR UPDATE`, item.Repo, item.Number, item.Kind); err != nil {
		return fmt.Errorf("store: cancel jobs: %w", err)
	}
	// It waits for a claim of the job that is under way.
	rows, err := tx.Query(ctx, `
		UPDATE river_job j SET state = 'cancelled', finalized_at = $5
		WHERE j.finalized_at IS NULL AND `+jobOfItem+`
		RETURNING j.id`, JobKind, item.Repo, item.Number, item.Kind, now)
	if err != nil {
		return fmt.Errorf("store: cancel jobs: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return fmt.Errorf("store: cancel jobs: %w", err)
	}
	// A new statement sees the lease such a claim has made.
	rows, err = tx.Query(ctx, `
		UPDATE leases SET released_at = $4, release = 'expired' WHERE `+ofItem+`
		RETURNING job_id, id`, item.Repo, item.Number, item.Kind, now)
	if err != nil {
		return fmt.Errorf("store: cancel jobs: %w", err)
	}
	leases := map[int64]int64{}
	var job, lease int64
	if _, err := pgx.ForEachRow(rows, []any{&job, &lease}, func() error {
		leases[job] = lease
		return nil
	}); err != nil {
		return fmt.Errorf("store: cancel jobs: %w", err)
	}
	for _, id := range ids {
		if err := s.appendDropped(ctx, tx, item, id, leases[id]); err != nil {
			return err
		}
	}
	return nil
}

// appendDropped appends job.dropped for a job; lease is that of the worker that
// had it, zero for none.
func (s *Store) appendDropped(ctx context.Context, tx Tx, item ItemRef, job, lease int64) error {
	fields := map[string]any{"job": job}
	if lease != 0 {
		fields["lease"] = lease
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: "dropped/" + strconv.FormatInt(job, 10),
		Type: EventJobDropped, Item: &item, Payload: payload,
	})
	return err
}

// LeaseRef names a lease as a worker presents it.
type LeaseRef struct {
	LeaseID      int64
	FencingToken int64
}

// ClaimedJob is a job leased to a worker.
type ClaimedJob struct {
	JobID     int64
	LeaseRef  LeaseRef
	ExpiresAt time.Time
	User      string
	Item      ItemRef
	Session   protocol.Session
}

// ClaimJob gives out no job to a worker of a user who is switched off, none while the instance is paused or the cost of the day
// has reached its limit, none of a paused repository, and no first job of an
// issue in a repository with as many items in work as its limit (Capabilities.Work).
//
// ClaimJob leases at most one job to a worker, in one transaction with the
// River job state and a job.leased event. A job matches when it runs
// for the worker's user, its repository is granted to that user, its needs are a subset of the worker's
// tags, its repository is among caps.Repos when they are given, the worker has a free slot under its slots and their limit or schedule, one account of the job's harness is not
// at its limit, and no other job of its item is leased. Of the jobs that match, those of the repair of a
// red base come first (redrepair.go), then those of the first priority. Among them the ones that wait
// for six hours or longer are taken by age, then the others by the least overlap
// of their paths with those of the items in work; with equal overlap the ones
// that wait for an hour or longer by age, then the others by the number of
// issues that wait for their item, then by age. Overlap is a preference: it never
// leaves a slot empty. A task has the last priority; one that waited for an
// hour is ordered as priority 3. The priority of an issue (priority.go) orders
// its implement jobs only: those of a high one come after fixes and reviews and
// before all others, those of a low one after tasks, however long each waited.
// No match is nil.
func (s *Store) ClaimJob(ctx context.Context, workerID int64, caps Capabilities) (*ClaimedJob, error) {
	for range claimAttempts {
		var job *ClaimedJob
		err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
			var err error
			job, err = s.claim(ctx, tx, workerID, caps)
			return err
		})
		// A concurrent claim leased another job of the same item first; the
		// next attempt no longer sees the item.
		if isUniqueViolation(err) {
			continue
		}
		return job, err
	}
	return nil, nil
}

func (s *Store) claim(ctx context.Context, tx pgx.Tx, workerID int64, caps Capabilities) (*ClaimedJob, error) {
	now := utc(s.now())
	var (
		userID    int64
		userName  string
		worker    string
		tags      []string
		harnesses []byte
		slots     int
		revoked   bool
	)
	// The row lock serializes the claims of one worker, so its slots hold.
	err := tx.QueryRow(ctx, `
		SELECT w.user_id, u.name, w.name, w.tags, w.harnesses, w.slots, w.revoked_at IS NOT NULL
		FROM workers w JOIN users u ON u.id = w.user_id
		WHERE w.id = $1 FOR UPDATE OF w`, workerID).
		Scan(&userID, &userName, &worker, &tags, &harnesses, &slots, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("worker %d: %w", workerID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	if revoked {
		return nil, ErrRevokedToken
	}
	atLimit := []protocol.Account{}
	for _, a := range caps.Accounts {
		if a.AtLimit {
			atLimit = append(atLimit, a)
		}
	}
	rawLimit, err := json.Marshal(atLimit)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE workers SET last_seen = $2, accounts_at_limit = $3 WHERE id = $1`, workerID, now, rawLimit); err != nil {
		return nil, err
	}
	if caps.FreeSlots <= 0 {
		return nil, nil
	}
	var live int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM leases WHERE worker_id = $1 AND released_at IS NULL`, workerID).Scan(&live); err != nil {
		return nil, err
	}
	limits, err := slotLimitsTx(ctx, tx, now)
	if err != nil {
		return nil, err
	}
	name := WorkerName{userName, worker}
	schedules, err := schedulesTx(ctx, tx, name)
	if err != nil {
		return nil, err
	}
	if !hasFreeSlot(live, allowedSlots(slots, holding(schedules[name], limits[workerID], now))) {
		return nil, nil
	}
	usable, err := usableHarnesses(harnesses, caps.Accounts)
	if err != nil {
		return nil, err
	}
	if len(usable) == 0 {
		return nil, nil
	}

	var repos []string
	if caps.Repos != nil {
		repos = make([]string, len(caps.Repos))
		for i, repo := range caps.Repos {
			repos[i] = strings.ToLower(repo)
		}
	}

	// A pause waits for this claim, and every later claim sees it.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+pauseLock+`)`); err != nil {
		return nil, err
	}
	pauses, err := pausesTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	paused := []string{}
	for _, p := range pauses {
		if p.Kind == PauseNewItems {
			continue
		}
		if p.Repo == "" {
			return nil, nil
		}
		paused = append(paused, strings.ToLower(p.Repo))
	}

	// Read after the lock, which a switch off takes alone.
	var disabled bool
	if err := tx.QueryRow(ctx, `SELECT disabled_at IS NOT NULL FROM users WHERE id = $1`, userID).Scan(&disabled); err != nil {
		return nil, err
	}
	if disabled {
		return nil, nil
	}

	day, err := s.costDayTx(ctx, tx, now)
	if err != nil {
		return nil, err
	}
	if day != nil && day.Reached() {
		return nil, nil
	}

	// Every job that matches, in the order without the overlap.
	candidates, err := queuedTx(ctx, tx, `j.args->>'user' = @user
		AND `+repoGranted("@user_id")+`
		AND (@repos::text[] IS NULL OR lower(j.args->>'repo') = ANY(@repos))
		AND NOT lower(j.args->>'repo') = ANY(@paused)
		AND j.args->'session'->>'harness' = ANY(@harnesses)
		AND `+needsMet("@tags::text[]")+`
		AND NOT `+jobItemLeased, pgx.NamedArgs{
		"user": userName, "user_id": userID, "repos": repos, "paused": paused, "harnesses": usable, "tags": tags,
	})
	if err != nil {
		return nil, err
	}
	if candidates, err = dropAboveLimit(ctx, tx, caps.Work.under(pauses), candidates); err != nil {
		return nil, err
	}
	if err := orderByOverlap(ctx, tx, caps.Work, candidates); err != nil {
		return nil, err
	}

	var jobID int64
	var rawArgs []byte
	for _, c := range candidates {
		// Another claim may hold the job or have taken it: the next one then.
		err = tx.QueryRow(ctx, `
			SELECT j.id, j.args FROM river_job j
			WHERE j.id = $1 AND j.state = 'available'
			  AND NOT `+jobItemLeased+`
			FOR UPDATE OF j SKIP LOCKED`, c.job).Scan(&jobID, &rawArgs)
		if !errors.Is(err, pgx.ErrNoRows) {
			break
		}
	}
	if len(candidates) == 0 || errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var args SessionArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("store: job %d: %w", jobID, err)
	}
	item := ItemRef{Repo: args.Repo, Number: args.Number, Kind: args.ItemKind}
	expires := now.Add(s.leaseDuration)
	job := &ClaimedJob{JobID: jobID, ExpiresAt: expires, User: args.User, Item: item, Session: args.Session}
	err = tx.QueryRow(ctx, `
		INSERT INTO leases (job_id, worker_id, item_repo, item_number, leased_at, expires_at, item_kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, fencing_token`, jobID, workerID, item.Repo, item.Number, now, expires, item.Kind).
		Scan(&job.LeaseRef.LeaseID, &job.LeaseRef.FencingToken)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE river_job SET state = 'running', attempt = attempt + 1, attempted_at = $2,
			attempted_by = array_append(coalesce(attempted_by, '{}'), $3)
		WHERE id = $1`, jobID, now, worker); err != nil {
		return nil, err
	}
	if s.claimFault != nil {
		if err := s.claimFault(ctx, tx); err != nil {
			return nil, err
		}
	}
	leased := map[string]any{
		"job": jobID, "lease": job.LeaseRef.LeaseID, "fencing_token": job.LeaseRef.FencingToken,
		"user": userName, "worker": worker, "expires_at": expires,
	}
	if args.PromptVersion != 0 {
		leased["prompt_version"] = args.PromptVersion
	}
	payload, err := json.Marshal(leased)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: "leased/" + strconv.FormatInt(job.LeaseRef.LeaseID, 10),
		Type: EventJobLeased, Item: &item, Payload: payload,
	}); err != nil {
		return nil, err
	}
	return job, nil
}

// usableHarnesses returns the harnesses of a worker that list no account or
// at least one account not reported at its limit.
func usableHarnesses(registered []byte, accounts []protocol.Account) ([]string, error) {
	var harnesses []protocol.Harness
	if err := json.Unmarshal(registered, &harnesses); err != nil {
		return nil, fmt.Errorf("store: harnesses of a worker: %w", err)
	}
	type account struct{ harness, name string }
	atLimit := map[account]bool{}
	for _, a := range accounts {
		if a.AtLimit {
			atLimit[account{a.Harness, a.Account}] = true
		}
	}
	usable := []string{}
	for _, h := range harnesses {
		ok := len(h.Accounts) == 0
		for _, a := range h.Accounts {
			if !atLimit[account{h.Harness, a}] {
				ok = true
			}
		}
		if ok && !slices.Contains(usable, h.Harness) {
			usable = append(usable, h.Harness)
		}
	}
	return usable, nil
}

// liveLease is a lease row locked for an update.
type liveLease struct {
	id     int64
	jobID  int64
	item   ItemRef
	expiry time.Time
}

// lockLive locks a lease of a worker and checks that it still holds: the
// token is the lease's, it is not released and not expired. Anything else is
// ErrLeaseLost, also a lease of another worker.
func lockLive(ctx context.Context, tx pgx.Tx, workerID int64, ref LeaseRef, now time.Time) (liveLease, error) {
	var l liveLease
	var owner, token int64
	var released bool
	err := tx.QueryRow(ctx, `
		SELECT id, job_id, worker_id, item_repo, item_number, item_kind, fencing_token, expires_at, released_at IS NOT NULL
		FROM leases WHERE id = $1 FOR UPDATE`, ref.LeaseID).
		Scan(&l.id, &l.jobID, &owner, &l.item.Repo, &l.item.Number, &l.item.Kind, &token, &l.expiry, &released)
	if errors.Is(err, pgx.ErrNoRows) {
		return liveLease{}, ErrLeaseLost
	}
	if err != nil {
		return liveLease{}, err
	}
	if owner != workerID || token != ref.FencingToken || released || !now.Before(l.expiry) {
		return liveLease{}, ErrLeaseLost
	}
	return l, nil
}

// Heartbeat extends a lease that still holds and returns its new expiry.
func (s *Store) Heartbeat(ctx context.Context, workerID int64, ref LeaseRef) (time.Time, error) {
	now := utc(s.now())
	expires := now.Add(s.leaseDuration)
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := lockLive(ctx, tx, workerID, ref, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE leases SET expires_at = $2 WHERE id = $1`, ref.LeaseID, expires); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE workers SET last_seen = $2 WHERE id = $1`, workerID, now)
		return err
	})
	if err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

// Completion is the end of a session.
type Completion struct {
	Outcome protocol.Outcome
	Result  json.RawMessage
	Summary string
	// Usage is what the session used; nil when it is not known.
	Usage *protocol.Usage
}

// Complete releases a lease that still holds, finalizes its River job and
// appends a job.result event with the result, all in one transaction. A
// result on a lease that no longer holds is ErrLeaseLost and is appended as a
// job.result_refused event instead; a resent refusal is stored once.
func (s *Store) Complete(ctx context.Context, workerID int64, ref LeaseRef, c Completion) error {
	err := s.complete(ctx, workerID, ref, c)
	if !errors.Is(err, ErrLeaseLost) {
		return err
	}
	if err := s.refuseResult(ctx, workerID, ref, c); err != nil {
		return err
	}
	return ErrLeaseLost
}

// refuseResult appends a job.result_refused event, on the lease's item when
// the lease exists.
func (s *Store) refuseResult(ctx context.Context, workerID int64, ref LeaseRef, c Completion) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var item *ItemRef
		var jobID *int64
		var l struct {
			job  int64
			item ItemRef
		}
		err := tx.QueryRow(ctx, `SELECT job_id, item_repo, item_number, item_kind FROM leases WHERE id = $1`, ref.LeaseID).
			Scan(&l.job, &l.item.Repo, &l.item.Number, &l.item.Kind)
		switch {
		case err == nil:
			item, jobID = &l.item, &l.job
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		fields := map[string]any{
			"job": jobID, "lease": ref.LeaseID, "fencing_token": ref.FencingToken, "worker_id": workerID,
			"outcome": c.Outcome, "result": c.Result, "summary": c.Summary,
		}
		if c.Usage != nil {
			fields["usage"] = c.Usage
		}
		payload, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		_, _, err = s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher,
			Key:    fmt.Sprintf("result_refused/%d/%d/%d", ref.LeaseID, ref.FencingToken, workerID),
			Type:   EventJobResultRefused, Item: item, Payload: payload,
		})
		return err
	})
}

func (s *Store) complete(ctx context.Context, workerID int64, ref LeaseRef, c Completion) error {
	var state string
	switch c.Outcome {
	case protocol.OutcomeSucceeded:
		state = "completed"
	case protocol.OutcomeFailed:
		state = "discarded"
	case protocol.OutcomeCancelled:
		state = "cancelled"
	default:
		return fmt.Errorf("store: unknown outcome %q", c.Outcome)
	}
	if len(c.Result) > 0 && !json.Valid(c.Result) {
		return errors.New("store: the result is not JSON")
	}
	now := utc(s.now())
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		l, err := lockLive(ctx, tx, workerID, ref, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE leases SET released_at = $2, release = 'completed' WHERE id = $1`, l.id, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE river_job SET state = $2::river_job_state, finalized_at = $3 WHERE id = $1`,
			l.jobID, state, now); err != nil {
			return err
		}
		fields := map[string]any{
			"job": l.jobID, "lease": l.id, "outcome": c.Outcome, "result": c.Result, "summary": c.Summary,
		}
		if c.Usage != nil {
			fields["usage"] = c.Usage
		}
		payload, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		_, _, err = s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: "result/" + strconv.FormatInt(l.id, 10),
			Type: EventJobResult, Item: &l.item, Payload: payload,
		})
		return err
	})
}

// SessionEvent is one agent-events event of a session with its id, unique
// within the lease.
type SessionEvent struct {
	ID    string
	Event json.RawMessage
}

// AppendSessionEvents stores the events of a session under a lease that
// still holds and returns the ids stored, also those stored before. Each
// event gets the source worker:<user>/<worker> and the key <lease>/<id>, so it
// is stored once per lease and id; an id twice in one batch is refused.
func (s *Store) AppendSessionEvents(ctx context.Context, workerID int64, ref LeaseRef, events []SessionEvent) ([]string, error) {
	seen := map[string]bool{}
	for _, e := range events {
		if e.ID == "" {
			return nil, errors.New("store: a session event needs an id")
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("store: event id %q twice in one batch", e.ID)
		}
		seen[e.ID] = true
	}
	now := utc(s.now())
	accepted := []string{}
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		l, err := lockLive(ctx, tx, workerID, ref, now)
		if err != nil {
			return err
		}
		var user, worker string
		if err := tx.QueryRow(ctx, `
			SELECT u.name, w.name FROM workers w JOIN users u ON u.id = w.user_id
			WHERE w.id = $1`, workerID).Scan(&user, &worker); err != nil {
			return err
		}
		source := WorkerSource(user, worker)
		for _, e := range events {
			var head struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(e.Event, &head); err != nil || head.Type == "" {
				return fmt.Errorf("store: event %q has no type", e.ID)
			}
			if _, _, err := s.appendEvent(ctx, tx, NewEvent{
				Source: source, Key: strconv.FormatInt(l.id, 10) + "/" + e.ID,
				Type: head.Type, Item: &l.item, Payload: e.Event,
			}); err != nil {
				return err
			}
			accepted = append(accepted, e.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return accepted, nil
}

// ExpireLeases releases every lease that expired at now, discards its job and
// appends a job.lease_lost event. It returns the job ids. The job does not go
// back to the queue: the flow of the item decides whether the session runs
// again, as a new job that counts against the budget. A lease completed
// concurrently is left alone: the row lock decides. The run is recorded for
// SpareLeases.
func (s *Store) ExpireLeases(ctx context.Context, now time.Time) ([]int64, error) {
	now = utc(now)
	var jobs []int64
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		jobs = nil
		rows, err := tx.Query(ctx, `
			SELECT id, job_id, item_repo, item_number, item_kind, worker_id, fencing_token FROM leases
			WHERE released_at IS NULL AND expires_at <= $1
			ORDER BY id FOR UPDATE`, now)
		if err != nil {
			return err
		}
		type expired struct {
			lease, job, worker, token int64
			item                      ItemRef
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (expired, error) {
			var e expired
			err := row.Scan(&e.lease, &e.job, &e.item.Repo, &e.item.Number, &e.item.Kind, &e.worker, &e.token)
			return e, err
		})
		if err != nil {
			return err
		}
		for _, e := range list {
			if _, err := tx.Exec(ctx, `UPDATE leases SET released_at = $2, release = 'expired' WHERE id = $1`, e.lease, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = $2 WHERE id = $1 AND state = 'running'`, e.job, now); err != nil {
				return err
			}
			payload, err := json.Marshal(map[string]any{
				"job": e.job, "lease": e.lease, "fencing_token": e.token, "worker_id": e.worker,
			})
			if err != nil {
				return err
			}
			if _, _, err := s.appendEvent(ctx, tx, NewEvent{
				Source: SourceDispatcher, Key: "lease_lost/" + strconv.FormatInt(e.lease, 10),
				Type: EventJobLeaseLost, Item: &e.item, Payload: payload,
			}); err != nil {
				return err
			}
			jobs = append(jobs, e.job)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO expiry_runs (ran_at) VALUES ($1)
			ON CONFLICT (one) DO UPDATE SET ran_at = excluded.ran_at`, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return jobs, nil
}

// SpareLeases is for a start of the dispatcher at now: nobody handed out jobs
// while it was down, so no other worker can have a job whose lease was live
// when ExpireLeases last ran. Such a lease holds for at least SparingTime from
// now, and its worker can go on under it. It returns how many were extended;
// before the first run of ExpireLeases there is none.
func (s *Store) SpareLeases(ctx context.Context, now time.Time) (int64, error) {
	now = utc(now)
	var spared int64
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE leases SET expires_at = $1
			WHERE released_at IS NULL AND expires_at < $1
			  AND expires_at > (SELECT ran_at FROM expiry_runs)`, now.Add(SparingTime))
		spared = tag.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	return spared, nil
}

// ExpiredLease is a lease that expired.
type ExpiredLease struct {
	LeaseID int64
	Worker  string
	LeaseInfo
}

// ExpiredLease returns the last expired lease of a job.
func (s *Store) ExpiredLease(ctx context.Context, jobID int64) (ExpiredLease, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	l := ExpiredLease{LeaseInfo: LeaseInfo{JobID: jobID}}
	var rawArgs []byte
	err := s.pool.QueryRow(ctx, `
		SELECT l.id, w.name, l.item_repo, l.item_number, l.item_kind, j.args
		FROM leases l JOIN workers w ON w.id = l.worker_id JOIN river_job j ON j.id = l.job_id
		WHERE l.job_id = $1 AND l.release = 'expired' ORDER BY l.id DESC LIMIT 1`, jobID).
		Scan(&l.LeaseID, &l.Worker, &l.Item.Repo, &l.Item.Number, &l.Item.Kind, &rawArgs)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExpiredLease{}, fmt.Errorf("expired lease of job %d: %w", jobID, ErrNotFound)
	}
	if err != nil {
		return ExpiredLease{}, err
	}
	var args SessionArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return ExpiredLease{}, fmt.Errorf("store: job %d: %w", jobID, err)
	}
	l.Session = args.Session
	return l, nil
}

// LeaseInfo is the job of a lease.
type LeaseInfo struct {
	JobID   int64
	Item    ItemRef
	Session protocol.Session
}

// Lease returns the job of a lease of the worker, whether the lease still
// holds or not; the fencing token is not checked. A lease that does not exist
// or belongs to another worker is ErrLeaseLost.
func (s *Store) Lease(ctx context.Context, workerID, leaseID int64) (LeaseInfo, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var info LeaseInfo
	var rawArgs []byte
	err := s.pool.QueryRow(ctx, `
		SELECT l.job_id, l.item_repo, l.item_number, l.item_kind, j.args
		FROM leases l JOIN river_job j ON j.id = l.job_id
		WHERE l.id = $1 AND l.worker_id = $2`, leaseID, workerID).
		Scan(&info.JobID, &info.Item.Repo, &info.Item.Number, &info.Item.Kind, &rawArgs)
	if errors.Is(err, pgx.ErrNoRows) {
		return LeaseInfo{}, ErrLeaseLost
	}
	if err != nil {
		return LeaseInfo{}, err
	}
	var args SessionArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return LeaseInfo{}, fmt.Errorf("store: job %d: %w", info.JobID, err)
	}
	info.Session = args.Session
	return info, nil
}
