package worker

import (
	"os"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

var keptLease = protocol.KeptLease{Job: "job-17", Lease: "lease-31"}

func (f *fixture) order(orders protocol.KeptOrders) {
	f.dispatcher.snapshot(func() { f.dispatcher.orders = orders })
}

// removals returns what the worker reported.
func (f *fixture) removals() (out []protocol.KeptResult) {
	f.dispatcher.snapshot(func() { out = append(out, f.dispatcher.removed...) })
	return out
}

// removeOrderedNow has the worker carry the orders out at once.
func (f *fixture) removeOrderedNow(orders protocol.KeptOrders, age time.Duration) {
	f.t.Helper()
	in := f.worker.config.fromFile()
	in.removeKept = age
	f.worker.settings.current = &in
	f.worker.orderKept(orders)
	f.worker.removeOrdered(f.t.Context())
}

func TestAnOrderedRemovalIsCarriedOutAndReported(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	f.order(protocol.KeptOrders{RemoveKept: []protocol.KeptLease{keptLease}})
	f.running()
	waitFor(t, "the report of the removal", func() bool { return len(f.removals()) == 1 })
	if got := f.removals()[0]; got.Outcome != protocol.KeptOutcomeRemoved || got.KeptLease != keptLease {
		t.Errorf("%+v", got)
	}
	if exists(path) {
		t.Error("the worktree is still there")
	}
	f.waitForKept(0)
}

func TestASafeWorktreeGoesByItselfOnlyWhenItIsOldEnough(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	safe := protocol.KeptOrders{SafeKept: []protocol.KeptLease{keptLease}}
	f.removeOrderedNow(safe, time.Hour)
	f.worker.kept.orders = protocol.KeptOrders{}
	f.removeOrderedNow(safe, 0)
	if !exists(path) || len(f.removals()) != 0 {
		t.Fatalf("a young one, or with the setting off: %+v", f.removals())
	}
	f.worker.kept.orders = protocol.KeptOrders{}
	// The commit of the session is older than this by now.
	time.Sleep(1100 * time.Millisecond)
	f.removeOrderedNow(safe, time.Millisecond)
	if exists(path) || len(f.removals()) != 1 {
		t.Errorf("an old one stays: %+v", f.removals())
	}
}

func TestAWorktreeOfARunningSessionIsNotRemoved(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	f.worker.repos.mu.Lock()
	f.worker.repos.active[path] = true
	f.worker.repos.mu.Unlock()
	f.removeOrderedNow(protocol.KeptOrders{
		RemoveKept: []protocol.KeptLease{keptLease}, SafeKept: []protocol.KeptLease{keptLease},
	}, time.Nanosecond)
	got := f.removals()
	if !exists(path) || len(got) != 1 || got[0].Outcome != protocol.KeptOutcomeRefused || got[0].Reason != keptRunning {
		t.Errorf("%v %+v", exists(path), got)
	}
}

func TestOnlyWhatPartitionMadeIsRemoved(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	// A directory and a branch with names partition does not give.
	own := f.clone + "/.worktrees/partition-mine"
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	r := f.worker.repos
	if _, err := r.in(t.Context(), f.clone, "branch", keptPrefix+"job-99-lease-99-mine", "HEAD"); err != nil {
		t.Fatal(err)
	}
	f.removeOrderedNow(protocol.KeptOrders{RemoveKept: []protocol.KeptLease{{Job: "job-99", Lease: "lease-99"}}}, 0)
	got := f.removals()
	if !exists(own) || !exists(path) || len(got) != 1 || got[0].Reason != keptGone {
		t.Errorf("%+v", got)
	}
	if !r.has(t.Context(), f.clone, "refs/heads/"+keptPrefix+"job-99-lease-99-mine") {
		t.Error("a branch partition did not make is gone")
	}
}

func TestAResultTheDispatcherDidNotTakeIsSentWithTheNextAttempt(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	f.dispatcher.snapshot(func() { f.dispatcher.refuseRemovals = 1 })
	time.Sleep(1100 * time.Millisecond)
	f.removeOrderedNow(protocol.KeptOrders{SafeKept: []protocol.KeptLease{keptLease}}, time.Millisecond)
	if exists(path) || len(f.removals()) != 0 {
		t.Fatalf("%v %+v", exists(path), f.removals())
	}
	// The worktree is gone, so the dispatcher names nothing any more.
	f.worker.orderKept(protocol.KeptOrders{})
	select {
	case <-f.worker.kept.again:
	default:
		t.Error("an answer of the dispatcher does not ask for the next attempt")
	}
	f.worker.removeOrdered(t.Context())
	f.worker.removeOrdered(t.Context())
	got := f.removals()
	if len(got) != 1 || got[0].Outcome != protocol.KeptOutcomeRemoved || got[0].KeptLease != keptLease {
		t.Errorf("%+v", got)
	}
}
