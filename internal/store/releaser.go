// Whom an item belongs to: the user of the person who released its issue, or
// the user of its repository, and then why.

package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// What the name of a person who released an issue is.
const (
	ReleasedByUser   = "user"
	ReleasedByGitHub = "github"
)

// Why an item gets the user of its repository and not that of the releaser.
const (
	WhyNoLinkedUser   = "no_linked_user"
	WhyUserOff        = "user_off"
	WhyNoGrant        = "no_grant"
	WhyRepositoryRule = "repository_rule"
	WhyPartition      = "released_by_partition"
	WhyUnknown        = "unknown_releaser"
)

// ReleaserTx returns the user of the person by, who released an issue of the
// repository, in the caller's transaction; kind says what by is and at is the
// position of the event that names a user, who may have been renamed since. Without a
// user who is on and has a grant it returns why. A GitHub login is never taken
// for the name of a user. The state and the grant hold until the transaction
// ends, but for a grant given meanwhile.
func (s *Store) ReleaserTx(ctx context.Context, tx Tx, repo, by, kind string, at int64) (user, why string, err error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	switch kind {
	case ReleasedByUser:
		err = tx.QueryRow(ctx, `SELECT `+nameSince("$1::text", "$2::bigint"), by, at).Scan(&user)
		if err != nil {
			return "", "", err
		}
	case ReleasedByGitHub:
		err = tx.QueryRow(ctx, `
			SELECT u.name FROM user_github_logins g JOIN users u ON u.id = g.user_id WHERE g.login = $1`,
			strings.ToLower(by)).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", WhyNoLinkedUser, nil
		}
		if err != nil {
			return "", "", err
		}
	default:
		return "", WhyUnknown, nil
	}
	disabled, err := s.UserDisabledTx(ctx, tx, user)
	if err != nil {
		return "", "", err
	}
	if disabled {
		return "", WhyUserOff, nil
	}
	exists, err := s.UserExistsTx(ctx, tx, user)
	if err != nil || !exists {
		return "", WhyNoLinkedUser, err
	}
	granted, err := s.GrantedTx(ctx, tx, user, repo)
	if err != nil || !granted {
		return "", WhyNoGrant, err
	}
	return user, "", nil
}

// Releaser is ReleaserTx in a transaction of its own.
func (s *Store) Releaser(ctx context.Context, repo, by, kind string, at int64) (user, why string, err error) {
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		user, why, err = s.ReleaserTx(ctx, tx, repo, by, kind, at)
		return err
	})
	return user, why, err
}

// GrantedRepos returns the repositories granted to a user, sorted.
func (s *Store) GrantedRepos(ctx context.Context, user string) ([]string, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT r.repo FROM user_repos r JOIN users u ON u.id = r.user_id WHERE u.name = $1 ORDER BY r.repo`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
