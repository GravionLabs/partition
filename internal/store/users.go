package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// tokenPrefix marks a worker token, so a leaked one is recognizable.
const tokenPrefix = "ptn_"

var repoPattern = regexp.MustCompile(`^[^/\s]+/[^/\s]+$`)

// Identity is the user and worker a token belongs to.
type Identity struct {
	UserID   int64
	User     string
	WorkerID int64
	Worker   string
	// Disabled says that the user is switched off: the worker gets no job and
	// is not registered, and only its live leases go on.
	Disabled bool
}

// CreateUser adds a user. A second user with the same name is ErrExists.
func (s *Store) CreateUser(ctx context.Context, name string, by Asker) error {
	if name == "" {
		return errors.New("store: a user needs a name")
	}
	return s.userChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users (name, created_at) VALUES ($1, $2)`, name, utc(s.now()))
		if isUniqueViolation(err) {
			return fmt.Errorf("user %q: %w", name, ErrExists)
		}
		if err != nil {
			return err
		}
		return s.appendUser(ctx, tx, EventUserCreated, userPayload{User: name, origin: by.origin()})
	})
}

// UserExists reports whether there is a user with the name.
func (s *Store) UserExists(ctx context.Context, name string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1)`, name).Scan(&exists)
	return exists, err
}

// UserExistsTx is UserExists in the caller's transaction.
func (s *Store) UserExistsTx(ctx context.Context, tx Tx, name string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1)`, name).Scan(&exists)
	return exists, err
}

// WorkerExists reports whether a user has a worker of that name, revoked or
// not.
func (s *Store) WorkerExists(ctx context.Context, user, worker string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return workerExists(ctx, s.pool, user, worker)
}

// WorkerExistsTx is WorkerExists in the caller's transaction.
func (s *Store) WorkerExistsTx(ctx context.Context, tx Tx, user, worker string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return workerExists(ctx, tx, user, worker)
}

// WorkerActiveTx reports whether a user has a worker of that name that is
// not removed or revoked, in the caller's transaction.
func (s *Store) WorkerActiveTx(ctx context.Context, tx Tx, user, worker string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM workers w JOIN users u ON u.id = w.user_id
			WHERE u.name = $1 AND w.name = $2 AND w.revoked_at IS NULL)`, user, worker).Scan(&active)
	return active, err
}

func workerExists(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, user, worker string) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM workers w JOIN users u ON u.id = w.user_id WHERE u.name = $1 AND w.name = $2)`, user, worker).Scan(&exists)
	return exists, err
}

// GrantedTx reports whether a repository is granted to a user, in the
// caller's transaction.
func (s *Store) GrantedTx(ctx context.Context, tx Tx, user, repo string) (bool, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var granted bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM user_repos r JOIN users u ON u.id = r.user_id WHERE u.name = $1 AND r.repo = $2)`,
		user, repo).Scan(&granted)
	return granted, err
}

// Granted reports whether a repository is granted to a user.
func (s *Store) Granted(ctx context.Context, user, repo string) (bool, error) {
	var granted bool
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var err error
		granted, err = s.GrantedTx(ctx, tx, user, repo)
		return err
	})
	return granted, err
}

// GrantRepo lets the workers of a user take jobs of a repository (owner/name).
// Granting twice is no error and changes nothing.
func (s *Store) GrantRepo(ctx context.Context, user, repo string, by Asker) error {
	if !repoPattern.MatchString(repo) {
		return fmt.Errorf("store: repository %q is not owner/name", repo)
	}
	return s.userChange(ctx, by, func(ctx context.Context, tx pgx.Tx) error {
		id, _, err := userID(ctx, tx, user)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO user_repos (user_id, repo) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, repo)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.appendUser(ctx, tx, EventUserGranted, userPayload{User: user, Repo: repo, origin: by.origin()})
	})
}

// CreateToken creates a new token for a worker of a user and returns it. Only
// its SHA-256 hash is stored, so the token cannot be shown again. A worker
// that already has a token gets a new one; the old one stops working.
func (s *Store) CreateToken(ctx context.Context, user, worker string) (string, error) {
	if worker == "" {
		return "", errors.New("store: a worker needs a name")
	}
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO workers (user_id, name, token_hash)
		SELECT id, $2, $3 FROM users WHERE name = $1
		ON CONFLICT (user_id, name) DO UPDATE SET token_hash = excluded.token_hash, revoked_at = NULL,
			kept_worktrees = CASE WHEN workers.revoked_at IS NULL THEN workers.kept_worktrees END,
			kept_bytes = CASE WHEN workers.revoked_at IS NULL THEN workers.kept_bytes END,
			kept_leases = CASE WHEN workers.revoked_at IS NULL THEN workers.kept_leases END`,
		user, worker, hash[:])
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", fmt.Errorf("user %q: %w", user, ErrNotFound)
	}
	return token, nil
}

// newToken returns a new worker token and the hash that is stored of it.
func newToken() (string, [32]byte, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", [32]byte{}, err
	}
	token := tokenPrefix + base64.RawURLEncoding.EncodeToString(secret)
	return token, hashToken(token), nil
}

// RevokeToken stops the token of a worker. Revoking twice is no error.
func (s *Store) RevokeToken(ctx context.Context, user, worker string) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		UPDATE workers w SET revoked_at = coalesce(w.revoked_at, $3)
		FROM users u WHERE u.id = w.user_id AND u.name = $1 AND w.name = $2`,
		user, worker, utc(s.now()))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("worker %q of user %q: %w", worker, user, ErrNotFound)
	}
	return nil
}

// Authenticate returns the identity of a token: ErrUnknownToken for a token
// that was never issued or was replaced, ErrRevokedToken for a revoked one.
func (s *Store) Authenticate(ctx context.Context, token string) (Identity, error) {
	hash := hashToken(token)
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var id Identity
	var revoked bool
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.name, w.id, w.name, w.revoked_at IS NOT NULL, u.disabled_at IS NOT NULL
		FROM workers w JOIN users u ON u.id = w.user_id
		WHERE w.token_hash = $1`, hash[:]).Scan(&id.UserID, &id.User, &id.WorkerID, &id.Worker, &revoked, &id.Disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrUnknownToken
	}
	if err != nil {
		return Identity{}, err
	}
	if revoked {
		return Identity{}, ErrRevokedToken
	}
	return id, nil
}

// Registration is what a worker announces about itself.
type Registration struct {
	Tags      []string
	Harnesses []protocol.Harness
	Slots     int
	// Version is empty when the worker names none.
	Version string
	// Revision is that of the settings the worker applies; nil is a worker that
	// does not follow settings.
	Revision *int64
	// MaxSlots is the bound of the machine for the slots; 0 is none.
	MaxSlots int
	// Refused are the settings the worker did not apply.
	Refused []protocol.RefusedSetting
	// KeptWorktrees and KeptBytes are the number and size of the kept
	// worktrees; both are nil when the worker did not report them.
	KeptWorktrees *int
	KeptBytes     *int64
	// Kept names those worktrees by job and lease; it counts only with the
	// figures.
	Kept []KeptLease
	// Preconditions are the checks of the machine; none when the worker did
	// not report them.
	Preconditions []protocol.Precondition
}

// KeptLease is the job and lease of the session that left a kept worktree.
type KeptLease struct {
	JobID   int64 `json:"job"`
	LeaseID int64 `json:"lease"`
}

// RegisterWorker stores the tags, harnesses, slots, version, kept worktrees and
// what it says about its settings of a worker and marks it seen; what a registration leaves
// out is none. Its leases stay. A version that is not the one stored is recorded once as
// EventWorkerVersion, also the change to none. A revoked worker is
// ErrRevokedToken.
func (s *Store) RegisterWorker(ctx context.Context, workerID int64, reg Registration) error {
	if reg.Slots < 0 {
		return errors.New("store: slots must not be negative")
	}
	if reg.MaxSlots < 0 {
		return errors.New("store: max slots must not be negative")
	}
	// NULL for a worker that does not follow settings and for none refused.
	var maxSlots *int
	var refused []byte
	if reg.Revision != nil {
		if reg.MaxSlots > 0 {
			maxSlots = &reg.MaxSlots
		}
		if len(reg.Refused) > 0 {
			var err error
			if refused, err = json.Marshal(reg.Refused); err != nil {
				return err
			}
		}
	}
	// One figure without the other is no report.
	keptWorktrees, keptBytes := reg.KeptWorktrees, reg.KeptBytes
	if keptWorktrees == nil || keptBytes == nil {
		keptWorktrees, keptBytes = nil, nil
	} else if *keptWorktrees < 0 || *keptBytes < 0 {
		return errors.New("store: the kept worktrees must not be negative")
	}
	var keptLeases []byte
	if keptWorktrees != nil && len(reg.Kept) > 0 {
		var err error
		if keptLeases, err = json.Marshal(reg.Kept); err != nil {
			return err
		}
	}
	var preconditions []byte
	if len(reg.Preconditions) > 0 {
		var err error
		if preconditions, err = json.Marshal(reg.Preconditions); err != nil {
			return err
		}
	}
	if reg.Version != "" && !protocol.ValidVersion(reg.Version) {
		return errors.New("store: a version is a short text without control characters")
	}
	tags := reg.Tags
	if tags == nil {
		tags = []string{}
	}
	harnesses := reg.Harnesses
	if harnesses == nil {
		harnesses = []protocol.Harness{}
	}
	raw, err := json.Marshal(harnesses)
	if err != nil {
		return err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		var before, user, name string
		var change int
		// The lock makes two registrations at once record a change once.
		err := tx.QueryRow(ctx, `
			UPDATE workers w SET tags = $2, harnesses = $3, slots = $4, last_seen = $5, version = $6,
				applied_settings = $7, max_slots = $8, refused_settings = $9,
				kept_worktrees = $10, kept_bytes = $11, kept_leases = $12, preconditions = $13,
				version_changes = w.version_changes + (old.version <> $6)::integer
			FROM (SELECT id, version FROM workers WHERE id = $1 FOR UPDATE) old, users u
			WHERE w.id = old.id AND u.id = w.user_id AND w.revoked_at IS NULL
			RETURNING old.version, w.version_changes, u.name, w.name`,
			workerID, tags, raw, reg.Slots, utc(s.now()), reg.Version,
			reg.Revision, maxSlots, refused, keptWorktrees, keptBytes, keptLeases,
			preconditions).Scan(&before, &change, &user, &name)
		if err != nil || before == reg.Version {
			return err
		}
		payload, err := json.Marshal(map[string]any{
			"user": user, "worker": name, "worker_id": strconv.FormatInt(workerID, 10), "version": reg.Version,
		})
		if err != nil {
			return err
		}
		_, _, err = s.AppendEventTx(ctx, tx, NewEvent{
			Source: SourceDispatcher, Key: fmt.Sprintf("worker_version/%d/%d", workerID, change),
			Type: EventWorkerVersion, Payload: payload,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		ctx, cancel := s.bound(ctx)
		defer cancel()
		var revoked bool
		if err := s.pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM workers WHERE id = $1`, workerID).Scan(&revoked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("worker %d: %w", workerID, ErrNotFound)
			}
			return err
		}
		return ErrRevokedToken
	}
	return err
}

func hashToken(token string) [32]byte { return sha256.Sum256([]byte(token)) }

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
