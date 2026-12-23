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

	"github.com/jackc/pgx/v5"
)

// EventSettingChanged is the event of a change of a setting. It is of the
// dispatcher and of no item; its payload is a settingPayload.
const EventSettingChanged = "setting.changed"

// settingsLock is the advisory lock of the settings. A change and a rebuild take
// it alone, so changes are in the log in the order in which they apply.
const settingsLock = `hashtextextended('partition/settings', 0)`

// SettingScope says what a setting is of. The zero value is the instance, Repo
// a repository, User and Worker a worker of a user.
type SettingScope struct {
	Repo         string
	User, Worker string
}

func (s SettingScope) valid() error {
	switch {
	case s.Repo != "" && (s.User != "" || s.Worker != ""):
		return errors.New("store: a setting is of a repository or of a worker, not both")
	case s.Repo != "" && !repoPattern.MatchString(s.Repo):
		return fmt.Errorf("store: %q is not owner/name", s.Repo)
	case (s.User == "") != (s.Worker == ""):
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
	By  string          `json:"by"`
}

// SetSetting writes a value and the event of the change in one transaction. by
// is the user who makes the change, who must exist. check may be nil; its error
// is returned and nothing is written. A change to the value the setting has,
// compared as JSON, writes nothing and returns changed false. A repository keeps
// the spelling of its first change.
func (s *Store) SetSetting(ctx context.Context, scope SettingScope, name string, value json.RawMessage, by string, check SettingCheck) (changed bool, err error) {
	if err := scope.valid(); err != nil {
		return false, err
	}
	switch {
	case name == "":
		return false, errors.New("store: a setting needs a name")
	case !json.Valid(value):
		return false, fmt.Errorf("store: the value of %s is not JSON", name)
	case by == "":
		return false, errors.New("store: a change of a setting needs the user who makes it")
	}
	err = s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		changed = false
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+settingsLock+`)`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name = $1)`, by).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("user %q: %w", by, ErrNotFound)
		}

		p := settingPayload{Repo: scope.Repo, User: scope.User, Worker: scope.Worker, Name: name, New: value, By: by}
		// A repository keeps one spelling, that of any of its settings.
		if scope.Repo != "" {
			err := tx.QueryRow(ctx, `SELECT repo FROM settings WHERE lower(repo) = lower($1) LIMIT 1`, scope.Repo).Scan(&p.Repo)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var old []byte
		var same bool
		err := tx.QueryRow(ctx, `
			SELECT value, value = $5::jsonb FROM settings
			WHERE lower(repo) = lower($1) AND user_name = $2 AND worker = $3 AND name = $4`,
			p.Repo, p.User, p.Worker, name, []byte(value)).Scan(&old, &same)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		p.Old = old
		if check != nil {
			if err := check(ctx, tx, old); err != nil {
				return err
			}
		}
		if same {
			return nil
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO settings (repo, user_name, worker, name, value) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (lower(repo), user_name, worker, name) DO UPDATE SET value = excluded.value`,
			p.Repo, p.User, p.Worker, name, []byte(value)); err != nil {
			return err
		}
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
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// Settings returns the current settings: those of the instance, of the workers,
// then of the repositories, each by name.
func (s *Store) Settings(ctx context.Context) ([]Setting, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return settingsTx(ctx, s.pool)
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
// of each setting the value of its last change.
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
			SELECT DISTINCT ON (lower(coalesce(payload->>'repo', '')), coalesce(payload->>'user', ''),
					coalesce(payload->>'worker', ''), payload->>'name')
				coalesce(payload->>'repo', ''), coalesce(payload->>'user', ''), coalesce(payload->>'worker', ''),
				payload->>'name', payload->'new'
			FROM events
			WHERE type = 'setting.changed' AND source = $1
			ORDER BY lower(coalesce(payload->>'repo', '')), coalesce(payload->>'user', ''),
				coalesce(payload->>'worker', ''), payload->>'name', position DESC`, SourceDispatcher)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: rebuild settings: %w", err)
	}
	return nil
}
