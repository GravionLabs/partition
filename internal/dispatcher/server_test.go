package dispatcher

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const prResult = `{"number":57,"head_commit":"bcaf42d19b8a11dc86e3bee085f1db4e51448d2d"}`

func TestRegisterAnswersFromTheToken(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	token := e.token("owner", "mac", repo)
	revoked := e.token("owner", "old", repo)
	if err := e.store.RevokeToken(e.ctx, "owner", "old"); err != nil {
		t.Fatal(err)
	}
	request := func(version int, name string) string {
		return fmt.Sprintf(`{"protocol_version":%d,"name":%q,"tags":["linux"],"harnesses":[{"harness":"claude","accounts":["personal"]}],"slots":2}`, version, name)
	}

	var resp protocol.RegisterResponse
	// The name in the body claims another worker; the token decides.
	if status := e.call(protocol.PathRegister, token, request(1, "server"), &resp); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if !resp.Accepted || resp.User != "owner" || resp.Worker != "mac" {
		t.Errorf("register = %+v, want accepted as owner/mac", resp)
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE name = 'mac' AND slots = 2 AND tags = '{linux}'`); n != 1 {
		t.Errorf("the registration of mac was not stored")
	}
	if n := e.count(`SELECT count(*) FROM workers WHERE name = 'server'`); n != 0 {
		t.Errorf("the name of the body created a worker")
	}

	refusals := map[string]struct {
		token, body, reason string
	}{
		"unknown token":   {"ptn_nope", request(1, "mac"), protocol.ReasonUnknownToken},
		"revoked token":   {revoked, request(1, "old"), protocol.ReasonRevokedToken},
		"other version":   {token, request(2, "mac"), protocol.ReasonProtocolVersion},
		"newer and wider": {token, `{"protocol_version":3,"hello":true}`, protocol.ReasonProtocolVersion},
	}
	for name, tt := range refusals {
		t.Run(name, func(t *testing.T) {
			var resp protocol.RegisterResponse
			if status := e.call(protocol.PathRegister, tt.token, tt.body, &resp); status != http.StatusOK {
				t.Fatalf("status %d, want 200", status)
			}
			if resp.Accepted || resp.Reason != tt.reason {
				t.Errorf("register = %+v, want refused with %s", resp, tt.reason)
			}
		})
	}

	if status, _ := e.post(protocol.PathRegister, "", request(1, "mac")); status != http.StatusUnauthorized {
		t.Errorf("register without a token: %d, want 401", status)
	}
	if status, _ := e.post(protocol.PathRegister, token, `{"protocol_version":1,"name":"mac"}`); status != http.StatusBadRequest {
		t.Errorf("register without required fields: %d, want 400", status)
	}
}

func TestExchangesRefuseAMissingUnknownOrRevokedToken(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	revoked := e.worker("owner", "mac", 1, repo)
	if err := e.store.RevokeToken(e.ctx, "owner", "mac"); err != nil {
		t.Fatal(err)
	}
	bodies := map[string]string{
		protocol.PathPull:      `{"protocol_version":1,"free_slots":1,"accounts":[]}`,
		protocol.PathHeartbeat: `{"protocol_version":1,"lease_id":"lease-1","fencing_token":1,"note":""}`,
		protocol.PathEvents:    `{"protocol_version":1,"lease_id":"lease-1","fencing_token":1,"events":[]}`,
		protocol.PathResult:    `{"protocol_version":1,"lease_id":"lease-1","fencing_token":1,"outcome":"failed","summary":"No."}`,
	}
	for path, body := range bodies {
		for name, token := range map[string]string{"missing": "", "unknown": "ptn_nope", "revoked": revoked} {
			if status, _ := e.post(path, token, body); status != http.StatusUnauthorized {
				t.Errorf("%s with a %s token: %d, want 401", path, name, status)
			}
		}
	}
	if n := e.count(`SELECT count(*) FROM events`); n != 0 {
		t.Errorf("refused requests left %d events", n)
	}
}

func TestPullLeasesOnlyAMatchingJob(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	stranger := e.worker("guest", "laptop", 1, "GravionLabs/other")
	e.enqueue(42)

	if job := e.pull(stranger, 1); job != nil {
		t.Errorf("a user without the repository got %+v", job)
	}
	if job := e.pull(mac, 0); job != nil {
		t.Errorf("a worker with no free slot got %+v", job)
	}
	resets := start.Add(time.Hour)
	var resp protocol.PullResponse
	e.call(protocol.PathPull, mac, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{
		{Harness: "claude", Account: "personal", AtLimit: true, ResetsAt: &resets},
	}}, &resp)
	if resp.Job != nil {
		t.Errorf("a worker whose only account is at its limit got %+v", resp.Job)
	}

	job := e.pull(mac, 1)
	if job == nil {
		t.Fatal("no job for a matching worker")
	}
	if !strings.HasPrefix(job.JobID, "job-") || !strings.HasPrefix(job.LeaseID, "lease-") || job.FencingToken < 1 {
		t.Errorf("ids %q %q %d", job.JobID, job.LeaseID, job.FencingToken)
	}
	if job.User != "owner" || job.Session.Repo != repo || job.Session.Item != "42" || job.Session.ResultSchema != protocol.ResultPullRequest {
		t.Errorf("job = %+v", job)
	}
	if !job.LeaseExpiresAt.Equal(start.Add(2 * time.Minute)) {
		t.Errorf("lease expires at %v", job.LeaseExpiresAt)
	}
	if again := e.pull(mac, 1); again != nil {
		t.Errorf("the job was handed out twice: %+v", again)
	}
	if status, _ := e.post(protocol.PathPull, mac, `{"protocol_version":1,"free_slots":-1,"accounts":[]}`); status != http.StatusBadRequest {
		t.Errorf("invalid pull: %d, want 400", status)
	}
}

func TestTwoUsersShareARepositoryButNotTheirJobs(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 2, repo)
	laptop := e.worker("guest", "laptop", 2, repo)
	e.enqueueFor("owner", 1)
	if job := e.pull(laptop, 2); job != nil {
		t.Fatalf("the guest got the owner's job: %+v", job)
	}
	e.enqueueFor("guest", 2)
	guests, owners := e.pull(laptop, 2), e.pull(mac, 2)
	if guests == nil || guests.User != "guest" || guests.Session.Item != "2" {
		t.Fatalf("job of the guest = %+v", guests)
	}
	if owners == nil || owners.User != "owner" || owners.Session.Item != "1" {
		t.Fatalf("job of the owner = %+v", owners)
	}

	// The lease of the other user is no lease of this worker.
	if got := heartbeat(e, laptop, leaseOf(owners)); got.Status != protocol.StatusLeaseLost {
		t.Errorf("heartbeat on the owner's lease = %+v", got)
	}
	var resp protocol.ResultResponse
	foreign := protocol.ResultRequest{Header: header, Lease: leaseOf(owners), Outcome: protocol.OutcomeSucceeded,
		Result: json.RawMessage(prResult), Summary: "Done."}
	if status := e.call(protocol.PathResult, laptop, foreign, &resp); status != http.StatusConflict {
		t.Errorf("result on the owner's lease: %d, want 409", status)
	}
	if got := heartbeat(e, mac, leaseOf(owners)); got.Status != protocol.StatusOK {
		t.Errorf("the owner lost the lease: %+v", got)
	}
}

func TestPullHandsOutNoJobWhileDraining(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(1)
	e.server.draining.Store(true)
	if job := e.pull(mac, 1); job != nil {
		t.Errorf("a draining server handed out %+v", job)
	}
	if n := e.count(`SELECT count(*) FROM leases`); n != 0 {
		t.Errorf("leases = %d, want 0", n)
	}
}

func heartbeat(e *env, token string, lease protocol.Lease) protocol.HeartbeatResponse {
	e.t.Helper()
	var resp protocol.HeartbeatResponse
	if status := e.call(protocol.PathHeartbeat, token, protocol.HeartbeatRequest{Header: header, Lease: lease, Note: "tests run"}, &resp); status != http.StatusOK {
		e.t.Fatalf("heartbeat: %d", status)
	}
	return resp
}

func leaseOf(job *protocol.Job) protocol.Lease {
	return protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken}
}

func TestHeartbeatExtendsTheLeaseOrAnswersLeaseLost(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	other := e.worker("owner", "server", 1, repo)
	e.enqueue(1)
	job := e.pull(mac, 1)

	e.clock.Advance(30 * time.Second)
	resp := heartbeat(e, mac, leaseOf(job))
	if resp.Status != protocol.StatusOK || resp.LeaseExpiresAt == nil || !resp.LeaseExpiresAt.Equal(start.Add(30*time.Second+2*time.Minute)) {
		t.Errorf("heartbeat = %+v, want ok until 10:02:30", resp)
	}

	stale := map[string]protocol.Lease{
		"stale fencing token": {LeaseID: job.LeaseID, FencingToken: job.FencingToken + 1},
		"unknown lease":       {LeaseID: "lease-999", FencingToken: job.FencingToken},
		"foreign lease id":    {LeaseID: "31", FencingToken: job.FencingToken},
	}
	for name, lease := range stale {
		if resp := heartbeat(e, mac, lease); resp.Status != protocol.StatusLeaseLost {
			t.Errorf("%s: %+v, want lease_lost", name, resp)
		}
	}
	if resp := heartbeat(e, other, leaseOf(job)); resp.Status != protocol.StatusLeaseLost {
		t.Errorf("heartbeat of another worker: %+v, want lease_lost", resp)
	}
	e.clock.Advance(2 * time.Minute)
	if resp := heartbeat(e, mac, leaseOf(job)); resp.Status != protocol.StatusLeaseLost {
		t.Errorf("heartbeat of an expired lease: %+v, want lease_lost", resp)
	}
}

func TestEventsAreStoredOnceUnderTheWorkerSource(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(5)
	job := e.pull(mac, 1)
	batch := protocol.EventsRequest{Header: header, Lease: leaseOf(job), Events: []protocol.EventEntry{
		{ID: "1", Event: json.RawMessage(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:05Z","run":"01JFG0000000000000000000A1","type":"run.started","tone":"neutral","profiles":["partition@1"],"host":{}}`)},
		{ID: "2", Event: json.RawMessage(`{"v":1,"seq":2,"ts":"2030-01-02T10:00:06Z","run":"01JFG0000000000000000000A1","type":"step.started","tone":"info","step":{"name":"test"}}`)},
	}}
	for range 2 { // the second is a resent batch
		var resp protocol.EventsResponse
		if status := e.call(protocol.PathEvents, mac, batch, &resp); status != http.StatusOK {
			t.Fatalf("events: %d", status)
		}
		if resp.Status != protocol.StatusOK || !reflect.DeepEqual(resp.Accepted, []string{"1", "2"}) {
			t.Errorf("events = %+v", resp)
		}
	}
	lease := strings.TrimPrefix(job.LeaseID, "lease-")
	var sessions []string
	for _, ev := range e.item(5) {
		if ev.Source != store.SourceDispatcher {
			sessions = append(sessions, ev.Source+" "+ev.Key+" "+ev.Type)
		}
	}
	want := []string{
		"worker:owner/mac " + lease + "/1 run.started",
		"worker:owner/mac " + lease + "/2 step.started",
	}
	if !reflect.DeepEqual(sessions, want) {
		t.Errorf("session events = %q, want %q", sessions, want)
	}

	dup := `{"protocol_version":1,"lease_id":"` + job.LeaseID + `","fencing_token":` + fmt.Sprint(job.FencingToken) + `,"events":[` +
		`{"id":"3","event":{"v":1,"seq":3,"ts":"2030-01-02T10:00:07Z","run":"r","type":"step.started","tone":"info","step":{"name":"a"}}},` +
		`{"id":"3","event":{"v":1,"seq":4,"ts":"2030-01-02T10:00:08Z","run":"r","type":"step.started","tone":"info","step":{"name":"b"}}}]}`
	if status, _ := e.post(protocol.PathEvents, mac, dup); status != http.StatusBadRequest {
		t.Errorf("an id twice in a batch: %d, want 400", status)
	}
	e.clock.Advance(2 * time.Minute)
	var resp protocol.EventsResponse
	e.call(protocol.PathEvents, mac, batch, &resp)
	if resp.Status != protocol.StatusLeaseLost {
		t.Errorf("events on an expired lease = %+v, want lease_lost", resp)
	}
}

func TestResultCompletesTheJobWithItsEvent(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(9)
	job := e.pull(mac, 1)

	wrongShape := protocol.ResultRequest{Header: header, Lease: leaseOf(job), Outcome: protocol.OutcomeSucceeded,
		Result: json.RawMessage(`{"verdict":"approve"}`), Summary: "Done."}
	if status, _ := e.post(protocol.PathResult, mac, wrongShape); status != http.StatusBadRequest {
		t.Errorf("a result of the wrong shape: %d, want 400", status)
	}
	if status, _ := e.post(protocol.PathResult, mac, `{"protocol_version":1,"lease_id":"`+job.LeaseID+`","fencing_token":1,"outcome":"succeeded","summary":"Done."}`); status != http.StatusBadRequest {
		t.Errorf("a success without a result: %d, want 400", status)
	}

	var resp protocol.ResultResponse
	req := protocol.ResultRequest{Header: header, Lease: leaseOf(job), Outcome: protocol.OutcomeSucceeded,
		Result: json.RawMessage(prResult), Summary: "Added it. The tests pass.",
		Usage: &protocol.Usage{Turns: ptr(int64(4)), Commands: ptr(int64(2)), CommandMS: ptr(int64(1500)), StartTokens: ptr(int64(24200)), Models: []protocol.ModelUsage{{Model: "large", OutputTokens: ptr(int64(900))}}}}
	if status := e.call(protocol.PathResult, mac, req, &resp); status != http.StatusOK || resp.Status != protocol.StatusOK {
		t.Fatalf("result: %d %+v", status, resp)
	}
	events := e.item(9)
	if got := types(events); !reflect.DeepEqual(got, []string{store.EventJobLeased, store.EventJobResult}) {
		t.Fatalf("events = %v", got)
	}
	var payload struct {
		Outcome string          `json:"outcome"`
		Result  json.RawMessage `json:"result"`
		Summary string          `json:"summary"`
		Usage   *protocol.Usage `json:"usage"`
	}
	if err := json.Unmarshal(events[1].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	var gotResult, wantResult any
	_ = json.Unmarshal(payload.Result, &gotResult)
	_ = json.Unmarshal([]byte(prResult), &wantResult)
	if payload.Outcome != "succeeded" || payload.Summary != "Added it. The tests pass." || !reflect.DeepEqual(gotResult, wantResult) {
		t.Errorf("job.result payload = %s", events[1].Payload)
	}
	if !reflect.DeepEqual(payload.Usage, req.Usage) {
		t.Errorf("usage of job.result = %s", events[1].Payload)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE state = 'completed'`); n != 1 {
		t.Errorf("completed jobs = %d, want 1", n)
	}

	// The same result again is stale now: 409, and logged as refused.
	if status := e.call(protocol.PathResult, mac, req, &resp); status != http.StatusConflict || resp.Status != protocol.StatusLeaseLost {
		t.Errorf("resent result: %d %+v, want 409 lease_lost", status, resp)
	}
	if got := types(e.item(9)); !reflect.DeepEqual(got, []string{store.EventJobLeased, store.EventJobResult, store.EventJobResultRefused}) {
		t.Errorf("events = %v", got)
	}
	if refused := e.item(9)[2].Payload; !strings.Contains(string(refused), `"turns"`) {
		t.Errorf("the refused result lost its usage: %s", refused)
	}
}

func TestAResultWithoutUsageIsTakenAndNamesNone(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(9)
	var resp protocol.ResultResponse
	req := protocol.ResultRequest{Header: header, Lease: leaseOf(e.pull(mac, 1)), Outcome: protocol.OutcomeFailed, Summary: "No."}
	if status := e.call(protocol.PathResult, mac, req, &resp); status != http.StatusOK {
		t.Fatalf("result: %d", status)
	}
	if payload := e.item(9)[1].Payload; strings.Contains(string(payload), "usage") {
		t.Errorf("job.result payload = %s", payload)
	}
}

func TestAStaleResultIsRefusedAndLogged(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(3)
	first := e.pull(mac, 1)
	e.clock.Advance(2 * time.Minute)
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	// The expired job is discarded; the flow enqueues the session again.
	e.enqueue(3)
	second := e.pull(mac, 1)
	if second == nil || second.JobID == first.JobID || second.FencingToken == first.FencingToken {
		t.Fatalf("the session did not come back as a new job with another token: %+v", second)
	}

	var resp protocol.ResultResponse
	late := protocol.ResultRequest{Header: header, Lease: leaseOf(first), Outcome: protocol.OutcomeSucceeded,
		Result: json.RawMessage(prResult), Summary: "Late."}
	if status := e.call(protocol.PathResult, mac, late, &resp); status != http.StatusConflict || resp.Status != protocol.StatusLeaseLost {
		t.Errorf("stale result: %d %+v, want 409 lease_lost", status, resp)
	}
	forged := late
	forged.Lease = protocol.Lease{LeaseID: second.LeaseID, FencingToken: first.FencingToken}
	if status := e.call(protocol.PathResult, mac, forged, &resp); status != http.StatusConflict {
		t.Errorf("old token on the new lease: %d, want 409", status)
	}
	want := []string{store.EventJobLeased, store.EventJobLeaseLost, store.EventJobLeased, store.EventJobResultRefused, store.EventJobResultRefused}
	if got := types(e.item(3)); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE state = 'running'`); n != 1 {
		t.Errorf("the job is no longer running under the new lease")
	}
}

func TestExpireOnceReturnsExpiredJobs(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(1)
	e.pull(mac, 1)
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 1 {
		t.Errorf("a live lease was expired")
	}
	e.clock.Advance(2 * time.Minute)
	if err := e.server.ExpireOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := types(e.item(1)); !reflect.DeepEqual(got, []string{store.EventJobLeased, store.EventJobLeaseLost}) {
		t.Errorf("events = %v", got)
	}
	if len(e.log.lines("lease expired", "job=job-")) != 1 {
		t.Errorf("no log line for the expired lease:\n%s", e.log)
	}
}

func TestExpiryLoopLogsErrorsAndKeepsRunning(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{ExpireEvery: 5 * time.Millisecond})
	e.pool.Close() // every expiry fails from now on
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.server.RunExpiry(ctx)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(e.log.lines("lease expiry failed")) < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if n := len(e.log.lines("lease expiry failed", "error=")); n < 3 {
		t.Errorf("logged %d failed expiries, want the loop to keep running", n)
	}
}

func TestMountedHandlerBringsItsOwnAuthentication(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	var calls atomic.Int32
	e.server.Mount("POST /webhooks/github", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Hub-Signature-256") != "sha256=ok" {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	req, _ := http.NewRequest(http.MethodPost, e.http.URL+"/webhooks/github", strings.NewReader("{}"))
	req.Header.Set("X-Hub-Signature-256", "sha256=ok")
	resp, err := e.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || calls.Load() != 1 {
		t.Errorf("webhook without a bearer token: %d after %d calls, want 202 from the handler", resp.StatusCode, calls.Load())
	}
	if status, _ := e.post("/webhooks/github", "", "{}"); status != http.StatusUnauthorized {
		t.Errorf("webhook with a bad signature: %d, want the handler's 401", status)
	}
	if len(e.log.lines("exchange=/webhooks/github", "status=202")) != 1 {
		t.Errorf("no log line of the mounted handler:\n%s", e.log)
	}
}

func TestEveryRequestHasATimeout(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{RequestTimeout: 50 * time.Millisecond})
	hadDeadline := make(chan bool, 1)
	e.server.Mount("POST /slow", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok := r.Context().Deadline()
		hadDeadline <- ok
		<-r.Context().Done()
	}))
	begin := time.Now()
	status, _ := e.post("/slow", "", "{}")
	if status != http.StatusServiceUnavailable {
		t.Errorf("a request past its timeout: %d, want 503", status)
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("the request took %v", took)
	}
	if !<-hadDeadline {
		t.Error("the handler's context had no deadline")
	}
	if len(e.log.lines("exchange=/slow", "outcome=timeout")) != 1 {
		t.Errorf("no timeout log line:\n%s", e.log)
	}
}

func TestEveryRequestIsLoggedAsOneLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(1)
	job := e.pull(mac, 1)
	heartbeat(e, mac, leaseOf(job))
	e.post(protocol.PathPull, "ptn_nope", `{"protocol_version":1,"free_slots":1,"accounts":[]}`)

	checks := [][]string{
		{"user=owner", "worker=mac", "exchange=register", "outcome=accepted", "duration="},
		{"user=owner", "worker=mac", "exchange=pull", "job=" + job.JobID, "outcome=leased", "status=200", "duration="},
		{"user=owner", "worker=mac", "exchange=heartbeat", "job=" + job.JobID, "outcome=ok", "duration="},
		{"exchange=pull", "outcome=unknown_token", "status=401"},
	}
	for _, parts := range checks {
		if n := len(e.log.lines(append([]string{"msg=request"}, parts...)...)); n != 1 {
			t.Errorf("%d log lines with %q, want 1:\n%s", n, parts, e.log)
		}
	}
	if strings.Contains(e.log.String(), mac) || strings.Contains(e.log.String(), "ptn_") {
		t.Error("a token is in the log")
	}
}

func TestServeStopsCleanly(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	mac := e.worker("owner", "mac", 1, repo)
	e.enqueue(1)
	e.pull(mac, 1)

	certPEM, keyPEM, err := GenerateCert("127.0.0.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(certPEM)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}

	entered := make(chan struct{})
	release := make(chan struct{})
	e.server.Mount("POST /slow", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + ln.Addr().String()
	ctx, stop := context.WithCancel(e.ctx)
	served := make(chan error, 1)
	go func() { served <- e.server.Serve(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}}) }()

	open := make(chan int, 1)
	go func() {
		resp, err := client.Post(url+"/slow", "application/json", strings.NewReader("{}"))
		if err != nil {
			open <- 0
			return
		}
		resp.Body.Close()
		open <- resp.StatusCode
	}()
	<-entered
	stop()
	// Serve waits for the open request.
	select {
	case err := <-served:
		t.Fatalf("Serve returned %v before the open request finished", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if status := <-open; status != http.StatusOK {
		t.Errorf("the open request ended with %d, want 200", status)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve = %v", err)
	}
	if _, err := client.Post(url+protocol.PathPull, "application/json", strings.NewReader("{}")); err == nil {
		t.Error("the stopped server still accepts requests")
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 1 {
		t.Errorf("live leases after the stop = %d, want 1", n)
	}

	if err := e.server.Serve(context.Background(), ln, nil); err == nil {
		t.Error("Serve without a certificate did not fail")
	}
}
