package dispatcher

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5"
)

const otherRepo = "GravionLabs/other"

// readOptions routes the repositories to their users, as partition.yaml does.
func readOptions() Options {
	return Options{RepoUsers: map[string]string{repo: "owner", otherRepo: "guest"}, KeepAlive: 50 * time.Millisecond}
}

func (e *env) readToken(user string, all bool) string {
	e.t.Helper()
	token, err := e.store.CreateReadToken(e.ctx, user, all)
	if err != nil {
		e.t.Fatal(err)
	}
	return token
}

func get(t *testing.T, ctx context.Context, client *http.Client, url, token string, header ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (e *env) state(token string) protocol.ReadState {
	e.t.Helper()
	resp := get(e.t, e.ctx, e.http.Client(), e.http.URL+protocol.PathState, token)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		e.t.Fatalf("state: %d %s %v", resp.StatusCode, body, err)
	}
	if err := protocol.ValidateReadState(body); err != nil {
		e.t.Fatalf("%v\n%s", err, body)
	}
	var state protocol.ReadState
	if err := json.Unmarshal(body, &state); err != nil {
		e.t.Fatal(err)
	}
	return state
}

// streamReader reads the messages of an open stream.
type streamReader struct {
	t       *testing.T
	body    io.ReadCloser
	scanner *bufio.Scanner
}

func openStream(t *testing.T, ctx context.Context, client *http.Client, base, token string, after int64, header ...string) *streamReader {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	t.Cleanup(cancel)
	resp := get(t, ctx, client, fmt.Sprintf("%s%s?after=%d", base, protocol.PathStream, after), token, header...)
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("stream: %d %s", resp.StatusCode, body)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(nil, 1<<20)
	return &streamReader{t: t, body: resp.Body, scanner: scanner}
}

// next returns the next message, or "keep-alive" as its type for a comment.
func (s *streamReader) next() (protocol.ReadEvent, bool) {
	s.t.Helper()
	var id, data string
	for s.scanner.Scan() {
		line := s.scanner.Text()
		switch {
		case strings.HasPrefix(line, ":"):
			return protocol.ReadEvent{Type: "keep-alive"}, true
		case strings.HasPrefix(line, "id: "):
			id = line[4:]
		case strings.HasPrefix(line, "data: "):
			data = line[6:]
		case line == "" && data != "":
			if err := protocol.ValidateReadEvent([]byte(data)); err != nil {
				s.t.Fatalf("%v\n%s", err, data)
			}
			var ev protocol.ReadEvent
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				s.t.Fatal(err)
			}
			if id != strconv.FormatInt(ev.Position, 10) {
				s.t.Fatalf("id %s of the message at %d", id, ev.Position)
			}
			return ev, true
		}
	}
	return protocol.ReadEvent{}, false
}

// drain returns the messages up to the first keep-alive, which says that there
// is nothing more to send.
func (s *streamReader) drain() []protocol.ReadEvent {
	s.t.Helper()
	var out []protocol.ReadEvent
	for {
		ev, ok := s.next()
		if !ok {
			s.t.Fatalf("the stream ended: %v", s.scanner.Err())
		}
		if ev.Type == "keep-alive" {
			return out
		}
		out = append(out, ev)
	}
}

// event returns the next message that is no comment.
func (s *streamReader) event() protocol.ReadEvent {
	s.t.Helper()
	for {
		ev, ok := s.next()
		if !ok {
			s.t.Fatalf("the stream ended: %v", s.scanner.Err())
		}
		if ev.Type != "keep-alive" {
			return ev
		}
	}
}

// append adds an event of the source, for an item of the repository or none.
func (e *env) append(source, key, typ, itemRepo string, number int, payload string) {
	e.t.Helper()
	ev := store.NewEvent{Source: source, Key: key, Type: typ, Payload: json.RawMessage(payload)}
	if itemRepo != "" {
		ev.Item = &store.ItemRef{Repo: itemRepo, Number: number}
	}
	if _, _, err := e.store.AppendEvent(e.ctx, ev); err != nil {
		e.t.Fatal(err)
	}
}

// twoUsers gives owner and guest a registered worker, an item with a lease and
// session events and a waiting job each.
func twoUsers(e *env) {
	e.t.Helper()
	for user, r := range map[string]string{"owner": repo, "guest": otherRepo} {
		token := e.worker(user, user+"-box", 2, r)
		for _, number := range []int{1, 2} {
			err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
				_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
					User: user, Item: store.ItemRef{Repo: r, Number: number},
					Session: protocol.Session{Role: "writer", Prompt: "p", Ref: "main", Base: "main",
						Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest},
				})
				if err != nil {
					return err
				}
				return e.store.PutItem(ctx, tx, store.Item{
					Ref: store.ItemRef{Repo: r, Number: number}, Owner: user, FlowName: "default", FlowVersion: latestDefault,
					Step: "implement", State: json.RawMessage(`{"pull":57}`),
				})
			})
			if err != nil {
				e.t.Fatal(err)
			}
		}
		job := e.pull(token, 1)
		if job == nil {
			e.t.Fatalf("no job for %s", user)
		}
		var resp protocol.EventsResponse
		if status := e.call(protocol.PathEvents, token, protocol.EventsRequest{
			Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken},
			Events: []protocol.EventEntry{{ID: "1", Event: json.RawMessage(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:00Z","run":"r1",
				"type":"step.started","tone":"info","text":"SECRET /home/x","label":"SECRET","subject":{"path":"SECRET"},
				"step":{"name":"test","command":"SECRET"},"done":{"path":"SECRET"}}`)}},
		}, &resp); status != http.StatusOK {
			e.t.Fatalf("events: %d", status)
		}
	}
	e.append(events.SourceGitHub, "g/none", "repository.seen", "", 0, `{"name":"x"}`)
}

// seen names what a list of messages is about.
func seen(list []protocol.ReadEvent) (repos []string, types []string) {
	for _, ev := range list {
		name := ""
		if ev.Item != nil {
			name = ev.Item.Repo
		}
		if !slices.Contains(repos, name) {
			repos = append(repos, name)
		}
		types = append(types, ev.Type)
	}
	slices.Sort(repos)
	return repos, types
}

func TestTheStateAndTheStreamShowAUserOnlyTheirOwn(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	twoUsers(e)
	// A refused result of the guest's worker on a lease of the owner names the
	// guest's worker on an item of the owner.
	guestBox := e.token("guest", "intruder")
	var lease int64
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM leases WHERE item_repo = $1`, repo).Scan(&lease); err != nil {
		t.Fatal(err)
	}
	e.post(protocol.PathResult, guestBox, protocol.ResultRequest{
		Header: header, Lease: protocol.Lease{LeaseID: leasePrefix + strconv.FormatInt(lease, 10), FencingToken: 999},
		Outcome: protocol.OutcomeFailed, Summary: "no",
	})

	for _, tt := range []struct {
		user    string
		all     bool
		repos   []string
		workers int
		items   int
		refused bool
	}{
		{user: "owner", repos: []string{repo}, workers: 1, items: 2},
		{user: "guest", repos: []string{otherRepo}, workers: 2, items: 2},
		{user: "owner", all: true, repos: []string{"", otherRepo, repo}, workers: 3, items: 4, refused: true},
	} {
		t.Run(fmt.Sprintf("%s all=%v", tt.user, tt.all), func(t *testing.T) {
			token := e.readToken(tt.user, tt.all)
			state := e.state(token)
			if len(state.Workers) != tt.workers || len(state.Items) != tt.items {
				t.Errorf("workers %+v, items %+v", state.Workers, state.Items)
			}
			want := 1
			if tt.all {
				want = 2
			}
			if len(state.Leases) != want || len(state.WaitingJobs) != want {
				t.Errorf("leases %+v, waiting %+v; want %d each", state.Leases, state.WaitingJobs, want)
			}
			if !tt.all {
				for _, w := range state.Workers {
					if w.User != tt.user {
						t.Errorf("worker of %s", w.User)
					}
				}
				for _, i := range state.Items {
					if i.User != tt.user || i.Repo != tt.repos[0] {
						t.Errorf("item %+v", i)
					}
				}
				for _, j := range state.WaitingJobs {
					if j.User != tt.user || j.Repo != tt.repos[0] {
						t.Errorf("job %+v", j)
					}
				}
				for _, l := range state.Leases {
					if l.User != tt.user || l.Repo != tt.repos[0] {
						t.Errorf("lease %+v", l)
					}
				}
			}
			list := openStream(t, e.ctx, e.http.Client(), e.http.URL, token, 0).drain()
			repos, types := seen(list)
			if !slices.Equal(repos, tt.repos) {
				t.Errorf("events of %q, want %q (%v)", repos, tt.repos, types)
			}
			if got := slices.Contains(types, "job.result_refused"); got != tt.refused {
				t.Errorf("refused result shown = %v, want %v", got, tt.refused)
			}
			for _, ev := range list {
				if strings.Contains(string(ev.Data), "SECRET") {
					t.Errorf("data %s", ev.Data)
				}
				if (ev.Type == "step.started") != (ev.Worker != nil) {
					t.Errorf("worker of %s: %+v", ev.Type, ev.Worker)
				}
				if ev.Worker != nil && !tt.all && ev.Worker.User != tt.user {
					t.Errorf("event names worker %+v", ev.Worker)
				}
				if ev.Type == "step.started" && !strings.Contains(string(ev.Data), `"step":{"name":"test"}`) {
					t.Errorf("data of the session event: %s", ev.Data)
				}
			}
		})
	}
}

// runStream runs the listener of a server that serves through httptest.
func runStream(t *testing.T, e *env) {
	t.Helper()
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.server.RunStream(ctx)
	}()
	t.Cleanup(func() {
		e.server.StopStreams()
		cancel()
		<-done
	})
}

func TestTheDataOfAnEventHoldsTheNamedFieldsOnly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ source, typ, payload, want string }{
		{"dispatcher", "item.step_changed", `{"from":"review","to":"merge","x":1}`, `{"from":"review","to":"merge"}`},
		{"dispatcher", "tracker.write", `{"id":"w","action":{"kind":"handover","reason":"r","code":"c","gates":["g"]}}`, `{"code":"c","kind":"handover","reason":"r"}`},
		// A handover from before there were codes has none.
		{"dispatcher", "tracker.write", `{"id":"w","action":{"kind":"handover","reason":"r"}}`, `{"kind":"handover","reason":"r"}`},
		{"dispatcher", "tracker.write_failed", `{"id":"w","kind":"close","error":"e"}`, `{"kind":"close"}`},
		{"dispatcher", "item.resumed", `{"by":"x"}`, `{}`},
		{"dispatcher", "job.result", `{"job":1,"result":{"verdict":"approve","findings":[{"text":"t"}]},
			"usage":{"turns":2,"models":[{"model":"m","input_tokens":3,"x":1}]}}`,
			`{"job":1,"result":{"verdict":"approve"},"usage":{"models":[{"input_tokens":3,"model":"m"}],"turns":2}}`},
		{"github", "pull_request.merged", `{"pull":3,"head":"h","head_ref":"b","base_ref":"main","title":"t"}`,
			`{"base_ref":"main","head":"h","head_ref":"b","pull":3}`},
		{"github", "item.accepted", `{"number":3,"required_tags":["macos"],"waiting":1,"title":"t"}`,
			`{"number":3,"required_tags":["macos"],"waiting":1}`},
		{"github", "something.else", `{"number":3}`, `{}`},
		{"worker:owner/mac", "job.result", `{"summary":"s","run":"r"}`, `{"run":"r"}`},
	} {
		got := string(eventData(store.StreamEvent{Event: store.Event{
			Source: tt.source, Type: tt.typ, Payload: json.RawMessage(tt.payload)}}))
		if got != tt.want {
			t.Errorf("%s %s: %s, want %s", tt.source, tt.typ, got, tt.want)
		}
	}
}

func TestTheStateNamesWorkersLimitsAndTheReasonOfAHandover(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	mac := e.worker("owner", "mac", 2, repo)
	resets := start.Add(time.Hour)
	over := start.Add(-time.Hour)
	var resp protocol.PullResponse
	e.call(protocol.PathPull, mac, protocol.PullRequest{Header: header, FreeSlots: 1, Accounts: []protocol.Account{
		{Harness: "claude", Account: "work", AtLimit: true, ResetsAt: &resets},
		{Harness: "claude", Account: "old", AtLimit: true, ResetsAt: &over},
		{Harness: "claude", Account: "fine"},
	}}, &resp)
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: ref(9), FlowName: "default", FlowVersion: latestDefault, Step: "handover", SessionsUsed: 3})
	})
	if err != nil {
		t.Fatal(err)
	}
	e.append(store.SourceDispatcher, "w1", events.TrackerWrite, repo, 9, `{"id":"w1","action":{"kind":"handover","reason":"the checks failed","code":"checks_timeout"}}`)

	state := e.state(e.readToken("owner", false))
	w := state.Workers[0]
	if w.Slots != 2 || w.Used != 0 || w.Free != 2 || w.LastSeen == nil ||
		len(w.AccountsAtLimit) != 1 || w.AccountsAtLimit[0].Account != "work" {
		t.Errorf("worker %+v", w)
	}
	// The item has no owner yet: it is that of the repository's user.
	if i := state.Items[0]; i.User != "owner" || i.HandoverReason != "the checks failed" || i.HandoverCode != "checks_timeout" || i.Pull != 0 || i.SessionsUsed != 3 || i.Flow.Name != "default" || i.Flow.Version != latestDefault {
		t.Errorf("item %+v", i)
	}
}

func TestTheStateMarksItemsNobodyHasToActOn(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.token("owner", "mac", repo)
	put := func(repo string, number int, step string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: store.ItemRef{Repo: repo, Number: number}, FlowName: "default", FlowVersion: latestDefault, Step: step})
		}); err != nil {
			t.Fatal(err)
		}
	}
	github := func(typ string, number int, key string) {
		e.append(events.SourceGitHub, key, typ, repo, number, `{}`)
	}
	for number, step := range map[int]string{1: "handover", 2: "handover", 3: "handover", 4: "review", 5: "merged", 6: "new", 9: "handover", 10: "closed"} {
		put(repo, number, step)
		github(events.ItemAccepted, number, fmt.Sprintf("a%d", number))
	}
	for _, number := range []int{2, 3, 4, 5, 6} {
		github(events.ItemWithdrawn, number, fmt.Sprintf("w%d", number))
	}
	github(events.ItemClosed, 3, "c3")
	github(events.ItemAccepted, 3, "again3")
	// The issue of 2 is closed, that of 9 was only changed, and 3 was closed
	// before it was accepted again.
	github(events.ItemClosed, 2, "c2")
	github(events.ItemWithdrawn, 9, "w9")
	put("o/archived", 7, "handover")
	put("o/archived", 8, "merged")

	got := map[int]string{}
	for _, i := range e.state(e.readToken("owner", true)).Items {
		got[i.Number] = i.Inactive
	}
	want := map[int]string{
		1: "", 2: protocol.InactiveWithdrawn, 3: "", 4: "", 5: "", 6: protocol.InactiveWithdrawn,
		7: protocol.InactiveRepo, 8: "", 9: "", 10: protocol.InactiveWithdrawn,
	}
	if !maps.Equal(got, want) {
		t.Errorf("inactive %v, want %v", got, want)
	}
}

func TestTheStreamGoesOnFromThePositionOfTheState(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	e.token("owner", "mac", repo)
	token := e.readToken("owner", false)
	e.append(events.SourceGitHub, "before", "checks.completed", repo, 1, `{"pull":1}`)
	position := e.state(token).Position
	e.append(events.SourceGitHub, "after", "checks.completed", repo, 1, `{"pull":2}`)

	s := openStream(t, e.ctx, e.http.Client(), e.http.URL, token, position)
	list := s.drain()
	if len(list) != 1 || string(list[0].Data) != `{"pull":2}` || list[0].Position <= position {
		t.Fatalf("after %d: %+v", position, list)
	}
	// A new event wakes the open stream.
	e.append(events.SourceGitHub, "live", "checks.completed", repo, 1, `{"pull":3}`)
	if ev := s.event(); string(ev.Data) != `{"pull":3}` {
		t.Errorf("live event %+v", ev)
	}

	// Last-Event-ID wins over after.
	again := openStream(t, e.ctx, e.http.Client(), e.http.URL, token, 0,
		"Last-Event-ID", strconv.FormatInt(list[0].Position, 10)).drain()
	if len(again) != 1 || string(again[0].Data) != `{"pull":3}` {
		t.Errorf("resumed: %+v", again)
	}

	end := e.state(token).Position
	for path, want := range map[string]int{
		protocol.PathStream:                                    http.StatusBadRequest,
		protocol.PathStream + "?after=x":                       http.StatusBadRequest,
		protocol.PathStream + "?after=-1":                      http.StatusBadRequest,
		fmt.Sprintf("%s?after=%d", protocol.PathStream, end+1): http.StatusConflict,
	} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestReadTokensAndWorkerTokensDoNotStandInForEachOther(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	mac := e.worker("owner", "mac", 1, repo)
	replaced := e.readToken("owner", false)
	read := e.readToken("owner", false)
	revoked := func() string {
		if err := e.store.CreateUser(e.ctx, "guest"); err != nil {
			t.Fatal(err)
		}
		token := e.readToken("guest", true)
		if err := e.store.RevokeReadToken(e.ctx, "guest"); err != nil {
			t.Fatal(err)
		}
		return token
	}()
	for name, token := range map[string]string{
		"none": "", "unknown": "ptr_unknown", "replaced": replaced, "revoked": revoked, "worker": mac,
	} {
		for _, path := range []string{protocol.PathState, protocol.PathStream + "?after=0"} {
			resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s token on %s: %d, want 401", name, path, resp.StatusCode)
			}
		}
	}

	var registered protocol.RegisterResponse
	status := e.call(protocol.PathRegister, read, protocol.RegisterRequest{
		Header: header, Name: "mac", Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 1}, &registered)
	if status != http.StatusOK || registered.Accepted || registered.Reason != protocol.ReasonUnknownToken {
		t.Errorf("register with a read token: %d %+v", status, registered)
	}
	lease := protocol.Lease{LeaseID: "lease-1", FencingToken: 1}
	for path, body := range map[string]any{
		protocol.PathPull:      protocol.PullRequest{Header: header, Accounts: []protocol.Account{}},
		protocol.PathHeartbeat: protocol.HeartbeatRequest{Header: header, Lease: lease},
		protocol.PathEvents:    protocol.EventsRequest{Header: header, Lease: lease, Events: []protocol.EventEntry{}},
		protocol.PathResult:    protocol.ResultRequest{Header: header, Lease: lease, Outcome: protocol.OutcomeFailed},
	} {
		if status, out := e.post(path, read, body); status != http.StatusUnauthorized {
			t.Errorf("%s with a read token: %d %s", path, status, out)
		}
	}
	for _, secret := range []string{mac, read, replaced, revoked} {
		if strings.Contains(e.log.String(), secret) {
			t.Error("a token is in the log")
		}
	}
	hash := sha256.Sum256([]byte(read))
	if n := e.count(`SELECT count(*) FROM read_tokens WHERE token_hash = $1`, hash[:]); n != 1 {
		t.Errorf("stored hashes of the token: %d", n)
	}
}

func TestAnOpenStreamEndsWhenItsTokenStopsHolding(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.token("owner", "mac", repo)
	s := openStream(t, e.ctx, e.http.Client(), e.http.URL, e.readToken("owner", false), 0)
	s.drain()
	if err := e.store.RevokeReadToken(e.ctx, "owner"); err != nil {
		t.Fatal(err)
	}
	for {
		if ev, ok := s.next(); !ok {
			return
		} else if ev.Type != "keep-alive" {
			t.Fatalf("event %+v", ev)
		}
	}
}

// serve runs Serve on a port of its own and returns its address, a client and
// the stop, which returns how long Serve took to return.
// The client asks for HTTP/2, as a worker does.
func serve(t *testing.T, e *env) (string, *http.Client, *x509.CertPool, func() time.Duration) {
	t.Helper()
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
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, ForceAttemptHTTP2: true}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	served := make(chan error, 1)
	go func() { served <- e.server.Serve(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}}) }()
	var took time.Duration
	stopped := false
	stop := func() time.Duration {
		if stopped {
			return took
		}
		stopped = true
		begin := time.Now()
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("Serve = %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("Serve does not return")
		}
		took = time.Since(begin)
		return took
	}
	t.Cleanup(func() { stop() })
	return "https://" + ln.Addr().String(), &http.Client{Transport: transport}, roots, stop
}

func TestAStreamOutlivesTheRequestTimeoutAndEndsWithTheDispatcher(t *testing.T) {
	t.Parallel()
	opts := readOptions()
	opts.RequestTimeout = 200 * time.Millisecond
	e := newEnv(t, opts)
	e.token("owner", "mac", repo)
	url, client, _, stop := serve(t, e)
	s := openStream(t, e.ctx, client, url, e.readToken("owner", false), 0)
	// Past the write timeout of the server, which is the request timeout and
	// 5 s.
	time.Sleep(5500 * time.Millisecond)
	e.append(events.SourceGitHub, "late", "checks.completed", repo, 1, `{"pull":1}`)
	if ev := s.event(); ev.Type != "checks.completed" {
		t.Fatalf("event %+v", ev)
	}
	if took := stop(); took > 2*time.Second {
		t.Errorf("the stop took %s", took)
	}
	for {
		if _, ok := s.next(); !ok {
			break
		}
	}
}

func TestTheDispatcherSpeaksHTTP11Only(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	url, _, roots, _ := serve(t, e)
	conn, err := tls.Dial("tcp", strings.TrimPrefix(url, "https://"),
		&tls.Config{RootCAs: roots, NextProtos: []string{"h2"}})
	if err == nil {
		defer conn.Close()
		t.Fatalf("a client of HTTP/2 only got %q", conn.ConnectionState().NegotiatedProtocol)
	}
}

// stall opens a stream over a connection that is never read after the request.
// It offers HTTP/2 first and must get HTTP/1.1: a stalled HTTP/2 reader could
// not be disconnected.
func stall(t *testing.T, url string, roots *x509.CertPool, token string) net.Conn {
	t.Helper()
	raw, err := net.Dial("tcp", strings.TrimPrefix(url, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.(*net.TCPConn).SetReadBuffer(4096); err != nil {
		t.Fatal(err)
	}
	conn := tls.Client(raw, &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", NextProtos: []string{"h2", "http/1.1"}})
	t.Cleanup(func() { raw.Close() })
	if err := conn.Handshake(); err != nil {
		t.Fatal(err)
	}
	if got := conn.ConnectionState().NegotiatedProtocol; got != "http/1.1" {
		t.Fatalf("negotiated %q", got)
	}
	if _, err := fmt.Fprintf(conn, "GET %s?after=0 HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\n\r\n", protocol.PathStream, token); err != nil {
		t.Fatal(err)
	}
	return conn
}

// fill appends events far beyond what the buffers of a connection hold.
func fill(e *env) {
	e.t.Helper()
	_, err := e.pool.Exec(e.ctx, `
		INSERT INTO events (source, key, type, item_repo, item_number, payload, created_at)
		SELECT 'dispatcher', 'fill/' || n, 'job.result', $1, 1,
			jsonb_build_object('summary', repeat('x', 16000)), now()
		FROM generate_series(1, 2000) n`, repo)
	if err != nil {
		e.t.Fatal(err)
	}
}

// heldTransactions describes the transactions of the dispatcher that are open
// for longer than limit: a short one ends by itself. A process of Postgres,
// such as an autovacuum worker, is not the dispatcher's. In the database of a
// test, every other client is the dispatcher or the test.
func heldTransactions(e *env, limit time.Duration) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
		SELECT format('%s, state %s, open for %s, query: %s',
			backend_type, state, clock_timestamp() - xact_start, query)
		FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
			AND backend_type = 'client backend'
			AND clock_timestamp() - xact_start > $1`, limit)
	if err != nil {
		e.t.Fatal(err)
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	return held
}

func TestHeldTransactionsAreThoseThatDoNotEndByThemselves(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	begin := func(query string) pgx.Tx {
		t.Helper()
		tx, err := e.pool.Begin(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(e.ctx) })
		if _, err := tx.Exec(e.ctx, query); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	begin(`SELECT 'held'`)
	short := begin(`SELECT 'short'`)
	if held := heldTransactions(e, time.Second); len(held) != 0 {
		t.Errorf("young transactions count as held: %q", held)
	}
	if err := short.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)

	held := heldTransactions(e, time.Second)
	if len(held) != 1 {
		t.Fatalf("held: %q", held)
	}
	for _, want := range []string{"client backend", "state idle in transaction", "open for 00:00:0", "query: SELECT 'held'"} {
		if !strings.Contains(held[0], want) {
			t.Errorf("%q does not name %q", held[0], want)
		}
	}
}

func TestAStalledReaderHoldsNothingUp(t *testing.T) {
	t.Parallel()
	opts := readOptions()
	opts.StreamWriteTimeout = 3 * time.Second
	e := newEnv(t, opts)
	mac := e.worker("owner", "mac", 1, repo)
	fill(e)
	url, _, roots, _ := serve(t, e)
	stall(t, url, roots, e.readToken("owner", false))
	time.Sleep(500 * time.Millisecond)

	begin := time.Now()
	e.enqueue(7)
	job := e.pull(mac, 1)
	if job == nil {
		t.Fatal("no job")
	}
	// What the reaction loop does with an event: read it and commit a decision.
	if _, err := e.store.ItemsBehind(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.append(store.SourceDispatcher, "react", "item.step_changed", repo, 7, `{}`)
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("the exchanges took %s", took)
	}
	// The write deadline disconnects the reader. Until then no transaction
	// stays open: one held across a write is as old as the stall. When the
	// write stalls depends on the buffers, so one look is not enough.
	deadline := time.Now().Add(10 * time.Second)
	var held []string
	for len(e.log.lines("exchange=stream")) == 0 {
		if len(held) == 0 {
			held = heldTransactions(e, time.Second)
		}
		if time.Now().After(deadline) {
			t.Fatal("the stalled reader is still connected")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(held) != 0 {
		t.Errorf("transactions held while the reader is stalled:\n%s", strings.Join(held, "\n"))
	}
}

func TestAStalledReaderDoesNotDelayTheStop(t *testing.T) {
	t.Parallel()
	opts := readOptions()
	opts.StreamWriteTimeout = time.Minute
	e := newEnv(t, opts)
	e.token("owner", "mac", repo)
	fill(e)
	url, _, roots, stop := serve(t, e)
	stall(t, url, roots, e.readToken("owner", false))
	time.Sleep(500 * time.Millisecond)
	if n := len(e.log.lines("exchange=stream")); n != 0 {
		t.Fatal("the stream ended before the stop")
	}
	took := stop()
	t.Logf("stop took %s", took)
	if took > 2*time.Second {
		t.Errorf("the stop took %s", took)
	}
}
