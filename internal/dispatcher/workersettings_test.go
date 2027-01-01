package dispatcher

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *env) setting(scope store.SettingScope, name, value string) {
	e.t.Helper()
	if _, err := e.store.SetSetting(e.ctx, scope, name, json.RawMessage(value), "owner", nil); err != nil {
		e.t.Fatal(err)
	}
}

// exchanges registers, pulls and, with the job it gets, heartbeats and returns
// the settings of the three answers.
func (e *env) exchanges(token string, req protocol.RegisterRequest) (sent [3]*protocol.SentSettings) {
	e.t.Helper()
	req.Header, req.Name, req.Tags = header, "box", []string{}
	req.Harnesses = []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}
	var registered protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, req, &registered); status != http.StatusOK || !registered.Accepted {
		e.t.Fatalf("register: %d %+v", status, registered)
	}
	e.enqueue(int(e.count(`SELECT count(*) FROM events`)) + 100)
	var pulled protocol.PullResponse
	if status := e.call(protocol.PathPull, token, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{}}, &pulled); status != http.StatusOK || pulled.Job == nil {
		e.t.Fatalf("pull: %d %+v", status, pulled)
	}
	var beat protocol.HeartbeatResponse
	if status := e.call(protocol.PathHeartbeat, token, protocol.HeartbeatRequest{Header: header,
		Lease: protocol.Lease{LeaseID: pulled.Job.LeaseID, FencingToken: pulled.Job.FencingToken}}, &beat); status != http.StatusOK || beat.Status != protocol.StatusOK {
		e.t.Fatalf("heartbeat: %d %+v", status, beat)
	}
	return [3]*protocol.SentSettings{registered.Settings, pulled.Settings, beat.Settings}
}

func TestTheAnswersCarryTheSettingsOfTheWorkerKeyByKey(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	own := store.SettingScope{User: "owner", Worker: "box"}
	want := func(slots string) {
		t.Helper()
		for i, sent := range e.exchanges(token, protocol.RegisterRequest{Slots: 10}) {
			raw, _ := json.Marshal(sent)
			if sent == nil || string(raw) != slots {
				t.Errorf("answer %d: %s, want %s", i, raw, slots)
			}
		}
	}
	want(`{"revision":0}`)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":2,"grace":"1m"}`)
	first, err := e.store.WorkerSettings(e.ctx, "owner", "box")
	if err != nil {
		t.Fatal(err)
	}
	e.setting(own, protocol.SettingWorker, `{"slots":3,"time_limit":"2h"}`)
	second, err := e.store.WorkerSettings(e.ctx, "owner", "box")
	if err != nil || second.Revision <= first.Revision {
		t.Fatalf("revisions %d, %d, %v", first.Revision, second.Revision, err)
	}
	raw, _ := json.Marshal(second.Revision)
	want(`{"revision":` + string(raw) + `,"slots":3,"time_limit":"2h","grace":"1m"}`)
}

func TestTheAgeOfKeptWorktreesOfTheWorkerGoesBeforeTheDefault(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ defaults, own, want string }{
		{`"48h"`, "", "48h"},
		{`"48h"`, `"off"`, "off"},
		{`"off"`, `"24h"`, "24h"},
	} {
		stored := store.WorkerSettings{Defaults: json.RawMessage(`{"remove_kept_after":` + tt.defaults + `}`)}
		if tt.own != "" {
			stored.Own = json.RawMessage(`{"remove_kept_after":` + tt.own + `}`)
		}
		sent, err := holdingValues(stored)
		if err != nil || sent.RemoveKeptAfter == nil || *sent.RemoveKeptAfter != tt.want {
			t.Errorf("%+v: %+v, %v", tt, sent, err)
		}
	}
}

func TestSettingsThatCannotBeReadFailNoExchange(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":0}`)
	for i, sent := range e.exchanges(token, protocol.RegisterRequest{Slots: 2}) {
		if sent != nil {
			t.Errorf("answer %d: %+v", i, sent)
		}
	}
	if got := e.log.lines("settings of the worker are not sent", "slots must be at least 1"); len(got) != 3 {
		t.Errorf("log lines %v", got)
	}
}

func TestAWorkerRegistersAgainAndTheStateShowsWhatItApplies(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":1}`)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	worker := func() protocol.ReadWorker {
		t.Helper()
		state := e.state(read)
		if len(state.Workers) != 1 {
			t.Fatalf("workers %+v", state.Workers)
		}
		return state.Workers[0]
	}
	sent := e.exchanges(token, protocol.RegisterRequest{Slots: 3})[0]
	if w := worker(); w.FollowsSettings || w.SettingsRevision != nil || w.SettingsCurrent != nil || w.RefusedSettings != nil {
		t.Errorf("an older worker: %+v", w)
	}
	// The store says 1 slot; the worker ignores it and keeps its 3.
	for number := range 2 {
		e.enqueue(number + 1)
		if e.pull(token, 1) == nil {
			t.Fatal("no job under the registered slots")
		}
	}
	if w := worker(); w.Slots != 3 || w.Used != 3 {
		t.Errorf("slots %+v", w)
	}

	req := protocol.RegisterRequest{
		Header: header, Name: "box", Tags: []string{}, Slots: 3, Revision: &sent.Revision,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
		Refused:   []protocol.RefusedSetting{{Key: "slots", Reason: "no"}},
	}
	var resp protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, req, &resp); status != http.StatusOK || !resp.Accepted {
		t.Fatalf("register: %d %+v", status, resp)
	}
	w := worker()
	if !w.FollowsSettings || *w.SettingsRevision != sent.Revision || !*w.SettingsCurrent ||
		!slices.Equal(w.RefusedSettings, req.Refused) || w.Used != 3 {
		t.Errorf("a follower with its leases: %+v", w)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 3 {
		t.Errorf("%d leases", n)
	}
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":2}`)
	if w := worker(); *w.SettingsCurrent {
		t.Errorf("after a change: %+v", w)
	}
}

func TestSettingsOfWorkersOnTheWebListener(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	operator := e.access("guest", "hand")
	viewer := e.access("guest")
	defaults := func(revision int64, value string) string {
		return changeBody(protocol.SettingWorkerDefaults, "", revision, value)
	}
	own := func(user, value string) string { return changeBody(protocol.SettingWorker, user, 0, value) }

	e.changed(admin, defaults(0, `{"slots":2}`))
	e.changed(admin, own("owner", `{"slots":3}`))
	got := e.changed(operator, own("guest", `{"grace":"1m"}`))
	if got.By != "guest" || got.Revision == 0 {
		t.Errorf("%+v", got)
	}
	for name, tt := range map[string]struct{ token, body string }{
		"defaults by an operator":   {operator, defaults(0, `{"slots":9}`)},
		"a worker of another":       {operator, own("owner", `{"slots":9}`)},
		"own worker without a role": {viewer, own("guest", `{"slots":9}`)},
		"defaults without a role":   {viewer, defaults(0, `{"slots":9}`)},
	} {
		if status, out := e.change(tt.token, tt.body); status != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	for token, want := range map[string][]string{
		admin:    {"worker_defaults", "worker guest", "worker owner"},
		operator: {"worker guest"},
		viewer:   {"worker guest"},
	} {
		if seen := e.seen(token); !slices.Equal(seen, want) {
			t.Errorf("seen %v, want %v", seen, want)
		}
	}
	if status, out := e.change(admin, changeBody(protocol.SettingWorker, "guest", got.Revision, `{"repositories":"{owner}/{repo}"}`)); status != http.StatusBadRequest {
		t.Errorf("a path: %d %s", status, out)
	}
	for value, why := range map[string]string{
		`{"tiers":{"claude":{"standard":{"model":"opus --verbose"}}}}`: "not one plain name",
		`{"tiers":{"claude":{"standard":{"effort":"enormous"}}}}`:      "does not know the effort",
	} {
		if status, out := e.change(admin, changeBody(protocol.SettingWorker, "guest", got.Revision, value)); status != http.StatusBadRequest || !strings.Contains(string(out), why) {
			t.Errorf("%s: %d %s", value, status, out)
		}
	}
	removed := e.changed(admin, changeBody(protocol.SettingWorker, "guest", got.Revision, `null`))
	if string(removed.Value) != "null" {
		t.Errorf("%+v", removed)
	}
}

func TestTheModelAndEffortOfTheWorkerWinOverTheDefaults(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults,
		`{"tiers":{"claude":{"standard":{"model":"sonnet","effort":"low"},"strong":{"model":"opus"}}}}`)
	e.setting(store.SettingScope{User: "owner", Worker: "box"}, protocol.SettingWorker,
		`{"tiers":{"claude":{"standard":{"effort":"high"}}}}`)
	want := map[string]map[string]protocol.TierValues{"claude": {
		"standard": {Model: "sonnet", Effort: "high"}, "strong": {Model: "opus"},
	}}
	for i, sent := range e.exchanges(token, protocol.RegisterRequest{Slots: 10}) {
		if sent == nil || !reflect.DeepEqual(sent.Tiers, want) {
			t.Errorf("answer %d: %+v", i, sent)
		}
	}
}

func TestTheStateNamesTheEffortsAWorkerRegisteredAndASettingTakesNoArguments(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	for _, value := range []string{`{"args":["x"]}`, `{"command":"x"}`,
		`{"tiers":{"claude":{"standard":{"model":"opus","args":["x"]}}}}`,
		`{"tiers":{"claude":{"standard":{"command":"x"}}}}`,
		`{"harnesses":[{"harness":"claude","args":["x"]}]}`,
	} {
		if status, out := e.change(admin, changeBody(protocol.SettingWorker, "owner", 0, value)); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", value, status, out)
		}
	}
	e.changed(admin, changeBody(protocol.SettingWorker, "owner", 0, `{"tiers":{"claude":{"standard":{"model":"opus"}}}}`))

	token := e.token("owner", "modelled", repo)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	req := protocol.RegisterRequest{Header: header, Name: "modelled", Tags: []string{}, Slots: 1,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"},
			Tiers: []string{"standard"}, Efforts: []string{"high"}}}}
	var resp protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, req, &resp); status != http.StatusOK || !resp.Accepted {
		t.Fatalf("register: %d %+v", status, resp)
	}
	want := []protocol.ReadHarness{{Harness: "claude", Tiers: []string{"standard"}, Efforts: []string{"high"}}}
	for _, w := range e.state(read).Workers {
		if w.Name == "modelled" && !reflect.DeepEqual(w.Harnesses, want) || w.Name != "modelled" && w.Harnesses != nil {
			t.Errorf("%s: %+v", w.Name, w.Harnesses)
		}
	}
}

// The store may still hold a path that the release before took: it is neither
// sent nor shown, and the other values hold.
func TestAPathInTheStoreIsLeftOut(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{User: "owner", Worker: "box"}, protocol.SettingWorker, `{"slots":2,"repositories":"a/{owner}/{repo}","worktree_dir":"w"}`)
	for i, sent := range e.exchanges(token, protocol.RegisterRequest{Slots: 1}) {
		raw, _ := json.Marshal(sent)
		if sent == nil || sent.Slots == nil || *sent.Slots != 2 || strings.Contains(string(raw), "{repo}") {
			t.Errorf("answer %d: %s", i, raw)
		}
	}
	if seen := e.seen(admin); !slices.Contains(seen, "worker owner") {
		t.Errorf("seen %v", seen)
	}
}

// A worker of the release before names models, max_slots and no_tools, and
// refuses by the first two. It registers, is sent the settings and gets jobs.
func TestTheWorkerOfTheReleaseBeforeWorksWithThisDispatcher(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":9,"shares":[],"tiers":{"claude":{"fast":{"model":"haiku"}}}}`)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	body := json.RawMessage(`{"protocol_version":1,"name":"box","tags":[],"slots":2,"version":"0.3.0","max_slots":4,"revision":1,` +
		`"harnesses":[{"harness":"claude","accounts":["personal"],"models":["sonnet"],"tiers":["standard"],"efforts":["low","high"],"no_tools":true}],` +
		`"refused":[{"key":"slots","reason":"above max_slots of worker.yaml"},` +
		`{"key":"tiers","reason":"claude, tier fast: the model is not in models of worker.yaml"}]}`)
	var registered protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, body, &registered); status != http.StatusOK || !registered.Accepted {
		t.Fatalf("register: %d %+v", status, registered)
	}
	if s := registered.Settings; s == nil || *s.Slots != 9 || s.Tiers["claude"]["fast"].Model != "haiku" {
		t.Errorf("settings %+v", s)
	}
	w := e.state(read).Workers[0]
	if !w.FollowsSettings || w.Slots != 2 || len(w.RefusedSettings) != 2 || len(w.Harnesses) != 1 || len(w.Harnesses[0].Efforts) != 2 {
		t.Errorf("%+v", w)
	}
	e.enqueue(1)
	if e.pull(token, 1) == nil {
		t.Error("no job")
	}
}

func TestTheSettingOfAWorkerForLeanSessionsCountsBeforeTheDefault(t *testing.T) {
	t.Parallel()
	for own, want := range map[string]bool{`{}`: true, `{"lean_sessions":false}`: false} {
		sent, err := holdingValues(store.WorkerSettings{
			Defaults: json.RawMessage(`{"lean_sessions":true}`), Own: json.RawMessage(own),
		})
		if err != nil || sent.LeanSessions == nil || *sent.LeanSessions != want {
			t.Errorf("own %s: %+v, %v", own, sent, err)
		}
	}
}
