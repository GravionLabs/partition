package dispatcher

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// updateEnv is a dispatcher with its reaction loop during an update.
type updateEnv struct {
	*env
	reactor *Reactor
}

// startDispatcher starts a dispatcher of a version on the store of e, in the
// place of the one that ran.
func (e *updateEnv) startDispatcher(version string) {
	e.t.Helper()
	server, err := New(Options{Store: e.store, Now: e.clock.Now, Version: version})
	if err != nil {
		e.t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	e.t.Cleanup(ts.Close)
	e.http.Close()
	e.server, e.http = server, ts
	if e.reactor, err = NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now,
		Route: fixedRoute("default", flow.DefaultPolicy("owner", "main"))}, RoutineOptions{Version: version}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *updateEnv) react() {
	e.t.Helper()
	if err := e.reactor.ProcessAll(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

// registers registers a worker that follows and returns the version the answer
// asks for.
func (e *updateEnv) registers(token, version string, refused *protocol.RefusedVersion) string {
	e.t.Helper()
	follows := true
	var resp protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, protocol.RegisterRequest{
		Header: header, Name: "w", Tags: []string{}, Slots: 1, Version: version, FollowsVersion: &follows, RefusedVersion: refused,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
	}, &resp); status != http.StatusOK || !resp.Accepted {
		e.t.Fatalf("register: %d %+v", status, resp)
	}
	return resp.WantedVersion
}

// pulls asks for a job without a free slot and returns the version the answer
// asks for.
func (e *updateEnv) pulls(token string) string {
	e.t.Helper()
	var resp protocol.PullResponse
	if status := e.call(protocol.PathPull, token, protocol.PullRequest{Header: header, Accounts: []protocol.Account{}}, &resp); status != http.StatusOK {
		e.t.Fatalf("pull: %d", status)
	}
	return resp.WantedVersion
}

func (e *updateEnv) request(version string) {
	e.t.Helper()
	if _, err := e.store.RequestUpdate(e.ctx, version, "alice"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *updateEnv) update() *protocol.ReadUpdate {
	e.t.Helper()
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		e.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, e.http.URL+protocol.PathState, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+read)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var state protocol.ReadState
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		e.t.Fatal(err)
	}
	return state.Update
}

func wantAsked(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s is asked for %q, want %q", what, got, want)
	}
}

// One update against the store: the workers one after the other, a restart of
// the dispatcher in the middle, a session that goes on, and a worker that was
// off.
func TestAnUpdateGoesOnAfterARestartOfTheDispatcher(t *testing.T) {
	t.Parallel()
	e := &updateEnv{env: newEnv(t, Options{Version: "1.0.0"})}
	e.startDispatcher("1.0.0")
	first, second, off := e.token("owner", "a", repo), e.token("owner", "b"), e.token("owner", "c")
	if u := e.update(); u != nil {
		t.Errorf("an update nobody asked for: %+v", u)
	}
	e.registers(off, "1.0.0", nil)
	e.clock.Advance(time.Hour)
	e.registers(first, "1.0.0", nil)
	e.registers(second, "1.0.0", nil)
	e.enqueue(1)
	job := e.pull(first, 1)
	if job == nil {
		t.Fatal("no job")
	}

	// The dispatcher first: one of the version before asks nobody.
	e.request("1.1.0")
	e.react()
	wantAsked(t, "a, by the version before,", e.pulls(first), "")

	e.startDispatcher("1.1.0")
	e.react()
	wantAsked(t, "a", e.pulls(first), "1.1.0")
	wantAsked(t, "b", e.pulls(second), "")

	// The dispatcher stops in the middle, for longer than a turn may take.
	e.clock.Advance(time.Minute)
	e.startDispatcher("1.1.0")
	e.react()
	var beat protocol.HeartbeatResponse
	e.call(protocol.PathHeartbeat, first, protocol.HeartbeatRequest{Header: header,
		Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken}}, &beat)
	if beat.Status != protocol.StatusOK || beat.WantedVersion != "1.1.0" {
		t.Errorf("heartbeat after the restart: %+v", beat)
	}
	wantAsked(t, "b", e.pulls(second), "")

	// The new version of a reports while the session of the one before runs.
	e.registers(first, "1.1.0", nil)
	e.react()
	wantAsked(t, "a, which has it,", e.pulls(first), "")
	wantAsked(t, "b", e.registers(second, "1.0.0", nil), "1.1.0")
	e.registers(second, "1.1.0", nil)
	e.react()
	if u := e.update(); u == nil || u.Version != "1.1.0" || u.By != "alice" || u.Stopped || len(u.Lacking) != 1 ||
		u.Lacking[0].Name != "c" || !strings.Contains(u.Lacking[0].Reason, "switched off") {
		t.Errorf("update %+v", u)
	}

	// c is switched on again.
	e.registers(off, "1.0.0", nil)
	e.react()
	wantAsked(t, "c", e.pulls(off), "1.1.0")
	e.registers(off, "1.1.0", nil)
	e.react()
	if u := e.update(); u == nil || len(u.Lacking) != 0 {
		t.Errorf("update %+v", u)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 1 {
		t.Errorf("%d live leases, want the one from before", n)
	}
}

// A worker that went back stops the update with its reason. The same command
// again asks it once more.
func TestAWorkerThatWentBackStopsTheUpdate(t *testing.T) {
	t.Parallel()
	e := &updateEnv{env: newEnv(t, Options{})}
	e.startDispatcher("1.1.0")
	first, second := e.token("owner", "a"), e.token("owner", "b")
	e.registers(first, "1.0.0", nil)
	e.registers(second, "1.0.0", nil)
	e.request("1.1.0")
	e.react()
	refused := &protocol.RefusedVersion{Version: "1.1.0", Reason: "partition 1.1.0 did not come up"}
	e.registers(first, "1.0.0", refused)
	e.react()
	wantAsked(t, "a", e.pulls(first), "")
	wantAsked(t, "b", e.pulls(second), "")
	u := e.update()
	if u == nil || !u.Stopped || len(u.Lacking) != 2 || !strings.Contains(u.Lacking[0].Reason, "stopped here: partition 1.1.0 did not come up") {
		t.Fatalf("update %+v", u)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'worker' = 'a' AND payload->>'reason' = $2`,
		store.EventUpdateStopped, refused.Reason); n != 1 {
		t.Errorf("%d events name the worker", n)
	}

	e.request("1.1.0")
	// It registers for another reason before its turn, with what it still knows.
	e.registers(first, "1.0.0", refused)
	e.react()
	wantAsked(t, "a, by the second command,", e.pulls(first), "1.1.0")
}

// Another reader sees the version, and none of the workers of the owner.
func TestAReaderSeesOnlyTheirWorkersOfAnUpdate(t *testing.T) {
	t.Parallel()
	e := &updateEnv{env: newEnv(t, Options{})}
	e.startDispatcher("1.1.0")
	e.registers(e.token("other", "x"), "1.0.0", nil)
	e.token("owner", "a")
	e.request("1.1.0")
	u := e.update()
	if u == nil || u.Version != "1.1.0" || len(u.Lacking) != 1 || u.Lacking[0].User != "owner" {
		t.Errorf("update %+v", u)
	}
}
