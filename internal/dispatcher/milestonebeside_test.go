package dispatcher

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// eventually waits until done says so.
func (e *releaseEnv) eventually(what string, done func() bool) {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("not after 10 s: %s", what)
		}
	}
}

func TestAHangingReadOfTheMilestonesHoldsUpNoItem(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, true)
	log := &logBuffer{}
	e.opts.Sweep, e.opts.Logger = 20*time.Millisecond, slog.New(slog.NewTextHandler(log, nil))
	e.restart()
	e.host.SetMilestones(repo, doneMilestone(3, commitA))
	var running, most, reads, ended atomic.Int32
	release := make(chan struct{})
	e.host.HoldMilestones(func(ctx context.Context) {
		reads.Add(1)
		if n := running.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer running.Add(-1)
		select {
		case <-release:
		case <-ctx.Done():
			// A read takes a moment to end after its cancel.
			time.Sleep(100 * time.Millisecond)
			ended.Add(1)
		}
	})
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); e.reactor.Run(ctx) }()
	e.eventually("the milestones are read", func() bool { return reads.Load() == 1 })

	// The read hangs, and the next one is due.
	e.clock.Advance(MilestoneEvery)
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.eventually("the item is decided", func() bool { return e.count(`SELECT count(*) FROM river_job`) == 1 })
	// Another caller waits for the read, it does not start a second one.
	other := make(chan error, 1)
	go func() { other <- e.reactor.ProcessAll(e.ctx) }()
	time.Sleep(100 * time.Millisecond)
	if reads.Load() != 1 || e.releases() != 0 {
		t.Errorf("%d reads, %d releases while the first read hangs", reads.Load(), e.releases())
	}

	release <- struct{}{}
	e.eventually("the release starts", func() bool { return e.releases() == 1 })
	e.eventually("the slow read is logged", func() bool {
		return strings.Contains(log.String(), `msg="a read of the milestones was slow" repo=`+repo+" duration=5m0s")
	})
	e.eventually("the read that was due follows", func() bool { return reads.Load() == 2 })
	release <- struct{}{}
	if err := <-other; err != nil {
		t.Error(err)
	}

	e.clock.Advance(MilestoneEvery)
	e.eventually("a third read", func() bool { return reads.Load() == 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the end of the loop does not cancel the read")
	}
	if ended.Load() != 1 {
		t.Error("the loop ended before the read of the milestones")
	}
	if most.Load() != 1 {
		t.Errorf("%d reads at the same time", most.Load())
	}
}

func TestASlowPassIsLoggedWithItsDuration(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		took   time.Duration
		logged bool
	}{"at the limit": {10 * time.Second, false}, "over it": {11 * time.Second, true}} {
		t.Run(name, func(t *testing.T) {
			e := newMilestoneEnv(t, true)
			log := &logBuffer{}
			e.opts.Logger = slog.New(slog.NewTextHandler(log, nil))
			e.restart()
			e.host.HoldMilestones(func(context.Context) { e.clock.Advance(c.took) })
			e.react()
			if got := strings.Contains(log.String(), `msg="a read of the milestones was slow"`); got != c.logged {
				t.Errorf("the read: logged %t: %s", got, log.String())
			}
			if strings.Contains(log.String(), "a pass of the reaction loop was slow") {
				t.Errorf("the pass counts the read: %s", log.String())
			}
			e.host.HoldMilestones(nil)
			if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			e.reactor.fault = func(context.Context, store.Tx) error {
				once.Do(func() { e.clock.Advance(c.took) })
				return nil
			}
			e.react()
			if got := strings.Contains(log.String(), `msg="a pass of the reaction loop was slow" duration=11s`); got != c.logged {
				t.Errorf("the pass: logged %t: %s", got, log.String())
			}
		})
	}
}
