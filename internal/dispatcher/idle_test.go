package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func quietState(now time.Time) protocol.ReadState {
	seen := now.Add(-time.Second)
	return protocol.ReadState{
		Workers:       []protocol.ReadWorker{{User: "owner", Name: "mac", Slots: 2, Free: 2, LastSeen: &seen}},
		BlockedIssues: []protocol.ReadBlockedIssue{{Repo: repo, Number: 2, Blockers: []string{repo + "#1"}}},
	}
}

func TestIdleNeedsAWorkerAndSomethingThatWaits(t *testing.T) {
	t.Parallel()
	now := start
	handover := protocol.ReadItem{Repo: repo, Number: 5, Step: flow.StepHandover}
	for name, c := range map[string]struct {
		change func(*protocol.ReadState)
		holds  bool
	}{
		"a released issue waits for a blocker": {func(*protocol.ReadState) {}, true},
		"an item is handed over": {func(s *protocol.ReadState) {
			s.BlockedIssues, s.Items = nil, []protocol.ReadItem{handover}
		}, true},
		"nothing is released": {func(s *protocol.ReadState) { s.BlockedIssues = nil }, false},
		"the handed-over item is closed": {func(s *protocol.ReadState) {
			s.BlockedIssues = nil
			closed := handover
			closed.Inactive = protocol.InactiveWithdrawn
			s.Items = []protocol.ReadItem{closed}
		}, false},
		"no worker": {func(s *protocol.ReadState) { s.Workers = nil }, false},
		"the worker is silent": {func(s *protocol.ReadState) {
			old := now.Add(-protocol.WorkerSilentAfter - time.Second)
			s.Workers[0].LastSeen = &old
		}, false},
		"the worker was never seen": {func(s *protocol.ReadState) { s.Workers[0].LastSeen = nil }, false},
		"the user is disabled":      {func(s *protocol.ReadState) { s.Workers[0].UserDisabled = true }, false},
		"the slots are at 0 by hand": {func(s *protocol.ReadState) {
			s.Workers[0].Free, s.Workers[0].SlotsBy = 0, protocol.SlotsByHand
		}, false},
		"the slots are at 0 by schedule": {func(s *protocol.ReadState) {
			s.Workers[0].Free, s.Workers[0].SlotsBy = 0, protocol.SlotsBySchedule
		}, false},
		"the instance is paused": {func(s *protocol.ReadState) {
			s.Pauses = []protocol.ReadPause{{Kind: protocol.PauseNewItems}}
		}, false},
		"the repository of all that waits is paused": {func(s *protocol.ReadState) {
			s.Pauses = []protocol.ReadPause{{Repo: repo}}
		}, false},
		"the cost limit is reached": {func(s *protocol.ReadState) {
			s.CostLimit = &protocol.ReadCostLimit{State: protocol.CostReached}
		}, false},
		"the cost limit is near": {func(s *protocol.ReadState) {
			s.CostLimit = &protocol.ReadCostLimit{State: protocol.CostNear}
		}, true},
	} {
		state := quietState(now)
		c.change(&state)
		if got := judgeIdle(state, now).holds; got != c.holds {
			t.Errorf("%s: holds %v, want %v", name, got, c.holds)
		}
	}
}

func TestIdleKnowsNothingYetRightAfterAStart(t *testing.T) {
	t.Parallel()
	state := quietState(start)
	state.Workers = nil
	if !judgeIdle(state, start).unknown(state, time.Minute) {
		t.Error("no worker seen right after a start is no end of an idle time")
	}
	if judgeIdle(state, start).unknown(state, protocol.WorkerSilentAfter) {
		t.Error("a worker not seen later is known to be gone")
	}
	state = quietState(start)
	state.BlockedIssues, state.UnreadRepos = nil, []string{repo}
	if !judgeIdle(state, start).unknown(state, time.Hour) {
		t.Error("an unread repository says nothing of what waits")
	}
	state.Pauses = []protocol.ReadPause{{}}
	if judgeIdle(state, start).unknown(state, time.Hour) {
		t.Error("a paused instance is not idle whatever is unread")
	}
}

func TestIdleHoldersAreTheEndsOfTheChains(t *testing.T) {
	t.Parallel()
	ref := func(n int) string { return fmt.Sprintf("%s#%d", repo, n) }
	blocked := func(n int, by ...int) protocol.ReadBlockedIssue {
		b := protocol.ReadBlockedIssue{Repo: repo, Number: n}
		for _, m := range by {
			b.Blockers = append(b.Blockers, ref(m))
		}
		return b
	}
	state := protocol.ReadState{
		Items: []protocol.ReadItem{
			{Repo: repo, Number: 1, Step: flow.StepHandover, Title: "one"},
			{Repo: repo, Number: 2, Step: flow.StepMerged},
			{Repo: repo, Number: 3, Step: flow.StepHandover},
			{Repo: repo, Number: 9, Step: "review"},
		},
		BlockedIssues: []protocol.ReadBlockedIssue{
			// A chain of three steps to 4, which is not released.
			blocked(10, 4), blocked(11, 10), blocked(12, 11, 2),
			blocked(13, 1),
			// Two ways to one holder count once, a circle ends, and a blocker in
			// work holds no one up.
			blocked(14, 1, 13), blocked(15, 16), blocked(16, 15), blocked(17, 9),
		},
	}
	var got []string
	for _, h := range idleHolders(state) {
		got = append(got, fmt.Sprintf("%d %s %d", h.Number, h.Reason, h.Holds))
	}
	want := []string{"4 not_released 3", "1 handed_over 2", "2 merged_open 1", "3 handed_over 0"}
	if !slices.Equal(got, want) {
		t.Fatalf("holders %q, want %q", got, want)
	}
}

type idleEnv struct {
	*notifyEnv
	blocked []store.BlockedIssue
	tok     string
	read    string
}

func newIdleEnv(t *testing.T) *idleEnv {
	t.Helper()
	e := &idleEnv{}
	e.notifyEnv = &notifyEnv{sender: &fakeSender{}, env: newEnv(t, Options{
		Blocked: func() ([]store.BlockedIssue, []string) { return e.blocked, nil },
	})}
	e.tok = e.worker("owner", "mac", 2, repo)
	var err error
	if e.read, err = e.store.CreateReadToken(e.ctx, "owner", true); err != nil {
		t.Fatal(err)
	}
	e.blocked = []store.BlockedIssue{{Ref: store.ItemRef{Repo: repo, Number: 2}, Blockers: []string{repo + "#1"}}}
	e.restart()
	e.once()
	return e
}

// pass lets the time go by in steps, the worker seen and the instance looked
// at in each.
func (e *idleEnv) pass(d time.Duration) {
	e.t.Helper()
	for ; d > 0; d -= time.Minute {
		e.clock.Advance(min(d, time.Minute))
		e.pull(e.tok, 0)
		e.look()
	}
}

func (e *idleEnv) look() {
	e.t.Helper()
	if err := e.server.idle.followIdle(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *idleEnv) events() []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT type FROM events WHERE type LIKE 'instance.%' ORDER BY position`)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, strings.TrimPrefix(typ, "instance.idle_"))
	}
	return out
}

func (e *idleEnv) idle() *protocol.ReadIdle {
	e.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, e.http.URL+protocol.PathState, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.read)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var state protocol.ReadState
	if err := json.NewDecoder(res.Body).Decode(&state); err != nil {
		e.t.Fatal(err)
	}
	return state.Idle
}

// session runs one session of a new job to its end.
func (e *idleEnv) session(number int) {
	e.t.Helper()
	e.enqueue(number)
	e.look()
	job := e.pull(e.tok, 1)
	if job == nil {
		e.t.Fatal("no job")
	}
	e.clock.Advance(time.Minute)
	if status := e.call(protocol.PathResult, e.tok, protocol.ResultRequest{
		Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken}, Outcome: protocol.OutcomeFailed, Summary: "no",
	}, &protocol.ResultResponse{}); status != http.StatusOK {
		e.t.Fatalf("result: %d", status)
	}
}

func TestAnIdleTimeBeginsAfterFifteenMinutesAndIsToldOnce(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.look()
	since := e.clock.Now()
	e.pass(14 * time.Minute)
	if got := e.events(); len(got) != 0 || e.idle() != nil {
		t.Fatalf("idle before 15 minutes: %q", got)
	}
	e.pass(time.Minute)
	e.pass(5 * time.Minute)
	if got := e.events(); !slices.Equal(got, []string{"started"}) {
		t.Fatalf("events %q", got)
	}
	idle := e.idle()
	if idle == nil || !idle.Since.Equal(since) || len(idle.Holders) != 1 || idle.Holders[0].Number != 1 {
		t.Fatalf("idle %+v, want since %s held up by 1", idle, since)
	}
	open, err := e.store.OpenIdle(e.ctx)
	if err != nil || open == nil || open.HoldsMost != repo {
		t.Fatalf("open idle time %+v, %v, want %s to hold the most", open, err, repo)
	}
	e.once()
	if len(e.sender.sent) != 1 || e.sender.sent[0].URL != "https://github.com/"+repo+"/issues/1" {
		t.Fatalf("sent %+v", e.sender.sent)
	}
	e.expect("idle 1")

	// A restart of the dispatcher keeps the idle time and tells it no second
	// time.
	server, err := New(Options{Store: e.store, Now: e.clock.Now, Blocked: func() ([]store.BlockedIssue, []string) { return e.blocked, nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.server = server
	e.http = httptest.NewServer(server.Handler())
	t.Cleanup(e.http.Close)
	e.restart()
	e.pass(20 * time.Minute)
	e.expect()
	if got := e.events(); !slices.Equal(got, []string{"started"}) {
		t.Fatalf("events after a restart %q", got)
	}

	// It ends with a pause; without a session in between the next one is not
	// told.
	if _, _, err := e.store.Pause(e.ctx, "", "", "owner"); err != nil {
		t.Fatal(err)
	}
	e.pass(time.Minute)
	if e.idle() != nil {
		t.Fatal("idle while paused")
	}
	if _, _, err := e.store.Unpause(e.ctx, "", "owner"); err != nil {
		t.Fatal(err)
	}
	e.pass(16 * time.Minute)
	if got := e.events(); !slices.Equal(got, []string{"started", "ended", "started"}) {
		t.Fatalf("events %q", got)
	}
	e.expect()

	// After a session it is told again.
	e.session(20)
	e.look()
	e.pass(14 * time.Minute)
	if e.idle() != nil {
		t.Fatal("idle within 15 minutes of a session")
	}
	e.pass(2 * time.Minute)
	e.expect("idle 1")
}

func TestASessionOrAWaitingJobKeepsTheInstanceFromBeingIdle(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.look()
	e.enqueue(20)
	e.pass(30 * time.Minute)
	if got := e.events(); len(got) != 0 {
		t.Fatalf("idle with a waiting job: %q", got)
	}
	if e.pull(e.tok, 1) == nil {
		t.Fatal("no job")
	}
	e.look()
	if a, err := e.store.SessionActivity(e.ctx); err != nil || !a.Busy {
		t.Fatalf("activity %+v, %v", a, err)
	}
	if got := e.events(); len(got) != 0 {
		t.Fatalf("idle with a running session: %q", got)
	}
}

func TestASessionBetweenTwoLooksStartsTheQuarterHourAnew(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.look()
	e.pass(10 * time.Minute)
	e.enqueue(20)
	job := e.pull(e.tok, 1)
	e.clock.Advance(time.Minute)
	if status := e.call(protocol.PathResult, e.tok, protocol.ResultRequest{
		Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken}, Outcome: protocol.OutcomeFailed, Summary: "no",
	}, &protocol.ResultResponse{}); status != http.StatusOK {
		t.Fatalf("result: %d", status)
	}
	ended := e.clock.Now()
	e.pass(14 * time.Minute)
	if e.idle() != nil {
		t.Fatal("idle within 15 minutes of a session")
	}
	e.pass(time.Minute)
	if idle := e.idle(); idle == nil || !idle.Since.Equal(ended) {
		t.Fatalf("idle %+v, want since %s", idle, ended)
	}
}

func TestTheReportShowsTheIdleTime(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.look()
	since := e.clock.Now()
	e.pass(30 * time.Minute)
	r, err := report.Read(e.ctx, e.store, since.Add(-time.Hour), e.clock.Now(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if r.Idle.Times != 1 || time.Duration(r.Idle.Seconds) != 30*time.Minute {
		t.Fatalf("idle %+v", r.Idle)
	}
	var out strings.Builder
	if err := r.Markdown(&out); err != nil || !strings.Contains(out.String(), "| Idle, everything waiting | 30") {
		t.Fatalf("%v:\n%s", err, out.String())
	}
}

func TestAReaderGetsTheHoldersItMaySee(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.token("other", "laptop", "o/theirs")
	mine, err := e.store.CreateReadToken(e.ctx, "other", false)
	if err != nil {
		t.Fatal(err)
	}
	e.blocked = append(e.blocked, store.BlockedIssue{Ref: store.ItemRef{Repo: repo, Number: 3}, Blockers: []string{"o/hidden#9"}})
	e.look()
	e.pass(15 * time.Minute)
	e.read = mine
	idle := e.idle()
	if idle == nil || len(idle.Holders) != 0 {
		t.Fatalf("a reader of no repository of the holders got %+v", idle)
	}
}

func TestTheExpiryLooksForAnIdleInstance(t *testing.T) {
	t.Parallel()
	e := newIdleEnv(t)
	e.look()
	e.clock.Advance(idleAfter)
	e.pull(e.tok, 0)
	e.server.expireEvery = time.Millisecond
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.server.RunExpiry(ctx)
	}()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); !slices.Equal(e.events(), []string{"started"}); {
		if time.Now().After(deadline) {
			t.Fatalf("events %q", e.events())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
