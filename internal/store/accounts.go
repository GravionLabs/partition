package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// LinkAccount links an account of the identity provider, named by its sub, to
// a user. Linking it again to the same user is no error and changes nothing; to
// another one it is ErrExists. An unknown user is ErrNotFound. A web write links
// an account only to a user who has none; a further one is ErrOnServerOnly.
func (s *Store) LinkAccount(ctx context.Context, user, sub string, by Asker) error {
	if strings.TrimSpace(sub) == "" {
		return errors.New("store: an account needs a sub")
	}
	return s.userChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		id, _, err := userID(ctx, tx, user)
		if err != nil {
			return err
		}
		var linked string
		err = tx.QueryRow(ctx, `
			SELECT u.name FROM user_accounts a JOIN users u ON u.id = a.user_id WHERE a.sub = $1`, sub).Scan(&linked)
		switch {
		case err == nil && linked == user:
			return nil
		case err == nil:
			return fmt.Errorf("account %q is linked to user %q: %w", sub, linked, ErrExists)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if !by.server {
			var has bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_accounts WHERE user_id = $1)`, id).Scan(&has); err != nil {
				return err
			}
			if has {
				return fmt.Errorf("user %q has a linked account, a further one: %w", user, ErrOnServerOnly)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_accounts (sub, user_id, created_at) VALUES ($1, $2, $3)`,
			sub, id, utc(s.now())); err != nil {
			return err
		}
		return s.appendUser(ctx, tx, EventUserAccountLinked, userPayload{User: user, Account: sub, origin: by.origin()})
	})
}

// UnlinkAccount ends the link of an account to a user; without one it is
// ErrNotFound. A web write is ErrOnServerOnly.
func (s *Store) UnlinkAccount(ctx context.Context, user, sub string, by Asker) error {
	if err := by.serverOnly("unlinking an account"); err != nil {
		return err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM user_accounts a USING users u
		WHERE u.id = a.user_id AND u.name = $1 AND a.sub = $2`, user, sub)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("account %q of user %q: %w", sub, user, ErrNotFound)
	}
	return nil
}

// AccountUser returns the user an account is linked to, ErrNotFound for an
// account without a link.
func (s *Store) AccountUser(ctx context.Context, sub string) (string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var user string
	err := s.pool.QueryRow(ctx, `
		SELECT u.name FROM user_accounts a JOIN users u ON u.id = a.user_id WHERE a.sub = $1`, sub).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("account %q: %w", sub, ErrNotFound)
	}
	return user, err
}

// AccountReader is what a signed-in account may read: what its linked user
// sees and, with all, what belongs to every user. An account without a link is
// ErrNotFound, one of a user who is switched off ErrUserDisabled.
func (s *Store) AccountReader(ctx context.Context, sub string, all bool) (Reader, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	r := Reader{All: all}
	var disabled bool
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.name, u.disabled_at IS NOT NULL FROM user_accounts a JOIN users u ON u.id = a.user_id
		WHERE a.sub = $1`, sub).Scan(&r.UserID, &r.User, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reader{}, fmt.Errorf("account %q: %w", sub, ErrNotFound)
	}
	if err == nil && disabled {
		return Reader{}, fmt.Errorf("account %q: %w", sub, ErrUserDisabled)
	}
	return r, err
}
