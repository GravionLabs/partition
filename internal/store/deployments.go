// The deployments a worker runs after a release (docs/releases.md#deployment).

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// States of a deployment.
const (
	DeploymentWaiting    = "waiting"
	DeploymentRunning    = "running"
	DeploymentSucceeded  = "succeeded"
	DeploymentFailed     = "failed"
	DeploymentSuperseded = "superseded"
)

// Event types of a deployment, all of the dispatcher and on the release.
const (
	EventDeploymentRequested  = "deployment.requested"
	EventDeploymentStarted    = "deployment.started"
	EventDeploymentSucceeded  = "deployment.succeeded"
	EventDeploymentFailed     = "deployment.failed"
	EventDeploymentSuperseded = "deployment.superseded"
	// EventDeploymentRetried says that a person asked to run it again.
	EventDeploymentRetried = "deployment.retry_requested"
)

// deployMargin is the time beyond the limit of the command within which the
// worker reports, before the dispatcher takes the deployment as failed.
const deployMargin = 5 * time.Minute

// Deployment is the deployment of one release of a repository.
type Deployment struct {
	ID      int64
	Repo    string
	Release int
	Version string
	State   string
	// Worker is the one that has or had it, empty before.
	Worker string
	// Reason says why it failed.
	Reason string
}

const deploymentColumns = `d.id, d.repo, d.release_number, d.version, d.state, d.worker, d.reason`

func scanDeployment(row pgx.CollectableRow) (Deployment, error) {
	var d Deployment
	err := row.Scan(&d.ID, &d.Repo, &d.Release, &d.Version, &d.State, &d.Worker, &d.Reason)
	return d, err
}

func queryDeployments(ctx context.Context, tx Tx, sql string, args ...any) ([]Deployment, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDeployment)
}

// appendDeployment appends an event about a deployment to its release.
func (s *Store) appendDeployment(ctx context.Context, tx Tx, typ, key string, d Deployment, output string) error {
	fields := map[string]any{"deployment": d.ID, "repo": d.Repo, "release": d.Release, "version": d.Version}
	if d.Worker != "" {
		fields["worker"] = d.Worker
	}
	if d.Reason != "" {
		fields["reason"] = d.Reason
	}
	if output != "" {
		fields["output"] = output
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: "deployment/" + strconv.FormatInt(d.ID, 10) + "/" + key,
		Type: typ, Item: &ItemRef{Repo: d.Repo, Number: d.Release, Kind: KindRelease}, Payload: payload,
	})
	return err
}

// RequestDeploymentTx records the deployment of a release that was published,
// in the caller's transaction. Nothing happens when no worker of the
// repository announces it. A deployment that still waits is superseded: only
// the newest is deployed. A version no command may be given makes a failed one.
func (s *Store) RequestDeploymentTx(ctx context.Context, tx Tx, release ItemRef, version string) error {
	var announced bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM workers w JOIN users u ON u.id = w.user_id
			JOIN user_repos r ON r.user_id = w.user_id
			WHERE w.revoked_at IS NULL AND u.disabled_at IS NULL
				AND lower(r.repo) = lower($1) AND lower($1) = ANY(w.deploys))`, release.Repo).Scan(&announced); err != nil {
		return fmt.Errorf("store: request deployment: %w", err)
	}
	if !announced {
		return nil
	}
	d := Deployment{Repo: release.Repo, Release: release.Number, Version: version, State: DeploymentWaiting}
	if !protocol.ValidDeployVersion(version) {
		d.Version, d.State, d.Reason = "", DeploymentFailed, "the release names no version a command can be given"
	}
	now := utc(s.now())
	err := tx.QueryRow(ctx, `
		INSERT INTO deployments (repo, release_number, version, state, reason, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (repo, release_number) DO NOTHING RETURNING id`,
		d.Repo, d.Release, d.Version, d.State, d.Reason, now).Scan(&d.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: request deployment: %w", err)
	}
	older, err := queryDeployments(ctx, tx, `
		UPDATE deployments d SET state = 'superseded', ended_at = $3
		WHERE lower(d.repo) = lower($1) AND d.state = 'waiting' AND d.id < $2
		RETURNING `+deploymentColumns, d.Repo, d.ID, now)
	if err != nil {
		return fmt.Errorf("store: request deployment: %w", err)
	}
	for _, o := range older {
		if err := s.appendDeployment(ctx, tx, EventDeploymentSuperseded, "superseded", o, ""); err != nil {
			return err
		}
	}
	typ := EventDeploymentRequested
	if d.State == DeploymentFailed {
		typ = EventDeploymentFailed
	}
	return s.appendDeployment(ctx, tx, typ, "requested", d, "")
}

// TakeDeployment gives the worker the deployment that waits for one of the
// repositories, and none while one of that repository runs, the instance or
// the repository is paused, or the worker's user is switched off or has no
// right to it. Nil is none.
func (s *Store) TakeDeployment(ctx context.Context, workerID int64, repos []protocol.DeployRepo) (*protocol.Deployment, error) {
	limits := map[string]time.Duration{}
	names := []string{}
	for _, r := range repos {
		name := strings.ToLower(r.Repo)
		limits[name] = time.Duration(r.TimeLimitSeconds) * time.Second
		names = append(names, name)
	}
	var out *protocol.Deployment
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		out = nil
		now := utc(s.now())
		// A pause waits for this, and every later one sees it.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+pauseLock+`)`); err != nil {
			return err
		}
		pauses, err := pausesTx(ctx, tx)
		if err != nil {
			return err
		}
		paused := []string{}
		for _, p := range pauses {
			if p.Kind == PauseNewItems {
				continue
			}
			if p.Repo == "" {
				return nil
			}
			paused = append(paused, strings.ToLower(p.Repo))
		}
		var worker string
		err = tx.QueryRow(ctx, `
			SELECT w.name FROM workers w JOIN users u ON u.id = w.user_id
			WHERE w.id = $1 AND w.revoked_at IS NULL AND u.disabled_at IS NULL FOR UPDATE OF w`, workerID).Scan(&worker)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		waiting, err := queryDeployments(ctx, tx, `
			SELECT `+deploymentColumns+` FROM deployments d
			WHERE d.state = 'waiting' AND lower(d.repo) = ANY($1) AND NOT lower(d.repo) = ANY($2)
				AND EXISTS (SELECT 1 FROM user_repos r JOIN workers w ON w.user_id = r.user_id
					WHERE w.id = $3 AND lower(r.repo) = lower(d.repo))
				AND NOT EXISTS (SELECT 1 FROM deployments o WHERE o.state = 'running' AND lower(o.repo) = lower(d.repo))
			ORDER BY d.id LIMIT 1 FOR UPDATE OF d SKIP LOCKED`, names, paused, workerID)
		if err != nil || len(waiting) == 0 {
			return err
		}
		d := waiting[0]
		d.State, d.Worker = DeploymentRunning, worker
		deadline := now.Add(limits[strings.ToLower(d.Repo)] + deployMargin)
		if _, err := tx.Exec(ctx, `
			UPDATE deployments SET state = 'running', worker_id = $2, worker = $3, started_at = $4, deadline = $5
			WHERE id = $1`, d.ID, workerID, worker, now, deadline); err != nil {
			return err
		}
		out = &protocol.Deployment{ID: d.ID, Repo: d.Repo, Version: d.Version}
		// A retried one starts again: the key holds the time.
		return s.appendDeployment(ctx, tx, EventDeploymentStarted, "started/"+now.Format(time.RFC3339Nano), d, "")
	})
	// Two workers at once: the other has it.
	if isUniqueViolation(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: take deployment: %w", err)
	}
	return out, nil
}

// FinishDeployment records the end of a deployment of the worker. One that is
// not the worker's, or ran again meanwhile, is ErrLeaseLost. A result that is
// sent again is taken without a second event.
func (s *Store) FinishDeployment(ctx context.Context, workerID int64, res protocol.DeployResultRequest) error {
	state := DeploymentSucceeded
	reason := ""
	output := ""
	if res.Outcome != protocol.DeploySucceeded {
		state, reason, output = DeploymentFailed, res.Reason, res.Output
		if reason == "" {
			reason = "the command " + strings.ReplaceAll(res.Outcome, "_", " ")
		}
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var d Deployment
		var owner *int64
		var lost bool
		var started *time.Time
		err := tx.QueryRow(ctx, `
			SELECT `+deploymentColumns+`, d.worker_id, d.lost, d.started_at FROM deployments d WHERE d.id = $1 FOR UPDATE`, res.ID).
			Scan(&d.ID, &d.Repo, &d.Release, &d.Version, &d.State, &d.Worker, &d.Reason, &owner, &lost, &started)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLeaseLost
		}
		if err != nil {
			return err
		}
		switch {
		case owner == nil || *owner != workerID || started == nil:
			return ErrLeaseLost
		case d.State == DeploymentRunning || d.State == DeploymentFailed && lost:
		case d.State == state:
			return nil
		default:
			return ErrLeaseLost
		}
		d.State, d.Reason = state, reason
		if _, err := tx.Exec(ctx, `UPDATE deployments SET state = $2, reason = $3, lost = false, ended_at = $4 WHERE id = $1`,
			d.ID, state, reason, utc(s.now())); err != nil {
			return err
		}
		typ := EventDeploymentSucceeded
		if state == DeploymentFailed {
			typ = EventDeploymentFailed
		}
		return s.appendDeployment(ctx, tx, typ, "ended/"+started.UTC().Format(time.RFC3339Nano), d, output)
	})
}

// ExpireDeployments fails the running deployments whose worker did not report
// in time. They are not run again by themselves.
func (s *Store) ExpireDeployments(ctx context.Context, now time.Time) error {
	now = utc(now)
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		expired, err := queryDeployments(ctx, tx, `
			UPDATE deployments d SET state = 'failed', lost = true, ended_at = $1,
				reason = 'the worker did not report in time'
			WHERE d.state = 'running' AND d.deadline <= $1
			RETURNING `+deploymentColumns, now)
		if err != nil {
			return err
		}
		for _, d := range expired {
			if err := s.appendDeployment(ctx, tx, EventDeploymentFailed, "lost/"+now.Format(time.RFC3339Nano), d, ""); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: expire deployments: %w", err)
	}
	return nil
}

// RetryDeployment lets the newest deployment of a repository run again, which
// must have failed.
func (s *Store) RetryDeployment(ctx context.Context, repo string) (Deployment, error) {
	var out Deployment
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		found, err := queryDeployments(ctx, tx, `
			SELECT `+deploymentColumns+` FROM deployments d WHERE lower(d.repo) = lower($1)
			ORDER BY d.id DESC LIMIT 1 FOR UPDATE`, repo)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return fmt.Errorf("%s has no deployment: %w", repo, ErrNotFound)
		}
		out = found[0]
		if out.State != DeploymentFailed {
			return fmt.Errorf("the newest deployment of %s is %s, only a failed one runs again", repo, out.State)
		}
		if out.Version == "" {
			return fmt.Errorf("the release of %s names no version a command can be given", repo)
		}
		out.State, out.Reason, out.Worker = DeploymentWaiting, "", ""
		if _, err := tx.Exec(ctx, `
			UPDATE deployments SET state = 'waiting', reason = '', lost = false, worker_id = NULL, worker = '',
				started_at = NULL, ended_at = NULL, deadline = NULL WHERE id = $1`, out.ID); err != nil {
			return err
		}
		return s.appendDeployment(ctx, tx, EventDeploymentRetried, "retry/"+utc(s.now()).Format(time.RFC3339Nano), out, "")
	})
	return out, err
}

// LatestDeployment returns the newest deployment of a repository, ErrNotFound
// for none.
func (s *Store) LatestDeployment(ctx context.Context, repo string) (Deployment, error) {
	all, err := s.deployments(ctx, `SELECT `+deploymentColumns+` FROM deployments d
		WHERE lower(d.repo) = lower($1) ORDER BY d.id DESC LIMIT 1`, repo)
	if err != nil {
		return Deployment{}, err
	}
	if len(all) == 0 {
		return Deployment{}, ErrNotFound
	}
	return all[0], nil
}

// DeploymentsOf returns the deployments of the releases.
func (s *Store) DeploymentsOf(ctx context.Context, releases []ItemRef) ([]Deployment, error) {
	repos := make([]string, len(releases))
	numbers := make([]int, len(releases))
	for i, r := range releases {
		repos[i], numbers[i] = r.Repo, r.Number
	}
	return s.deployments(ctx, `SELECT `+deploymentColumns+` FROM deployments d
		JOIN unnest($1::text[], $2::integer[]) AS r(repo, number) ON r.repo = d.repo AND r.number = d.release_number`,
		repos, numbers)
}

func (s *Store) deployments(ctx context.Context, sql string, args ...any) ([]Deployment, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("store: deployments: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanDeployment)
	if err != nil {
		return nil, fmt.Errorf("store: deployments: %w", err)
	}
	return out, nil
}
