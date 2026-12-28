package dispatcher

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *env) disable(user string) {
	e.t.Helper()
	if _, err := e.store.DisableUser(e.ctx, user, user); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) revoke(user, r string) {
	e.t.Helper()
	if _, err := e.store.RevokeGrant(e.ctx, user, r, user); err != nil {
		e.t.Fatal(err)
	}
}

func TestAWorkerOfAUserWhoIsSwitchedOffGetsNoJobAndIsNotRegistered(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(5)
	e.disable("owner")
	// A pull is answered, not refused with 401, which would end the worker.
	if job := e.pull(mac, 1); job != nil {
		t.Errorf("job %+v", job)
	}
	var resp protocol.RegisterResponse
	status := e.call(protocol.PathRegister, mac, protocol.RegisterRequest{
		Header: header, Name: "mac", Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 1,
	}, &resp)
	if status != http.StatusOK || resp.Accepted || resp.Reason != protocol.ReasonRevokedToken {
		t.Errorf("register: %d %+v", status, resp)
	}
}

func TestARunningSessionGoesOnAfterItsRightIsTakenAway(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*env){
		"revoke":  func(e *env) { e.revoke("owner", repo) },
		"disable": func(e *env) { e.disable("owner") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, Options{})
			mac := e.worker("owner", "mac", 1, repo)
			e.enqueue(5)
			job := e.pull(mac, 1)
			change(e)
			if beat := heartbeat(e, mac, leaseOf(job)); beat.Status != protocol.StatusOK {
				t.Errorf("heartbeat %+v", beat)
			}
			var stored protocol.EventsResponse
			e.call(protocol.PathEvents, mac, protocol.EventsRequest{Header: header, Lease: leaseOf(job), Events: []protocol.EventEntry{
				{ID: "1", Event: json.RawMessage(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:06Z","run":"r","type":"step.started","tone":"info","step":{"name":"test"}}`)},
			}}, &stored)
			if stored.Status != protocol.StatusOK || len(stored.Accepted) != 1 {
				t.Errorf("events %+v", stored)
			}
			var done protocol.ResultResponse
			status := e.call(protocol.PathResult, mac, protocol.ResultRequest{Header: header, Lease: leaseOf(job),
				Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(prResult), Summary: "Done."}, &done)
			if status != http.StatusOK || done.Status != protocol.StatusOK {
				t.Errorf("result: %d %+v", status, done)
			}
		})
	}
}

func TestTheReadTokenOfAUserWhoIsSwitchedOffReadsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	e.token("owner", "mac", repo)
	token := e.readToken("owner", true)
	s := openStream(t, e.ctx, e.http.Client(), e.http.URL, token, 0)
	e.disable("owner")
	s.ends()
	resp := get(t, e.ctx, e.http.Client(), e.http.URL+protocol.PathState, token)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("state: %d", resp.StatusCode)
	}
}

func TestTheAccountOfAUserWhoIsSwitchedOffReadsAndChangesNothing(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	token := e.access("owner", "operator", "admin")
	s := e.open(token, 0)
	e.disable("owner")
	s.ends()
	e.logged("outcome=user_disabled")
	resp, body := e.request(http.MethodGet, protocol.PathState, "Bearer "+token)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, codeUserDisabled) {
		t.Errorf("state: %d %s", resp.StatusCode, body)
	}
	if status, body := e.write(token, protocol.PathPause, `{}`); status != http.StatusForbidden {
		t.Errorf("pause: %d %s", status, body)
	}
	if pauses, err := e.store.Pauses(e.ctx); err != nil || len(pauses) != 0 {
		t.Errorf("pauses %+v, %v", pauses, err)
	}
}

// An older reader decodes the state without the mark of a worker.
func TestTheStateMarksTheWorkersOfAUserWhoIsSwitchedOff(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	twoUsers(e)
	e.disable("guest")
	// state validates against the schema.
	state := e.state(e.readToken("owner", true))
	marked := map[string]bool{}
	for _, w := range state.Workers {
		marked[w.User] = w.UserDisabled
	}
	if !marked["guest"] || marked["owner"] {
		t.Errorf("marked %v", marked)
	}
	// The first job of each user is leased, the second one waits.
	reasons := map[string]string{}
	for _, j := range state.WaitingJobs {
		reasons[j.User] = j.Reason
	}
	if reasons["guest"] != protocol.WaitUserDisabled || reasons["owner"] == protocol.WaitUserDisabled {
		t.Errorf("waiting %+v", state.WaitingJobs)
	}

	resp := get(t, e.ctx, e.http.Client(), e.http.URL+protocol.PathState, e.readToken("owner", true))
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var older struct {
		Workers []struct {
			User string `json:"user"`
			Name string `json:"name"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(body, &older); err != nil || len(older.Workers) != 2 {
		t.Errorf("older reader: %+v, %v", older, err)
	}
}

func TestAnItemIsNotTakenOrGivenBackWithoutTheRight(t *testing.T) {
	t.Parallel()
	changes := map[string]struct {
		change func(*reactEnv)
		want   string
	}{
		"revoke":  {func(e *reactEnv) { e.revoke("owner", repo) }, "is not granted"},
		"disable": {func(e *reactEnv) { e.disable("owner") }, "is switched off"},
	}
	for name, c := range changes {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.implementing()
			c.change(e)
			e.takeRefused("owner", c.want)
			err := Resume(e.ctx, e.store, flow.Builtin(), ref(7), "owner")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Resume = %v, want %q", err, c.want)
			}
		})
	}
}

func TestAnApprovedHeadIsMergedWithoutTheUser(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*reactEnv){
		"revoke":  func(e *reactEnv) { e.revoke("owner", repo) },
		"disable": func(e *reactEnv) { e.disable("owner") },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.approve(e.toReview(), headA)
			change(e)
			e.checks(events.ConclusionSuccess)
			if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
				t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
			}
		})
	}
}
