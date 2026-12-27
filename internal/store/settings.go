// A setting is kept in the store when it changes in operation (ADR 0010). Every
// change is an event with who made it, the old and the new value, and the table
// of the current settings can be rebuilt from these events. Nothing is cached:
// each read asks the table, so a running dispatcher sees a change at once.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// EventSettingChanged is the event of a change of a setting. It is of the
// dispatcher and of no item; its payload is a settingPayload.
const EventSettingChanged = "setting.changed"

// settingsLock is the advisory lock of the settings. A change and a rebuild take
// it alone, so changes are in the log in the order in which they apply.
const settingsLock = `hashtextextended('partition/settings', 0)`

// SettingScope says what a setting is of. The zero value is the instance, Repo
// a repository, User and Worker a worker of a user, and User alone, for the
// limit of the cost of a day, a user.
type SettingScope struct {
	Repo         string
	User, Worker string
}

// valid says whether the setting of that name can have this scope.
func (s SettingScope) valid(name string) error {
	switch {
	case s.Repo != "" && (s.User != "" || s.Worker != ""):
		return errors.New("store: a setting is of a repository or of a worker, not both")
	case s.Repo != "" && !repoPattern.MatchString(s.Repo):
		return fmt.Errorf("store: %q is not owner/name", s.Repo)
	case (s.User == "") != (s.Worker == "") && (s.Worker != "" || name != SettingCostLimit):
		return errors.New("store: a worker is named by its user and its name")
	}
	return nil
}

// Setting is a current setting.
type Setting struct {
	Scope SettingScope
	Name  string
	Value json.RawMessage
}

// SettingCheck says whether a change may be made. old is the current value, nil
// without one. It runs under the lock of the settings, in the transaction of the
// change, so what it reads through tx holds until the change is written. It must
// only read.
type SettingCheck func(ctx context.Context, tx Tx, old json.RawMessage) error

type settingPayload struct {
	Repo   string `json:"repo,omitempty"`
	User   string `json:"user,omitempty"`
	Worker string `json:"worker,omitempty"`
	Name   string `json:"name"`
	// Old is left out for a setting that had no value.
	Old json.RawMessage `json:"old,omitempty"`
	New json.RawMessage `json:"new"`
	// Removed says that the setting was taken out of the store; New is null.
	Removed bool   `json:"removed,omitempty"`
	By      string `json:"by"`
}

// SetSetting writes a value and the event of the change in one transaction. by
// is the user who makes the change, who must exist. check may be nil; its error
// is returned and nothing is written. A change to the value the setting has,
// compared as JSON, writes nothing and returns changed false. A repository keeps
// the spelling of its first change.
func (s *Store) SetSetting(ctx context.Context, scope SettingScope, name string, value json.RawMessage, by string, check SettingCheck) (changed bool, err error) {
	if err := validChange(Setting{Scope: scope, Name: name, Value: value}, by); err != nil {
		return false, err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		changed, err = s.setSettingTx(ctx, tx, Setting{Scope: scope, Name: name, Value: value}, by, check)
		return err
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// UpdateSetting is SetSetting with a value that next works out from the current
// one, nil without one. next runs under the lock of the settings, in the
// transaction of the change, so what it reads through tx holds until the change
// is written; it must only read. Its error is returned and nothing is written.
func (s *Store) UpdateSetting(ctx context.Context, scope SettingScope, name, by string,
	next func(ctx context.Context, tx Tx, old json.RawMessage) (json.RawMessage, error)) (changed bool, err error) {
	if err := scope.valid(name); err != nil {
		return false, err
	}
	if by == "" {
		return false, errors.New("store: a change of a setting needs the user who makes it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		var old []byte
		err := tx.QueryRow(ctx, `
			SELECT value FROM settings
			WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4`,
			scope.Repo, scope.User, scope.Worker, name).Scan(&old)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		value, err := next(ctx, tx, old)
		if err != nil {
			return err
		}
		set := Setting{Scope: scope, Name: name, Value: value}
		if err := validChange(set, by); err != nil {
			return err
		}
		changed, err = s.setSettingTx(ctx, tx, set, by, nil)
		return err
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// RemoveSetting takes a setting out of the store and appends the event of that,
// with the old value, in one transaction. check may be nil; it also runs for a
// setting the store does not hold, and its error is returned with nothing
// written. Without an error of check, such a setting is ErrNotFound.
func (s *Store) RemoveSetting(ctx context.Context, scope SettingScope, name, by string, check SettingCheck) error {
	if err := validChange(Setting{Scope: scope, Name: name, Value: json.RawMessage("null")}, by); err != nil {
		return err
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		p := settingPayload{Repo: scope.Repo, User: scope.User, Worker: scope.Worker, Name: name,
			New: json.RawMessage("null"), Removed: true, By: by}
		var old []byte
		err := tx.QueryRow(ctx, `
			SELECT repo, value FROM settings
			WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4`,
			scope.Repo, scope.User, scope.Worker, name).Scan(&p.Repo, &old)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		p.Old = old
		if check != nil {
			if err := check(ctx, tx, old); err != nil {
				return err
			}
		}
		if old == nil {
			return fmt.Errorf("setting %s: %w", name, ErrNotFound)
		}
		if scope == (SettingScope{}) && name == SettingCostLimit {
			if err := s.keepCostZoneTx(ctx, tx, old, nil, by); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM settings
			WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4`,
			p.Repo, p.User, p.Worker, name); err != nil {
			return err
		}
		return s.appendSetting(ctx, tx, p)
	})
}

// ErrRemoved refuses new work of a repository that was removed from the store.
var ErrRemoved = errors.New("store: the repository was removed")

// refuseRemoved is ErrRemoved for a repository that was removed and not added
// again. It takes the lock of the settings, shared, so a removal at the same
// time either sees the work that is being written or comes first.
func (s *Store) refuseRemoved(ctx context.Context, tx Tx, repo string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+settingsLock+`)`); err != nil {
		return err
	}
	var removed bool
	err := tx.QueryRow(ctx, `
		SELECT payload ? 'removed' FROM events
		WHERE type = 'setting.changed' AND source = $1
		  AND lower(payload->>'repo') = lower($2) AND payload->>'name' = 'repository'
		ORDER BY position DESC LIMIT 1`, SourceDispatcher, repo).Scan(&removed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if removed {
		return fmt.Errorf("repository %s: %w", repo, ErrRemoved)
	}
	return nil
}

// HeldError refuses an import of settings the store holds already.
type HeldError struct {
	// Names say which, with the repository or the worker of each.
	Names []string
	// Settings are the refused ones of the import, in the order of Names.
	Settings []Setting
}

func (e *HeldError) Error() string {
	return "store: the store holds " + strings.Join(e.Names, ", ") + " already"
}

// Is makes a HeldError an ErrExists.
func (e *HeldError) Is(target error) bool { return target == ErrExists }

// ImportSettings writes settings the store does not hold yet, each with its
// event, all or none. by is as in SetSetting. When the store holds one of them,
// also one that was cleared, nothing is written and the error is a *HeldError
// that names those.
func (s *Store) ImportSettings(ctx context.Context, settings []Setting, by string) error {
	for _, set := range settings {
		if err := validChange(set, by); err != nil {
			return err
		}
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		var held HeldError
		for _, set := range settings {
			var exists bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM settings
					WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4)`,
				set.Scope.Repo, set.Scope.User, set.Scope.Worker, set.Name).Scan(&exists); err != nil {
				return err
			}
			if exists {
				name := set.Name
				switch {
				case set.Scope.Repo != "":
					name = set.Scope.Repo + " " + name
				case set.Scope.Worker != "":
					name = set.Scope.User + "/" + set.Scope.Worker + " " + name
				case set.Scope.User != "":
					name = set.Scope.User + " " + name
				}
				held.Names = append(held.Names, name)
				held.Settings = append(held.Settings, set)
			}
		}
		if len(held.Names) != 0 {
			return &held
		}
		for _, set := range settings {
			if _, err := s.setSettingTx(ctx, tx, set, by, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

func validChange(set Setting, by string) error {
	if err := set.Scope.valid(set.Name); err != nil {
		return err
	}
	switch {
	case set.Name == "":
		return errors.New("store: a setting needs a name")
	case !json.Valid(set.Value):
		return fmt.Errorf("store: the value of %s is not JSON", set.Name)
	case by == "":
		return errors.New("store: a change of a setting needs the user who makes it")
	}
	return nil
}

// ByDispatcher is who makes a change of the dispatcher itself.
const ByDispatcher = "partition"

// lockSettings takes the lock of the settings for a change by the user by.
func lockSettings(ctx context.Context, tx Tx, by string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+settingsLock+`)`); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1)`, by).Scan(&exists); err != nil {
		return err
	}
	// The dispatcher changes a setting only to switch off what it may no
	// longer do (ADR 0017).
	if !exists && by != ByDispatcher {
		return fmt.Errorf("user %q: %w", by, ErrNotFound)
	}
	return nil
}

// setSettingTx is SetSetting under lockSettings.
func (s *Store) setSettingTx(ctx context.Context, tx Tx, set Setting, by string, check SettingCheck) (changed bool, err error) {
	p := settingPayload{Repo: set.Scope.Repo, User: set.Scope.User, Worker: set.Scope.Worker, Name: set.Name, New: set.Value, By: by}
	// A repository keeps one spelling, that of any of its settings.
	if set.Scope.Repo != "" {
		// Also that of one that was removed: its items are named with it.
		err := tx.QueryRow(ctx, `
			SELECT repo FROM (
				SELECT repo, 0 AS rank, 0::bigint AS position FROM settings WHERE lower(repo) = lower($1)
				UNION ALL
				SELECT payload->>'repo', 1, position FROM events
				WHERE type = 'setting.changed' AND source = $2 AND lower(payload->>'repo') = lower($1)) r
			ORDER BY rank, position DESC LIMIT 1`, set.Scope.Repo, SourceDispatcher).Scan(&p.Repo)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	var old []byte
	var same bool
	err = tx.QueryRow(ctx, `
		SELECT value, value = $5::jsonb FROM settings
		WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4`,
		p.Repo, p.User, p.Worker, set.Name, []byte(set.Value)).Scan(&old, &same)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	p.Old = old
	if check != nil {
		if err := check(ctx, tx, old); err != nil {
			return false, err
		}
	}
	// Also for the value the limit has already: a version before this setting
	// changes the limit only.
	if set.Scope == (SettingScope{}) && set.Name == SettingCostLimit {
		if err := s.keepCostZoneTx(ctx, tx, old, set.Value, by); err != nil {
			return false, err
		}
	}
	if same {
		return false, nil
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO settings (repo, user_name, worker, name, value) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (lower(repo), user_name, worker, name) DO UPDATE SET value = excluded.value`,
		p.Repo, p.User, p.Worker, set.Name, []byte(set.Value)); err != nil {
		return false, err
	}
	if err := s.appendSetting(ctx, tx, p); err != nil {
		return false, err
	}
	return true, nil
}

// appendSetting appends the event of a change under lockSettings.
func (s *Store) appendSetting(ctx context.Context, tx Tx, p settingPayload) error {
	payload, err := json.Marshal(p)
	if err != nil {
		return err
	}
	// The lock makes the last position of the events of settings stable.
	var last int64
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(position), 0) FROM events WHERE type = 'setting.changed'`).Scan(&last); err != nil {
		return err
	}
	if _, duplicate, err := s.appendEvent(ctx, tx, NewEvent{
		Source: SourceDispatcher, Key: "setting/" + strconv.FormatInt(last, 10),
		Type: EventSettingChanged, Payload: payload,
	}); err != nil {
		return err
	} else if duplicate {
		// Without its event the value could not be rebuilt.
		return errors.New("store: the event of the setting is in the log already")
	}
	return nil
}

// Settings returns the current settings: those of the instance, of the workers,
// then of the repositories, each by name.
func (s *Store) Settings(ctx context.Context) ([]Setting, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return settingsTx(ctx, s.pool)
}

// ChangedSetting is a current setting with its last change.
type ChangedSetting struct {
	Setting
	By string
	At time.Time
	// Revision is the position of the event of that change.
	Revision int64
}

// SettingRevisionTx returns the position of the event of the last change of a
// setting, 0 without one and for one that was removed since. In a SettingCheck it holds until the change is
// written.
func (s *Store) SettingRevisionTx(ctx context.Context, tx Tx, scope SettingScope, name string) (int64, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	var revision int64
	err := tx.QueryRow(ctx, `
		SELECT CASE WHEN payload ? 'removed' THEN 0 ELSE position END FROM events
		WHERE type = 'setting.changed' AND source = $1
		  AND lower(coalesce(payload->>'repo', '')) = lower($2)
		  AND coalesce(payload->>'user', '') = $3
		  AND coalesce(payload->>'worker', '') = $4
		  AND payload->>'name' = $5
		-- The CASE is named position too.
		ORDER BY events.position DESC LIMIT 1`,
		SourceDispatcher, scope.Repo, scope.User, scope.Worker, name).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: revision of %s: %w", name, err)
	}
	return revision, nil
}

// ChangedSettings returns Settings, each with who changed it last and when.
func (s *Store) ChangedSettings(ctx context.Context) ([]ChangedSetting, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT s.repo, s.user_name, s.worker, s.name, s.value, e.by, e.created_at, e.position
		FROM settings s
		CROSS JOIN LATERAL (
			SELECT payload->>'by' AS by, created_at, position FROM events
			WHERE type = 'setting.changed' AND source = $1
			  AND lower(coalesce(payload->>'repo', '')) = lower(s.repo)
			  AND coalesce(payload->>'user', '') = s.user_name
			  AND coalesce(payload->>'worker', '') = s.worker
			  AND payload->>'name' = s.name
			ORDER BY position DESC LIMIT 1) e
		ORDER BY lower(s.repo), s.user_name, s.worker, s.name`, SourceDispatcher)
	if err != nil {
		return nil, fmt.Errorf("store: settings: %w", err)
	}
	settings, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ChangedSetting, error) {
		var set ChangedSetting
		var value []byte
		err := row.Scan(&set.Scope.Repo, &set.Scope.User, &set.Scope.Worker, &set.Name, &value, &set.By, &set.At, &set.Revision)
		set.Value = value
		set.At = set.At.UTC()
		return set, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: settings: %w", err)
	}
	return settings, nil
}

// SettingValue is what a setting was after one of its changes.
type SettingValue struct {
	// Value is JSON null after a removal.
	Value json.RawMessage
	At    time.Time
}

// RepoSettingHistory returns the values a setting of a repository had, the
// oldest first.
func (s *Store) RepoSettingHistory(ctx context.Context, repo, name string) ([]SettingValue, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT payload->'new', created_at FROM events
		WHERE type = 'setting.changed' AND source = $1
		  AND lower(payload->>'repo') = lower($2) AND payload->>'name' = $3
		ORDER BY position`, SourceDispatcher, repo, name)
	if err != nil {
		return nil, fmt.Errorf("store: history of %s: %w", name, err)
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SettingValue, error) {
		var v SettingValue
		var value []byte
		err := row.Scan(&value, &v.At)
		v.Value, v.At = value, v.At.UTC()
		return v, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: history of %s: %w", name, err)
	}
	return values, nil
}

// SettingsTx is Settings in the caller's transaction.
func (s *Store) SettingsTx(ctx context.Context, tx Tx) ([]Setting, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return settingsTx(ctx, tx)
}

func settingsTx(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) ([]Setting, error) {
	rows, err := q.Query(ctx, `
		SELECT repo, user_name, worker, name, value FROM settings
		ORDER BY lower(repo), user_name, worker, name`)
	if err != nil {
		return nil, fmt.Errorf("store: settings: %w", err)
	}
	settings, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Setting, error) {
		var set Setting
		var value []byte
		err := row.Scan(&set.Scope.Repo, &set.Scope.User, &set.Scope.Worker, &set.Name, &value)
		set.Value = value
		return set, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: settings: %w", err)
	}
	return settings, nil
}

// RebuildSettings replaces the table of the settings with what the events say:
// of each setting the value of its last change, and none of one that was
// removed last.
func (s *Store) RebuildSettings(ctx context.Context) error {
	err := s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+settingsLock+`)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM settings`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO settings (repo, user_name, worker, name, value)
			SELECT repo, user_name, worker, name, value FROM (
				SELECT DISTINCT ON (lower(coalesce(payload->>'repo', '')), coalesce(payload->>'user', ''),
						coalesce(payload->>'worker', ''), payload->>'name')
					coalesce(payload->>'repo', '') AS repo, coalesce(payload->>'user', '') AS user_name,
					coalesce(payload->>'worker', '') AS worker, payload->>'name' AS name, payload->'new' AS value,
					payload ? 'removed' AS removed
				FROM events
				WHERE type = 'setting.changed' AND source = $1
				ORDER BY lower(coalesce(payload->>'repo', '')), coalesce(payload->>'user', ''),
					coalesce(payload->>'worker', ''), payload->>'name', position DESC) last
			WHERE NOT removed`, SourceDispatcher)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: rebuild settings: %w", err)
	}
	return nil
}
