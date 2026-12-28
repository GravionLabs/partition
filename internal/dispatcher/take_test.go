package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (e *reactEnv) takeOver(user string) error {
	return Take(e.ctx, e.store, flow.Builtin(), ref(7), user)
}

func (e *reactEnv) mustTakeOver() {
	e.t.Helper()
	if err := e.takeOver("owner"); err != nil {
		e.t.Fatal(err)
	}
}

func (e *reactEnv) takeRefused(user, want string) {
	e.t.Helper()
	before := e.count(`SELECT count(*) FROM events`)
	open := e.count(`SELECT count(*) FROM river_job WHERE finalized_at IS NULL`)
	if err := e.takeOver(user); err == nil || !strings.Contains(err.Error(), want) {
		e.t.Errorf("Take = %v, want %q", err, want)
	}
	if after := e.count(`SELECT count(*) FROM events`); after != before {
		e.t.Errorf("a refused take-over wrote %d events", after-before)
	}
	if after := e.count(`SELECT count(*) FROM river_job WHERE finalized_at IS NULL`); after != open {
		e.t.Errorf("a refused take-over ended %d jobs", open-after)
	}
}

// implementing accepts item 7 and returns the running implement session.
func (e *reactEnv) implementing() *store.ClaimedJob {
	e.t.Helper()
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	return e.take()
}

// reviewing returns the running review session of pull request 12.
func (e *reactEnv) reviewing() *store.ClaimedJob {
	e.t.Helper()
	job := e.implementing()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	e.finish(job, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	return e.take()
}

// decideOnly decides every event of item 7 and does none of what follows: no
// merge and no write.
func (e *reactEnv) decideOnly() {
	e.t.Helper()
	for {
		ev, err := e.reactor.step(e.ctx, ref(7))
		if err != nil {
			e.t.Fatal(err)
		}
		if ev == nil {
			return
		}
	}
}

// takenOver checks that item 7 is with the person, and nothing of it runs.
func (e *reactEnv) takenOver() {
	e.t.Helper()
	e.react()
	e.none()
	if item := e.itemState(7); item.Step != flow.StepHandover {
		e.t.Errorf("item %+v, want a handover", item)
	}
	if n := e.count(`SELECT count(*) FROM leases WHERE released_at IS NULL`); n != 0 {
		e.t.Errorf("%d live leases", n)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE finalized_at IS NULL`); n != 0 {
		e.t.Errorf("%d open jobs", n)
	}
	if got := e.host.Merges(); len(got) != 0 {
		e.t.Errorf("merges %+v", got)
	}
	if !slices.ContainsFunc(e.writes(), func(w string) bool { return strings.Contains(w, "taken over by owner") }) {
		e.t.Errorf("writes %q, want the handover of the take-over", e.writes())
	}
}

func TestATakeOverEndsTheRunningSession(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	job := e.implementing()
	e.mustTakeOver()

	all, err := e.store.EventsAfter(e.ctx, ref(7), 0)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(ev store.Event) bool { return ev.Type == flow.EventItemTakenOver })
	if i < 0 || !strings.Contains(string(all[i].Payload), `"owner"`) {
		t.Fatalf("no item.taken_over with the user: %v", types(all))
	}

	if _, err := e.store.Heartbeat(e.ctx, e.worker, job.LeaseRef); !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("Heartbeat = %v", err)
	}
	if _, err := e.store.AppendSessionEvents(e.ctx, e.worker, job.LeaseRef,
		[]store.SessionEvent{{ID: "1", Event: json.RawMessage(`{"type":"session.started"}`)}}); !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("AppendSessionEvents = %v", err)
	}
	err = e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Result: json.RawMessage(`{"number":12,"head_commit":"` + headA + `"}`),
	})
	if !errors.Is(err, store.ErrLeaseLost) {
		t.Errorf("Complete = %v", err)
	}
	e.takenOver()
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventJobResult); n != 0 {
		t.Errorf("%d results", n)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1`, store.EventJobResultRefused); n != 1 {
		t.Errorf("%d refused results, want 1", n)
	}
}

func TestATakeOverDropsAJobNoWorkerHas(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.mustTakeOver()
	e.takenOver()
}

// An event that was not decided yet and asks for a session or a merge starts
// none.
func TestNothingStartsForAnEventBeforeTheTakeOver(t *testing.T) {
	t.Parallel()
	t.Run("a failed session would run again", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.fail(e.implementing(), "No.")
		e.mustTakeOver()
		e.takeRefused("owner", "is taken over already")
		e.takenOver()
		if n := e.count(`SELECT count(*) FROM river_job`); n != 1 {
			t.Errorf("%d jobs, want the first only", n)
		}
	})
	t.Run("a review asked for changes", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.finish(e.reviewing(), `{"verdict":"changes","commit":"`+headA+`","findings":[{"text":"x"}]}`)
		e.mustTakeOver()
		e.takenOver()
		if n := e.count(`SELECT count(*) FROM river_job`); n != 2 {
			t.Errorf("%d jobs, want the implement and review sessions only", n)
		}
	})
	t.Run("a review approved", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		review := e.reviewing()
		if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
		e.mustTakeOver()
		e.takenOver()
		if n := e.count(`SELECT count(*) FROM events WHERE type IN ($1, $2)`, EventMergeRequested, EventMergeHeld); n != 0 {
			t.Errorf("%d merges asked for", n)
		}
	})
}

func TestATakeOverIsRefusedWhileAMergeIsAskedFor(t *testing.T) {
	t.Parallel()
	approved := func(e *reactEnv) {
		review := e.reviewing()
		if err := e.host.Checks(e.ctx, repo, 12, events.ConclusionSuccess); err != nil {
			e.t.Fatal(err)
		}
		e.react()
		e.finish(review, `{"verdict":"approve","commit":"`+headA+`","findings":[],`+evidence+`}`)
	}
	t.Run("asked for", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		approved(e)
		e.decideOnly()
		e.takeRefused("owner", "a merge of")
	})
	t.Run("held by a pause", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		approved(e)
		if _, _, err := e.store.Pause(e.ctx, "", "", "owner"); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.takeRefused("owner", "a merge of")
	})
	t.Run("at the same time", func(t *testing.T) {
		host := &blockingHost{merging: make(chan struct{}), go_: make(chan struct{})}
		e := newReactEnv(t, ReactorOptions{Route: repairOff().Route, CodeHost: host})
		host.CodeHost = e.host
		approved(e)
		reacted := make(chan error, 1)
		go func() { reacted <- e.reactor.ProcessAll(e.ctx) }()
		<-host.merging
		taken := make(chan error, 1)
		go func() { taken <- e.takeOver("owner") }()
		select {
		case err := <-taken:
			t.Errorf("Take = %v during the merge call, want it to wait", err)
		case <-time.After(200 * time.Millisecond):
		}
		close(host.go_)
		if err := <-taken; err == nil || !strings.Contains(err.Error(), "merged") {
			t.Errorf("Take = %v, want it refused as merged", err)
		}
		if err := <-reacted; err != nil {
			t.Fatal(err)
		}
	})
}

// blockingHost holds a merge call until it is told to go on.
type blockingHost struct {
	CodeHost
	merging, go_ chan struct{}
}

func (h *blockingHost) Merge(ctx context.Context, repo string, number int, head, method string) (string, error) {
	close(h.merging)
	<-h.go_
	return h.CodeHost.Merge(ctx, repo, number, head, method)
}

func TestATakeOverIsAllOrNothing(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	job := e.implementing()
	before := e.count(`SELECT count(*) FROM events`)
	crash := errors.New("crash")
	err := take(e.ctx, e.store, flow.Builtin(), ref(7), taker{by: "owner"}, func(context.Context, store.Tx) error { return crash })
	if !errors.Is(err, crash) {
		t.Fatalf("take = %v", err)
	}
	if after := e.count(`SELECT count(*) FROM events`); after != before {
		t.Errorf("%d events written", after-before)
	}
	if _, err := e.store.Heartbeat(e.ctx, e.worker, job.LeaseRef); err != nil {
		t.Errorf("Heartbeat = %v, want the lease to hold", err)
	}
	if n := e.count(`SELECT count(*) FROM river_job WHERE state = 'running'`); n != 1 {
		t.Errorf("%d running jobs, want 1", n)
	}
}

func TestATakeOverIsRefusedWithAReason(t *testing.T) {
	t.Parallel()
	t.Run("no grant and another user's item", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.implementing()
		e.takeRefused("nobody", "is not granted to user")
		e.token("guest", "laptop", "guest/own")
		e.takeRefused("guest", "is not granted to user")
		if err := e.store.GrantRepo(e.ctx, "guest", repo); err != nil {
			t.Fatal(err)
		}
		e.takeRefused("guest", `is an item of user "owner"`)
	})
	t.Run("handed over, merged and closed", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.takeRefused("owner", "not found")
		e.handOver(flow.RoleReview)
		e.takeRefused("owner", "is handed over already")
		if _, err := e.host.Merge(e.ctx, repo, 12, headA, "squash"); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.takeRefused("owner", "its step is merged")
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE items SET step = 'closed'`)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		e.takeRefused("owner", "its step is closed")
	})
	t.Run("a task and a release", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		for _, kind := range []store.Kind{store.KindTask, store.KindRelease} {
			err := Take(e.ctx, e.store, flow.Builtin(), store.ItemRef{Repo: repo, Number: 1, Kind: kind}, "owner")
			if err == nil || !strings.Contains(err.Error(), "only the item of an issue") {
				t.Errorf("Take of a %s = %v", kind, err)
			}
		}
	})
	for name, version := range map[string]int{"default": 6, "draft": 1} {
		t.Run("a flow without the take-over: "+name, func(t *testing.T) {
			policy := flow.DefaultPolicy("owner", "main")
			e := newReactEnv(t, ReactorOptions{Route: func(string, []string) (string, int, flow.Policy, error) {
				return name, version, policy, nil
			}})
			e.implementing()
			e.takeRefused("owner", "does not know the take-over")
		})
	}
}

func TestATakenOverItemIsGivenBack(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, repairOff())
	e.reviewing()
	e.mustTakeOver()
	e.takenOver()
	e.takeRefused("owner", "is taken over already")
	if err := e.resume("owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if job := e.take(); job.Session.Role != flow.RoleReview || job.Session.Ref != headA {
		t.Errorf("session %+v, want a review of the head", job.Session)
	}
	if item := e.itemState(7); item.Step != flow.StepReview || item.SessionsUsed != 0 {
		t.Errorf("item %+v", item)
	}
	// And it can be taken over again.
	e.mustTakeOver()
	e.react()
	e.none()
}

// A restart that waits, noted for an acceptance before the take-over, does not
// close the item and start it anew.
func TestATakeOverEndsAWaitingRestart(t *testing.T) {
	t.Parallel()
	for _, running := range []bool{true, false} {
		name := "a waiting job"
		if running {
			name = "a running job"
		}
		t.Run(name, func(t *testing.T) {
			e := newReactEnv(t, repairOff())
			e.accept()
			e.react()
			if running {
				e.take()
			}
			// The loop has decided none of these.
			e.closeIssue(1)
			e.accept()
			e.mustTakeOver()
			e.takenOver()
			if !e.labeled() {
				t.Error("the label of the handover is gone")
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->>'to' = $2`, flow.EventStepChanged, flow.StepClosed); n != 0 {
				t.Errorf("%d step changes to closed", n)
			}
		})
	}
}

func TestATakeOverIsRefusedWhileTheItemIsAboutToGoOn(t *testing.T) {
	t.Parallel()
	t.Run("given back", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.implementing()
		e.mustTakeOver()
		e.react()
		if err := e.resume("owner"); err != nil {
			t.Fatal(err)
		}
		e.takeRefused("owner", "was given back")
		e.react()
		e.mustTakeOver()
		e.takenOver()
	})
	t.Run("accepted again", func(t *testing.T) {
		e := newReactEnv(t, repairOff())
		e.implementing()
		e.mustTakeOver()
		e.react()
		e.withdraw()
		e.react()
		e.accept()
		e.takeRefused("owner", "was accepted again")
		e.react()
		e.mustTakeOver()
		e.takenOver()
	})
}
