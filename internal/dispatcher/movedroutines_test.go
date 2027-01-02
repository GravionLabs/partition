package dispatcher

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// movedEnv has work for each of the routines flaky, alerts, red-base,
// release-sync and onboard.
type movedEnv struct {
	*reactEnv
	writes *fake.Tracker
	opts   ReactorOptions
	log    *logBuffer
}

func newMovedEnv(t *testing.T, opts ReactorOptions, of RoutineOptions) *movedEnv {
	t.Helper()
	base := newEnv(t, Options{})
	e := &movedEnv{writes: fake.NewTracker(base.store), log: &logBuffer{}}
	opts.TaskPolicy, opts.Now, opts.Sweep = configured, base.clock.Now, 20*time.Millisecond
	opts.Logger = slog.New(slog.NewTextHandler(e.log, nil))
	of.Issues, of.FlakyIssues = e.writes, func(string) bool { return true }
	of.Dependencies, of.DependencyRepos = e.writes, []string{repo}
	opts.BaseOf = func(string) string { return "main" }
	opts.RedBaseRepos, opts.RedRepairRepos, opts.RedRepairs = []string{repo}, []string{repo}, e.writes
	e.opts = opts
	e.reactEnv = newRoutinesOn(t, base, opts, of)
	e.writes.SetDependencyAlerts(repo, events.DependencyAlerts{Alerts: []events.DependencyAlert{
		{Number: 1, Package: "lodash", CreatedAt: e.clock.Now().Add(-2 * alertDue)},
	}})
	return e
}

// work appends the events that the routines react to.
func (e *movedEnv) work() {
	e.t.Helper()
	e.flaky("test", "a")
	e.flaky("test", "b")
	e.base(events.BaseRed, headA, 0)
	e.conflict(3, head(1), head(2))
}

// wantOnce fails unless each routine but onboard did its work once.
func (e *movedEnv) wantOnce() {
	e.t.Helper()
	if red, sync := e.redTasks(), e.syncTasks(); red != 1 || sync != 1 {
		e.t.Errorf("%d tasks of the red base, %d of the release pull request, want one each", red, sync)
	}
	kinds := map[string]int{}
	for _, w := range e.writes.Writes() {
		kinds[w.Kind]++
	}
	if kinds[fake.WriteFlakyIssue] != 1 || kinds[fake.WriteAlertsIssue] != 1 {
		e.t.Errorf("writes %v, want one issue of the flaky check and one of the alerts", kinds)
	}
}

func TestTheMovedStepsAreRoutinesThatEventsWake(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	found := map[string]routine{}
	for _, one := range e.reactor.runner.list {
		found[one.name] = one.routine
	}
	for _, name := range []string{"flaky", "alerts", "red-base", "release-sync", "onboard", "replay", "plans", "breakdowns", "accept", "refine",
		"waits", "base-moves", "patterns", "rhythms", "proposals"} {
		if one, ok := found[name]; !ok || !one.onEvent || one.every > 30*time.Second {
			t.Errorf("%s: in the list %t, woken by events %t, every %s", name, ok, one.onEvent, one.every)
		}
	}
}

// The race detector watches the six beside the loop.
func TestTheMovedRoutinesRunBesideTheLoop(t *testing.T) {
	t.Parallel()
	host, m := &replayHost{}, &marks{}
	e := newMovedEnv(t, ReactorOptions{Replays: host, Marks: m}, RoutineOptions{})
	m.store = e.store
	e.sandbox(true)
	// The session of the release pull request goes on beside the other two.
	if err := e.store.RegisterWorker(e.ctx, e.worker, store.Registration{
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 3,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.startOnboard("", false); err != nil {
		t.Fatal(err)
	}
	startRun(t, e.reactEnv, 1)

	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	ended := make(chan struct{})
	go func() { defer close(ended); e.reactor.Run(ctx) }()
	e.work()

	// The worker ends the sessions of the red base and of the onboard task; the
	// clock makes the routines due also without an event.
	until := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not after 30 s: %s\n%s", what, e.log)
			}
			e.clock.Advance(20 * time.Millisecond)
			job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1})
			switch {
			case err != nil:
				t.Fatal(err)
			case job == nil:
			case job.Session.Role == flow.KindRedBase:
				e.finish(job, redAnswer)
			case job.Session.Role == flow.KindOnboard:
				e.host.OpenPull(repo, 31, events.PullText{Branch: job.Session.Ref, Base: "main", Title: "chore: onboard", Body: onboardBody})
				e.finish(job, onboarded)
			}
		}
	}
	until("the flaky check is reported", func() bool { return e.events(events.FlakyReported) == 2 })
	until("the alert is reported", func() bool { return e.events(events.DependencyAlertsReported) == 1 })
	until("the repair of the red base and the issue of the replay run are released", func() bool { return e.events(events.IssueReleaseMarked) == 2 })
	until("the conflict has its task", func() bool { return e.syncTasks() == 1 })
	until("the onboard task is checked", func() bool { return e.events(EventOnboardChecked) == 1 })
	if err := e.store.StopReplayBy(e.ctx, "first", "owner"); err != nil {
		t.Fatal(err)
	}
	until("the replay run is cleaned up", func() bool { return len(e.uncleaned()) == 0 })
	// The end cancels what runs, which is an error in the log.
	log := e.log.String()
	cancel()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop does not end")
	}

	e.wantOnce()
	if created := e.writes.Created(); len(created) != 1 {
		t.Errorf("%d issues of repairs", len(created))
	}
	if len(host.branches) != 1 || len(host.issues) != 1 || len(m.calls) != 2 {
		t.Errorf("branches %q, issues %q, marks %q", host.branches, host.issues, m.calls)
	}
	if strings.Contains(log, "level=ERROR") {
		t.Errorf("the log: %s", log)
	}
}

// Two dispatchers for a moment, as at a restart.
func TestTwoRunsAtTheSameTimeDoTheWorkOnce(t *testing.T) {
	t.Parallel()
	e := newMovedEnv(t, ReactorOptions{}, RoutineOptions{})
	e.work()
	opts := e.opts
	opts.Store, opts.Route = e.store, fixedRoute("default", flow.DefaultPolicy("owner", "main"))
	opts.Tracker, opts.CodeHost, opts.Sync = e.tracker, e.host, e.host
	var all sync.WaitGroup
	for range 4 {
		r, err := NewReactor(opts, e.routineOpts)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range r.runner.list {
			all.Go(func() {
				if err := r.runner.runDue(e.ctx, one, true); err != nil {
					t.Errorf("%s: %v", one.name, err)
				}
			})
		}
	}
	all.Wait()
	e.wantOnce()
}
