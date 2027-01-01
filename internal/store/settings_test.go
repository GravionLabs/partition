package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// set changes a setting and fails the test on an error.
func (e *env) set(scope SettingScope, name, value, by string) bool {
	e.t.Helper()
	changed, err := e.store.SetSetting(e.ctx, scope, name, json.RawMessage(value), by, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return changed
}

func (e *env) users(names ...string) {
	e.t.Helper()
	for _, name := range names {
		if err := e.store.CreateUser(e.ctx, name); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) settings() []Setting {
	e.t.Helper()
	settings, err := e.store.Settings(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return settings
}

// settingEvents are the payloads of the changes in the order of the log.
func (e *env) settingEvents() []map[string]any {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT payload FROM events WHERE type = $1 AND source = $2 ORDER BY position`,
		EventSettingChanged, SourceDispatcher)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var p map[string]any
		if err := rows.Scan(&p); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestAChangeOfASettingWritesTheValueAndAnEvent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice", "bob")
	worker := SettingScope{User: "alice", Worker: "laptop"}
	for _, change := range []struct {
		scope           SettingScope
		name, value, by string
	}{
		{SettingScope{}, "daily_cost_limit", `{"usd": 5}`, "alice"},
		{SettingScope{}, "daily_cost_limit", `{"usd": 7}`, "bob"},
		{SettingScope{Repo: "acme/Shop"}, "enabled", `false`, "alice"},
		{worker, "schedule", `null`, "bob"},
	} {
		if !e.set(change.scope, change.name, change.value, change.by) {
			t.Errorf("%+v: not changed", change)
		}
		e.clock.Advance(1)
	}
	want := []map[string]any{
		{"name": "daily_cost_limit", "new": map[string]any{"usd": 5.0}, "by": "alice"},
		{"name": "daily_cost_limit", "old": map[string]any{"usd": 5.0}, "new": map[string]any{"usd": 7.0}, "by": "bob"},
		{"repo": "acme/Shop", "name": "enabled", "new": false, "by": "alice"},
		{"user": "alice", "worker": "laptop", "name": "schedule", "new": nil, "by": "bob"},
	}
	if got := e.settingEvents(); !reflect.DeepEqual(got, want) {
		t.Errorf("events %v\nwant %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND created_at >= $2`, EventSettingChanged, start); n != 4 {
		t.Errorf("%d events with a time", n)
	}
	got := e.settings()
	if len(got) != 3 || got[0].Name != "daily_cost_limit" || string(got[0].Value) != `{"usd": 7}` ||
		got[1].Scope != worker || got[2].Scope.Repo != "acme/Shop" {
		t.Errorf("settings %+v", got)
	}
}

func TestAChangeWithoutAKnownUserOrAValidSettingWritesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice")
	for _, tt := range []struct {
		scope           SettingScope
		name, value, by string
		notFound        bool
	}{
		{name: "n", value: `1`},
		{name: "n", value: `1`, by: "nobody", notFound: true},
		{value: `1`, by: "alice"},
		{name: "n", value: `{`, by: "alice"},
		{name: "n", by: "alice"},
		{scope: SettingScope{Repo: "shop"}, name: "n", value: `1`, by: "alice"},
		{scope: SettingScope{Worker: "laptop"}, name: "n", value: `1`, by: "alice"},
		{scope: SettingScope{Repo: "a/b", User: "alice", Worker: "laptop"}, name: "n", value: `1`, by: "alice"},
	} {
		changed, err := e.store.SetSetting(e.ctx, tt.scope, tt.name, json.RawMessage(tt.value), tt.by, nil)
		if err == nil || changed || errors.Is(err, ErrNotFound) != tt.notFound {
			t.Errorf("%+v: changed %v, err %v", tt, changed, err)
		}
	}
	if len(e.settings()) != 0 || len(e.settingEvents()) != 0 {
		t.Errorf("written: %+v %v", e.settings(), e.settingEvents())
	}
}

func TestARefusingCheckWritesNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice")
	e.set(SettingScope{}, "n", `1`, "alice")
	refused := errors.New("refused")
	for _, value := range []string{`2`, `1`} {
		var saw string
		changed, err := e.store.SetSetting(e.ctx, SettingScope{}, "n", json.RawMessage(value), "alice",
			func(ctx context.Context, tx Tx, old json.RawMessage) error {
				saw = string(old)
				if settings, err := e.store.SettingsTx(ctx, tx); err != nil || len(settings) != 1 {
					t.Errorf("settings in the check: %+v %v", settings, err)
				}
				return refused
			})
		if !errors.Is(err, refused) || changed || saw != "1" {
			t.Errorf("%s: changed %v, old %q, err %v", value, changed, saw, err)
		}
	}
	if got := e.settings(); len(got) != 1 || string(got[0].Value) != "1" || len(e.settingEvents()) != 1 {
		t.Errorf("written: %+v %v", got, e.settingEvents())
	}
}

func TestAChangeToTheSameValueWritesNoEvent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice")
	repo := SettingScope{Repo: "acme/Shop"}
	e.set(repo, "labels", `{"a": 1, "b": [2]}`, "alice")
	// The same JSON in another form, and the repository in another spelling.
	if e.set(SettingScope{Repo: "ACME/shop"}, "labels", `{"b":[2],"a":1}`, "alice") {
		t.Error("changed")
	}
	if n := len(e.settingEvents()); n != 1 {
		t.Errorf("%d events", n)
	}
	e.set(SettingScope{Repo: "ACME/shop"}, "enabled", `true`, "alice")
	for _, got := range e.settings() {
		if got.Scope != repo {
			t.Errorf("spelling %+v", got)
		}
	}
}

func TestChangesAtTheSameTimeAreInTheLogInTheOrderTheyApply(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice")
	const changes = 8
	var wg sync.WaitGroup
	for i := range changes {
		wg.Go(func() {
			if _, err := e.store.SetSetting(e.ctx, SettingScope{}, "n", json.RawMessage(strconv.Itoa(i)), "alice", nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	events := e.settingEvents()
	if len(events) != changes {
		t.Fatalf("%d events", len(events))
	}
	// Each change starts from the value of the one before it in the log.
	for i := 1; i < len(events); i++ {
		if events[i]["old"] != events[i-1]["new"] {
			t.Errorf("event %d: old %v after %v", i, events[i]["old"], events[i-1]["new"])
		}
	}
	got, err := strconv.ParseFloat(string(e.settings()[0].Value), 64)
	if err != nil || got != events[changes-1]["new"] {
		t.Errorf("value %v, last event %v", got, events[changes-1]["new"])
	}
}

func TestTheSettingsAreRebuiltFromTheEvents(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice")
	e.set(SettingScope{}, "n", `1`, "alice")
	e.set(SettingScope{}, "n", `{"big": 12345678901234567890, "text": "<a>"}`, "alice")
	e.set(SettingScope{Repo: "acme/Shop"}, "n", `null`, "alice")
	e.set(SettingScope{Repo: "acme/shop"}, "m", `[1]`, "alice")
	e.set(SettingScope{User: "alice", Worker: "laptop"}, "n", `"x"`, "alice")
	want := e.settings()
	if _, err := e.pool.Exec(e.ctx, `UPDATE settings SET value = '0'; INSERT INTO settings (name, value) VALUES ('stray', '1')`); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RebuildSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.settings(); !reflect.DeepEqual(got, want) {
		t.Errorf("rebuilt %+v\nwant %+v", got, want)
	}
}

func TestAnImportWritesAllSettingsOrNone(t *testing.T) {
	e := newEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	held := Setting{Name: "held", Value: json.RawMessage(`1`)}
	free := Setting{Name: "free", Value: json.RawMessage(`2`)}
	if err := e.store.ImportSettings(e.ctx, []Setting{held}, "alice"); err != nil {
		t.Fatal(err)
	}
	var refused *HeldError
	err := e.store.ImportSettings(e.ctx, []Setting{free, held}, "alice")
	if !errors.As(err, &refused) || !errors.Is(err, ErrExists) || !slices.Equal(refused.Names, []string{"held"}) ||
		len(refused.Settings) != 1 || refused.Settings[0].Name != "held" {
		t.Fatalf("import of a held setting: %v", err)
	}
	if err := e.store.ImportSettings(e.ctx, []Setting{free}, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("import by an unknown user: %v", err)
	}
	got, err := e.store.ChangedSettings(e.ctx)
	if err != nil || len(got) != 1 || got[0].Name != "held" || got[0].By != "alice" || !got[0].At.Equal(e.clock.Now()) {
		t.Fatalf("settings %+v, %v", got, err)
	}
	other := Setting{Name: "other", Value: json.RawMessage(`3`)}
	if err := e.store.ImportSettings(e.ctx, []Setting{free, other}, "alice"); err != nil {
		t.Fatal(err)
	}
	if got, err := e.store.Settings(e.ctx); err != nil || len(got) != 3 {
		t.Fatalf("settings %+v, %v", got, err)
	}
}

// The history of the settings of a worker is of that worker only, and names the
// people as they are named now.
func TestTheHistoryOfASettingOfAWorker(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.users("alice", "bob")
	box := SettingScope{User: "alice", Worker: "box"}
	e.set(box, "worker", `{"slots":1}`, "bob")
	e.set(SettingScope{User: "alice", Worker: "other"}, "worker", `{"slots":7}`, "alice")
	e.set(SettingScope{User: "bob", Worker: "box"}, "worker", `{"slots":8}`, "bob")
	e.set(SettingScope{}, "worker", `{"slots":9}`, "bob")
	e.set(box, "worker", `{"slots":2}`, "alice")
	e.rename("alice", "alicia", "bob")

	history, err := e.store.SettingHistory(e.ctx, SettingScope{User: "alicia", Worker: "box"}, "worker")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range history {
		got = append(got, c.By+" "+string(c.Value))
	}
	if want := []string{`bob {"slots": 1}`, `alicia {"slots": 2}`}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
