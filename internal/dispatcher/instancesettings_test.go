package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// setCostLimits stores the limits of a kind as its setting, made by a user of
// its own.
func setCostLimits(ctx context.Context, s *store.Store, kind string, limits CostLimits) error {
	if err := s.CreateUser(ctx, "limits"); err != nil && !errors.Is(err, store.ErrExists) {
		return err
	}
	value, err := json.Marshal(protocol.TaskLimits{RunCostUSD: &limits.RunCostUSD, WeekCostUSD: &limits.WeekCostUSD})
	if err != nil {
		return err
	}
	_, err = s.SetSetting(ctx, store.SettingScope{}, protocol.TaskSetting(kind), value, "limits", nil)
	return err
}

// A change of the tier and budget of a kind holds for the next task, without a
// restart.
func TestATaskStartedAfterAChangeHasIt(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	repos, err := NewStoredRepositories(e.ctx, e.store, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	admin := e.access("owner", "boss")
	if _, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		r.Base, r.User = "main", "owner"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A repository that is switched off has no tasks.
	if _, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		r.Off = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, err := repos.Current().TaskPolicy(repo, flow.KindObserve)
	if err != nil {
		t.Fatal(err)
	}
	set := e.changed(admin, changeBody("task:observe", "", 0, `{"tier":"cheap","budget":9}`))
	after, err := repos.Current().TaskPolicy(repo, flow.KindObserve)
	if err != nil {
		t.Fatal(err)
	}
	if after.Tier != "cheap" || after.Budget != 9 || before.Tier == "cheap" || before.Budget == 9 {
		t.Errorf("before %s %d, after %s %d", before.Tier, before.Budget, after.Tier, after.Budget)
	}
	e.changed(admin, changeBody("task:observe", "", set.Revision, noValue))
	if again, err := repos.Current().TaskPolicy(repo, flow.KindObserve); err != nil || again.Tier != before.Tier || again.Budget != before.Budget {
		t.Errorf("removed: %s %d, %v", again.Tier, again.Budget, err)
	}
}

func TestTheSettingsOfTasksAndBackupAreChangedByAdmins(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	operator := e.access("guest", "hand")
	reader := e.access("guest")
	for name, tc := range map[string]struct {
		value   string
		refused map[string]string
	}{
		"task:observe": {`{"run_cost_usd":2}`, map[string]string{
			`{"budget":0}`: "tasks.observe.budget", `{"run_cost_usd":0}`: "tasks.observe.run_cost_usd",
		}},
		"task:acceptance": {`{"budget":2}`, map[string]string{`{"week_cost_usd":1}`: "tasks.acceptance.week_cost_usd"}},
		"backup": {`{"at":"03:00","time_zone":"UTC","warn_after":"26h"}`, map[string]string{
			`{"at":"03:00"}`: "backup.time_zone", `{"warn_after":"-1h"}`: "backup.warn_after",
		}},
	} {
		body := func(revision int64, value string) string { return changeBody(name, "", revision, value) }
		for _, token := range []string{operator, reader} {
			if status, out := e.change(token, body(0, tc.value)); status != http.StatusForbidden {
				t.Errorf("%s: %d %s", name, status, out)
			}
		}
		for value, key := range tc.refused {
			if status, out := e.change(admin, body(0, value)); status != http.StatusBadRequest || !strings.Contains(out, key) {
				t.Errorf("%s %s: %d %s", name, value, status, out)
			}
		}
		for _, value := range []string{`{"other":1}`, `7`} {
			if status, out := e.change(admin, body(0, value)); status != http.StatusBadRequest {
				t.Errorf("%s %s: %d %s", name, value, status, out)
			}
		}
		events := e.settingEvents()
		if status, out := e.change(admin, body(0, noValue)); status != http.StatusOK || e.settingEvents() != events {
			t.Errorf("%s: nothing to remove: %d %s", name, status, out)
		}
		set := e.changed(admin, body(0, tc.value))
		if set.Name != name || set.By != "owner" || e.settingEvents() != events+1 {
			t.Errorf("%s: %+v", name, set)
		}
		if status, out := e.change(admin, body(0, tc.value)); status != http.StatusConflict ||
			protocol.ValidateSettingConflict([]byte(out)) != nil {
			t.Errorf("%s: %d %s", name, status, out)
		}
		for _, token := range []string{admin, operator} {
			if names := e.seen(token); !slices.Contains(names, name) {
				t.Errorf("%s: seen %q", name, names)
			}
		}
		if names := e.seen(reader); slices.Contains(names, name) {
			t.Errorf("%s: seen without a role %q", name, names)
		}
		e.changed(admin, body(set.Revision, noValue))
	}
	if _, out := e.change(admin, changeBody("task:nothing", "", 0, `{"budget":2}`)); !strings.Contains(out, "no kind of task") {
		t.Errorf("an unknown kind: %s", out)
	}
}

func TestTheDispatcherRecordsWhetherItHasABackupCommand(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	if got, err := BackupCommandConfigured(e.ctx, e.store); err != nil || got != nil {
		t.Fatalf("before a start: %v %v", got, err)
	}
	for _, configured := range []bool{false, false, true, false} {
		if err := RecordBackupCommand(e.ctx, e.store, configured); err != nil {
			t.Fatal(err)
		}
		if got, err := BackupCommandConfigured(e.ctx, e.store); err != nil || got == nil || *got != configured {
			t.Errorf("%t: %v %v", configured, got, err)
		}
	}
	if all, err := e.store.RepoEventsSince(e.ctx, store.SourceDispatcher, EventBackupConfigured, start.AddDate(-100, 0, 0)); err != nil || len(all) != 3 {
		t.Errorf("%d events, %v", len(all), err)
	}
}
