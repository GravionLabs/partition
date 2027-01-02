// A routine is recurring work that runs beside the reaction loop (ADR 0026).
// The runner starts each in a goroutine of its own and knows none by name; the
// list is in routines.go.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// routine is one piece of recurring work. It never changes the step of an item.
type routine struct {
	// name is what the log calls it.
	name string
	// every is the time from the start of one run to the next. Three of them
	// without a good run are a failure of the dispatcher, so it is longer than
	// a run may take.
	every time.Duration
	// onEvent says whether a new event in the log starts a run before that.
	onEvent bool
	run     func(ctx context.Context) error
}

// minRoutineGrace is how long any routine may be without a good run.
const minRoutineGrace = 90 * time.Second

// routineDue says whether a routine whose last run began then, zero for none,
// runs now.
func routineDue(began, now time.Time, every time.Duration, woken bool) bool {
	return woken || began.IsZero() || now.Sub(began) >= every
}

// routineFailing says whether a routine had no good run for too long. Good is
// the end of the last one; before the first, and after a new start, the time
// counts from started.
func routineFailing(good, started, now time.Time, every time.Duration) bool {
	if good.Before(started) {
		good = started
	}
	return now.Sub(good) > max(missedPasses*every, minRoutineGrace)
}

// runningRoutine is a routine with what the runner keeps of it.
type runningRoutine struct {
	routine
	// wake holds at most one wake: those that come during a run are one.
	wake chan struct{}
	// running is held during a run.
	running sync.Mutex
	// mu guards the times and is never held during a run: began is when the
	// last run began, good when the last one without an error ended.
	mu          sync.Mutex
	began, good time.Time
}

func (s *runningRoutine) times() (began, good time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.began, s.good
}

// runner runs routines.
type runner struct {
	list []*runningRoutine
	now  func() time.Time
	// look is the longest wait before the clock is asked again.
	look time.Duration
	log  *slog.Logger
}

func newRunner(list []routine, now func() time.Time, look time.Duration, log *slog.Logger) *runner {
	r := &runner{now: now, look: look, log: log}
	for _, one := range list {
		r.list = append(r.list, &runningRoutine{routine: one, wake: make(chan struct{}, 1)})
	}
	return r
}

// start runs each routine in a goroutine of its own until ctx ends. The
// returned function waits for the end of all of them.
func (r *runner) start(ctx context.Context) (wait func()) {
	var all sync.WaitGroup
	for _, s := range r.list {
		all.Go(func() { r.follow(ctx, s) })
	}
	return all.Wait
}

// wake asks for a run of each routine that a new event wakes. It never blocks.
func (r *runner) wake() {
	for _, s := range r.list {
		if !s.onEvent {
			continue
		}
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// follow runs one routine whenever it is due or woken, until ctx ends.
func (r *runner) follow(ctx context.Context, s *runningRoutine) {
	for woken := false; ctx.Err() == nil; {
		if err := r.runDue(ctx, s, woken); err != nil && ctx.Err() == nil {
			r.log.Error("a routine failed", "routine", s.name, "error", err)
		}
		began, _ := s.times()
		timer := time.NewTimer(min(s.every-r.now().Sub(began), r.look))
		select {
		case <-ctx.Done():
		case <-s.wake:
			woken = true
		case <-timer.C:
			woken = false
		}
		timer.Stop()
	}
}

// runAllDue runs the routines that are due once, one after the other in the
// order of the list. It stands for a wake by an event too.
func (r *runner) runAllDue(ctx context.Context) error {
	var failed error
	for _, s := range r.list {
		if err := r.runDue(ctx, s, s.onEvent); err != nil {
			failed = errors.Join(failed, fmt.Errorf("routine %s: %w", s.name, err))
		}
	}
	return failed
}

// runDue runs the routine if it is due once a run that goes on has ended.
func (r *runner) runDue(ctx context.Context, s *runningRoutine, woken bool) error {
	s.running.Lock()
	defer s.running.Unlock()
	began, _ := s.times()
	begin := r.now()
	if !routineDue(began, begin, s.every, woken) {
		return nil
	}
	s.mu.Lock()
	s.began = begin
	s.mu.Unlock()
	err := caught(ctx, s.run)
	end := r.now()
	if took := end.Sub(begin); took > slowAfter {
		r.log.Warn("a routine was slow", "routine", s.name, "duration", took)
	}
	if err == nil {
		s.mu.Lock()
		s.good = end
		s.mu.Unlock()
	}
	return err
}

// caught calls run and returns a panic as an error with its stack.
func caught(ctx context.Context, run func(context.Context) error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v\n%s", v, debug.Stack())
		}
	}()
	return run(ctx)
}

// failing names the routines without a good run for too long, for a dispatcher
// that serves since started. It never waits for a run.
func (r *runner) failing(started, now time.Time) []string {
	var names []string
	for _, s := range r.list {
		if _, good := s.times(); routineFailing(good, started, now, s.every) {
			names = append(names, s.name)
		}
	}
	return names
}
