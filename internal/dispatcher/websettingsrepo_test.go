package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// repoValue is the value of a repository of user, switched off and with every
// other key at its default, then changed by with.
func repoValue(t *testing.T, user string, with map[string]any) string {
	t.Helper()
	value := map[string]any{
		"on": false, "base": "main", "user": user, "accept_label": nil, "skip_labels": nil,
		"close_issues": false, "flaky_issues": false, "red_base_issues": false, "proposals": false,
		"plan_issues": false, "plan_label": nil, "release": nil,
	}
	for k, v := range with {
		value[k] = v
	}
	out, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func repoChange(name string, revision int64, value string) string {
	return `{"name":"repository","repo":"` + name + `","revision":` + strconv.FormatInt(revision, 10) + `,"value":` + value + `}`
}

func labelChange(name string, revision int64, value string) string {
	return `{"name":"` + name + `","revision":` + strconv.FormatInt(revision, 10) + `,"value":` + value + `}`
}

// stored is a repository as the store holds it.
func (e *webEnv) stored(name string) (config.Repo, bool) {
	e.t.Helper()
	settings, err := e.store.Settings(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	all, err := DecodeRepositories(settings)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range all.Repos {
		if strings.EqualFold(r.Repo, name) {
			return r, true
		}
	}
	return config.Repo{}, false
}

func (e *webEnv) refused(token, body string, status int, code string) string {
	e.t.Helper()
	before := e.settingEvents()
	got, out := e.change(token, body)
	if got != status || !strings.HasPrefix(out, `{"error":"`+code+`"`) {
		e.t.Errorf("%s: %d %s, want %d %s", body, got, out, status, code)
	}
	if after := e.settingEvents(); after != before {
		e.t.Errorf("%s: a refused change wrote %d events", body, after-before)
	}
	return out
}

func TestOnlyAnAdminAddsARepositoryAndSetsItsBaseUserAndTheLabelsOfTheInstance(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	// The role of an operator gives nothing of this, also for an own
	// repository.
	operator := e.access("owner", "hand")
	admin := e.access("guest", "boss")
	added := repoValue(t, "owner", nil)
	for _, token := range []string{operator, e.access("owner")} {
		e.refused(token, repoChange(repo, 0, added), http.StatusForbidden, "no_right")
		for _, name := range []string{protocol.SettingAcceptLabel, protocol.SettingSkipLabels} {
			e.refused(token, labelChange(name, 0, "null"), http.StatusForbidden, "no_right")
		}
	}
	set := e.changed(admin, repoChange(repo, 0, added))
	if set.Repo != repo || set.Name != protocol.SettingRepository || set.By != "guest" {
		t.Errorf("%+v", set)
	}
	for _, with := range []map[string]any{{"base": "release/next"}, {"user": "guest"}} {
		e.refused(operator, repoChange(repo, set.Revision, repoValue(t, "owner", with)), http.StatusForbidden, "no_right")
	}
	set = e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "guest", map[string]any{"base": "release/next"})))
	if r, ok := e.stored(repo); !ok || r.User != "guest" || r.Base != "release/next" {
		t.Errorf("%+v %v", r, ok)
	}

	label := e.changed(admin, labelChange(protocol.SettingAcceptLabel, 0, `"go"`))
	if string(label.Value) != `"go"` || label.By != "guest" {
		t.Errorf("%+v", label)
	}
	e.changed(admin, labelChange(protocol.SettingSkipLabels, 0, `["wait"]`))
	// A label goes through the checks of config check, with every repository.
	out := e.refused(admin, labelChange(protocol.SettingAcceptLabel, label.Revision, `"wait"`), http.StatusBadRequest, "invalid_value")
	if !strings.Contains(out, "also a skip label") {
		t.Error(out)
	}
}

func TestAnOperatorChangesTheirOwnRepositories(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	// The workers of twoUsers have the grant of owner for repo and of guest
	// for otherRepo.
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	other := e.changed(admin, repoChange(otherRepo, 0, repoValue(t, "guest", nil)))

	operator := e.access("owner", "hand")
	mine := map[string]any{
		"on": true, "accept_label": "go", "skip_labels": []string{}, "close_issues": true,
		"flaky_issues": true, "red_base_issues": true, "proposals": true,
		"plan_issues": true, "plan_label": "plan",
		"release": map[string]any{"candidate_workflow": "", "release_workflow": "release.yml", "test": false, "test_needs": []string{"mac"}},
	}
	// The name of a repository is taken without regard to case.
	set = e.changed(operator, repoChange(strings.ToUpper(repo), set.Revision, repoValue(t, "owner", mine)))
	r, _ := e.stored(repo)
	if set.Repo != repo || r.Off || r.AcceptLabel == nil || *r.AcceptLabel != "go" || !r.CloseIssues || !r.PlanIssues ||
		r.Release == nil || r.Release.ReleaseWorkflow != "release.yml" || !slices.Equal(r.Release.TestNeeds, []string{"mac"}) {
		t.Errorf("%+v %+v", set, r)
	}
	set = e.changed(operator, repoChange(repo, set.Revision, repoValue(t, "owner", nil)))
	if r, _ := e.stored(repo); !r.Off || r.Release != nil || r.AcceptLabel != nil {
		t.Errorf("%+v", r)
	}

	before := e.settingEvents()
	// Another's repository and one the store does not hold are answered alike,
	// whatever the state they name.
	for _, name := range []string{otherRepo, "nobody/nothing"} {
		for _, revision := range []int64{0, other.Revision} {
			e.refused(operator, repoChange(name, revision, repoValue(t, "owner", nil)), http.StatusForbidden, "no_right")
		}
	}
	// Also with the current state and the unchanged user and base of the
	// repository, so that only whose it is refuses the change.
	e.refused(operator, repoChange(otherRepo, other.Revision, repoValue(t, "guest", map[string]any{"close_issues": true})),
		http.StatusForbidden, "no_right")
	// A name that only Unicode folding takes for the own repository would be
	// stored as a second one.
	e.refused(operator, repoChange(strings.Replace(repo, "s", "\u017f", 1), 0, repoValue(t, "owner", nil)),
		http.StatusBadRequest, "invalid")
	e.refused(e.access("owner"), repoChange(repo, set.Revision, repoValue(t, "owner", nil)), http.StatusForbidden, "no_right")
	if after := e.settingEvents(); after != before {
		t.Errorf("%d events", after-before)
	}
}

func TestOnlyAnAdminMarksARepositoryAsASandbox(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	operator := e.access("owner", "hand")
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	marked := repoValue(t, "owner", map[string]any{"sandbox": true})
	e.refused(operator, repoChange(repo, set.Revision, marked), http.StatusForbidden, "no_right")
	if r, _ := e.stored(repo); r.Sandbox {
		t.Error("an operator marked it")
	}
	set = e.changed(admin, repoChange(repo, set.Revision, marked))
	if r, _ := e.stored(repo); !r.Sandbox {
		t.Error("an admin did not mark it")
	}
	// An operator neither ends the mark nor loses their other changes to it.
	e.refused(operator, repoChange(repo, set.Revision, repoValue(t, "owner", nil)), http.StatusForbidden, "no_right")
	set = e.changed(operator, repoChange(repo, set.Revision,
		repoValue(t, "owner", map[string]any{"sandbox": true, "close_issues": true})))
	if r, _ := e.stored(repo); !r.Sandbox || !r.CloseIssues {
		t.Errorf("%+v", r)
	}
	e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "owner", nil)))
	if r, _ := e.stored(repo); r.Sandbox {
		t.Error("an admin did not end the mark")
	}
}

func TestANewRepositoryStartsSwitchedOff(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	out := e.refused(admin, repoChange(repo, 0, repoValue(t, "owner", map[string]any{"on": true})), http.StatusBadRequest, "invalid_value")
	if !strings.Contains(out, "starts switched off") {
		t.Error(out)
	}
	if _, ok := e.stored(repo); ok {
		t.Fatal("the repository is stored")
	}
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	if r, ok := e.stored(repo); !ok || !r.Off {
		t.Errorf("%+v %v", r, ok)
	}
	// Its user has the grant, so a later change switches it on.
	e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "owner", map[string]any{"on": true})))
	if r, _ := e.stored(repo); r.Off {
		t.Error("still off")
	}
}

func TestAChangeOfARepositoryThatTheChecksRefuseWritesNothing(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))

	// From an old state.
	next := e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "owner", map[string]any{"close_issues": true})))
	for _, revision := range []int64{0, set.Revision} {
		out := e.refused(admin, repoChange(repo, revision, repoValue(t, "owner", nil)), http.StatusConflict, "changed_since")
		if err := protocol.ValidateSettingConflict([]byte(out)); err != nil {
			t.Fatalf("%v in %s", err, out)
		}
		var conflict protocol.SettingConflict
		if err := json.Unmarshal([]byte(out), &conflict); err != nil {
			t.Fatal(err)
		}
		if conflict.Setting.Revision != next.Revision || conflict.Setting.Repo != repo {
			t.Errorf("%+v", conflict.Setting)
		}
	}
	e.refused(e.access("owner", "hand"), repoChange(repo, set.Revision, repoValue(t, "owner", nil)), http.StatusConflict, "changed_since")
	label := e.changed(admin, labelChange(protocol.SettingAcceptLabel, 0, `"go"`))
	e.refused(admin, labelChange(protocol.SettingAcceptLabel, 0, `"other"`), http.StatusConflict, "changed_since")
	e.changed(admin, labelChange(protocol.SettingAcceptLabel, label.Revision, "null"))

	// Unknown fields and keys that stay in the file.
	release := map[string]any{"candidate_workflow": "", "release_workflow": "", "test": nil, "test_needs": nil, "faults": "propose"}
	for _, body := range []string{
		repoChange(repo, next.Revision, repoValue(t, "owner", map[string]any{"release": release})),
		repoChange(repo, next.Revision, repoValue(t, "owner", map[string]any{"routes": []string{}})),
		repoChange(repo, next.Revision, repoValue(t, "owner", map[string]any{"Base": "x"})),
		repoChange(repo, next.Revision, `{"on":true}`),
		labelChange("routes", 0, "null"),
		labelChange("web", 0, "null"),
	} {
		e.refused(admin, body, http.StatusBadRequest, "invalid")
	}

	// The checks of config check and of the user.
	for want, with := range map[string]map[string]any{
		"base: is required":     {"base": ""},
		"there is no user":      {"user": "nobody"},
		"has the grant":         {"user": "guest", "on": true},
		"also a skip label":     {"skip_labels": []string{"go"}, "accept_label": "go"},
		"has no effect without": {"plan_label": "plan"},
	} {
		out := e.refused(admin, repoChange(repo, next.Revision, repoValue(t, "owner", with)), http.StatusBadRequest, "invalid_value")
		if !strings.Contains(out, want) {
			t.Errorf("%s: %s", want, out)
		}
	}
}

func TestAStoredRepositoryWithRemovedKeysCanBeReadAndChanged(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	old := repoValue(t, "owner", map[string]any{"code_scanning": map[string]any{"days": 3}, "secret_scanning": true})
	if _, err := e.store.SetSetting(e.ctx, store.SettingScope{Repo: repo}, SettingRepository, json.RawMessage(old), "owner", nil); err != nil {
		t.Fatal(err)
	}
	operator := e.access("owner", "hand")

	_, body := e.request(http.MethodGet, protocol.PathSettings, "Bearer "+operator)
	if err := protocol.ValidateSettings([]byte(body)); err != nil {
		t.Fatalf("%v in %s", err, body)
	}
	var settings protocol.Settings
	if err := json.Unmarshal([]byte(body), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Settings) != 1 {
		t.Fatalf("%s", body)
	}
	// As the web app does: the value it was handed, with one key changed.
	held := settings.Settings[0]
	var value map[string]any
	if err := json.Unmarshal(held.Value, &value); err != nil {
		t.Fatal(err)
	}
	value["close_issues"] = true
	posted, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	e.changed(operator, repoChange(repo, held.Revision, string(posted)))
	if r, _ := e.stored(repo); !r.CloseIssues {
		t.Errorf("%+v", r)
	}
}

func TestAPersonReadsTheirOwnRepositoriesAndAnAdminAll(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", nil)))
	e.changed(admin, repoChange(otherRepo, 0, repoValue(t, "guest", nil)))
	e.changed(admin, labelChange(protocol.SettingAcceptLabel, 0, `"go"`))

	repos := func(token string) []string {
		t.Helper()
		_, body := e.request(http.MethodGet, protocol.PathSettings, "Bearer "+token)
		if err := protocol.ValidateSettings([]byte(body)); err != nil {
			t.Fatalf("%v in %s", err, body)
		}
		var settings protocol.Settings
		if err := json.Unmarshal([]byte(body), &settings); err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, set := range settings.Settings {
			names = append(names, strings.TrimSpace(set.Name+" "+set.Repo))
		}
		slices.Sort(names)
		return names
	}
	all := []string{"accept_label", "repository " + repo, "repository " + otherRepo}
	slices.Sort(all)
	for name, tc := range map[string]struct {
		token string
		want  []string
	}{
		"admin":            {admin, all},
		"operator":         {e.access("owner", "hand"), []string{"repository " + repo}},
		"another operator": {e.access("guest", "hand"), []string{"repository " + otherRepo}},
		"no role":          {e.access("guest"), []string{"repository " + otherRepo}},
	} {
		if got := repos(tc.token); !slices.Equal(got, tc.want) {
			t.Errorf("%s reads %v, want %v", name, got, tc.want)
		}
	}
}

// Criterion 5 of #582: a repository says that the old label names no longer
// count; a setting without the key has not ended.
func TestARepositoryEndsTheChangeoverOfItsLabels(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	set := e.changed(admin, repoChange(repo, 0, repoValue(t, "owner", map[string]any{"accept_label": "agent:auto"})))
	if r, _ := e.stored(repo); r.OldLabelsEnded {
		t.Errorf("%+v", r)
	}
	e.changed(admin, repoChange(repo, set.Revision, repoValue(t, "owner",
		map[string]any{"accept_label": "agent:auto", "old_labels_ended": true})))
	if r, _ := e.stored(repo); !r.OldLabelsEnded {
		t.Errorf("%+v", r)
	}
}
