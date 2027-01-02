package dispatcher

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

// The parts together: the store, its one LISTEN, the loop and the runner. The
// sweep is an hour, so only the notification wakes them.
func TestAHangingRoutineHoldsUpNoItem(t *testing.T) {
	t.Parallel()
	e := newMilestoneEnv(t, false)
	e.opts.Sweep = time.Hour
	e.restart()
	var hangs, ended atomic.Bool
	var woken atomic.Int32
	e.reactor.runner = newRunner([]routine{
		{name: "hangs", every: time.Hour, run: func(ctx context.Context) error {
			hangs.Store(true)
			<-ctx.Done()
			ended.Store(true)
			return ctx.Err()
		}},
		{name: "woken", every: time.Hour, onEvent: true, run: func(context.Context) error { woken.Add(1); return nil }},
	}, e.clock.Now, time.Hour, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); e.reactor.Run(ctx) }()
	// The first run, and the one after the start of the LISTEN.
	e.eventually("the routines run", func() bool { return hangs.Load() && woken.Load() == 2 })

	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.eventually("the item is decided", func() bool { return e.count(`SELECT count(*) FROM river_job`) == 1 })
	e.eventually("the event wakes the routine", func() bool { return woken.Load() > 2 })

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop does not end")
	}
	if !ended.Load() {
		t.Error("the loop ended before its routine")
	}
}
