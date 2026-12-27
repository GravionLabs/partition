// The repair of a red base: the issue that the log names for the current red
// phase of a repository. Its sessions come ahead of all other work but the test
// of a release candidate (docs/queue.md#the-repair-of-a-red-base). No label and
// no text of GitHub makes an issue the repair.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// EventBaseRepair is events.BaseRepair; that package imports this one.
const EventBaseRepair = "base.repair"

// RepairByPerson is the via of a repair a person named. It counts before the
// answer of any session, also a later one.
const RepairByPerson = "person"

// ErrBaseNotRed says that the base of the repository is not red.
var ErrBaseNotRed = errors.New("store: the base of the repository is not red")

// RedPhaseTx returns the key of the base.red event of the red phase the base of
// the repository is in; empty when it is not red.
func (s *Store) RedPhaseTx(ctx context.Context, tx Tx, repo string) (string, error) {
	phases, err := redPhasesTx(ctx, tx, []string{repo})
	return phases[repo], err
}

// redPhasesTx returns the red phase of each of the repositories that has one.
func redPhasesTx(ctx context.Context, tx pgx.Tx, repos []string) (map[string]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.repo, e.key
		FROM unnest($1::text[]) r(repo)
		CROSS JOIN LATERAL (
			SELECT type, key FROM events
			WHERE source = $2 AND item_repo IS NULL AND type IN ($3, $4) AND starts_with(key, r.repo || '#0/')
			ORDER BY position DESC LIMIT 1
		) e
		WHERE e.type = $3`, repos, SourceGitHub, eventBaseRed, eventBaseGreen)
	if err != nil {
		return nil, fmt.Errorf("store: red phases: %w", err)
	}
	out := map[string]string{}
	var repo, key string
	_, err = pgx.ForEachRow(rows, []any{&repo, &key}, func() error {
		out[repo] = key
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: red phases: %w", err)
	}
	return out, nil
}

// BaseGreenSinceRepairTx reports whether the base of the repository of the item
// was green again after its last repair session was started: a red phase that
// is current then is another one than the session was started for. A red phase
// that the log has only after the start, with no green between, is the one the
// session saw first.
func (s *Store) BaseGreenSinceRepairTx(ctx context.Context, tx Tx, item ItemRef) (bool, error) {
	var green bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM events
			WHERE source = $1 AND item_repo IS NULL AND type = $2 AND starts_with(key, $3::text || '#0/')
				AND position > (
					SELECT max(position) FROM events
					WHERE item_repo = $3 AND item_number = $4 AND item_kind = $5 AND source = $6 AND type = $7))`,
		SourceGitHub, eventBaseGreen, item.Repo, item.Number, item.Kind, SourceDispatcher, eventRepairSession).Scan(&green)
	if err != nil {
		return false, fmt.Errorf("store: repair session of %s: %w", item, err)
	}
	return green, nil
}

// redRepairsTx returns the issues that repair a base of the repositories that is
// red now: of each red phase the one a person named last, else the one a session
// named last.
func redRepairsTx(ctx context.Context, tx pgx.Tx, repos []string) (map[issueKey]bool, error) {
	out := map[issueKey]bool{}
	if len(repos) == 0 {
		return out, nil
	}
	phases, err := redPhasesTx(ctx, tx, repos)
	if err != nil || len(phases) == 0 {
		return out, err
	}
	keys := make([]string, 0, len(phases))
	for _, key := range phases {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (payload->>'phase') payload->>'repo', (payload->>'number')::integer
		FROM events
		WHERE source = $1 AND type = $2 AND item_repo IS NULL AND payload->>'phase' = ANY($3)
		ORDER BY payload->>'phase', (payload->>'via' = $4) DESC, position DESC`,
		SourceDispatcher, EventBaseRepair, keys, RepairByPerson)
	if err != nil {
		return nil, fmt.Errorf("store: red repairs: %w", err)
	}
	var ref ItemRef
	_, err = pgx.ForEachRow(rows, []any{&ref.Repo, &ref.Number}, func() error {
		ref.Kind = KindIssue
		out[keyOf(ref)] = true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: red repairs: %w", err)
	}
	return out, nil
}

// BaseRepairSpec names an issue of a repository as the repair of a red phase.
type BaseRepairSpec struct {
	Repo   string
	Number int
	// Phase is the key of the base.red event, Via and By say who knows it, and
	// Key makes the event one of a kind.
	Phase, Via, By, Key string
}

// NameRepairTx appends base.repair in the caller's transaction.
func (s *Store) NameRepairTx(ctx context.Context, tx Tx, spec BaseRepairSpec) error {
	payload, err := json.Marshal(map[string]any{
		"repo": spec.Repo, "number": spec.Number, "phase": spec.Phase, "via": spec.Via, "by": spec.By,
	})
	if err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: spec.Phase + "/" + EventBaseRepair + "/" + spec.Key,
		Type: EventBaseRepair, Payload: payload,
	})
	return err
}

// NameRepair names an issue as the repair of the red base of its repository for
// a person. It is ErrBaseNotRed when that base is not red.
func (s *Store) NameRepair(ctx context.Context, ref ItemRef, by string) error {
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		// The person may write the name of the repository in another case.
		repo := ref.Repo
		err := tx.QueryRow(ctx, `
			SELECT payload->>'repo' FROM events
			WHERE source = $1 AND type = $2 AND item_repo IS NULL AND lower(payload->>'repo') = lower($3)
			ORDER BY position DESC LIMIT 1`, SourceGitHub, eventBaseRed, ref.Repo).Scan(&repo)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		phase, err := s.RedPhaseTx(ctx, tx, repo)
		if err != nil {
			return err
		}
		if phase == "" {
			return ErrBaseNotRed
		}
		return s.NameRepairTx(ctx, tx, BaseRepairSpec{
			Repo: repo, Number: ref.Number, Phase: phase, Via: RepairByPerson, By: by,
			Key: strconv.FormatInt(s.now().UnixNano(), 10),
		})
	})
	if err != nil && !errors.Is(err, ErrBaseNotRed) {
		return fmt.Errorf("store: name repair: %w", err)
	}
	return err
}

// TaskCauseTx returns the cause the task was requested with.
func (s *Store) TaskCauseTx(ctx context.Context, tx Tx, task ItemRef) (string, error) {
	var cause string
	err := tx.QueryRow(ctx, `
		SELECT coalesce(payload->>'cause', '') FROM events
		WHERE item_repo = $1 AND item_number = $2 AND item_kind = $3 AND source = $4 AND type = $5
		ORDER BY position LIMIT 1`, task.Repo, task.Number, task.Kind, SourceDispatcher, eventTaskRequested).Scan(&cause)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("store: cause of %s: %w", task, err)
	}
	return cause, nil
}

// The types of the events that request a task and that are appended with every
// repair session, flow.EventTaskRequested and flow.EventRepairSession: the store
// does not know the flows.
const (
	eventTaskRequested = "task.requested"
	eventRepairSession = "item.repair_session"
)

// ItemStarted says whether a worker ever had a session of the item.
func (s *Store) ItemStarted(ctx context.Context, item ItemRef) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var started bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM river_job j JOIN leases l ON l.job_id = j.id WHERE `+jobOfItem+`)`,
		JobKind, item.Repo, item.Number, item.Kind).Scan(&started)
	if err != nil {
		return false, fmt.Errorf("store: sessions of %s: %w", item, err)
	}
	return started, nil
}
