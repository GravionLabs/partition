// Who asks for a change of users, and the rules a change of the web app is held
// to (ADR 0023). They are here, so no caller can leave them out.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Types of the events of new users and of what they are given. They are of the
// dispatcher and of no item; their payload is a userPayload.
const (
	EventUserCreated       = "user.created"
	EventUserGranted       = "user.granted"
	EventUserAccountLinked = "user.account_linked"
)

// ErrOnServerOnly refuses a change that only a command on server makes.
var ErrOnServerOnly = errors.New("only a command on server does this")

// How a change was made, the field via of its event.
const (
	viaServer = "server"
	viaWeb    = "web"
)

// Asker is who asks for a change of users, made with OnServer or FromWeb. The
// zero value is a web write of nobody, which is refused.
type Asker struct {
	by     string
	server bool
}

// OnServer is a command on server: by is the user it names, empty without one.
func OnServer(by string) Asker { return Asker{by: by, server: true} }

// FromWeb is a write of the signed-in user by in the web app.
func FromWeb(by string) Asker { return Asker{by: by} }

// origin is what the event of a change says about who made it.
type origin struct {
	By  string `json:"by,omitempty"`
	Via string `json:"via"`
}

func (a Asker) origin() origin {
	if a.server {
		return origin{By: a.by, Via: viaServer}
	}
	return origin{By: a.by, Via: viaWeb}
}

// serverOnly refuses a web write.
func (a Asker) serverOnly(what string) error {
	if a.server {
		return nil
	}
	return fmt.Errorf("%s: %w", what, ErrOnServerOnly)
}

// userChange runs one change of users in one transaction. It takes the lock of
// the settings, which lets one change at a time pass and checks that the user
// who asks exists, and the lock of the pauses alone, so no claim leases a job
// of a user after the change returned. In a web write that user is also
// switched on, as of this transaction.
func (s *Store) userChange(ctx context.Context, by Asker, change func(ctx context.Context, tx pgx.Tx) error) error {
	if !by.server && by.by == "" {
		return errors.New("store: a web write needs who asks for it")
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := by.check(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+pauseLock+`)`); err != nil {
			return err
		}
		return change(ctx, tx)
	})
}

// check takes the lock of the settings and refuses a user who may not ask.
func (a Asker) check(ctx context.Context, tx Tx) error {
	if a.server {
		if a.by == "" {
			_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+settingsLock+`)`)
			return err
		}
		return lockSettings(ctx, tx, a.by)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+settingsLock+`)`); err != nil {
		return err
	}
	// Not lockSettings: it lets the dispatcher pass, which signs in nowhere.
	var disabled bool
	err := tx.QueryRow(ctx, `SELECT disabled_at IS NOT NULL FROM users WHERE name = $1`, a.by).Scan(&disabled)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("user %q: %w", a.by, ErrNotFound)
	case err == nil && disabled:
		return fmt.Errorf("user %q: %w", a.by, ErrUserDisabled)
	}
	return err
}

// userID is the id of a user, ErrNotFound for an unknown one.
func userID(ctx context.Context, tx pgx.Tx, user string) (id int64, disabled bool, err error) {
	err = tx.QueryRow(ctx, `SELECT id, disabled_at IS NOT NULL FROM users WHERE name = $1`, user).Scan(&id, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("user %q: %w", user, ErrNotFound)
	}
	return id, disabled, err
}

type userPayload struct {
	User    string `json:"user"`
	Repo    string `json:"repo,omitempty"`
	Account string `json:"account,omitempty"`
	origin
}

// appendUser appends the event of a change under userChange.
func (s *Store) appendUser(ctx context.Context, tx pgx.Tx, typ string, p userPayload) error {
	// The keys are apart from those of the rights and of the GitHub logins: a
	// version before, which does not know these events, counts only its own.
	return s.appendChange(ctx, tx, typ, "users/"+p.User,
		[]string{EventUserCreated, EventUserGranted, EventUserAccountLinked}, p)
}

// appendChange appends an event under userChange. Its key is prefix and the
// position of the last event of the types that share the prefix's form.
func (s *Store) appendChange(ctx context.Context, tx pgx.Tx, typ, prefix string, types []string, p any) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	// The lock makes the last position of these events stable.
	var last int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(position), 0) FROM events WHERE type = ANY($1)`, types).Scan(&last); err != nil {
		return err
	}
	_, duplicate, err := s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: prefix + "/" + strconv.FormatInt(last, 10), Type: typ, Payload: payload,
	})
	if err == nil && duplicate {
		err = errors.New("store: the event of the change is in the log already")
	}
	return err
}
