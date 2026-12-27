// The rights of a user that are taken away: a grant, and the user as a whole.
// A change and its event are one transaction (see userChange).

package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Types of the events of the rights of a user. They are of the dispatcher and
// of no item; their payload is a rightPayload.
const (
	EventGrantRevoked = "user.grant_revoked"
	EventUserDisabled = "user.disabled"
	EventUserEnabled  = "user.enabled"
)

// ErrUserDisabled refuses a user who is switched off.
var ErrUserDisabled = errors.New("the user is switched off")

type rightPayload struct {
	User string `json:"user"`
	Repo string `json:"repo,omitempty"`
	origin
}

// RevokeGrant takes the grant of a repository away from a user, compared
// without case. Jobs of it are handed out no more; sessions that run go on.
// changed is false when it was revoked before. An unknown user, and a grant
// that never was, is ErrNotFound.
func (s *Store) RevokeGrant(ctx context.Context, user, repo string, by Asker) (changed bool, err error) {
	err = s.rightsChange(ctx, user, by, func(ctx context.Context, tx pgx.Tx, id int64, _ bool) error {
		changed = false
		tag, err := tx.Exec(ctx, `DELETE FROM user_repos WHERE user_id = $1 AND lower(repo) = lower($2)`, id, repo)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var before bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM events WHERE type = $1 AND source = $2
					AND payload->>'user' = $3 AND lower(payload->>'repo') = lower($4))`,
				EventGrantRevoked, SourceDispatcher, user, repo).Scan(&before); err != nil {
				return err
			}
			if !before {
				return fmt.Errorf("grant of %s to user %q: %w", repo, user, ErrNotFound)
			}
			return nil
		}
		changed = true
		return s.appendRight(ctx, tx, EventGrantRevoked, rightPayload{User: user, Repo: repo, origin: by.origin()})
	})
	return changed && err == nil, err
}

// DisableUser switches a user off: their workers get no new job and nobody
// reads or changes anything as this user. Sessions that run go on. changed is
// false when they were switched off already; an unknown user is ErrNotFound.
// In the web app nobody switches off their own user.
func (s *Store) DisableUser(ctx context.Context, user string, by Asker) (changed bool, err error) {
	if !by.server && user == by.by {
		return false, fmt.Errorf("switching off the own user %q: %w", user, ErrOnServerOnly)
	}
	return s.setDisabled(ctx, EventUserDisabled, user, by, true)
}

// EnableUser undoes DisableUser. A token that was revoked stays revoked. A web
// write is ErrOnServerOnly.
func (s *Store) EnableUser(ctx context.Context, user string, by Asker) (changed bool, err error) {
	if err := by.serverOnly("switching a user on"); err != nil {
		return false, err
	}
	return s.setDisabled(ctx, EventUserEnabled, user, by, false)
}

func (s *Store) setDisabled(ctx context.Context, typ, user string, by Asker, off bool) (changed bool, err error) {
	err = s.rightsChange(ctx, user, by, func(ctx context.Context, tx pgx.Tx, id int64, disabled bool) error {
		changed = false
		if disabled == off {
			return nil
		}
		var at any
		if off {
			at = utc(s.now())
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET disabled_at = $2 WHERE id = $1`, id, at); err != nil {
			return err
		}
		changed = true
		return s.appendRight(ctx, tx, typ, rightPayload{User: user, origin: by.origin()})
	})
	return changed && err == nil, err
}

// rightsChange runs one change of the rights of a user under userChange. It
// needs who asks for it.
func (s *Store) rightsChange(ctx context.Context, user string, by Asker,
	change func(ctx context.Context, tx pgx.Tx, id int64, disabled bool) error) error {
	if by.by == "" {
		return errors.New("store: a change of the rights of a user needs who asks for it")
	}
	return s.userChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		id, disabled, err := userID(ctx, tx, user)
		if err != nil {
			return err
		}
		return change(ctx, tx, id, disabled)
	})
}

// appendRight appends the event of a change under rightsChange.
func (s *Store) appendRight(ctx context.Context, tx pgx.Tx, typ string, p rightPayload) error {
	return s.appendChange(ctx, tx, typ, "rights/"+p.User,
		[]string{EventGrantRevoked, EventUserDisabled, EventUserEnabled}, p)
}

// UserDisabledTx reports whether the user is switched off, in the caller's
// transaction; the answer holds until that ends. An unknown user is not.
func (s *Store) UserDisabledTx(ctx context.Context, tx Tx, user string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+pauseLock+`)`); err != nil {
		return false, err
	}
	var disabled bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1 AND disabled_at IS NOT NULL)`, user).Scan(&disabled)
	return disabled, err
}
