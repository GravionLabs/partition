package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// replayRun marks o/r as a sandbox and starts a run whose items 1 to 3 have the
// issues 1 to 3. The job of item 1 needs the tags.
func replayRun(e *env, limit float64, needs ...string) Identity {
	e.t.Helper()
	id := e.worker("owner", "mac", []string{"o/r"}, claude(3))
	e.markSandbox(true)
	var items []ReplayItem
	for n := 1; n <= 3; n++ {
		items = append(items, ReplayItem{Run: "a", N: n, Source: n, Commit: "c", Policy: json.RawMessage(`{}`)})
	}
	if err := e.store.StartReplay(e.ctx, ReplayRun{Name: "a", Repo: "o/r", LimitUSD: limit, StartedBy: "owner"}, items); err != nil {
		e.t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		if err := e.store.SetReplayIssue(e.ctx, "a", n, n); err != nil {
			e.t.Fatal(err)
		}
		if n == 1 {
			e.enqueue("o/r", n, needs...)
		} else {
			e.enqueue("o/r", n)
		}
	}
	return id
}

func (e *env) markSandbox(on bool) {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, "admin", OnServer("")); err != nil && !errors.Is(err, ErrExists) {
		e.t.Fatal(err)
	}
	value := json.RawMessage(`{"sandbox": true}`)
	if !on {
		value = json.RawMessage(`{}`)
	}
	if _, err := e.store.SetSetting(e.ctx, SettingScope{Repo: "o/r"}, "repository", value, "admin", nil); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) stopReason() string {
	e.t.Helper()
	var reason string
	if err := e.pool.QueryRow(e.ctx, `SELECT coalesce(max(payload->>'reason'), '') FROM events WHERE type = 'replay.stopped'`).Scan(&reason); err != nil {
		e.t.Fatal(err)
	}
	return reason
}

func TestStartReplayRefuses(t *testing.T) {
	e := newEnv(t)
	e.markSandbox(true)
	items := []ReplayItem{{N: 1, Policy: json.RawMessage(`{}`)}}
	start := func(name, repo string, limit float64) error {
		return e.store.StartReplay(e.ctx, ReplayRun{Name: name, Repo: repo, LimitUSD: limit, StartedBy: "owner"}, items)
	}
	for _, limit := range []float64{0, -1, 10.01} {
		if start("a", "o/r", limit) == nil {
			t.Errorf("limit %v accepted", limit)
		}
	}
	if start("a", "o/other", 1) == nil {
		t.Error("a repository that is no sandbox accepted")
	}
	if err := start("a", "O/R", 10); err != nil {
		t.Fatal(err)
	}
	if err := start("b", "o/r", 1); !errors.Is(err, ErrExists) {
		t.Errorf("a second run: %v", err)
	}
	if err := e.store.StopReplay(e.ctx, "a", "x"); err != nil {
		t.Fatal(err)
	}
	if err := start("a", "o/r", 1); !errors.Is(err, ErrExists) {
		t.Errorf("a used name: %v", err)
	}
	if err := start("b", "o/r", 1); err != nil {
		t.Errorf("after the end: %v", err)
	}
}

func TestOneSessionOfAReplayRunAtATimeUpToItsLimit(t *testing.T) {
	e := newEnv(t)
	id := replayRun(e, 1).WorkerID
	first := e.claim(Identity{WorkerID: id}, free(3))
	if first == nil {
		t.Fatal("nothing claimed")
	}
	if job := e.claim(Identity{WorkerID: id}, free(3)); job != nil {
		t.Fatalf("a second session: %+v", job)
	}
	e.complete(id, first, usd(0.4))
	e.session(id, usd(0.6))
	if job := e.claim(Identity{WorkerID: id}, free(3)); job != nil {
		t.Fatalf("a session at the limit: %+v", job)
	}
	if got, want := e.stopReason(), "the known cost of 1.00 USD reached the limit of 1.00 USD"; got != want {
		t.Errorf("reason %q, want %q", got, want)
	}
}

func TestOnlyTheJobAReplayRunMayStartHasAPlace(t *testing.T) {
	e := newEnv(t)
	id := replayRun(e, 1)
	e.enqueue("o/r", 9)
	check := func(when string, want map[int]int) {
		t.Helper()
		state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, work)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int]int{}
		for _, j := range state.WaitingJobs {
			got[j.Item.Number] = j.Place
			if j.Reason != protocol.WaitQueued {
				t.Errorf("%s: #%d waits for %q", when, j.Item.Number, j.Reason)
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: places %v, want %v", when, got, want)
		}
	}
	check("before the first session", map[int]int{1: 1, 2: 0, 3: 0, 9: 2})
	first := e.claim(id, free(3))
	if first == nil || first.Item.Number != 1 {
		t.Fatalf("claimed %+v", first)
	}
	check("during a session", map[int]int{2: 0, 3: 0, 9: 1})
	e.complete(id.WorkerID, first, usd(0.4))
	check("after a session", map[int]int{2: 1, 3: 0, 9: 2})
	e.markSandbox(false)
	check("without the mark", map[int]int{2: 0, 3: 0, 9: 1})
	if got := e.stopReason(); got != "" {
		t.Errorf("reading stopped the run: %q", got)
	}
	e.markSandbox(true)
	e.complete(id.WorkerID, e.claim(id, free(3)), usd(0.6))
	check("at the limit", map[int]int{3: 0, 9: 1})
	if err := e.store.StopReplay(e.ctx, "a", "x"); err != nil {
		t.Fatal(err)
	}
	check("after the stop", map[int]int{3: 0, 9: 1})
}

func TestAnUnknownCostStopsAReplayRun(t *testing.T) {
	e := newEnv(t)
	id := replayRun(e, 5).WorkerID
	e.session(id, nil)
	if job := e.claim(Identity{WorkerID: id}, free(3)); job != nil {
		t.Fatalf("claimed %+v", job)
	}
	if got := e.stopReason(); got != "the cost of a session is not known" {
		t.Errorf("reason %q", got)
	}
}

func TestALostSandboxMarkStopsAReplayRunAtTheClaim(t *testing.T) {
	e := newEnv(t)
	id := replayRun(e, 5)
	e.markSandbox(false)
	if job := e.claim(id, free(3)); job != nil {
		t.Fatalf("claimed %+v", job)
	}
	if got := e.stopReason(); got != ReplayNoSandbox {
		t.Errorf("reason %q", got)
	}
	// The job of a run that is stopped stays; another item goes on.
	e.enqueue("o/r", 9)
	if job := e.claim(id, free(3)); job == nil || job.Item.Number != 9 {
		t.Fatalf("claimed %+v", job)
	}
}

func (e *env) complete(worker int64, job *ClaimedJob, cost *float64) {
	e.t.Helper()
	c := Completion{Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{}`)}
	if cost != nil {
		c.Usage = &protocol.Usage{CostUSD: cost}
	}
	if err := e.store.Complete(e.ctx, worker, job.LeaseRef, c); err != nil {
		e.t.Fatal(err)
	}
}

// The two workers see different first jobs of the run, so only the lock of the
// run keeps the second claim from leasing one while the first is under way.
func TestClaimsAtOnceLeaseOneSessionOfAReplayRun(t *testing.T) {
	e := newEnv(t)
	first := replayRun(e, 5, "gpu")
	if err := e.store.RegisterWorker(e.ctx, first.WorkerID, claude(3, "gpu")); err != nil {
		t.Fatal(err)
	}
	second := e.worker("owner", "linux", []string{"o/r"}, claude(3))
	var held atomic.Bool
	claiming, goOn := make(chan struct{}), make(chan struct{})
	e.store.claimFault = func(context.Context, Tx) error {
		if held.CompareAndSwap(false, true) {
			close(claiming)
			<-goOn
		}
		return nil
	}
	claim := func(id Identity) <-chan *ClaimedJob {
		done := make(chan *ClaimedJob, 1)
		go func() {
			job, err := e.store.ClaimJob(e.ctx, id.WorkerID, free(3))
			if err != nil {
				t.Error(err)
			}
			done <- job
		}()
		return done
	}
	under := claim(first)
	select {
	case <-claiming:
	case job := <-under:
		t.Fatalf("the first claim leased nothing: %+v", job)
	}
	other := claim(second)
	var got *ClaimedJob
	select {
	case got = <-other:
		t.Error("the second claim did not wait for the first")
		close(goOn)
	case <-time.After(300 * time.Millisecond):
		close(goOn)
		got = <-other
	}
	if job := <-under; job == nil || job.Item.Number != 1 {
		t.Errorf("the first claim: %+v, want issue 1", job)
	}
	if got != nil {
		t.Errorf("a second session: %+v", got)
	}
}
