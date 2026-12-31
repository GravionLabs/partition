// The prompts a person stored are settings of the instance (ADR 0010), one per
// role, and one per text a flow adds to a role under the name of that text.
// Every change is an event, so those events are the versions: the version of a
// prompt is the position of the event of its change. A removed prompt has the
// value null, so its removal is a version too.

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// promptPrefix starts the name of the setting of the prompt of a role.
const promptPrefix = "prompt:"

// PromptSetting is the name of the setting of the prompt of a role. Its value
// is the text as a JSON string, null without one.
func PromptSetting(role string) string { return promptPrefix + role }

// PromptVersion is what the prompt of a role was after one of its changes.
type PromptVersion struct {
	Version int64
	// Text is nil after a removal.
	Text *string
	// BuiltIn is the digest of the built-in text the prompt was stored over;
	// empty for a removal, for a change of a version that did not record it,
	// and from PromptVersionsTx.
	BuiltIn string
	By      string
	At      time.Time
}

// SetPrompt stores the text of a prompt, or removes it when text is nil, as
// SetSetting does. builtIn is the digest of the built-in text of now.
func (s *Store) SetPrompt(ctx context.Context, role string, text *string, builtIn, by string, check SettingCheck) error {
	value, err := json.Marshal(text)
	if err != nil {
		return err
	}
	set := Setting{Name: PromptSetting(role), Value: value}
	if text != nil {
		set.builtIn = builtIn
	}
	if err := validChange(set, by); err != nil {
		return err
	}
	return s.InTx(ctx, func(ctx context.Context, tx Tx) error {
		if err := lockSettings(ctx, tx, by); err != nil {
			return err
		}
		_, err := s.setSettingTx(ctx, tx, set, by, check)
		return err
	})
}

// PromptVersions returns the versions of the stored prompts by role, the newest
// first. The first of a role is in force. An empty role means every role.
func (s *Store) PromptVersions(ctx context.Context, role string) (map[string][]PromptVersion, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return promptVersions(ctx, s.pool, role)
}

// PromptVersionsTx is PromptVersions of every role in the caller's transaction,
// only the version in force of each.
func (s *Store) PromptVersionsTx(ctx context.Context, tx Tx) (map[string]PromptVersion, error) {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	// Only the roles the table holds, each with its last change.
	rows, err := tx.Query(ctx, `
		SELECT s.name, e.position, s.value
		FROM settings s
		CROSS JOIN LATERAL (
			SELECT position FROM events
			WHERE type = 'setting.changed' AND source = $1
			  AND coalesce(payload->>'repo', '') = '' AND coalesce(payload->>'worker', '') = ''
			  AND payload->>'name' = s.name
			ORDER BY position DESC LIMIT 1) e
		WHERE s.repo = '' AND s.worker = '' AND starts_with(s.name, $2) AND s.value <> 'null'::jsonb`,
		SourceDispatcher, promptPrefix)
	if err != nil {
		return nil, fmt.Errorf("store: stored prompts: %w", err)
	}
	out := map[string]PromptVersion{}
	var name string
	var position int64
	var value []byte
	_, err = pgx.ForEachRow(rows, []any{&name, &position, &value}, func() error {
		v := PromptVersion{Version: position}
		if err := json.Unmarshal(value, &v.Text); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		out[strings.TrimPrefix(name, promptPrefix)] = v
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: stored prompts: %w", err)
	}
	return out, nil
}

func promptVersions(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, role string) (map[string][]PromptVersion, error) {
	name := ""
	if role != "" {
		name = PromptSetting(role)
	}
	rows, err := q.Query(ctx, `
		SELECT payload->>'name', position, payload->'new', coalesce(payload->>'built_in', ''),
			`+nameSince("events.payload->>'by'", "events.position")+`, created_at FROM events
		WHERE type = 'setting.changed' AND source = $1
		  AND coalesce(payload->>'repo', '') = '' AND coalesce(payload->>'worker', '') = ''
		  AND starts_with(payload->>'name', $2) AND ($3 = '' OR payload->>'name' = $3)
		ORDER BY position DESC`, SourceDispatcher, promptPrefix, name)
	if err != nil {
		return nil, fmt.Errorf("store: prompt versions: %w", err)
	}
	out := map[string][]PromptVersion{}
	var value []byte
	var v PromptVersion
	_, err = pgx.ForEachRow(rows, []any{&name, &v.Version, &value, &v.BuiltIn, &v.By, &v.At}, func() error {
		next := v
		next.Text, next.At = nil, v.At.UTC()
		if value != nil {
			if err := json.Unmarshal(value, &next.Text); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		r := strings.TrimPrefix(name, promptPrefix)
		out[r] = append(out[r], next)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: prompt versions: %w", err)
	}
	return out, nil
}
