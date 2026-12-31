// The rename of a user. Rows refer to a user by id and need no change; what
// holds the name itself is written anew in the transaction of the rename. Past
// events keep the name they were written with: who reads one goes through
// nameSince.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// EventUserRenamed is the event of a rename. It is of the dispatcher and of no
// item; its payload is a renamePayload.
const EventUserRenamed = "user.renamed"

type renamePayload struct {
	UserID int64  `json:"user_id"`
	Old    string `json:"old"`
	New    string `json:"new"`
	// By is who renamed, by the name they have after it.
	By string `json:"by"`
}

// renameAttempts bounds the tries of a rename that Postgres ends because it and
// a decision of the dispatcher wait for each other.
const renameAttempts = 5

// nameSince is the SQL of the name that the user has now whom an event names.
// name and position are SQL expressions: the name in the event and the position
// of the event, with their columns qualified, as the query inside reads events
// too. The first rename of that name after the event says who was
// meant, so a user who took a freed name later is never taken for them. A name
// that was not renamed since is returned as it is.
func nameSince(name, position string) string {
	return `coalesce((SELECT ru.name FROM events rn JOIN users ru ON ru.id = (rn.payload->>'user_id')::bigint
		WHERE rn.type = 'user.renamed' AND rn.source = '` + SourceDispatcher + `'
		  AND rn.payload->>'old' = ` + name + ` AND rn.position > ` + position + `
		ORDER BY rn.position LIMIT 1), ` + name + `)`
}

// payloadSince is the SQL of the payload of an event whose by is the name that
// person has now.
func payloadSince(payload, position string) string {
	return payload + ` || jsonb_build_object('by', ` + nameSince(payload+`->>'by'`, position) + `)`
}

// nameNow returns the name of the user somebody means who may have read it
// before a rename: the name itself while a user has it, else the one that its
// last owner has now, else the name.
func nameNow(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	var now string
	err := tx.QueryRow(ctx, `
		SELECT coalesce((SELECT name FROM users WHERE name = $1),
			(SELECT u.name FROM events e JOIN users u ON u.id = (e.payload->>'user_id')::bigint
				WHERE e.type = 'user.renamed' AND e.source = $2 AND e.payload->>'old' = $1
				ORDER BY e.position DESC LIMIT 1), $1)`, name, SourceDispatcher).Scan(&now)
	if err != nil {
		return "", fmt.Errorf("store: the user %q: %w", name, err)
	}
	return now, nil
}

// RenameUser gives a user another name. Their tokens, grants, links, settings,
// items and jobs stay theirs. A name that another user has is ErrExists, an
// unknown user ErrNotFound; then nothing is changed.
func (s *Store) RenameUser(ctx context.Context, user, name, by string) error {
	if name == "" {
		return errors.New("store: a user needs a name")
	}
	for attempt := 1; ; attempt++ {
		err := s.rightsChange(ctx, user, by, func(ctx context.Context, tx pgx.Tx, id int64, _ bool) error {
			return s.renameTx(ctx, tx, renamePayload{UserID: id, Old: user, New: name, By: by})
		})
		if attempt == renameAttempts || !isDeadlock(err) {
			return err
		}
	}
}

// renameTx is RenameUser under rightsChange. Its locks keep out every change of
// a setting, every claim and every new job until the rename is committed.
func (s *Store) renameTx(ctx context.Context, tx pgx.Tx, p renamePayload) error {
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1)`, p.New).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("user %q: %w", p.New, ErrExists)
	}
	_, err := tx.Exec(ctx, `UPDATE users SET name = $2 WHERE id = $1`, p.UserID, p.New)
	if isUniqueViolation(err) {
		// Created since the look above.
		return fmt.Errorf("user %q: %w", p.New, ErrExists)
	}
	if err != nil {
		return err
	}
	if err := renameInRows(ctx, tx, p.Old, p.New); err != nil {
		return err
	}
	return s.appendRename(ctx, tx, p)
}

// renameInRows writes the name anew where a row holds it as text.
func renameInRows(ctx context.Context, tx pgx.Tx, old, name string) error {
	for _, row := range []struct{ what, query string }{
		{"the settings of the workers", `UPDATE settings SET user_name = $2 WHERE user_name = $1`},
		{"the repositories", `
			UPDATE settings SET value = jsonb_set(value, '{user}', to_jsonb($2::text))
			WHERE repo <> '' AND name = 'repository' AND value->>'user' = $1`},
		{"the jobs", `
			UPDATE river_job SET args = jsonb_set(args, '{user}', to_jsonb($2::text))
			WHERE kind = '` + JobKind + `' AND finalized_at IS NULL AND args->>'user' = $1`},
		// An item decides with the policy it was accepted with, and starts the
		// job of its state again.
		{"the policies of the items", `
			UPDATE items SET policy = jsonb_set(policy, '{user}', to_jsonb($2::text)) WHERE policy->>'user' = $1`},
		{"the jobs of the items", `
			UPDATE items SET state = jsonb_set(state, '{job,user}', to_jsonb($2::text)) WHERE state->'job'->>'user' = $1`},
		{"the approvals", `
			UPDATE items SET state = jsonb_set(state, '{approved_by}', to_jsonb($2::text))
			WHERE kind = 'release' AND state->>'approved_by' = $1`},
		{"the policies of the replays", `
			UPDATE replay_items SET policy = jsonb_set(policy, '{user}', to_jsonb($2::text)) WHERE policy->>'user' = $1`},
		{"the replays", `UPDATE replay_runs SET started_by = $2 WHERE started_by = $1`},
		{"the updates", `UPDATE instance_updates SET requested_by = $2 WHERE requested_by = $1`},
	} {
		if _, err := tx.Exec(ctx, row.query, old, name); err != nil {
			return fmt.Errorf("store: rename in %s: %w", row.what, err)
		}
	}
	return nil
}

// appendRename appends the event of a rename under rightsChange.
func (s *Store) appendRename(ctx context.Context, tx pgx.Tx, p renamePayload) error {
	if p.By == p.Old {
		p.By = p.New
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	// The lock makes the last position of these events stable.
	var last int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(position), 0) FROM events WHERE type = 'user.renamed'`).Scan(&last); err != nil {
		return err
	}
	_, duplicate, err := s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: "user_renamed/" + strconv.FormatInt(p.UserID, 10) + "/" + strconv.FormatInt(last, 10),
		Type: EventUserRenamed, Payload: payload,
	})
	if err == nil && duplicate {
		// Without its event the past of the user could not be found.
		err = errors.New("store: the event of the rename is in the log already")
	}
	return err
}

func isDeadlock(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40P01"
}
