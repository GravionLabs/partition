package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/jackc/pgx/v5"
)

const repo = "GravionLabs/partition"

func TestClaimLeasesAJobWithItsEvent(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(2))
	jobID := e.enqueue(repo, 43)

	job := e.claim(w, free(2))
	if job == nil {
		t.Fatal("no job")
	}
	if job.JobID != jobID || job.User != "owner" || job.Item != (ItemRef{Repo: repo, Number: 43}) {
		t.Errorf("job = %+v", job)
	}
	if job.Session.Repo != repo || job.Session.Item != "43" || job.Session.Role != "writer" || job.Session.Harness != "claude" {
		t.Errorf("session = %+v", job.Session)
	}
	if !job.ExpiresAt.Equal(start.Add(2 * time.Minute)) {
		t.Errorf("expires at %v, want %v", job.ExpiresAt, start.Add(2*time.Minute))
	}
	if job.LeaseRef.FencingToken <= 0 {
		t.Errorf("fencing token %d", job.LeaseRef.FencingToken)
	}
	if state := e.jobState(jobID); state != "running" {
		t.Errorf("River state = %s, want running", state)
	}
	events, err := e.store.EventsAfter(e.ctx, job.Item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Type != EventJobLeased || events[0].Source != SourceDispatcher {
		t.Fatalf("events = %+v, want one job.leased", events)
	}
	var payload struct {
		Job          int64  `json:"job"`
		Lease        int64  `json:"lease"`
		FencingToken int64  `json:"fencing_token"`
		Worker       string `json:"worker"`
		User         string `json:"user"`
	}
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil || payload.Worker != "mac" || payload.User != "owner" ||
		payload.Job != jobID || payload.Lease != job.LeaseRef.LeaseID || payload.FencingToken != job.LeaseRef.FencingToken {
		t.Errorf("payload %s", events[0].Payload)
	}

	if again := e.claim(w, free(1)); again != nil {
		t.Errorf("second claim got job %d, the only job is leased", again.JobID)
	}
}

func TestClaimMatchesTheWorker(t *testing.T) {
	cases := []struct {
		name  string
		reg   Registration
		caps  Capabilities
		needs []string
		want  bool
	}{
		{"everything matches", claude(1), free(1), nil, true},
		{"needs are a subset of the tags", claude(1, "macos", "gpu"), free(1), []string{"macos"}, true},
		{"a need is missing", claude(1, "linux"), free(1), []string{"macos"}, false},
		{"no free slot reported", claude(1), free(0), nil, false},
		{"no slot registered", claude(0), free(1), nil, false},
		{"the account is at its limit", claude(1), Capabilities{FreeSlots: 1, Accounts: []protocol.Account{
			{Harness: "claude", Account: "personal", AtLimit: true},
		}}, nil, false},
		{"another account is free", Registration{
			Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal", "work"}}}, Slots: 1,
		}, Capabilities{FreeSlots: 1, Accounts: []protocol.Account{
			{Harness: "claude", Account: "personal", AtLimit: true},
		}}, nil, true},
		{"another harness", Registration{
			Harnesses: []protocol.Harness{{Harness: "codex", Accounts: []string{"personal"}}}, Slots: 1,
		}, free(1), nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, c.reg)
			e.enqueue(repo, 1, c.needs...)
			job := e.claim(w, c.caps)
			if (job != nil) != c.want {
				t.Errorf("claimed %v, want %v", job != nil, c.want)
			}
		})
	}
}

// prioritized enqueues a job of an item with a priority.
func prioritized(e *env, repo string, number, priority int, needs ...string) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: number}, Needs: needs, Priority: priority,
			Session: protocol.Session{Role: "writer", Harness: "claude"},
		})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestClaimTakesTheFirstPriorityThenTheOldest(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(10))
	prioritized(e, repo, 1, 3)
	prioritized(e, repo, 2, 3)
	prioritized(e, repo, 3, 2)
	prioritized(e, repo, 4, 1)
	prioritized(e, repo, 5, 1)
	prioritized(e, repo, 6, 0) // none is the first
	// Neither needs nor rights give way to a priority.
	prioritized(e, repo, 7, 1, "gpu")
	prioritized(e, "GravionLabs/other", 8, 1)

	var got []int
	for job := e.claim(w, free(1)); job != nil; job = e.claim(w, free(1)) {
		got = append(got, job.Item.Number)
	}
	if want := []int{4, 5, 6, 3, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

// An item has one live lease, also when its second job has the first priority.
func TestAPriorityDoesNotLeaseAnItemTwice(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(2))
	prioritized(e, repo, 1, 3)
	if e.claim(w, free(2)) == nil {
		t.Fatal("no job")
	}
	prioritized(e, repo, 1, 1)
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claimed %+v, its item is leased", job)
	}
}

func TestClaimRespectsTheSlotsOfAWorker(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	e.enqueue(repo, 1)
	e.enqueue(repo, 2)
	if e.claim(w, free(1)) == nil {
		t.Fatal("no first job")
	}
	// The worker says it has a free slot, but its one slot holds a lease.
	if job := e.claim(w, free(1)); job != nil {
		t.Errorf("claim beyond the slots got job %d", job.JobID)
	}
}

// Both processes of a worker during an exchange claim with its token, also at
// once: together they hold no more leases than the worker has slots.
func TestClaimsAtOnceKeepTheSlotsOfAWorker(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(3))
	for n := range 8 {
		e.enqueue(repo, n+1)
	}
	var wg sync.WaitGroup
	var claimed atomic.Int32
	for range 8 {
		wg.Go(func() {
			// Each believes every slot to be free.
			job, err := e.store.ClaimJob(e.ctx, w.WorkerID, free(3))
			if err != nil {
				t.Error(err)
			}
			if job != nil {
				claimed.Add(1)
			}
		})
	}
	wg.Wait()
	if claimed.Load() != 3 {
		t.Errorf("%d leases with 3 slots", claimed.Load())
	}
}

func TestClaimHandsOutOnlyTheJobsOfTheUser(t *testing.T) {
	e := newEnv(t)
	owner := e.worker("owner", "mac", []string{repo}, claude(20))
	guest := e.worker("guest", "server", []string{repo}, claude(20))
	e.enqueue(repo, 100)
	if job := e.claim(guest, free(20)); job != nil {
		t.Fatalf("the guest got job %d of %s", job.JobID, job.User)
	}
	for n := range 5 {
		e.enqueue(repo, n+1)
		e.enqueueFor("guest", repo, n+11)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[string]int{}
	for user, worker := range map[string]Identity{"owner": owner, "guest": guest} {
		for range 3 {
			wg.Go(func() {
				for {
					job, err := e.store.ClaimJob(e.ctx, worker.WorkerID, free(20))
					if err != nil {
						t.Error(err)
						return
					}
					if job == nil {
						return
					}
					if job.User != user {
						t.Errorf("a worker of %s got job %d of %s", user, job.JobID, job.User)
					}
					mu.Lock()
					got[user]++
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	if want := map[string]int{"owner": 6, "guest": 5}; !reflect.DeepEqual(got, want) {
		t.Errorf("claimed %v, want %v", got, want)
	}
}

func TestClaimNeedsTheGrantAlsoForAJobOfTheUser(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	guest := e.worker("guest", "server", []string{"guest/own"}, claude(1))
	e.enqueueFor("guest", repo, 1)
	if job := e.claim(guest, free(1)); job != nil {
		t.Errorf("the guest got job %d of a repository without a grant", job.JobID)
	}
}

func TestClaimNeverHandsOutARepositoryNotGrantedToTheUser(t *testing.T) {
	e := newEnv(t)
	owner := e.worker("owner", "mac", []string{repo}, claude(10))
	guest := e.worker("guest", "server", []string{"guest/own"}, claude(10))
	for n := range 5 {
		e.enqueue(repo, n+1)
	}
	if job := e.claim(guest, free(10)); job != nil {
		t.Fatalf("the guest got job %d of %s", job.JobID, job.Item.Repo)
	}
	guestJob := e.enqueueFor("guest", "guest/own", 1)

	var wg sync.WaitGroup
	got := make(chan *ClaimedJob, 20)
	for range 2 {
		wg.Go(func() {
			for {
				job, err := e.store.ClaimJob(e.ctx, guest.WorkerID, free(10))
				if err != nil {
					t.Error(err)
					return
				}
				if job == nil {
					return
				}
				got <- job
			}
		})
	}
	for range 2 {
		wg.Go(func() {
			for range 3 {
				if _, err := e.store.ClaimJob(e.ctx, owner.WorkerID, free(10)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	close(got)
	var guestGot []int64
	for job := range got {
		guestGot = append(guestGot, job.JobID)
	}
	if !reflect.DeepEqual(guestGot, []int64{guestJob}) {
		t.Errorf("the guest got jobs %v, want only %d", guestGot, guestJob)
	}
}

func TestParallelClaimsNeverDoubleTake(t *testing.T) {
	e := newEnv(t)
	const items, jobsPerItem, workers = 12, 3, 8
	var ids []Identity
	for i := range workers {
		ids = append(ids, e.worker("owner", fmt.Sprintf("w%d", i), []string{repo}, claude(items)))
	}
	for n := range items {
		for range jobsPerItem {
			e.enqueue(repo, n+1)
		}
	}

	var mu sync.Mutex
	var claimed []*ClaimedJob
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			for {
				job, err := e.store.ClaimJob(e.ctx, id.WorkerID, free(items))
				if err != nil {
					t.Error(err)
					return
				}
				if job == nil {
					return
				}
				mu.Lock()
				claimed = append(claimed, job)
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	jobs := map[int64]bool{}
	itemsTaken := map[ItemRef]bool{}
	for _, job := range claimed {
		if jobs[job.JobID] {
			t.Errorf("job %d taken twice", job.JobID)
		}
		jobs[job.JobID] = true
		if itemsTaken[job.Item] {
			t.Errorf("item %s taken twice", job.Item)
		}
		itemsTaken[job.Item] = true
	}
	if len(claimed) != items {
		t.Errorf("claimed %d jobs, want one per item: %d", len(claimed), items)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != items {
		t.Errorf("live leases = %d, want %d", n, items)
	}
}

func TestEachLeaseHasAFencingTokenOfItsOwnAndStaleTokensAreRefused(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	e.enqueue(repo, 1)
	first := e.claim(w, free(1))

	e.clock.Advance(3 * time.Minute)
	if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// The flow enqueues the session again as a new job.
	e.enqueue(repo, 1)
	second := e.claim(w, free(1))
	if second == nil || second.JobID == first.JobID {
		t.Fatalf("the session did not come back as a new job: %+v", second)
	}
	if second.LeaseRef.FencingToken == first.LeaseRef.FencingToken {
		t.Errorf("token %d after %d, want another one", second.LeaseRef.FencingToken, first.LeaseRef.FencingToken)
	}

	stale := first.LeaseRef
	forged := LeaseRef{LeaseID: second.LeaseRef.LeaseID, FencingToken: first.LeaseRef.FencingToken}
	for name, ref := range map[string]LeaseRef{"old lease": stale, "old token on the new lease": forged} {
		if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, ref); !errors.Is(err, ErrLeaseLost) {
			t.Errorf("%s: Heartbeat = %v, want ErrLeaseLost", name, err)
		}
		if _, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, ref, []SessionEvent{{ID: "1", Event: runStarted}}); !errors.Is(err, ErrLeaseLost) {
			t.Errorf("%s: AppendSessionEvents = %v, want ErrLeaseLost", name, err)
		}
		if err := e.store.Complete(e.ctx, w.WorkerID, ref, Completion{Outcome: protocol.OutcomeSucceeded}); !errors.Is(err, ErrLeaseLost) {
			t.Errorf("%s: Complete = %v, want ErrLeaseLost", name, err)
		}
	}
	if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, second.LeaseRef); err != nil {
		t.Errorf("Heartbeat of the live lease = %v", err)
	}
}

func TestHeartbeatExtendsALiveLease(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	other := e.worker("owner", "server", []string{repo}, claude(1))
	e.enqueue(repo, 1)
	job := e.claim(w, free(1))

	e.clock.Advance(90 * time.Second)
	expires, err := e.store.Heartbeat(e.ctx, w.WorkerID, job.LeaseRef)
	if err != nil {
		t.Fatal(err)
	}
	if want := start.Add(90*time.Second + 2*time.Minute); !expires.Equal(want) {
		t.Errorf("expires at %v, want %v", expires, want)
	}
	// Past the first expiry the extended lease still holds.
	e.clock.Advance(60 * time.Second)
	if jobs, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil || len(jobs) != 0 {
		t.Errorf("ExpireLeases = %v, %v; want none", jobs, err)
	}
	if _, err := e.store.Heartbeat(e.ctx, other.WorkerID, job.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("heartbeat of another worker = %v, want ErrLeaseLost", err)
	}
	// Once expired, a heartbeat is refused even before ExpireLeases runs.
	e.clock.Advance(2 * time.Minute)
	if _, err := e.store.Heartbeat(e.ctx, w.WorkerID, job.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("heartbeat of an expired lease = %v, want ErrLeaseLost", err)
	}
}

var runStarted = json.RawMessage(`{"v":1,"seq":1,"ts":"2030-01-02T10:00:05Z","run":"01JFG0000000000000000000A1","type":"run.started","tone":"neutral","host":{}}`)

func TestSessionEventsAreStoredOncePerLease(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	e.enqueue(repo, 1)
	job := e.claim(w, free(1))
	step := json.RawMessage(`{"v":1,"seq":2,"ts":"2030-01-02T10:00:06Z","run":"01JFG0000000000000000000A1","type":"step.started","tone":"info","step":{"name":"test"}}`)

	batch := []SessionEvent{{ID: "1", Event: runStarted}, {ID: "2", Event: step}}
	for range 2 { // a resent batch
		accepted, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, job.LeaseRef, batch)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(accepted, []string{"1", "2"}) {
			t.Errorf("accepted = %v", accepted)
		}
	}
	if n := e.count(`SELECT count(*) FROM events WHERE source = $1 AND key LIKE $2`, "worker:owner/mac", fmt.Sprintf("%d/%%", job.LeaseRef.LeaseID)); n != 2 {
		t.Errorf("session events = %d, want 2", n)
	}
	events, err := e.store.EventsAfter(e.ctx, job.Item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := types(events); !reflect.DeepEqual(got, []string{EventJobLeased, "run.started", "step.started"}) {
		t.Errorf("events of the item = %v", got)
	}

	if _, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, job.LeaseRef, []SessionEvent{{ID: "3", Event: step}, {ID: "3", Event: step}}); err == nil {
		t.Error("an id twice in one batch was accepted")
	}
	if _, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, job.LeaseRef, []SessionEvent{{ID: "4", Event: json.RawMessage(`{"v":1}`)}}); err == nil {
		t.Error("an event without a type was accepted")
	}
	e.clock.Advance(2 * time.Minute)
	if _, err := e.store.AppendSessionEvents(e.ctx, w.WorkerID, job.LeaseRef, []SessionEvent{{ID: "5", Event: step}}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("events on an expired lease = %v, want ErrLeaseLost", err)
	}
}

func TestCompleteFinalizesTheJob(t *testing.T) {
	for outcome, state := range map[protocol.Outcome]string{
		protocol.OutcomeSucceeded: "completed",
		protocol.OutcomeFailed:    "discarded",
		protocol.OutcomeCancelled: "cancelled",
	} {
		t.Run(string(outcome), func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, claude(1))
			e.enqueue(repo, 1)
			e.enqueue(repo, 1)
			job := e.claim(w, free(1))
			result := json.RawMessage(`{"number":57,"head_commit":"bcaf42d19b8a11dc86e3bee085f1db4e51448d2d"}`)
			if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: outcome, Result: result, Summary: "Done.", Usage: &protocol.Usage{Effort: "high"}}); err != nil {
				t.Fatal(err)
			}
			if got := e.jobState(job.JobID); got != state {
				t.Errorf("River state = %s, want %s", got, state)
			}
			events, err := e.store.EventsAfter(e.ctx, job.Item, 0)
			if err != nil {
				t.Fatal(err)
			}
			last := events[len(events)-1]
			var payload struct {
				Outcome string          `json:"outcome"`
				Result  json.RawMessage `json:"result"`
				Usage   map[string]any  `json:"usage"`
			}
			if err := json.Unmarshal(last.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if last.Type != EventJobResult || payload.Outcome != string(outcome) {
				t.Errorf("last event %s %s", last.Type, last.Payload)
			}
			if payload.Usage["effort"] != "high" {
				t.Errorf("usage of the event: %v", payload.Usage)
			}
			if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: outcome}); !errors.Is(err, ErrLeaseLost) {
				t.Errorf("second Complete = %v, want ErrLeaseLost", err)
			}
			// The slot and the item are free again: the second job of the item is next.
			if next := e.claim(w, free(1)); next == nil || next.JobID == job.JobID {
				t.Errorf("next claim = %+v, want the item's other job", next)
			}
		})
	}
}

func TestCompleteRefusesAnExpiredLease(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	e.enqueue(repo, 1)
	job := e.claim(w, free(1))
	e.clock.Advance(2 * time.Minute)
	if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Complete = %v, want ErrLeaseLost", err)
	}
	if got := e.jobState(job.JobID); got != "running" {
		t.Errorf("River state = %s, want running until ExpireLeases", got)
	}
	// The refused result is in the log of the item, once also when resent.
	result := json.RawMessage(`{"number":57}`)
	if err := e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded, Result: result, Summary: "Late."}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("resent Complete = %v, want ErrLeaseLost", err)
	}
	events, err := e.store.EventsAfter(e.ctx, job.Item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := types(events); !reflect.DeepEqual(got, []string{EventJobLeased, EventJobResultRefused}) {
		t.Fatalf("events = %v", got)
	}
	var payload struct {
		Job          int64 `json:"job"`
		FencingToken int64 `json:"fencing_token"`
	}
	if err := json.Unmarshal(events[1].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Job != job.JobID || payload.FencingToken != job.LeaseRef.FencingToken {
		t.Errorf("payload = %s", events[1].Payload)
	}
	// A lease that never existed is refused and logged without an item.
	if err := e.store.Complete(e.ctx, w.WorkerID, LeaseRef{LeaseID: 999, FencingToken: 1}, Completion{Outcome: protocol.OutcomeFailed}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Complete of an unknown lease = %v, want ErrLeaseLost", err)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND item_repo IS NULL`, EventJobResultRefused); n != 1 {
		t.Errorf("refusals without an item = %d, want 1", n)
	}
}

func TestLeaseNamesTheJobOfTheWorker(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	other := e.worker("owner", "server", []string{repo}, claude(1))
	e.enqueue(repo, 7)
	job := e.claim(w, free(1))

	// Expiry does not hide the job: a late result still finds its schema.
	e.clock.Advance(3 * time.Minute)
	info, err := e.store.Lease(e.ctx, w.WorkerID, job.LeaseRef)
	if err != nil {
		t.Fatal(err)
	}
	want := ItemRef{Repo: repo, Number: 7}
	if info.JobID != job.JobID || info.Item != want || info.Session.ResultSchema != protocol.ResultPullRequest {
		t.Errorf("Lease = %+v", info)
	}
	if _, err := e.store.Lease(e.ctx, other.WorkerID, job.LeaseRef); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Lease of another worker = %v, want ErrLeaseLost", err)
	}
	stale := LeaseRef{LeaseID: job.LeaseRef.LeaseID, FencingToken: job.LeaseRef.FencingToken + 1}
	if _, err := e.store.Lease(e.ctx, w.WorkerID, stale); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Lease with another token = %v, want ErrLeaseLost", err)
	}
	if _, err := e.store.Lease(e.ctx, w.WorkerID, LeaseRef{LeaseID: 999, FencingToken: job.LeaseRef.FencingToken}); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("Lease of an unknown lease = %v, want ErrLeaseLost", err)
	}
}

func TestExpireLeasesDiscardsTheJobs(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(2))
	e.enqueue(repo, 1)
	e.enqueue(repo, 2)
	old := e.claim(w, free(2))
	e.clock.Advance(time.Minute)
	young := e.claim(w, free(1))

	if jobs, err := e.store.ExpireLeases(e.ctx, start.Add(2*time.Minute-time.Microsecond)); err != nil || len(jobs) != 0 {
		t.Errorf("ExpireLeases before the expiry = %v, %v", jobs, err)
	}
	jobs, err := e.store.ExpireLeases(e.ctx, start.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(jobs, []int64{old.JobID}) {
		t.Errorf("expired jobs = %v, want [%d]", jobs, old.JobID)
	}
	if got := e.jobState(old.JobID); got != "discarded" {
		t.Errorf("River state of the expired job = %s, want discarded", got)
	}
	if job, err := e.store.ClaimJob(e.ctx, w.WorkerID, free(2)); err != nil || job != nil {
		t.Errorf("claim after the expiry = %+v, %v; want none: the flow enqueues again", job, err)
	}
	if got := e.jobState(young.JobID); got != "running" {
		t.Errorf("River state of the live job = %s, want running", got)
	}
	events, err := e.store.EventsAfter(e.ctx, old.Item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := types(events); !reflect.DeepEqual(got, []string{EventJobLeased, EventJobLeaseLost}) {
		t.Errorf("events = %v", got)
	}
	if again, err := e.store.ExpireLeases(e.ctx, start.Add(2*time.Minute)); err != nil || len(again) != 0 {
		t.Errorf("second ExpireLeases = %v, %v; want none", again, err)
	}
}

// A start spares the leases that were live when the expiry last ran, and no
// others (ADR 0004).
func TestSpareLeasesSparesTheLeasesLiveAtTheLastExpiry(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(3))
	e.enqueue(repo, 1)
	e.enqueue(repo, 2)
	ran := e.claim(w, free(1))

	// Before the first run of the expiry nothing is known to have been live.
	if n, err := e.store.SpareLeases(e.ctx, e.clock.Now()); err != nil || n != 0 {
		t.Fatalf("SpareLeases before any run = %d, %v", n, err)
	}
	// It runs out before the last run, which does not happen to release it.
	e.clock.Advance(time.Minute)
	live := e.claim(w, free(1))
	if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE leases SET expires_at = $2 WHERE id = $1`, ran.LeaseRef.LeaseID, e.clock.Now()); err != nil {
		t.Fatal(err)
	}

	e.clock.Advance(time.Hour)
	start := e.clock.Now()
	for i, want := range []int64{1, 0} { // a second start at once changes nothing
		if n, err := e.store.SpareLeases(e.ctx, start); err != nil || n != want {
			t.Fatalf("SpareLeases %d = %d, %v; want %d", i, n, err, want)
		}
	}
	jobs, err := e.store.ExpireLeases(e.ctx, start.Add(SparingTime-time.Microsecond))
	if err != nil || !slices.Equal(jobs, []int64{ran.JobID}) {
		t.Fatalf("ExpireLeases in the sparing time = %v, %v; want only job %d", jobs, err, ran.JobID)
	}
	jobs, err = e.store.ExpireLeases(e.ctx, start.Add(SparingTime))
	if err != nil || !slices.Equal(jobs, []int64{live.JobID}) {
		t.Fatalf("ExpireLeases after the sparing time = %v, %v; want job %d", jobs, err, live.JobID)
	}
	// A released lease is never taken up again.
	if n, err := e.store.SpareLeases(e.ctx, start); err != nil || n != 0 {
		t.Errorf("SpareLeases of released leases = %d, %v", n, err)
	}
}

func TestExpireLeasesAndCompleteRaceWithOneWinner(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(1))
	for round := range 20 {
		e.enqueue(repo, round+1)
		job := e.claim(w, free(1))
		if job == nil {
			t.Fatalf("round %d: no job", round)
		}
		// Complete sees the lease live at the clock; ExpireLeases is driven
		// past the expiry. Both may win alone; together exactly one does.
		expireAt := e.clock.Now().Add(2 * time.Minute)
		var completeErr, expireErr error
		var expired []int64
		var wg sync.WaitGroup
		wg.Go(func() {
			completeErr = e.store.Complete(e.ctx, w.WorkerID, job.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded})
		})
		wg.Go(func() { expired, expireErr = e.store.ExpireLeases(e.ctx, expireAt) })
		wg.Wait()
		if expireErr != nil || (completeErr != nil && !errors.Is(completeErr, ErrLeaseLost)) {
			t.Fatalf("round %d: Complete %v, ExpireLeases %v", round, completeErr, expireErr)
		}
		completed := completeErr == nil
		if completed == (len(expired) == 1) {
			t.Fatalf("round %d: Complete won %v, ExpireLeases expired %v; want exactly one winner", round, completed, expired)
		}
		var release string
		if err := e.pool.QueryRow(e.ctx, `SELECT release FROM leases WHERE id = $1`, job.LeaseRef.LeaseID).Scan(&release); err != nil {
			t.Fatal(err)
		}
		want, state := "completed", "completed"
		if !completed {
			want, state = "expired", "discarded"
		}
		if release != want || e.jobState(job.JobID) != state {
			t.Fatalf("round %d: lease %s, job %s; want %s, %s", round, release, e.jobState(job.JobID), want, state)
		}
	}
}

func TestAFailedClaimLeavesTheJobUnleased(t *testing.T) {
	for name, fault := range map[string]func(ctx context.Context, tx pgx.Tx) error{
		"an error":            func(context.Context, pgx.Tx) error { return errors.New("injected") },
		"a closed connection": func(ctx context.Context, tx pgx.Tx) error { return tx.Conn().Close(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			w := e.worker("owner", "mac", []string{repo}, claude(1))
			jobID := e.enqueue(repo, 1)
			e.store.claimFault = fault
			if job, err := e.store.ClaimJob(e.ctx, w.WorkerID, free(1)); err == nil {
				t.Fatalf("claim with %s = %+v, want an error", name, job)
			}
			if got := e.jobState(jobID); got != "available" {
				t.Errorf("River state = %s, want available", got)
			}
			if n := e.count(`SELECT count(*) FROM leases`); n != 0 {
				t.Errorf("leases = %d, want 0", n)
			}
			if n := e.count(`SELECT count(*) FROM events`); n != 0 {
				t.Errorf("events = %d, want 0", n)
			}
			e.store.claimFault = nil
			if job := e.claim(w, free(1)); job == nil || job.JobID != jobID {
				t.Errorf("claim after the fault = %+v, want job %d", job, jobID)
			}
		})
	}
}

// queued enqueues a job that so many issues wait for, put into the queue some
// time ago.
func queued(e *env, number, priority, waiting int, ago time.Duration) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		id, err := e.store.EnqueueJob(ctx, tx, JobSpec{
			User: "owner", Item: ItemRef{Repo: repo, Number: number}, Priority: priority, Waiting: waiting,
			Session: protocol.Session{Role: "writer", Harness: "claude"},
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE river_job SET scheduled_at = now() - $2::interval WHERE id = $1`, id, ago)
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestClaimTakesWhatMostWaitForAndNoJobWaitsForEver(t *testing.T) {
	e := newEnv(t)
	w := e.worker("owner", "mac", []string{repo}, claude(20))
	queued(e, 1, 3, 0, 50*time.Minute)
	queued(e, 2, 3, 2, 40*time.Minute)
	queued(e, 3, 3, 10, time.Minute)
	queued(e, 4, 3, 2, 30*time.Minute)
	// Longer than an hour: by age alone, before every newer one.
	queued(e, 5, 3, 0, 61*time.Minute)
	queued(e, 6, 3, 0, 70*time.Minute)
	queued(e, 7, 3, 5, 65*time.Minute)
	// What has begun goes first, however new.
	queued(e, 8, 2, 0, 0)
	queued(e, 9, 1, 0, 0)

	var got []int
	for job := e.claim(w, free(1)); job != nil; job = e.claim(w, free(1)) {
		got = append(got, job.Item.Number)
	}
	if want := []int{9, 8, 6, 7, 5, 3, 2, 4, 1}; !slices.Equal(got, want) {
		t.Errorf("items in the order %v, want %v", got, want)
	}
}

// A pull that names repositories gets a job of one of them only; grants, tags,
// accounts and the lease of an item hold as without them.
func TestClaimOnlyTheRepositoriesAskedFor(t *testing.T) {
	e := newEnv(t)
	const mine, other, denied = "GravionLabs/partition", "GravionLabs/cartouche", "GravionLabs/denied"
	w := e.worker("owner", "mac", []string{mine, other}, claude(10))
	e.enqueue(other, 1)
	e.enqueue(denied, 2)
	e.enqueue(mine, 3, "windows")
	wanted := e.enqueue(mine, 4)
	e.enqueue(mine, 4)

	only := func(repos ...string) Capabilities {
		c := free(10)
		c.Repos = repos
		return c
	}
	atLimit := only("gravionlabs/PARTITION")
	atLimit.Accounts = []protocol.Account{{Harness: "claude", Account: "personal", AtLimit: true}}
	if job := e.claim(w, atLimit); job != nil {
		t.Errorf("claim at the limit = %+v", job)
	}
	if job := e.claim(w, only("gravionlabs/PARTITION", denied)); job == nil || job.JobID != wanted {
		t.Fatalf("claim = %+v, want job %d", job, wanted)
	}
	// The other job of item 4 waits for its lease.
	if job := e.claim(w, only(mine, denied, "GravionLabs/none")); job != nil {
		t.Errorf("second claim = %+v", job)
	}
	if job := e.claim(w, free(10)); job == nil || job.Item.Repo != other {
		t.Errorf("claim without repos = %+v", job)
	}
}
