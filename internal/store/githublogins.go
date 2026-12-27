// The GitHub logins of a user. A change and its event are one transaction (see
// userChange).

package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Types of the events of the GitHub logins of a user. They are of the
// dispatcher and of no item; their payload is a githubLoginPayload.
const (
	EventGitHubLinked   = "user.github_linked"
	EventGitHubUnlinked = "user.github_unlinked"
)

// githubLogin is the form of a GitHub login: letters, digits and hyphens with
// no hyphen at the start, and for a managed account an underscore and the
// short code of its enterprise. Older accounts may end with a hyphen or have
// two in a row.
var githubLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*(_[A-Za-z0-9]+)?$`)

// maxGitHubLogin is the longest login GitHub gives.
const maxGitHubLogin = 39

type githubLoginPayload struct {
	User  string `json:"user"`
	Login string `json:"login"`
	origin
}

// LinkGitHubLogin links a GitHub login to a user; it is stored in lower case.
// changed is false when it was linked to this user before. A login of another
// user is ErrExists, an unknown user ErrNotFound. A web write links a login
// only to a user who has none; a further one is ErrOnServerOnly.
func (s *Store) LinkGitHubLogin(ctx context.Context, user, login string, by Asker) (changed bool, err error) {
	return s.changeGitHubLogin(ctx, EventGitHubLinked, user, login, by, func(ctx context.Context, tx pgx.Tx, id int64, login string) (bool, error) {
		var owner string
		err := tx.QueryRow(ctx, `
			SELECT u.name FROM user_github_logins g JOIN users u ON u.id = g.user_id WHERE g.login = $1`, login).Scan(&owner)
		switch {
		case err == nil && owner == user:
			return false, nil
		case err == nil:
			return false, fmt.Errorf("GitHub login %q is linked to user %q: %w", login, owner, ErrExists)
		case !errors.Is(err, pgx.ErrNoRows):
			return false, err
		}
		if !by.server {
			var has bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_github_logins WHERE user_id = $1)`, id).Scan(&has); err != nil {
				return false, err
			}
			if has {
				return false, fmt.Errorf("user %q has a GitHub login, a further one: %w", user, ErrOnServerOnly)
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO user_github_logins (login, user_id, created_at) VALUES ($1, $2, $3)`,
			login, id, utc(s.now()))
		return true, err
	})
}

// UnlinkGitHubLogin ends the link of a GitHub login to a user. changed is
// false when the user has no such link; an unknown user is ErrNotFound. A web
// write is ErrOnServerOnly.
func (s *Store) UnlinkGitHubLogin(ctx context.Context, user, login string, by Asker) (changed bool, err error) {
	if err := by.serverOnly("unlinking a GitHub login"); err != nil {
		return false, err
	}
	return s.changeGitHubLogin(ctx, EventGitHubUnlinked, user, login, by, func(ctx context.Context, tx pgx.Tx, id int64, login string) (bool, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM user_github_logins WHERE login = $1 AND user_id = $2`, login, id)
		return err == nil && tag.RowsAffected() > 0, err
	})
}

// changeGitHubLogin runs one change of a login under rightsChange, whose lock
// lets one change at a time pass. change reports whether it changed anything;
// typ is the event of that.
func (s *Store) changeGitHubLogin(ctx context.Context, typ, user, login string, by Asker,
	change func(ctx context.Context, tx pgx.Tx, id int64, login string) (bool, error)) (changed bool, err error) {
	// Checked before it is lowered: some other letters lower to ASCII ones.
	if len(login) > maxGitHubLogin || !githubLogin.MatchString(login) {
		return false, fmt.Errorf("store: %q is no GitHub login", login)
	}
	login = strings.ToLower(login)
	err = s.rightsChange(ctx, user, by, func(ctx context.Context, tx pgx.Tx, id int64, _ bool) error {
		var err error
		if changed, err = change(ctx, tx, id, login); err != nil || !changed {
			return err
		}
		return s.appendGitHubLogin(ctx, tx, typ, githubLoginPayload{User: user, Login: login, origin: by.origin()})
	})
	return changed && err == nil, err
}

// appendGitHubLogin appends the event of a change under rightsChange.
func (s *Store) appendGitHubLogin(ctx context.Context, tx pgx.Tx, typ string, p githubLoginPayload) error {
	// The keys are apart from those of the rights: a version before, which does
	// not know these events, counts only its own and would take one of these
	// again.
	return s.appendChange(ctx, tx, typ, "github_login/"+p.Login,
		[]string{EventGitHubLinked, EventGitHubUnlinked}, p)
}
