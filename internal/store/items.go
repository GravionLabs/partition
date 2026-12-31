package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Item is the generic state of an item, kept with the flow and the flow
// version it started with.
type Item struct {
	Ref          ItemRef
	Owner        string // user name; empty for none
	FlowName     string
	FlowVersion  int
	Step         string
	SessionsUsed int
	// ProcessedPosition is the last event position the flow has seen. PutItem
	// does not change it; MarkProcessed does.
	ProcessedPosition int64
	State             json.RawMessage
	// Policy is the policy the item was accepted with; nil until then.
	Policy json.RawMessage
}

// The steps in which an issue is done, as the flows name them.
const (
	stepMerged = EndMerged
	stepClosed = EndClosed
)

// PutItem creates or replaces the state of an item in the caller's
// transaction, all but its processed position. A nil Policy keeps the stored
// one.
func (s *Store) PutItem(ctx context.Context, tx Tx, item Item) error {
	if item.FlowName == "" || item.Step == "" {
		return errors.New("store: an item needs a flow name and a step")
	}
	state := item.State
	if len(state) == 0 {
		state = json.RawMessage(`{}`)
	}
	if !json.Valid(state) {
		return errors.New("store: the state of an item is not JSON")
	}
	if len(item.Policy) > 0 && !json.Valid(item.Policy) {
		return errors.New("store: the policy of an item is not JSON")
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var owner *int64
	if item.Owner != "" {
		// The caller may have read the name before a rename.
		name, err := nameNow(ctx, tx, item.Owner)
		if err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE name = $1`, name).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("user %q: %w", item.Owner, ErrNotFound)
			}
			return err
		}
		owner = &id
	}
	// The priority of an issue ends with it, in the transaction that ends it.
	if item.Ref.Kind == KindIssue && (item.Step == stepMerged || item.Step == stepClosed) {
		var before string
		err := tx.QueryRow(ctx, `SELECT step FROM items WHERE repo = $1 AND number = $2 AND kind = 'issue'`,
			item.Ref.Repo, item.Ref.Number).Scan(&before)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if before != item.Step {
			if err := s.endPriorityTx(ctx, tx, item.Ref, item.Step); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO items (repo, number, kind, owner_user_id, flow_name, flow_version, step, sessions_used, state, policy)
		VALUES ($1, $2, $10, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (repo, number, kind) DO UPDATE SET
			owner_user_id = excluded.owner_user_id, flow_name = excluded.flow_name,
			flow_version = excluded.flow_version, step = excluded.step,
			sessions_used = excluded.sessions_used, state = excluded.state,
			policy = coalesce(excluded.policy, items.policy)`,
		item.Ref.Repo, item.Ref.Number, owner, item.FlowName, item.FlowVersion, item.Step, item.SessionsUsed, []byte(state), []byte(item.Policy), item.Ref.Kind)
	return err
}

// ForgetPolicyTx removes the policy an item was accepted with, so its next
// acceptance routes it anew. PutItem never removes one.
func (s *Store) ForgetPolicyTx(ctx context.Context, tx Tx, ref ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := tx.Exec(ctx, `UPDATE items SET policy = NULL WHERE repo = $1 AND number = $2 AND kind = $3`,
		ref.Repo, ref.Number, ref.Kind)
	return err
}

// GetItem returns the state of an item, or ErrNotFound.
func (s *Store) GetItem(ctx context.Context, ref ItemRef) (Item, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return getItem(ctx, s.pool, ref)
}

// GetItemTx is GetItem in the caller's transaction.
func (s *Store) GetItemTx(ctx context.Context, tx Tx, ref ItemRef) (Item, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return getItem(ctx, tx, ref)
}

// rowQuerier is a pool or a transaction.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func getItem(ctx context.Context, q rowQuerier, ref ItemRef) (Item, error) {
	item := Item{Ref: ref}
	var owner *string
	var state, policy []byte
	err := q.QueryRow(ctx, `
		SELECT u.name, i.flow_name, i.flow_version, i.step, i.sessions_used, i.processed_position, i.state, i.policy
		FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
		WHERE i.repo = $1 AND i.number = $2 AND i.kind = $3`, ref.Repo, ref.Number, ref.Kind).
		Scan(&owner, &item.FlowName, &item.FlowVersion, &item.Step, &item.SessionsUsed, &item.ProcessedPosition, &state, &policy)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, fmt.Errorf("item %s: %w", ref, ErrNotFound)
	}
	if err != nil {
		return Item{}, err
	}
	if owner != nil {
		item.Owner = *owner
	}
	item.State, item.Policy = state, policy
	return item, nil
}

// LockItem takes the advisory lock of an item until the caller's transaction
// ends, so one item is decided by one goroutine at a time.
func (s *Store) LockItem(ctx context.Context, tx Tx, ref ItemRef) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "item:"+ref.String())
	return err
}

// Held is the connection HoldItem holds an item's lock on. fn runs its
// queries on it, never on another connection of the pool: the callers waiting
// in LockItem for the same item each hold a connection of the pool, and with
// a small pool a second connection for fn would never come.
type Held struct {
	s    *Store
	conn *pgxpool.Conn
}

// InTx runs fn in a transaction on the held connection, bounded by the query
// timeout.
func (h Held) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	ctx, cancel := h.s.bound(ctx)
	defer cancel()
	return pgx.BeginFunc(ctx, h.conn, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

// HoldItem takes the advisory lock of an item on a connection of its own and
// holds it while fn runs, outside any transaction: fn is bounded by ctx only,
// not by the query timeout, so it may call a slow service and record each
// outcome in a transaction of its own through held. The lock holds off
// LockItem of the same item. Only taking and releasing the lock are bounded
// by the query timeout.
func (s *Store) HoldItem(ctx context.Context, ref ItemRef, fn func(ctx context.Context, held Held) error) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	key := "item:" + ref.String()
	lockCtx, cancel := s.bound(ctx)
	_, err = conn.Exec(lockCtx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, key)
	cancel()
	if err != nil {
		return err
	}
	defer func() {
		// The lock is released even when ctx has ended; a connection that
		// cannot release it is closed, which releases it too.
		unlockCtx, cancel := s.bound(context.WithoutCancel(ctx))
		defer cancel()
		if _, err := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key); err != nil {
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	return fn(ctx, Held{s: s, conn: conn})
}

// ItemsBehind returns the items with an event after their processed
// position, also those with events and no state yet, oldest event first.
func (s *Store) ItemsBehind(ctx context.Context) ([]ItemRef, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT e.item_repo, e.item_number, e.item_kind
		FROM events e LEFT JOIN items i ON i.repo = e.item_repo AND i.number = e.item_number AND i.kind = e.item_kind
		WHERE e.item_repo IS NOT NULL AND e.position > coalesce(i.processed_position, 0) AND e.type <> $1
		GROUP BY e.item_repo, e.item_number, e.item_kind
		ORDER BY min(e.position)`, EventQuota)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRef)
}

// WatchedItems returns the numbers of the items of a repository whose issue a
// reader still watches for its close: those neither merged nor closed, and the
// merged ones that may still have the label of a handover.
func (s *Store) WatchedItems(ctx context.Context, repo string) ([]int, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT i.number FROM items i
		WHERE i.kind = 'issue' AND i.repo = $1 AND (i.step NOT IN ('merged', 'closed') OR (i.step = 'merged' AND
			(SELECT e.payload->'action'->>'kind' FROM events e
				WHERE e.item_repo = i.repo AND e.item_number = i.number AND e.item_kind = i.kind AND e.source = $2
					AND e.type = 'tracker.write' AND e.payload->'action'->>'kind' IN ('handover', 'mark', 'resume', 'unmark')
				ORDER BY e.position DESC LIMIT 1) IN ('handover', 'mark')))
		ORDER BY i.number`, repo, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: watched items: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

// OpenItems returns what of a repository has not ended: the issues, tasks and
// releases whose step is none of those of their kind in ended, and the issues
// with an acceptance no flow has seen yet. The repository is compared without
// case.
func (s *Store) OpenItems(ctx context.Context, tx Tx, repo string, ended map[Kind][]string) ([]ItemRef, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := tx.Query(ctx, `
		SELECT repo, number, kind FROM items
		WHERE lower(repo) = lower($1) AND step <> ALL(CASE kind
			WHEN 'issue' THEN $2::text[] WHEN 'task' THEN $3::text[] ELSE $4::text[] END)
		UNION
		SELECT e.item_repo, e.item_number, e.item_kind FROM events e
		LEFT JOIN items i ON i.repo = e.item_repo AND i.number = e.item_number AND i.kind = e.item_kind
		WHERE lower(e.item_repo) = lower($1) AND e.source = $5 AND e.type = $6
			AND e.position > coalesce(i.processed_position, 0)
		ORDER BY 3, 2`, repo, ended[KindIssue], ended[KindTask], ended[KindRelease], SourceGitHub, EventItemAccepted)
	if err != nil {
		return nil, fmt.Errorf("store: open items: %w", err)
	}
	items, err := pgx.CollectRows(rows, scanRef)
	if err != nil {
		return nil, fmt.Errorf("store: open items: %w", err)
	}
	return items, nil
}

// ItemBase returns the base branch of the policy an item was accepted with;
// empty when the item is unknown or has no policy.
func (s *Store) ItemBase(ctx context.Context, ref ItemRef) (string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var base string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(policy->>'base', '') FROM items WHERE repo = $1 AND number = $2 AND kind = $3`,
		ref.Repo, ref.Number, ref.Kind).Scan(&base)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: base of item %s: %w", ref, err)
	}
	return base, nil
}

// MarkProcessed advances the processed position of an item in the caller's
// transaction, the one that stores the flow's decision. A position behind the
// stored one is ErrPositionBehind; an unknown item is ErrNotFound.
func (s *Store) MarkProcessed(ctx context.Context, tx Tx, item ItemRef, position int64) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var current int64
	err := tx.QueryRow(ctx, `SELECT processed_position FROM items WHERE repo = $1 AND number = $2 AND kind = $3 FOR UPDATE`,
		item.Repo, item.Number, item.Kind).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("item %s: %w", item, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if position < current {
		return fmt.Errorf("item %s at %d, asked %d: %w", item, current, position, ErrPositionBehind)
	}
	_, err = tx.Exec(ctx, `UPDATE items SET processed_position = $3 WHERE repo = $1 AND number = $2 AND kind = $4`,
		item.Repo, item.Number, position, item.Kind)
	return err
}

// ItemIssues returns the numbers of the issues of a repository that are items,
// also those with an acceptance no flow has seen yet. The repository is
// compared without case.
func (s *Store) ItemIssues(ctx context.Context, repo string) ([]int, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT number FROM items WHERE lower(repo) = lower($1) AND kind = 'issue'
		UNION
		SELECT item_number FROM events
		WHERE lower(item_repo) = lower($1) AND item_kind = 'issue' AND source = $2 AND type = $3
		ORDER BY 1`, repo, SourceGitHub, EventItemAccepted)
	if err != nil {
		return nil, fmt.Errorf("store: items of a repository: %w", err)
	}
	numbers, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("store: items of a repository: %w", err)
	}
	return numbers, nil
}
