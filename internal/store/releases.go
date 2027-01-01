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

	"github.com/jackc/pgx/v5"
)

// NewRelease is a release to start (ADR 0008).
type NewRelease struct {
	Repo string
	// Flow is the name of the flow of releases, Version the one it runs on.
	Flow    string
	Version int
	// Requested is the type of the event that starts it, StepNew the step it
	// starts in and Ended the steps of a release that is over.
	Requested string
	StepNew   string
	Ended     []string
	// Milestone is the number of the milestone that starts it, zero for none:
	// one starts at most one release. Payload is that of the request and State
	// the first state of the release; both may be nil.
	Milestone int
	Payload   json.RawMessage
	State     json.RawMessage
}

// StartRelease starts a release in one transaction: it takes a number, appends
// the event that requests it and writes its row. While a release of the
// repository has not ended it returns that one, with started false. The
// repository is written as a user was granted it, if one was.
func (s *Store) StartRelease(ctx context.Context, release NewRelease) (ref ItemRef, started bool, err error) {
	if !repoPattern.MatchString(release.Repo) {
		return ItemRef{}, false, fmt.Errorf("store: %q is not a repository (owner/name)", release.Repo)
	}
	if release.Flow == "" || release.Version < 1 || release.Requested == "" || release.StepNew == "" || len(release.Ended) == 0 {
		return ItemRef{}, false, errors.New("store: a release needs a flow, its version, an event, a first step and its last ones")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		ref, started = ItemRef{Kind: KindRelease}, false
		err := tx.QueryRow(ctx, `SELECT repo FROM user_repos WHERE lower(repo) = lower($1) ORDER BY repo = $1 DESC, repo LIMIT 1`,
			release.Repo).Scan(&ref.Repo)
		if errors.Is(err, pgx.ErrNoRows) {
			ref.Repo = release.Repo
		} else if err != nil {
			return err
		}
		// One start of a repository at a time, so the check below holds.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(lower($1), 0))`, "release:"+ref.Repo); err != nil {
			return err
		}
		if err := s.refuseRemoved(ctx, tx, ref.Repo); err != nil {
			return err
		}
		var repo string
		var number int
		if release.Milestone > 0 {
			err := tx.QueryRow(ctx, milestoneReleaseQuery, ref.Repo, KindRelease, SourceDispatcher, release.Requested,
				release.Milestone).Scan(&repo, &number)
			if err == nil {
				ref.Repo, ref.Number = repo, number
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		err = tx.QueryRow(ctx, `
			SELECT repo, number FROM items WHERE lower(repo) = lower($1) AND kind = $2 AND step <> ALL($3)`,
			ref.Repo, KindRelease, release.Ended).Scan(&repo, &number)
		if err == nil {
			ref.Repo, ref.Number = repo, number
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nextval('release_numbers')`).Scan(&ref.Number); err != nil {
			return err
		}
		if _, _, err := s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: "release/" + ref.Repo + "/" + strconv.Itoa(ref.Number),
			Type: release.Requested, Item: &ref, Payload: release.Payload,
		}); err != nil {
			return err
		}
		started = true
		return s.PutItem(ctx, tx, Item{Ref: ref, FlowName: release.Flow, FlowVersion: release.Version, Step: release.StepNew, State: release.State})
	})
	if err != nil {
		return ItemRef{}, false, err
	}
	return ref, started, nil
}

const milestoneReleaseQuery = `
	SELECT item_repo, item_number FROM events
	WHERE lower(item_repo) = lower($1) AND item_kind = $2 AND source = $3 AND type = $4
		AND payload->'milestone'->>'number' = $5::int::text
	LIMIT 1`

// MilestoneReleased reports whether the milestone started a release, which the
// event of the type requested records.
func (s *Store) MilestoneReleased(ctx context.Context, repo, requested string, milestone int) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var itemRepo string
	var number int
	err := s.pool.QueryRow(ctx, milestoneReleaseQuery, repo, KindRelease, SourceDispatcher, requested, milestone).
		Scan(&itemRepo, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: release of a milestone: %w", err)
	}
	return true, nil
}

// LastRepoNote returns the position and payload of the last event of the type
// whose payload names the repository, zero and nil when there is none.
func (s *Store) LastRepoNote(ctx context.Context, typ, repo string) (int64, json.RawMessage, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var position int64
	var payload []byte
	err := s.pool.QueryRow(ctx, `
		SELECT position, payload FROM events WHERE source = $1 AND type = $2 AND lower(payload->>'repo') = lower($3)
		ORDER BY position DESC LIMIT 1`, SourceDispatcher, typ, repo).Scan(&position, &payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("store: last note: %w", err)
	}
	return position, payload, nil
}

// LatestRelease returns the newest release of a repository, which is the open
// one if there is one, or ErrNotFound. The repository is compared without case.
func (s *Store) LatestRelease(ctx context.Context, repo string) (Item, error) {
	bounded, cancel := s.bound(ctx)
	defer cancel()
	ref := ItemRef{Kind: KindRelease}
	err := s.pool.QueryRow(bounded, `
		SELECT repo, number FROM items WHERE lower(repo) = lower($1) AND kind = $2 ORDER BY number DESC LIMIT 1`,
		repo, KindRelease).Scan(&ref.Repo, &ref.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, fmt.Errorf("release of %s: %w", repo, ErrNotFound)
	}
	if err != nil {
		return Item{}, fmt.Errorf("store: latest release: %w", err)
	}
	return s.GetItem(ctx, ref)
}

// LastReleaseMerge returns the payload of the last event of the type among the
// releases of the repository, nil when there is none.
func (s *Store) LastReleaseMerge(ctx context.Context, repo, typ string) (json.RawMessage, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var payload []byte
	err := s.pool.QueryRow(ctx, `
		SELECT payload FROM events WHERE lower(item_repo) = lower($1) AND item_kind = $2 AND source = $3 AND type = $4
		ORDER BY position DESC LIMIT 1`, repo, KindRelease, SourceDispatcher, typ).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: last merged release: %w", err)
	}
	return payload, nil
}

// HasReleaseSection reports whether the last recorded start of the dispatcher
// names a release section for the repository. The repository is compared without case.
func (s *Store) HasReleaseSection(ctx context.Context, repo string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var payload []byte
	err := s.pool.QueryRow(ctx, `
		SELECT payload FROM events WHERE source = $1 AND type = $2 ORDER BY position DESC LIMIT 1`,
		SourceDispatcher, EventDispatcherStarted).Scan(&payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: release sections: %w", err)
	}
	var start DispatcherStart
	if err := json.Unmarshal(payload, &start); err != nil {
		return false, fmt.Errorf("store: release sections: %w", err)
	}
	return slices.ContainsFunc(start.ReleaseRepos, func(r string) bool { return strings.EqualFold(r, repo) }), nil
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
	// Deployment is that of the release, nil without one.
	Deployment *Deployment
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
				ORDER BY e.position DESC LIMIT 1),
			d.deployed, d.version, d.worker, d.reason
		FROM (
			SELECT i.repo, i.number, i.kind, coalesce(u.name, $3::jsonb ->> lower(i.repo), '') AS user_name, i.step, i.state,
				row_number() OVER (PARTITION BY lower(i.repo) ORDER BY i.number DESC) AS nth
			FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
			WHERE i.kind = $4 AND `+itemVisible+`
		) r
		LEFT JOIN LATERAL (
			SELECT state AS deployed, version, worker, reason FROM deployments
			WHERE deployments.repo = r.repo AND deployments.release_number = r.number) d ON true
		WHERE nth <= 2
		ORDER BY lower(repo), number DESC`, reader.All, reader.User, users, KindRelease, SourceDispatcher)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ReleaseRow, error) {
		var r ReleaseRow
		var state []byte
		var deployed, version, worker, reason *string
		err := row.Scan(&r.Ref.Repo, &r.Ref.Number, &r.Ref.Kind, &r.User, &r.Step, &state, &r.StepChangedAt,
			&deployed, &version, &worker, &reason)
		r.State = state
		if deployed != nil {
			r.Deployment = &Deployment{State: *deployed, Version: *version, Worker: *worker, Reason: *reason}
		}
		return r, err
	})
}
