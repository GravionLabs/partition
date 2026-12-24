// A pause stops new work, of the instance or of one repository. It is in the
// event log only: of the events of a scope the last one counts, so it survives
// a restart and says who asked.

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

// Types of the events of a pause. They are of the dispatcher and of no item;
// their payload is a pausePayload.
const (
	EventPaused   = "dispatch.paused"
	EventUnpaused = "dispatch.unpaused"
)

// pauseLock is the advisory lock of the pauses: a change takes it alone, a
// claim shares it, so no claim leases a job after a pause has returned.
const pauseLock = `hashtextextended('partition/pause', 0)`

// Pause is a pause that holds.
type Pause struct {
	// Repo is the paused repository, empty for the instance.
	Repo   string
	Reason string
	// By names who asked.
	By    string
	Since time.Time
}

// Pauses are the pauses that hold, that of the instance first.
type Pauses []Pause

// Covering returns the pause that holds the repository, that of the instance
// before its own, and whether there is one.
func (p Pauses) Covering(repo string) (Pause, bool) {
	i := slices.IndexFunc(p, func(p Pause) bool { return p.Repo == "" || strings.EqualFold(p.Repo, repo) })
	if i < 0 {
		return Pause{}, false
	}
	return p[i], true
}

type pausePayload struct {
	Repo   string `json:"repo,omitempty"`
	Reason string `json:"reason,omitempty"`
	By     string `json:"by"`
	Via    Via    `json:"via,omitempty"`
}

// Via says where a change by a person came from; empty is the command line.
type Via string

// ViaWeb is the Via of a change through the web listener.
const ViaWeb Via = "web"

func viaOf(via []Via) Via {
	if len(via) == 0 {
		return ""
	}
	return via[0]
}

// ErrNotGranted refuses the pause of a repository no user has.
var ErrNotGranted = errors.New("not granted to any user")

// Pauses returns the pauses that hold.
func (s *Store) Pauses(ctx context.Context) (Pauses, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return pausesTx(ctx, s.pool)
}

// PausesTx is Pauses in the caller's transaction.
func (s *Store) PausesTx(ctx context.Context, tx Tx) (Pauses, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return pausesTx(ctx, tx)
}

func pausesTx(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (Pauses, error) {
	// The types are literals, so the partial index serves the query.
	rows, err := q.Query(ctx, `
		SELECT type, payload, created_at FROM (
			SELECT DISTINCT ON (lower(coalesce(payload->>'repo', ''))) lower(coalesce(payload->>'repo', '')) AS scope,
				type, payload, created_at
			FROM events
			WHERE type IN ('dispatch.paused', 'dispatch.unpaused') AND source = $1
			ORDER BY lower(coalesce(payload->>'repo', '')), position DESC
		) last
		WHERE type = 'dispatch.paused'
		ORDER BY scope`, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: pauses: %w", err)
	}
	pauses, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Pause, error) {
		var typ string
		var raw []byte
		var since time.Time
		if err := row.Scan(&typ, &raw, &since); err != nil {
			return Pause{}, err
		}
		var p pausePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return Pause{}, err
		}
		return Pause{Repo: p.Repo, Reason: p.Reason, By: p.By, Since: since.UTC()}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: pauses: %w", err)
	}
	return pauses, nil
}

// PausedTx returns how long the repository was paused up to until, by itself
// or with the instance. Time under both pauses counts once.
func (s *Store) PausedTx(ctx context.Context, tx Tx, repo string, until time.Time) (time.Duration, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		SELECT type, lower(coalesce(payload->>'repo', '')), created_at FROM events
		WHERE type IN ('dispatch.paused', 'dispatch.unpaused') AND source = $1 AND created_at <= $2
			AND lower(coalesce(payload->>'repo', '')) IN ('', lower($3))
		ORDER BY position`, SourceDispatcher, utc(until), repo)
	if err != nil {
		return 0, fmt.Errorf("store: paused time: %w", err)
	}
	var (
		typ, scope string
		at, since  time.Time
		total      time.Duration
		holding    = map[string]bool{}
	)
	if _, err := pgx.ForEachRow(rows, []any{&typ, &scope, &at}, func() error {
		before := len(holding)
		if typ == EventPaused {
			holding[scope] = true
		} else {
			delete(holding, scope)
		}
		switch {
		case before == 0 && len(holding) > 0:
			since = at
		case before > 0 && len(holding) == 0:
			total += at.Sub(since)
		}
		return nil
	}); err != nil {
		return 0, fmt.Errorf("store: paused time: %w", err)
	}
	if len(holding) > 0 {
		total += until.Sub(since)
	}
	return total, nil
}

// Pause stops new work in the repository, or with an empty one in the
// instance. A scope that is paused already is left as it is, with its reason:
// changed is false and held is the pause that holds. A repository must be
// granted to a user, so a mistyped name is refused.
func (s *Store) Pause(ctx context.Context, repo, reason, by string, via ...Via) (held Pause, changed bool, err error) {
	return s.setPause(ctx, EventPaused, repo, reason, by, viaOf(via))
}

// Unpause ends the pause of exactly this scope: that of the instance leaves
// those of repositories, and the other way around. held is the pause that
// ended; changed is false when there was none.
func (s *Store) Unpause(ctx context.Context, repo, by string, via ...Via) (held Pause, changed bool, err error) {
	return s.setPause(ctx, EventUnpaused, repo, "", by, viaOf(via))
}

func (s *Store) setPause(ctx context.Context, typ, repo, reason, by string, via Via) (held Pause, changed bool, err error) {
	if repo != "" && !repoPattern.MatchString(repo) {
		return Pause{}, false, fmt.Errorf("store: %q is not owner/name", repo)
	}
	if by == "" {
		return Pause{}, false, errors.New("store: a pause needs who asks for it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		held, changed = Pause{}, false
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+pauseLock+`)`); err != nil {
			return err
		}
		pauses, err := pausesTx(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(pauses, func(p Pause) bool { return strings.EqualFold(p.Repo, repo) })
		if i >= 0 {
			held = pauses[i]
		}
		if (typ == EventPaused) == (i >= 0) {
			return nil
		}
		if typ == EventPaused && repo != "" {
			var granted bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_repos WHERE lower(repo) = lower($1))`, repo).Scan(&granted); err != nil {
				return err
			}
			if !granted {
				return fmt.Errorf("store: %s is %w", repo, ErrNotGranted)
			}
		}
		payload, err := json.Marshal(pausePayload{Repo: repo, Reason: reason, By: by, Via: via})
		if err != nil {
			return err
		}
		// The lock makes the last position of the events of pauses stable.
		var last int64
		if err := tx.QueryRow(ctx, `
			SELECT coalesce(max(position), 0) FROM events WHERE type IN ('dispatch.paused', 'dispatch.unpaused')`).Scan(&last); err != nil {
			return err
		}
		if _, _, err := s.appendEvent(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: "pause/" + strings.ToLower(repo) + "/" + strconv.FormatInt(last, 10),
			Type: typ, Payload: payload,
		}); err != nil {
			return err
		}
		changed = true
		if typ == EventPaused {
			held = Pause{Repo: repo, Reason: reason, By: by, Since: utc(s.now())}
		}
		return nil
	})
	return held, changed, err
}
