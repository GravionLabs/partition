package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// keep runs a session that leaves an unpushed commit and a file of 1000 bytes,
// so its worktree is kept, and returns the path of that worktree.
func (f *fixture) keepWorktree() string {
	f.t.Helper()
	f.run(job("commit"))
	found := f.worktrees()
	if len(found) != 1 {
		f.t.Fatalf("worktrees %v, want one kept", found)
	}
	f.dispatcher.snapshot(func() { f.dispatcher.results = nil })
	return found[0]
}

// running starts the worker and returns how to end it.
func (f *fixture) running() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	now := make(chan struct{})
	close(now)
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, now) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			f.t.Error(err)
		}
	}
	f.t.Cleanup(stop)
	return stop
}

// reported returns the figures of the last registration; ok is false when it
// named none.
func (f *fixture) reported() (worktrees int, bytes int64, ok bool) {
	f.dispatcher.snapshot(func() {
		if n := len(f.dispatcher.registrations); n > 0 {
			last := f.dispatcher.registrations[n-1]
			if (last.KeptWorktrees == nil) != (last.KeptBytes == nil) {
				f.t.Errorf("one figure without the other: %+v", last)
			}
			if last.KeptWorktrees != nil {
				worktrees, bytes, ok = *last.KeptWorktrees, *last.KeptBytes, true
			}
		}
	})
	return worktrees, bytes, ok
}

func (f *fixture) registrations() (n int) {
	f.dispatcher.snapshot(func() { n = len(f.dispatcher.registrations) })
	return n
}

func (f *fixture) waitForKept(want int) {
	f.t.Helper()
	waitFor(f.t, "report of the kept worktrees", func() bool {
		n, _, ok := f.reported()
		return ok && n == want
	})
}

func TestTheWorkerReportsItsKeptWorktreesAfterItsStart(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	if err := os.WriteFile(filepath.Join(path, "left"), make([]byte, 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	want := size(context.Background(), path)
	if want < 1000 {
		t.Fatalf("size %d", want)
	}
	f.running()
	f.waitForKept(1)
	if _, bytes, _ := f.reported(); bytes != want {
		t.Errorf("%d bytes, want %d", bytes, want)
	}
	f.dispatcher.snapshot(func() {
		if first := f.dispatcher.registrations[0]; first.KeptWorktrees != nil || first.KeptBytes != nil {
			t.Errorf("the registration before the count names figures: %+v", first)
		}
	})
}

func TestARegistrationNamesTheJobAndLeaseOfEachKeptWorktree(t *testing.T) {
	f := newFixture(t)
	path := f.keepWorktree()
	j := job("commit")
	if filepath.Base(path) != worktreePrefix+j.JobID+"-"+j.LeaseID {
		t.Fatalf("worktree %s", path)
	}
	f.running()
	f.waitForKept(1)
	want := []protocol.KeptLease{{Job: j.JobID, Lease: j.LeaseID}}
	f.dispatcher.snapshot(func() {
		last := f.dispatcher.registrations[len(f.dispatcher.registrations)-1]
		if !slices.Equal(last.Kept, want) {
			t.Errorf("kept %v, want %v", last.Kept, want)
		}
	})
}

func TestAnotherWorktreeOfTheSameFiguresIsAChange(t *testing.T) {
	k := newKeptReport()
	of := func(lease string) *keptFigures {
		return &keptFigures{worktrees: 1, bytes: 5, leases: []protocol.KeptLease{{Job: "job-1", Lease: lease}}}
	}
	if !k.take(of("lease-1")) || k.take(of("lease-1")) || !k.take(of("lease-2")) {
		t.Error("a change of the list alone is not seen")
	}
}

func TestAWorkerWithoutKeptWorktreesReportsZero(t *testing.T) {
	f := newFixture(t)
	f.running()
	f.waitForKept(0)
}

func TestACleanupAndANewCountRegisterAgain(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.recount = 20 * time.Millisecond
	f.dispatcher.jobs = []protocol.Job{job("commit")}
	f.running()
	// The cleanup of the session keeps its worktree.
	f.waitForKept(1)
	before := f.registrations()
	// Counts that find the same say nothing.
	time.Sleep(200 * time.Millisecond)
	if n := f.registrations(); n != before {
		t.Errorf("%d registrations, want %d without a change", n, before)
	}
	// A person removes it; the next count sees that.
	if err := os.RemoveAll(f.worktrees()[0]); err != nil {
		t.Fatal(err)
	}
	f.waitForKept(0)
}

func TestACleanupRegistersAgainWithoutAWaitForTheNextCount(t *testing.T) {
	f := newFixture(t)
	f.running()
	f.waitForKept(0)
	f.dispatcher.snapshot(func() { f.dispatcher.jobs = []protocol.Job{job("commit")} })
	f.waitForKept(1)
}

func TestTheWorktreeOfARunningSessionIsNotCounted(t *testing.T) {
	f := newFixture(t)
	j := job("release")
	tree, err := f.worker.repos.prepare(context.Background(), j, f.worker.inForce().places)
	if err != nil {
		t.Fatal(err)
	}
	// A kept branch of its name lists it beside what is kept.
	git(t, f.clone, "update-ref", "refs/heads/"+keptPrefix+j.JobID+"-"+j.LeaseID, "HEAD")
	found, err := f.worker.countKept(context.Background())
	if err != nil || !found.equal(keptFigures{}) {
		t.Errorf("%+v, %v, want nothing kept", found, err)
	}
	f.worker.repos.remove(context.Background(), tree)
}

func TestAWorktreeThatDisappearsWhileItIsMeasuredIsLeftOut(t *testing.T) {
	f := newFixture(t)
	f.keepWorktree()
	f.worker.measure = func(_ context.Context, path string) int64 {
		if err := os.RemoveAll(path); err != nil {
			t.Error(err)
		}
		return 5
	}
	found, err := f.worker.countKept(context.Background())
	if err != nil || !found.equal(keptFigures{}) {
		t.Errorf("%+v, %v, want nothing and no error", found, err)
	}
}

func TestAFailedCountIsLoggedAndSendsNeitherFigure(t *testing.T) {
	f := newFixture(t)
	f.keepWorktree()
	f.worker.timing.recount = 20 * time.Millisecond
	f.running()
	f.waitForKept(1)
	// Git cannot read a clone with a broken config.
	if err := os.WriteFile(filepath.Join(f.clone, ".git", "config"), []byte("["), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "registration without figures", func() bool {
		_, _, ok := f.reported()
		return !ok
	})
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	if !strings.Contains(f.logs.String(), "kept worktrees not counted") {
		t.Error("the failure is not logged")
	}
}

func TestASlowCountHoldsUpNoPullNoHeartbeatAndNoPreparation(t *testing.T) {
	f := newFixture(t)
	f.keepWorktree()
	measuring := make(chan struct{}, 1)
	f.worker.measure = func(ctx context.Context, _ string) int64 {
		signalOn(measuring)
		<-ctx.Done()
		return 0
	}
	stop := f.running()
	<-measuring
	var beats int
	f.dispatcher.snapshot(func() {
		beats = len(f.dispatcher.heartbeats)
		next := job("slow")
		next.JobID, next.LeaseID, next.Session.Ref = "job-18", "lease-32", "feat/other"
		f.dispatcher.jobs = []protocol.Job{next}
	})
	waitFor(t, "result beside the count", func() bool {
		var n, after int
		f.dispatcher.snapshot(func() { n, after = len(f.dispatcher.results), len(f.dispatcher.heartbeats) })
		return n == 1 && after > beats
	})
	if got := f.result().Outcome; got != protocol.OutcomeSucceeded {
		t.Errorf("outcome %q", got)
	}
	// The count still runs and ends with the worker.
	stop()
}

func TestTheExchangeEndsTheCountFirstAndAFailedOneCountsAgain(t *testing.T) {
	f := newFixture(t)
	f.keepWorktree()
	var counting, atExec, execs atomic.Int32
	measuring := make(chan struct{}, 1)
	f.worker.measure = func(ctx context.Context, _ string) int64 {
		counting.Add(1)
		defer counting.Add(-1)
		signalOn(measuring)
		<-ctx.Done()
		// Long enough to be seen by an exchange that does not wait.
		time.Sleep(50 * time.Millisecond)
		return 0
	}
	requests := make(chan os.Signal, 1)
	f.worker.exchange = Exchange{
		Requests: requests,
		Check:    func(context.Context) (string, error) { return "2.0.0", nil },
		// It does not exchange: the worker goes on.
		Exec: func(context.Context, []string) error {
			atExec.Add(counting.Load())
			execs.Add(1)
			return errors.New("not exchanged")
		},
	}
	f.running()
	<-measuring
	requests <- os.Interrupt
	waitFor(t, "exchange", func() bool { return execs.Load() == 1 })
	if n := atExec.Load(); n != 0 {
		t.Errorf("%d counts run at the exchange", n)
	}
	select {
	case <-measuring:
	case <-time.After(10 * time.Second):
		t.Fatal("no count after the failed exchange")
	}
}

func TestAChangeOfThePathsAsksForACountAtTheNewOnes(t *testing.T) {
	f := newFixture(t)
	f.keepWorktree()
	// The paths of the file lead elsewhere; those in force are the fixture's.
	held := f.worker.config.fromFile()
	f.worker.config.Repositories = filepath.Join(t.TempDir(), "{owner}", "{repo}")
	f.worker.settings.current = &held
	found, err := f.worker.countKept(context.Background())
	if err != nil || found.worktrees != 1 {
		t.Errorf("%+v, %v, want the worktree at the paths in force", found, err)
	}

	select {
	case <-f.worker.kept.again:
	default:
	}
	f.worker.config.Root = t.TempDir()
	if in := f.apply(1, protocol.WorkerValues{Repositories: ptr("{owner}/{repo}")}); in.places.same(held.places) {
		t.Fatalf("the paths were not taken: %+v", in)
	}
	select {
	case <-f.worker.kept.again:
	default:
		t.Error("no count asked for after the change of the paths")
	}
}

func TestARegistrationNamesNoMoreKeptWorktreesThanItMay(t *testing.T) {
	var f keptFigures
	for range protocol.MaxKeptReported + 1 {
		f.add("job-1-lease-2", 1)
	}
	if f.worktrees != protocol.MaxKeptReported+1 || f.bytes != int64(f.worktrees) || len(f.leases) != protocol.MaxKeptReported {
		t.Fatalf("%d worktrees, %d bytes, %d named", f.worktrees, f.bytes, len(f.leases))
	}
	req := &protocol.RegisterRequest{
		Header: protocol.Header{ProtocolVersion: protocol.Version}, Name: "w", Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"a"}}}, Slots: 1, Kept: f.leases,
	}
	if _, err := protocol.Encode(req); err != nil {
		t.Errorf("the schema refuses as many as the worker names: %v", err)
	}
	req.Kept = append(req.Kept, f.leases[0])
	if _, err := protocol.Encode(req); err == nil {
		t.Error("the schema takes more")
	}
}
