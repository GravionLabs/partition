package dispatcher

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/worker"
)

const testFingerprint = "sha256:00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

var testListener = WorkerListener{URL: "https://server.lan:8443", Fingerprint: testFingerprint}

func workersEnv(t *testing.T) *webEnv {
	t.Helper()
	return newPeopleEnv(t, Options{WorkerListener: testListener})
}

func workerBody(action, user, name string) string {
	return `{"action":"` + action + `","user":"` + user + `","worker":"` + name + `"}`
}

func (e *webEnv) workerChange(token, action, user, name string) (int, string) {
	e.t.Helper()
	return e.write(token, protocol.PathWorkers, workerBody(action, user, name))
}

// newToken makes a change that must answer with a token.
func (e *webEnv) newToken(token, action, user, name string) protocol.WorkerChangeResponse {
	e.t.Helper()
	status, out := e.workerChange(token, action, user, name)
	if status != http.StatusOK {
		e.t.Fatalf("%s %s/%s: %d %s", action, user, name, status, out)
	}
	if err := protocol.ValidateWorkerChangeResponse([]byte(out)); err != nil {
		e.t.Fatalf("%v in %s", err, out)
	}
	var response protocol.WorkerChangeResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		e.t.Fatal(err)
	}
	return response
}

func TestOnlyAnAdminChangesWorkers(t *testing.T) {
	t.Parallel()
	e := workersEnv(t)
	before := e.events()
	for name, token := range map[string]string{
		"operator": e.access("owner", "hand"),
		"no role":  e.access("owner"),
	} {
		for _, action := range []string{"add", "new_token", "remove"} {
			// Of a worker of their own and of one that does not exist alike.
			for _, worker := range []string{"owner-box", "none"} {
				status, out := e.workerChange(token, action, "owner", worker)
				e.outcome(name+" "+action+" "+worker, status, out, http.StatusForbidden, protocol.RefusedNoRight, before)
			}
		}
	}
	if status, out := e.workerChange("nonsense", "add", "owner", "x"); status != http.StatusUnauthorized {
		t.Errorf("without a token: %d %s", status, out)
	}
	if status := e.call(protocol.PathWorkers, "", protocol.RegisterRequest{}, nil); status != http.StatusNotFound {
		t.Errorf("the worker listener: %d", status)
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE revoked_at IS NULL`); n != 2 {
		t.Errorf("%d workers", n)
	}
	// Of every user.
	admin := e.access("owner", "boss")
	e.newToken(admin, "add", "guest", "second")
}

func TestAddingAWorkerShowsTheTokenAndTheStepsOnce(t *testing.T) {
	t.Parallel()
	e := workersEnv(t)
	admin := e.access("owner", "boss")
	req, err := http.NewRequestWithContext(e.ctx, http.MethodPost, e.web.URL+protocol.PathWorkers,
		strings.NewReader(workerBody("add", "owner", "laptop")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+admin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.web.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("the answer with the token may be cached: %q", got)
	}
	var added protocol.WorkerChangeResponse
	if err := json.Unmarshal(raw, &added); err != nil || !strings.HasPrefix(added.Token, "ptn_") {
		t.Fatalf("%v %s", err, raw)
	}
	if want := "partition worker --dispatcher https://server.lan:8443 --token-file laptop.token --config worker.yaml"; added.Command != want {
		t.Errorf("command %q", added.Command)
	}
	// The worker takes the file as it is.
	path := filepath.Join(t.TempDir(), "worker.yaml")
	if err := os.WriteFile(path, []byte(added.Config), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := worker.LoadConfig(path)
	if err != nil {
		t.Fatalf("%v in %s", err, added.Config)
	}
	if config.Fingerprint != testFingerprint || config.Name != "laptop" {
		t.Errorf("%+v", config)
	}
	// The token is the one of the worker.
	if status := e.call(protocol.PathRegister, added.Token, protocol.RegisterRequest{
		Header: header, Name: "laptop", Tags: []string{}, Slots: 1,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
	}, &protocol.RegisterResponse{}); status != http.StatusOK {
		t.Errorf("register: %d", status)
	}

	// Nothing keeps the token or says it again.
	if strings.Contains(e.log.String(), added.Token) {
		t.Error("the token is in the log")
	}
	if n := e.count(`SELECT count(*) FROM events WHERE payload::text LIKE '%' || $1 || '%' OR key LIKE '%' || $1 || '%'`, added.Token); n != 0 {
		t.Error("the token is in an event")
	}
	_, state := e.request(http.MethodGet, protocol.PathState, "Bearer "+admin)
	if strings.Contains(state, added.Token) || !strings.Contains(state, "laptop") {
		t.Errorf("the state: %s", state)
	}
	if got := e.payloads("worker.added"); len(got) != 1 || got[0]["by"] != "owner" || got[0]["worker"] != "laptop" || got[0]["via"] != "web" {
		t.Errorf("%v", got)
	}
}

func TestANameIsTakenUntilTheWorkerIsRemoved(t *testing.T) {
	t.Parallel()
	e := workersEnv(t)
	admin := e.access("owner", "boss")
	first := e.newToken(admin, "add", "owner", "laptop")
	before := e.events()
	for _, tc := range []struct {
		name, action, user, worker, code string
		status                           int
	}{
		{"the name again", "add", "owner", "laptop", protocol.RefusedWorkerExists, http.StatusConflict},
		{"an unknown user", "add", "nobody", "laptop", protocol.RefusedNoUser, http.StatusNotFound},
		{"an unknown worker", "new_token", "owner", "none", protocol.RefusedNoWorker, http.StatusNotFound},
		{"nothing to remove", "remove", "owner", "none", protocol.RefusedNoWorker, http.StatusNotFound},
	} {
		status, out := e.workerChange(admin, tc.action, tc.user, tc.worker)
		e.outcome(tc.name, status, out, tc.status, tc.code, before)
	}
	for _, name := range []string{"a b", "-x", "x;rm", "a/b", strings.Repeat("a", 65)} {
		status, out := e.workerChange(admin, "add", "owner", name)
		if status != http.StatusBadRequest || !strings.Contains(out, protocol.RefusedInvalidValue) {
			t.Errorf("%q: %d %s", name, status, out)
		}
	}

	second := e.newToken(admin, "new_token", "owner", "laptop")
	if second.Token == "" || second.Token == first.Token || second.Command == "" || second.Config == "" {
		t.Errorf("%+v", second)
	}
	if n := len(e.payloads("worker.token_replaced")); n != 1 {
		t.Errorf("%d events of a new token", n)
	}

	for range 2 {
		status, out := e.workerChange(admin, "remove", "owner", "laptop")
		if status != http.StatusOK || strings.Contains(out, "token") {
			t.Fatalf("remove: %d %s", status, out)
		}
	}
	if got := e.payloads("worker.removed"); len(got) != 1 || got[0]["by"] != "owner" {
		t.Errorf("%v", got)
	}
	status, out := e.workerChange(admin, "new_token", "owner", "laptop")
	if status != http.StatusNotFound {
		t.Errorf("a new token of a removed worker: %d %s", status, out)
	}
	if third := e.newToken(admin, "add", "owner", "laptop"); third.Token == "" {
		t.Error("the name of a removed worker is not used again")
	}
}

func TestWithoutAListenerNoTokenIsMade(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	admin := e.access("owner", "boss")
	before := e.events()
	status, out := e.workerChange(admin, "add", "owner", "laptop")
	e.outcome("add", status, out, http.StatusNotFound, protocol.RefusedNoListener, before)
}

// trendWorkers are the workers the trends of a week name.
func (e *webEnv) trendWorkers(token string) []string {
	e.t.Helper()
	day := e.clock.Now().UTC()
	_, body := e.request(http.MethodGet, protocol.PathTrends+"?since="+day.AddDate(0, 0, -6).Format(time.RFC3339)+
		"&until="+day.Add(time.Hour).Format(time.RFC3339)+"&time_zone=UTC", "Bearer "+token)
	var trends protocol.ReadTrends
	if err := json.Unmarshal([]byte(body), &trends); err != nil {
		e.t.Fatalf("%v in %s", err, body)
	}
	names := []string{}
	for _, w := range trends.Workers {
		names = append(names, w.Name)
	}
	return names
}

func TestAWorkerWithARunningSessionStaysAndARemovedOneKeepsItsHistory(t *testing.T) {
	t.Parallel()
	e := workersEnv(t)
	admin := e.access("owner", "boss")
	added := e.newToken(admin, "add", "owner", "laptop")
	var registered protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, added.Token, protocol.RegisterRequest{
		Header: header, Name: "laptop", Tags: []string{}, Slots: 1,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
	}, &registered); status != http.StatusOK {
		t.Fatalf("register: %d", status)
	}
	e.changed(admin, `{"name":"schedule","user":"owner","worker":"laptop","revision":0,"value":`+
		`{"time_zone":"UTC","schedule":[{"days":["mon"],"from":"00:00","to":"01:00","slots":1}]}}`)
	if e.pull(added.Token, 1) == nil {
		t.Fatal("no job")
	}
	before := e.events()

	status, out := e.workerChange(admin, "remove", "owner", "laptop")
	if status != http.StatusConflict {
		t.Fatalf("remove: %d %s", status, out)
	}
	if err := protocol.ValidateWorkerRefused([]byte(out)); err != nil {
		t.Fatalf("%v in %s", err, out)
	}
	var refused protocol.WorkerRefused
	if err := json.Unmarshal([]byte(out), &refused); err != nil {
		t.Fatal(err)
	}
	if len(refused.Sessions) != 1 || refused.Sessions[0].Repo != repo || refused.Sessions[0].Number == 0 ||
		refused.Sessions[0].Role != "writer" || refused.Sessions[0].Kind != "issue" {
		t.Errorf("%+v", refused.Sessions)
	}
	if after := e.events(); after != before {
		t.Errorf("a refused removal wrote %d events", after-before)
	}

	e.clock.Advance(24 * time.Hour)
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	admin = e.access("owner", "boss")
	history := e.count(`SELECT count(*) FROM events`)
	if code, got := e.workerChange(admin, "remove", "owner", "laptop"); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, got)
	}
	_, state := e.request(http.MethodGet, protocol.PathState, "Bearer "+admin)
	if strings.Contains(state, `"laptop"`) {
		t.Errorf("the state names the removed worker: %s", state)
	}
	if seen := e.seen(admin); slices.Contains(seen, "schedule owner") {
		t.Errorf("its schedule is left: %v", seen)
	}
	if got := e.trendWorkers(admin); !slices.ContainsFunc(got, func(w string) bool { return w == "laptop" }) {
		t.Errorf("the figures lost the removed worker: %v", got)
	}
	if n := e.count(`SELECT count(*) FROM events`); n <= history {
		t.Errorf("events were lost: %d, %d before", n, history)
	}
	// A page that is not current gets no schedule for it again.
	status, out = e.change(admin, `{"name":"schedule","user":"owner","worker":"laptop","revision":0,"value":`+night+`}`)
	if status != http.StatusNotFound || !strings.Contains(out, protocol.RefusedNoWorker) {
		t.Errorf("a schedule of a removed worker: %d %s", status, out)
	}
}
