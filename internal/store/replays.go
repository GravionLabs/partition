// The runs of replays (docs/replay.md). The state of a run and its event are
// written in one transaction. The claim holds a run to one session at a time,
// to its limit and to the mark of its repository.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// The events of a replay run; their payload is a ReplayRun.
const (
	EventReplayStarted  = "replay.started"
	EventReplayFinished = "replay.finished"
	EventReplayStopped  = "replay.stopped"
)

// The states of a replay run.
const (
	ReplayRunning = "running"
	ReplayDone    = "done"
	ReplayStopped = "stopped"
)

// MaxReplayLimitUSD is the highest cost limit of a run.
const MaxReplayLimitUSD = 10

// ReplayRun is one run of a replay set, and the payload of its events.
type ReplayRun struct {
	Name         string  `json:"run"`
	Set          string  `json:"set"`
	Repo         string  `json:"repo"`
	ConfigSHA256 string  `json:"config_sha256"`
	LimitUSD     float64 `json:"limit_usd"`
	StartedBy    string  `json:"started_by"`
	State        string  `json:"state"`
	// Reason says why a run is stopped.
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"-"`
}

// ReplayItem is one issue of a run.
type ReplayItem struct {
	Run    string
	N      int
	Source int
	Commit string
	// Title and Body are those of the old issue at the start of the run.
	Title, Body string
	FlowName    string
	FlowVersion int
	Policy      json.RawMessage
	Branched    bool
	// Issue is the number of the new issue, zero until it is written.
	Issue int
	// Outcome is the step the item was on when the run ended, empty while it
	// runs and for an item without one.
	Outcome string
	// Cleaned says that nothing of the item is left open on the code host.
	Cleaned bool
}

// Branch is the branch of the item, partition/replay-<run>-<n>.
func (i ReplayItem) Branch() string { return fmt.Sprintf("partition/replay-%s-%d", i.Run, i.N) }

const replayLock = `hashtext('partition.replay')`

const runColumns = `name, set_name, repo, config_sha256, limit_usd, started_by, state, reason, created_at`

func scanRun(row pgx.Row) (ReplayRun, error) {
	var r ReplayRun
	err := row.Scan(&r.Name, &r.Set, &r.Repo, &r.ConfigSHA256, &r.LimitUSD, &r.StartedBy, &r.State, &r.Reason, &r.CreatedAt)
	return r, err
}

const itemColumns = `run, n, source_issue, commit_sha, title, body, flow_name, flow_version, policy, branched, coalesce(issue, 0), outcome, cleaned`

func scanReplayItem(row pgx.CollectableRow) (ReplayItem, error) {
	var i ReplayItem
	err := row.Scan(&i.Run, &i.N, &i.Source, &i.Commit, &i.Title, &i.Body, &i.FlowName, &i.FlowVersion, &i.Policy, &i.Branched, &i.Issue, &i.Outcome, &i.Cleaned)
	return i, err
}

// RefuseReplayTx refuses a run of this name, or any while another one runs.
func refuseReplayTx(ctx context.Context, tx pgx.Tx, name string) error {
	var held, running string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT name FROM replay_runs WHERE name = $1), ''),
		coalesce((SELECT name FROM replay_runs WHERE state = 'running'), '')`, name).Scan(&held, &running)
	switch {
	case err != nil:
		return fmt.Errorf("store: replay runs: %w", err)
	case held != "":
		return fmt.Errorf("a replay run has the name %s already: %w", name, ErrExists)
	case running != "":
		return fmt.Errorf("the replay run %s is running: %w", running, ErrExists)
	}
	return nil
}

// sandboxTx says whether the repository is marked as a sandbox.
func sandboxTx(ctx context.Context, tx pgx.Tx, repo string) (bool, error) {
	var marked bool
	err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(value->>'sandbox' = 'true'), false) FROM settings
		WHERE lower(repo) = lower($1) AND user_name = '' AND worker = '' AND name = $2`,
		repo, protocol.SettingRepository).Scan(&marked)
	if err != nil {
		return false, fmt.Errorf("store: sandbox mark of %s: %w", repo, err)
	}
	return marked, nil
}

// SandboxTx says whether the repository is marked as a sandbox.
func (s *Store) SandboxTx(ctx context.Context, tx Tx, repo string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return sandboxTx(ctx, tx, repo)
}

// StartReplay records a run with its items and the event of its start. It
// refuses a name a run has, a second running run, a limit out of range and a
// repository that is not marked as a sandbox.
func (s *Store) StartReplay(ctx context.Context, run ReplayRun, items []ReplayItem) error {
	if !(run.LimitUSD > 0 && run.LimitUSD <= MaxReplayLimitUSD) {
		return fmt.Errorf("store: the cost limit of a replay is above 0 and at most %d USD", MaxReplayLimitUSD)
	}
	if run.Name == "" || run.StartedBy == "" || len(items) == 0 {
		return errors.New("store: a replay run needs a name, the person who starts it and items")
	}
	run.State, run.Reason = ReplayRunning, ""
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+replayLock+`)`); err != nil {
			return err
		}
		if err := refuseReplayTx(ctx, tx, run.Name); err != nil {
			return err
		}
		marked, err := sandboxTx(ctx, tx, run.Repo)
		if err != nil {
			return err
		}
		if !marked {
			return fmt.Errorf("the repository %s is not marked as a sandbox", run.Repo)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO replay_runs (`+runColumns+`) VALUES ($1, $2, $3, $4, $5, $6, $7, '', $8)`,
			run.Name, run.Set, run.Repo, run.ConfigSHA256, run.LimitUSD, run.StartedBy, run.State, utc(s.now())); err != nil {
			return fmt.Errorf("store: replay run %s: %w", run.Name, err)
		}
		for _, i := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO replay_items
				(run, n, source_issue, commit_sha, title, body, flow_name, flow_version, policy)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
				run.Name, i.N, i.Source, i.Commit, i.Title, i.Body, i.FlowName, i.FlowVersion, i.Policy); err != nil {
				return fmt.Errorf("store: replay run %s: %w", run.Name, err)
			}
		}
		return s.appendReplay(ctx, tx, EventReplayStarted, run)
	})
}

func (s *Store) appendReplay(ctx context.Context, tx pgx.Tx, typ string, run ReplayRun) error {
	payload, err := json.Marshal(run)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: typ + "/" + run.Name, Type: typ, Payload: payload,
	})
	return err
}

// endReplayTx ends a running run; one that ended before stays as it is.
func (s *Store) endReplayTx(ctx context.Context, tx pgx.Tx, name, state, reason string) error {
	run, err := scanRun(tx.QueryRow(ctx, `UPDATE replay_runs SET state = $2, reason = $3
		WHERE name = $1 AND state = 'running' RETURNING `+runColumns, name, state, reason))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: end of replay run %s: %w", name, err)
	}
	// The clean-up closes the issues, which moves their items on.
	if _, err := tx.Exec(ctx, `UPDATE replay_items ri SET outcome = i.step FROM items i
		WHERE ri.run = $1 AND i.repo = $2 AND i.number = ri.issue AND i.kind = $3`, name, run.Repo, KindIssue); err != nil {
		return fmt.Errorf("store: outcomes of replay run %s: %w", name, err)
	}
	typ := EventReplayFinished
	if state == ReplayStopped {
		typ = EventReplayStopped
	}
	return s.appendReplay(ctx, tx, typ, run)
}

// StopReplay ends a running run as stopped, for the reason.
func (s *Store) StopReplay(ctx context.Context, name, reason string) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		return s.endReplayTx(ctx, tx, name, ReplayStopped, reason)
	})
}

// FinishReplay ends a running run as done when every item of it has its issue
// and that item is on one of the ended steps.
func (s *Store) FinishReplay(ctx context.Context, name string, ended []string) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var open int
		err := tx.QueryRow(ctx, `SELECT count(*) FROM replay_items ri JOIN replay_runs r ON r.name = ri.run
			LEFT JOIN items i ON i.repo = r.repo AND i.number = ri.issue AND i.kind = $3
			WHERE ri.run = $1 AND (i.step IS NULL OR NOT i.step = ANY($2))`, name, ended, KindIssue).Scan(&open)
		if err != nil {
			return fmt.Errorf("store: items of replay run %s: %w", name, err)
		}
		if open > 0 {
			return nil
		}
		return s.endReplayTx(ctx, tx, name, ReplayDone, "")
	})
}

// RunningReplay returns the run that runs with its items in their order; nil
// is none.
func (s *Store) RunningReplay(ctx context.Context) (*ReplayRun, []ReplayItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	run, err := scanRun(s.pool.QueryRow(ctx, `SELECT `+runColumns+` FROM replay_runs WHERE state = 'running'`))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("store: running replay: %w", err)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+itemColumns+` FROM replay_items WHERE run = $1 ORDER BY n`, run.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("store: running replay: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanReplayItem)
	if err != nil {
		return nil, nil, fmt.Errorf("store: running replay: %w", err)
	}
	return &run, items, nil
}

// ReplayCheck refuses a run of this name, or any while another one runs, before
// anything is read for it; StartReplay asks again.
func (s *Store) ReplayCheck(ctx context.Context, name string) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error { return refuseReplayTx(ctx, tx, name) })
}

// ReplayItemTx returns the item of a run that the issue ref was written for,
// nil for an item of no run.
func (s *Store) ReplayItemTx(ctx context.Context, tx Tx, ref ItemRef) (*ReplayItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if ref.Kind != KindIssue {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT `+itemColumns+` FROM replay_items
		WHERE issue = $2 AND run IN (SELECT name FROM replay_runs WHERE lower(repo) = lower($1))`, ref.Repo, ref.Number)
	if err != nil {
		return nil, fmt.Errorf("store: replay item %s: %w", ref, err)
	}
	items, err := pgx.CollectRows(rows, scanReplayItem)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// SetReplayBranched records that the branch of an item is written.
func (s *Store) SetReplayBranched(ctx context.Context, run string, n int) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE replay_items SET branched = true WHERE run = $1 AND n = $2`, run, n)
	return err
}

// SetReplayIssue records the number of the new issue of an item.
func (s *Store) SetReplayIssue(ctx context.Context, run string, n, issue int) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE replay_items SET issue = $3 WHERE run = $1 AND n = $2`, run, n, issue)
	return err
}

// replayKey is the issue of an item of a run, the repository in lower case.
type replayKey struct {
	repo   string
	number int
}

// replayRunsTx returns the name of the run of each issue that belongs to one.
func replayRunsTx(ctx context.Context, tx pgx.Tx) (map[replayKey]string, error) {
	rows, err := tx.Query(ctx, `SELECT lower(r.repo), ri.issue, r.name FROM replay_items ri
		JOIN replay_runs r ON r.name = ri.run WHERE ri.issue IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("store: replay items: %w", err)
	}
	runs := map[replayKey]string{}
	var (
		k    replayKey
		name string
	)
	if _, err := pgx.ForEachRow(rows, []any{&k.repo, &k.number, &name}, func() error {
		runs[k] = name
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: replay items: %w", err)
	}
	return runs, nil
}

// withoutHeld returns the candidates without the jobs their replay run holds
// back: all of a run that may start no session, else all but its first.
func withoutHeld(runs map[replayKey]string, candidates []*candidate, may func(run string) (bool, error)) ([]*candidate, error) {
	asked := map[string]bool{}
	var failed error
	kept := slices.DeleteFunc(candidates, func(c *candidate) bool {
		name, ok := runs[replayKey{strings.ToLower(c.item.Repo), c.item.Number}]
		if !ok || c.item.Kind != KindIssue || failed != nil {
			return false
		}
		if asked[name] {
			return true
		}
		asked[name] = true
		starts, err := may(name)
		failed = err
		return !starts
	})
	return kept, failed
}

// holdReplays drops from the candidates of a claim the jobs of runs that may
// not start a session now: of a run that ended, of one with a live lease, and
// of all but the first job of a run. A run whose repository lost its mark, whose
// known cost reached its limit or that had a session without a known cost is
// stopped here. The lock of the run holds until the claim commits, so of two
// claims only one leases a session of it.
func (s *Store) holdReplays(ctx context.Context, tx pgx.Tx, candidates []*candidate) ([]*candidate, error) {
	runs, err := replayRunsTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	return withoutHeld(runs, candidates, func(name string) (bool, error) { return s.maySessionTx(ctx, tx, name) })
}

// holdReplayPlacesTx says of the jobs a replay run holds back that no worker
// can take them, by the rules of holdReplays, but locks and stops no run. Their
// reason stays the one the workers give.
func holdReplayPlacesTx(ctx context.Context, tx pgx.Tx, jobs []WaitingJob) error {
	runs, err := replayRunsTx(ctx, tx)
	if err != nil {
		return err
	}
	var ids []int64
	byID := map[int64]*WaitingJob{}
	for i, j := range jobs {
		if _, ok := runs[replayKey{strings.ToLower(j.Item.Repo), j.Item.Number}]; ok && j.takeable && j.Item.Kind == KindIssue {
			ids, byID[j.JobID] = append(ids, j.JobID), &jobs[i]
		}
	}
	if len(ids) == 0 {
		return nil
	}
	queued, err := queuedTx(ctx, tx, `j.id = ANY(@ids)`, pgx.NamedArgs{"ids": ids})
	if err != nil {
		return err
	}
	kept, err := withoutHeld(runs, queued, func(name string) (bool, error) {
		run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+` FROM replay_runs WHERE name = $1`, name))
		if err != nil {
			return false, fmt.Errorf("store: replay run %s: %w", name, err)
		}
		may, _, err := judgeRunTx(ctx, tx, run)
		return may, err
	})
	if err != nil {
		return err
	}
	for _, j := range byID {
		j.takeable = false
	}
	for _, c := range kept {
		byID[c.job].takeable = true
	}
	return nil
}

// maySessionTx locks the run and says whether a session of it may start, and
// stops the run that may start none any more.
func (s *Store) maySessionTx(ctx context.Context, tx pgx.Tx, name string) (bool, error) {
	run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+` FROM replay_runs WHERE name = $1 FOR UPDATE`, name))
	if err != nil {
		return false, fmt.Errorf("store: replay run %s: %w", name, err)
	}
	may, stop, err := judgeRunTx(ctx, tx, run)
	if err != nil || stop == "" {
		return may, err
	}
	return false, s.endReplayTx(ctx, tx, name, ReplayStopped, stop)
}

// judgeRunTx says whether a session of the run may start now, and why the run
// has to be stopped, empty when it has not.
func judgeRunTx(ctx context.Context, tx pgx.Tx, run ReplayRun) (may bool, stop string, err error) {
	if run.State != ReplayRunning {
		return false, "", nil
	}
	marked, err := sandboxTx(ctx, tx, run.Repo)
	if err != nil {
		return false, "", err
	}
	if !marked {
		return false, ReplayNoSandbox, nil
	}
	cost, err := replayCostTx(ctx, tx, run)
	if err != nil {
		return false, "", err
	}
	switch {
	case cost.live > 0:
		return false, "", nil
	case cost.unknown > 0:
		return false, "the cost of a session is not known", nil
	case cost.reached:
		return false, fmt.Sprintf("the known cost of %.2f USD reached the limit of %.2f USD", cost.spent, run.LimitUSD), nil
	}
	return true, "", nil
}

// replayCost is what the sessions of a run cost: the live ones, those that ended
// without a known cost, the known sum and whether it reached the limit.
type replayCost struct {
	live, unknown int
	reached       bool
	spent         float64
}

func replayCostTx(ctx context.Context, tx pgx.Tx, run ReplayRun) (replayCost, error) {
	var c replayCost
	// As the cost of a day: the sum is exact, and the result of a session whose
	// lease was lost is in its refusal.
	err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE l.released_at IS NULL),
			count(*) FILTER (WHERE l.released_at IS NOT NULL AND r.payload->'usage'->>'cost_usd' IS NULL),
			coalesce(sum((r.payload->'usage'->>'cost_usd')::numeric), 0) >= $4::float8::numeric,
			coalesce(sum((r.payload->'usage'->>'cost_usd')::numeric), 0)::float8
		FROM replay_items ri
		JOIN leases l ON lower(l.item_repo) = lower($2) AND l.item_number = ri.issue AND l.item_kind = $5
		LEFT JOIN events r ON r.source = $3 AND r.key = CASE l.release
			WHEN 'expired' THEN 'result_refused/' || l.id || '/' || l.fencing_token || '/' || l.worker_id
			ELSE 'result/' || l.id END
		WHERE ri.run = $1`, run.Name, run.Repo, SourceDispatcher, run.LimitUSD, KindIssue).Scan(&c.live, &c.unknown, &c.reached, &c.spent)
	if err != nil {
		return c, fmt.Errorf("store: cost of replay run %s: %w", run.Name, err)
	}
	return c, nil
}

// ReplayNoSandbox is the reason of a run stopped because its repository lost
// the mark.
const ReplayNoSandbox = "the repository is no longer marked as a sandbox"
