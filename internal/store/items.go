package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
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
}

// PutItem creates or replaces the state of an item in the caller's
// transaction, all but its processed position.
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
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var owner *int64
	if item.Owner != "" {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE name = $1`, item.Owner).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("user %q: %w", item.Owner, ErrNotFound)
			}
			return err
		}
		owner = &id
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO items (repo, number, owner_user_id, flow_name, flow_version, step, sessions_used, state)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (repo, number) DO UPDATE SET
			owner_user_id = excluded.owner_user_id, flow_name = excluded.flow_name,
			flow_version = excluded.flow_version, step = excluded.step,
			sessions_used = excluded.sessions_used, state = excluded.state`,
		item.Ref.Repo, item.Ref.Number, owner, item.FlowName, item.FlowVersion, item.Step, item.SessionsUsed, []byte(state))
	return err
}

// GetItem returns the state of an item, or ErrNotFound.
func (s *Store) GetItem(ctx context.Context, ref ItemRef) (Item, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	item := Item{Ref: ref}
	var owner *string
	var state []byte
	err := s.pool.QueryRow(ctx, `
		SELECT u.name, i.flow_name, i.flow_version, i.step, i.sessions_used, i.processed_position, i.state
		FROM items i LEFT JOIN users u ON u.id = i.owner_user_id
		WHERE i.repo = $1 AND i.number = $2`, ref.Repo, ref.Number).
		Scan(&owner, &item.FlowName, &item.FlowVersion, &item.Step, &item.SessionsUsed, &item.ProcessedPosition, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, fmt.Errorf("item %s: %w", ref, ErrNotFound)
	}
	if err != nil {
		return Item{}, err
	}
	if owner != nil {
		item.Owner = *owner
	}
	item.State = state
	return item, nil
}

// MarkProcessed advances the processed position of an item in the caller's
// transaction, the one that stores the flow's decision. A position behind the
// stored one is ErrPositionBehind; an unknown item is ErrNotFound.
func (s *Store) MarkProcessed(ctx context.Context, tx Tx, item ItemRef, position int64) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var current int64
	err := tx.QueryRow(ctx, `SELECT processed_position FROM items WHERE repo = $1 AND number = $2 FOR UPDATE`,
		item.Repo, item.Number).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("item %s: %w", item, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if position < current {
		return fmt.Errorf("item %s at %d, asked %d: %w", item, current, position, ErrPositionBehind)
	}
	_, err = tx.Exec(ctx, `UPDATE items SET processed_position = $3 WHERE repo = $1 AND number = $2`,
		item.Repo, item.Number, position)
	return err
}
