// The priority of an issue changes the order in which the claim serves its
// jobs, and nothing else. It belongs to repository and number, not to a job: an
// issue that waits for a blocker has none. It is in the event log only, where
// the last event of an issue counts. The open blockers of a high issue count as
// high too, over any number of steps, as far as the blockers are known and
// their repositories are of the same user.

package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// EventPriorityChanged is the event of a change of a priority. It is of the
// dispatcher and of no item, so no flow decides on it; its payload is a
// priorityPayload.
const EventPriorityChanged = "priority.changed"

// Priority is how urgent an issue is.
type Priority string

// The priorities; an issue without one is normal.
const (
	PriorityHigh   Priority = "high"
	PriorityNormal Priority = "normal"
	PriorityLow    Priority = "low"
)

// Why a priority ends without a person.
const (
	EndMerged = "merged"
	EndClosed = "closed"
)

// priorityByEnd is who ends the priority of a merged or closed issue.
const priorityByEnd = "partition"

// priorityLock is the advisory lock of the changes of priorities.
const priorityLock = `hashtextextended('partition/priority', 0)`

type priorityPayload struct {
	Repo   string   `json:"repo"`
	Number int      `json:"number"`
	Old    Priority `json:"old"`
	New    Priority `json:"new"`
	By     string   `json:"by"`
	Via    Via      `json:"via,omitempty"`
	// Reason is one of End*, for an end without a person.
	Reason string `json:"reason,omitempty"`
}

// IssuePriority is a priority that is not normal.
type IssuePriority struct {
	Ref      ItemRef
	Priority Priority
	// By is who set the priority of the issue itself, empty for an issue that
	// is only raised.
	By string
	// Set is what a person set, normal for an issue that is only raised.
	Set Priority
	// RaisedBy is the high issue that makes this one count as high, nil for
	// one that counts by itself.
	RaisedBy *ItemRef
}

// issueKey is an issue without the case of its repository.
type issueKey struct {
	repo   string
	number int
}

func keyOf(ref ItemRef) issueKey { return issueKey{strings.ToLower(ref.Repo), ref.Number} }

// PriorityState says where an issue stands for partition.
type PriorityState string

// The states of the issue of a change of priority.
const (
	PriorityOfAccepted    PriorityState = "accepted"
	PriorityOfBlocked     PriorityState = "blocked"
	PriorityOfNotAccepted PriorityState = "not_accepted"
)

// PriorityChange is the answer of SetPriority.
type PriorityChange struct {
	Ref      ItemRef
	Old, New Priority
	Changed  bool
	State    PriorityState
	// Unreleased are the blockers, over any number of steps, that nobody
	// released: they are not worked on, whatever their priority.
	Unreleased []ItemRef
	// RaisedBy is the high issue that makes this one count as high.
	RaisedBy *ItemRef
}

// SetPriority sets the priority of an issue. A value it has already writes
// nothing. The repository must be granted to a user, so a mistyped name is
// refused with ErrNotGranted.
func (s *Store) SetPriority(ctx context.Context, ref ItemRef, to Priority, by string, via ...Via) (PriorityChange, error) {
	out := PriorityChange{Ref: ref, New: to}
	switch {
	case ref.Kind != KindIssue || ref.Number < 1 || !repoPattern.MatchString(ref.Repo):
		return out, fmt.Errorf("store: %s is no issue", ref)
	case to != PriorityHigh && to != PriorityNormal && to != PriorityLow:
		return out, fmt.Errorf("store: %q is no priority, want high, normal or low", to)
	case by == "":
		return out, errors.New("store: a priority needs who asks for it")
	}
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		out = PriorityChange{Ref: ref, New: to}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+priorityLock+`)`); err != nil {
			return err
		}
		// The repository keeps the spelling of its grant.
		err := tx.QueryRow(ctx, `SELECT repo FROM user_repos WHERE lower(repo) = lower($1) LIMIT 1`, ref.Repo).Scan(&out.Ref.Repo)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("store: %s is %w", ref.Repo, ErrNotGranted)
		}
		if err != nil {
			return err
		}
		explicit, err := explicitPrioritiesTx(ctx, tx)
		if err != nil {
			return err
		}
		out.Old = PriorityNormal
		if e, ok := explicit[keyOf(ref)]; ok {
			out.Old = e.Set
		}
		if out.Old != to {
			if err := s.appendPriority(ctx, tx, priorityPayload{
				Repo: out.Ref.Repo, Number: ref.Number, Old: out.Old, New: to, By: by, Via: viaOf(via),
			}); err != nil {
				return err
			}
			out.Changed = true
		}
		return s.describePriorityTx(ctx, tx, &out)
	})
	return out, err
}

// describePriorityTx sets the state, the unreleased blockers and the raising
// issue of a change.
func (s *Store) describePriorityTx(ctx context.Context, tx Tx, out *PriorityChange) error {
	graph, err := blockerGraphTx(ctx, tx)
	if err != nil {
		return err
	}
	released, err := releasedTx(ctx, tx)
	if err != nil {
		return err
	}
	accepted, err := acceptedTx(ctx, tx)
	if err != nil {
		return err
	}
	key := keyOf(out.Ref)
	switch {
	case accepted[key]:
		out.State = PriorityOfAccepted
	case released[key]:
		out.State = PriorityOfBlocked
	default:
		out.State = PriorityOfNotAccepted
	}
	for _, ref := range graph.reachable(out.Ref) {
		if k := keyOf(ref); !released[k] && !accepted[k] {
			out.Unreleased = append(out.Unreleased, ref)
		}
	}
	sortRefs(out.Unreleased)
	priorities, err := prioritiesTx(ctx, tx)
	if err != nil {
		return err
	}
	for _, p := range priorities {
		if keyOf(p.Ref) == key {
			out.RaisedBy = p.RaisedBy
		}
	}
	return nil
}

// appendPriority writes a change; the caller holds priorityLock.
func (s *Store) appendPriority(ctx context.Context, tx Tx, p priorityPayload) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	// The lock makes the last position of the changes stable.
	var last int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) FROM events WHERE type = 'priority.changed'`).Scan(&last); err != nil {
		return err
	}
	_, _, err = s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher,
		Key:    "priority/" + strings.ToLower(p.Repo) + "/" + strconv.Itoa(p.Number) + "/" + strconv.FormatInt(last, 10),
		Type:   EventPriorityChanged, Payload: payload,
	})
	return err
}

// EndPriority makes a merged or closed issue normal again; reason is one of
// End*. An issue without a priority writes nothing.
func (s *Store) EndPriority(ctx context.Context, ref ItemRef, reason string) error {
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		return s.endPriorityTx(ctx, tx, ref, reason)
	})
}

func (s *Store) endPriorityTx(ctx context.Context, tx Tx, ref ItemRef, reason string) error {
	// Most issues have none, and take no lock.
	explicit, err := explicitPrioritiesTx(ctx, tx)
	if err != nil {
		return err
	}
	if _, ok := explicit[keyOf(ref)]; !ok {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+priorityLock+`)`); err != nil {
		return err
	}
	if explicit, err = explicitPrioritiesTx(ctx, tx); err != nil {
		return err
	}
	e, ok := explicit[keyOf(ref)]
	if !ok {
		return nil
	}
	return s.appendPriority(ctx, tx, priorityPayload{
		Repo: e.Ref.Repo, Number: ref.Number, Old: e.Set, New: PriorityNormal, By: priorityByEnd, Reason: reason,
	})
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// explicitPrioritiesTx are the priorities a person set that are not normal.
func explicitPrioritiesTx(ctx context.Context, q querier) (map[issueKey]IssuePriority, error) {
	// The type is a literal, so the partial index serves the query.
	rows, err := q.Query(ctx, `
		SELECT DISTINCT ON (lower(payload->>'repo'), (payload->>'number')::integer)
			payload->>'repo', (payload->>'number')::integer, payload->>'new',
			`+nameSince("events.payload->>'by'", "events.position")+`
		FROM events
		WHERE type = 'priority.changed' AND source = $1
		ORDER BY lower(payload->>'repo'), (payload->>'number')::integer, position DESC`, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: priorities: %w", err)
	}
	out := map[issueKey]IssuePriority{}
	var p IssuePriority
	if _, err := pgx.ForEachRow(rows, []any{&p.Ref.Repo, &p.Ref.Number, &p.Set, &p.By}, func() error {
		if p.Set != PriorityNormal {
			p.Priority = p.Set
			out[keyOf(p.Ref)] = p
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: priorities: %w", err)
	}
	return out, nil
}

// blockerGraph holds the open blockers of issues whose repositories are of one
// user with that of the issue.
type blockerGraph struct {
	edges map[issueKey][]ItemRef
}

// reachable are the blockers of the issue over any number of steps, each once
// and without the issue itself, also in a circle.
func (g blockerGraph) reachable(from ItemRef) []ItemRef {
	seen := map[issueKey]bool{keyOf(from): true}
	var out []ItemRef
	next := []ItemRef{from}
	for len(next) > 0 {
		at := next[0]
		next = next[1:]
		for _, b := range g.edges[keyOf(at)] {
			if !seen[keyOf(b)] {
				seen[keyOf(b)] = true
				out, next = append(out, b), append(next, b)
			}
		}
	}
	return out
}

func blockerGraphTx(ctx context.Context, q querier) (blockerGraph, error) {
	g := blockerGraph{edges: map[issueKey][]ItemRef{}}
	// An edge between repositories of different users is left out, so nothing
	// of another user is raised or named.
	rows, err := q.Query(ctx, `
		SELECT b.repo, b.number, x.ref
		FROM issue_blockers b
		CROSS JOIN LATERAL jsonb_array_elements_text(b.blockers) AS x(ref)
		WHERE EXISTS (
			SELECT 1 FROM user_repos a JOIN user_repos c ON c.user_id = a.user_id
			WHERE lower(a.repo) = lower(b.repo) AND lower(c.repo) = lower(split_part(x.ref, '#', 1)))
		ORDER BY lower(b.repo), b.number, x.ref`)
	if err != nil {
		return g, fmt.Errorf("store: blockers: %w", err)
	}
	var from ItemRef
	var to string
	if _, err := pgx.ForEachRow(rows, []any{&from.Repo, &from.Number, &to}, func() error {
		ref, err := ParseItemRef(to)
		if err != nil {
			return err
		}
		g.edges[keyOf(from)] = append(g.edges[keyOf(from)], ref)
		return nil
	}); err != nil {
		return g, fmt.Errorf("store: blockers: %w", err)
	}
	return g, nil
}

// releasedTx are the issues whose blockers were read with their release
// holding.
func releasedTx(ctx context.Context, q querier) (map[issueKey]bool, error) {
	return issueSetTx(ctx, q, `SELECT repo, number FROM issue_blockers WHERE released`)
}

// acceptedTx are the issues with a standing acceptance.
func acceptedTx(ctx context.Context, q querier) (map[issueKey]bool, error) {
	return issueSetTx(ctx, q, `
		SELECT item_repo, item_number FROM (
			SELECT DISTINCT ON (lower(item_repo), item_number) item_repo, item_number, type FROM events
			WHERE source = $1 AND item_kind = 'issue' AND type IN ($2, $3)
			ORDER BY lower(item_repo), item_number, position DESC
		) last WHERE type = $2`, SourceGitHub, EventItemAccepted, EventItemWithdrawn)
}

func issueSetTx(ctx context.Context, q querier, sql string, args ...any) (map[issueKey]bool, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("store: issues: %w", err)
	}
	out := map[issueKey]bool{}
	var ref ItemRef
	if _, err := pgx.ForEachRow(rows, []any{&ref.Repo, &ref.Number}, func() error {
		out[keyOf(ref)] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("store: issues: %w", err)
	}
	return out, nil
}

// prioritiesTx are the issues whose priority is not normal: those a person set,
// and the blockers that the high ones raise, ordered by repository and number.
func prioritiesTx(ctx context.Context, q querier) ([]IssuePriority, error) {
	all, err := explicitPrioritiesTx(ctx, q)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	graph, err := blockerGraphTx(ctx, q)
	if err != nil {
		return nil, err
	}
	var high []ItemRef
	for _, p := range all {
		if p.Set == PriorityHigh {
			high = append(high, p.Ref)
		}
	}
	// Of several high issues the first names the blocker.
	sortRefs(high)
	for _, root := range high {
		for _, ref := range graph.reachable(root) {
			p, ok := all[keyOf(ref)]
			if !ok {
				p = IssuePriority{Ref: ref, Set: PriorityNormal}
			}
			// One that is high by itself needs no other.
			if p.Set == PriorityHigh || p.RaisedBy != nil {
				continue
			}
			p.Priority, p.RaisedBy = PriorityHigh, &root
			all[keyOf(ref)] = p
		}
	}
	out := make([]IssuePriority, 0, len(all))
	for _, p := range all {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b IssuePriority) int { return compareRefs(a.Ref, b.Ref) })
	return out, nil
}

func compareRefs(a, b ItemRef) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Repo), strings.ToLower(b.Repo)), cmp.Compare(a.Number, b.Number))
}

func sortRefs(refs []ItemRef) { slices.SortFunc(refs, compareRefs) }

// Priorities are the issues whose priority is not normal, raised blockers
// among them.
func (s *Store) Priorities(ctx context.Context) ([]IssuePriority, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var out []IssuePriority
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		out, err = prioritiesTx(ctx, tx)
		return err
	})
	return out, err
}

// UnreleasedBlockers are the blockers of an issue, over any number of steps,
// that nobody released.
func (s *Store) UnreleasedBlockers(ctx context.Context, ref ItemRef) ([]ItemRef, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	change := PriorityChange{Ref: ref}
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return s.describePriorityTx(ctx, tx, &change)
	})
	return change.Unreleased, err
}

// SaveBlockers keeps the open blockers of an issue as just read, each as
// owner/repo#n. released says that the issue is released, so it is worked on
// once they are closed; nil leaves what is stored, false for a new row.
func (s *Store) SaveBlockers(ctx context.Context, ref ItemRef, blockers []string, released *bool) error {
	if blockers == nil {
		blockers = []string{}
	}
	raw, err := json.Marshal(blockers)
	if err != nil {
		return err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO issue_blockers (repo, number, blockers, released) VALUES ($1, $2, $3, coalesce($4, false))
		ON CONFLICT (lower(repo), number) DO UPDATE
		SET blockers = excluded.blockers, released = coalesce($4, issue_blockers.released)
		WHERE issue_blockers.blockers <> excluded.blockers
			OR issue_blockers.released <> coalesce($4, issue_blockers.released)`,
		ref.Repo, ref.Number, raw, released)
	if err != nil {
		return fmt.Errorf("store: blockers of %s: %w", ref, err)
	}
	return nil
}

// UnreleaseBlocked notes that an issue is not released any more.
func (s *Store) UnreleaseBlocked(ctx context.Context, ref ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := s.pool.Exec(ctx, `
		UPDATE issue_blockers SET released = false WHERE lower(repo) = lower($1) AND number = $2 AND released`,
		ref.Repo, ref.Number); err != nil {
		return fmt.Errorf("store: release of %s: %w", ref, err)
	}
	return nil
}

// ForgetBlockers drops what is stored of the blockers of an issue that has no
// open one any more.
func (s *Store) ForgetBlockers(ctx context.Context, ref ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := s.pool.Exec(ctx, `DELETE FROM issue_blockers WHERE lower(repo) = lower($1) AND number = $2`,
		ref.Repo, ref.Number); err != nil {
		return fmt.Errorf("store: blockers of %s: %w", ref, err)
	}
	return nil
}
