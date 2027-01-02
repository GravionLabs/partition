package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// startedRunner runs the routines on the clock of a synctest bubble, whose end
// the returned function asks for and waits for.
func startedRunner(t *testing.T, log *logBuffer, list ...routine) (r *runner, stop func()) {
	t.Helper()
	r = newRunner(list, time.Now, 30*time.Second, slog.New(slog.NewTextHandler(log, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	wait := r.start(ctx)
	return r, func() { cancel(); wait() }
}

// after lets time pass and then everything that is due happen.
func after(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestWhenARoutineIsDue(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		began time.Time
		woken bool
		want  bool
	}{
		"it never ran":               {time.Time{}, false, true},
		"its interval is not over":   {start.Add(-time.Minute + 1), false, false},
		"its interval is over":       {start.Add(-time.Minute), false, true},
		"an event woke it before it": {start, true, true},
	} {
		if got := routineDue(c.began, start, time.Minute, c.woken); got != c.want {
			t.Errorf("%s: due %t", name, got)
		}
	}
}

func TestWhenARoutineIsFailing(t *testing.T) {
	t.Parallel()
	never := time.Time{}
	for name, c := range map[string]struct {
		good  time.Time
		every time.Duration
		after time.Duration
		want  bool
	}{
		"three intervals after the start":      {never, 5 * time.Minute, 15 * time.Minute, false},
		"more than that":                       {never, 5 * time.Minute, 15*time.Minute + 1, true},
		"three intervals after a good run":     {start.Add(time.Hour), 5 * time.Minute, 75 * time.Minute, false},
		"more than that after it":              {start.Add(time.Hour), 5 * time.Minute, 75*time.Minute + 1, true},
		"a good run before the start":          {start.Add(-time.Hour), 5 * time.Minute, 15 * time.Minute, false},
		"90 s with a short interval":           {never, time.Second, 90 * time.Second, false},
		"more than 90 s with a short interval": {never, time.Second, 90*time.Second + 1, true},
	} {
		if got := routineFailing(c.good, start, start.Add(c.after), c.every); got != c.want {
			t.Errorf("%s: failing %t", name, got)
		}
	}
}

func TestARoutineRunsAtItsInterval(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		var at []time.Duration
		_, stop := startedRunner(t, &logBuffer{}, routine{name: "a", every: 5 * time.Minute, run: func(context.Context) error {
			at = append(at, time.Since(begin))
			time.Sleep(time.Minute)
			return nil
		}})
		after(12 * time.Minute)
		stop()
		if want := []time.Duration{0, 5 * time.Minute, 10 * time.Minute}; !slices.Equal(at, want) {
			t.Errorf("runs at %v, want %v", at, want)
		}
	})
}

func TestARoutineNeverOverlapsWithItself(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		running, runs := 0, 0
		r, stop := startedRunner(t, &logBuffer{}, routine{name: "a", every: time.Minute, onEvent: true, run: func(context.Context) error {
			if running++; running > 1 {
				t.Error("two runs at the same time")
			}
			time.Sleep(150 * time.Second)
			running--
			runs++
			return nil
		}})
		for range 10 {
			after(time.Minute)
			r.wake()
		}
		stop()
		if runs < 3 {
			t.Errorf("%d runs", runs)
		}
	})
}

func TestWakesDuringARunGiveOneRunAfterIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var asks, other atomic.Int32
		r, stop := startedRunner(t, &logBuffer{},
			routine{name: "asks", every: time.Hour, onEvent: true, run: func(context.Context) error {
				asks.Add(1)
				time.Sleep(10 * time.Second)
				return nil
			}},
			routine{name: "other", every: time.Hour, run: func(context.Context) error { other.Add(1); return nil }})
		defer stop()
		after(time.Second)
		for range 5 {
			r.wake()
		}
		after(0)
		if asks.Load() != 1 {
			t.Fatalf("%d runs while the first goes on", asks.Load())
		}
		after(10 * time.Minute)
		if asks.Load() != 2 || other.Load() != 1 {
			t.Errorf("%d runs of the routine that asks for wakes, %d of the other, want 2 and 1", asks.Load(), other.Load())
		}
	})
}

func TestABrokenRoutineStopsNoOther(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		run func(context.Context) error
		// runs is how often it runs in three minutes, logged what the log says.
		runs   int32
		logged string
	}{
		"hangs":  {func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, 1, ""},
		"fails":  {func(context.Context) error { return errors.New("no answer") }, 4, `msg="a routine failed" routine=broken error="no answer"`},
		"panics": {func(context.Context) error { panic("out of range") }, 4, `msg="a routine failed" routine=broken error="panic: out of range`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				log := &logBuffer{}
				var broken, good atomic.Int32
				begin := time.Now()
				r, stop := startedRunner(t, log,
					routine{name: "broken", every: time.Minute, run: func(ctx context.Context) error { broken.Add(1); return c.run(ctx) }},
					routine{name: "good", every: time.Minute, run: func(context.Context) error { good.Add(1); return nil }})
				after(3*time.Minute + time.Second)
				if broken.Load() != c.runs || good.Load() != 4 {
					t.Errorf("%d runs of the broken routine and %d of the other, want %d and 4", broken.Load(), good.Load(), c.runs)
				}
				if got := r.failing(begin, time.Now()); !slices.Equal(got, []string{"broken"}) {
					t.Errorf("failing: %v", got)
				}
				stop()
				if got := int32(strings.Count(log.String(), "a routine failed")); c.logged == "" && got != 0 ||
					c.logged != "" && (got != c.runs || !strings.Contains(log.String(), c.logged)) {
					t.Errorf("the log: %s", log)
				}
			})
		})
	}
}

func TestTheEndCancelsTheRoutinesAndWaitsForThem(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ended := make(chan string, 2)
		hang := func(name string) routine {
			return routine{name: name, every: time.Minute, run: func(ctx context.Context) error {
				<-ctx.Done()
				time.Sleep(time.Second)
				ended <- name
				return ctx.Err()
			}}
		}
		_, stop := startedRunner(t, &logBuffer{}, hang("a"), hang("b"))
		after(time.Second)
		stop()
		if len(ended) != 2 {
			t.Errorf("%d of 2 routines had ended", len(ended))
		}
	})
}

func TestARunOfMoreThanTenSecondsIsLogged(t *testing.T) {
	t.Parallel()
	for took, want := range map[time.Duration]bool{10 * time.Second: false, 11 * time.Second: true} {
		clock, log := &fakeClock{now: start}, &logBuffer{}
		r := newRunner([]routine{{name: "a", every: time.Hour, run: func(context.Context) error { clock.Advance(took); return nil }}},
			clock.Now, time.Hour, slog.New(slog.NewTextHandler(log, nil)))
		if err := r.runAllDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(log.String(), `msg="a routine was slow" routine=a duration=11s`); got != want {
			t.Errorf("%s: logged %t: %s", took, got, log)
		}
	}
}

func TestOnePassRunsTheDueRoutinesInTheirOrder(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: start}
	var ran []string
	note := func(name string, every time.Duration, onEvent bool, err error) routine {
		return routine{name: name, every: every, onEvent: onEvent, run: func(context.Context) error { ran = append(ran, name); return err }}
	}
	broken := errors.New("broken")
	r := newRunner([]routine{
		note("c", time.Minute, false, broken), note("a", time.Hour, false, nil), note("b", time.Hour, true, nil),
	}, clock.Now, time.Minute, slog.New(slog.DiscardHandler))
	for _, want := range [][]string{{"c", "a", "b"}, {"b"}, {"c", "b"}} {
		ran = nil
		err := r.runAllDue(t.Context())
		if !slices.Equal(ran, want) {
			t.Errorf("ran %v, want %v", ran, want)
		}
		if slices.Contains(want, "c") != errors.Is(err, broken) {
			t.Errorf("%v: error %v", want, err)
		}
		if len(want) == 1 {
			clock.Advance(time.Minute)
		}
	}
}
