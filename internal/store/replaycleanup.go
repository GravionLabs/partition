// What ends a replay run and what follows its end (docs/replay.md): the stop by
// a person, the clean-up and what partition replay show reads.

package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ofReplay holds when the issue was written for a replay run.
func ofReplay(repo, number string) string {
	return `EXISTS (SELECT 1 FROM replay_items ri JOIN replay_runs rr ON rr.name = ri.run
		WHERE lower(rr.repo) = lower(` + repo + `) AND ri.issue = ` + number + `)`
}

// ReplayStoppedBy starts the reason of a run a person stopped.
const ReplayStoppedBy = "stopped by "

// StopReplayBy ends a running run as stopped by the person and cancels every
// job of its items: a running session loses its lease. A run that ended is
// refused with its state.
func (s *Store) StopReplayBy(ctx context.Context, name, by string) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		// The lock first, as a claim takes it before it takes a job.
		run, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+` FROM replay_runs WHERE name = $1 FOR UPDATE`, name))
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("there is no replay run %s: %w", name, ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("store: replay run %s: %w", name, err)
		}
		if run.State != ReplayRunning {
			state := run.State
			if run.Reason != "" {
				state += " (" + run.Reason + ")"
			}
			return fmt.Errorf("the replay run %s is not running: it is %s", name, state)
		}
		if err := s.endReplayTx(ctx, tx, name, ReplayStopped, ReplayStoppedBy+by); err != nil {
			return err
		}
		return s.cancelReplayJobsTx(ctx, tx, run)
	})
}

// CancelReplayJobs cancels every job of the items of an ended run.
func (s *Store) CancelReplayJobs(ctx context.Context, run ReplayRun) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error { return s.cancelReplayJobsTx(ctx, tx, run) })
}

func (s *Store) cancelReplayJobsTx(ctx context.Context, tx Tx, run ReplayRun) error {
	rows, err := tx.Query(ctx, `SELECT issue FROM replay_items WHERE run = $1 AND issue IS NOT NULL ORDER BY n`, run.Name)
	if err != nil {
		return fmt.Errorf("store: jobs of replay run %s: %w", run.Name, err)
	}
	issues, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return fmt.Errorf("store: jobs of replay run %s: %w", run.Name, err)
	}
	for _, issue := range issues {
		ref := ItemRef{Repo: run.Repo, Number: issue}
		if err := s.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		if err := s.CancelJobsTx(ctx, tx, ref); err != nil {
			return err
		}
	}
	return nil
}

// ReplayQuiet says whether no session of the run can write any more: it has no
// live lease, and a lease that was taken back is older than a lease lasts, so
// its worker has had a heartbeat refused.
func (s *Store) ReplayQuiet(ctx context.Context, run ReplayRun) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var busy bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM replay_items ri
		JOIN leases l ON lower(l.item_repo) = lower($2) AND l.item_number = ri.issue AND l.item_kind = $3
		WHERE ri.run = $1 AND (l.released_at IS NULL OR l.release = 'expired' AND l.released_at > $4))`,
		run.Name, run.Repo, KindIssue, utc(s.now().Add(-s.leaseDuration))).Scan(&busy)
	if err != nil {
		return false, fmt.Errorf("store: sessions of replay run %s: %w", run.Name, err)
	}
	return !busy, nil
}

// HadSession says whether a session of the issue was ever given out.
func (s *Store) HadSession(ctx context.Context, repo string, issue int) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var had bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leases
		WHERE lower(item_repo) = lower($1) AND item_number = $2 AND item_kind = $3)`, repo, issue, KindIssue).Scan(&had)
	if err != nil {
		return false, fmt.Errorf("store: sessions of %s#%d: %w", repo, issue, err)
	}
	return had, nil
}

// ReplayStatus is a run with what follows its end.
type ReplayStatus struct {
	ReplayRun
	// Cleaned says that nothing of an ended run is left open; CleanupError is
	// why the last try of the clean-up failed.
	Cleaned      bool
	CleanupError string
}

func scanReplayStatus(row pgx.CollectableRow) (ReplayStatus, error) {
	var r ReplayStatus
	err := row.Scan(&r.Name, &r.Set, &r.Repo, &r.ConfigSHA256, &r.LimitUSD, &r.StartedBy, &r.State, &r.Reason, &r.CreatedAt,
		&r.Cleaned, &r.CleanupError)
	return r, err
}

const statusColumns = runColumns + `, cleaned_at IS NOT NULL, cleanup_error`

func (s *Store) replayStatuses(ctx context.Context, where string, args ...any) ([]ReplayStatus, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT `+statusColumns+` FROM replay_runs WHERE `+where+` ORDER BY created_at, name`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: replay runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, scanReplayStatus)
	if err != nil {
		return nil, fmt.Errorf("store: replay runs: %w", err)
	}
	return runs, nil
}

// ReplayRuns returns every run, the oldest first.
func (s *Store) ReplayRuns(ctx context.Context) ([]ReplayStatus, error) {
	return s.replayStatuses(ctx, `true`)
}

// UncleanedReplays returns the ended runs that have something left open.
func (s *Store) UncleanedReplays(ctx context.Context) ([]ReplayStatus, error) {
	return s.replayStatuses(ctx, `state <> 'running' AND cleaned_at IS NULL`)
}

// ReplayItems returns the items of a run in their order.
func (s *Store) ReplayItems(ctx context.Context, run string) ([]ReplayItem, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT `+itemColumns+` FROM replay_items WHERE run = $1 ORDER BY n`, run)
	if err != nil {
		return nil, fmt.Errorf("store: items of replay run %s: %w", run, err)
	}
	items, err := pgx.CollectRows(rows, scanReplayItem)
	if err != nil {
		return nil, fmt.Errorf("store: items of replay run %s: %w", run, err)
	}
	return items, nil
}

// ReplayDetail is what partition replay show says of one run.
type ReplayDetail struct {
	ReplayStatus
	// SpentUSD is the known cost of its sessions, UnknownCost how many ended
	// without one.
	SpentUSD    float64
	UnknownCost int
	// Items have the step they are on as outcome while the run runs.
	Items []ReplayItem
}

// Replay returns one run; ErrNotFound when there is none of the name.
func (s *Store) Replay(ctx context.Context, name string) (ReplayDetail, error) {
	var d ReplayDetail
	runs, err := s.replayStatuses(ctx, `name = $1`, name)
	if err != nil {
		return d, err
	}
	if len(runs) == 0 {
		return d, fmt.Errorf("there is no replay run %s: %w", name, ErrNotFound)
	}
	d.ReplayStatus = runs[0]
	if d.Items, err = s.ReplayItems(ctx, name); err != nil {
		return d, err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		cost, err := replayCostTx(ctx, tx, d.ReplayRun)
		d.SpentUSD, d.UnknownCost = cost.spent, cost.unknown
		if err != nil {
			return err
		}
		for i, item := range d.Items {
			if item.Outcome != "" || item.Issue == 0 {
				continue
			}
			err := tx.QueryRow(ctx, `SELECT coalesce(max(step), '') FROM items WHERE repo = $1 AND number = $2 AND kind = $3`,
				d.Repo, item.Issue, KindIssue).Scan(&d.Items[i].Outcome)
			if err != nil {
				return fmt.Errorf("store: items of replay run %s: %w", name, err)
			}
		}
		return nil
	})
	return d, err
}

// SetReplayCleaned records that nothing of an item is left open.
func (s *Store) SetReplayCleaned(ctx context.Context, run string, n int) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE replay_items SET cleaned = true WHERE run = $1 AND n = $2`, run, n)
	return err
}

// SetReplayCleanup records the end of a try of the clean-up of a run: why it
// failed, or empty when nothing of the run is left open.
func (s *Store) SetReplayCleanup(ctx context.Context, run, failed string) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE replay_runs SET cleanup_error = $2,
		cleaned_at = CASE WHEN $2 = '' THEN $3::timestamptz END WHERE name = $1`, run, failed, utc(s.now()))
	return err
}
