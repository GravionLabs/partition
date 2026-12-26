package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// exchangeRun is a running worker that can be asked for the exchange.
type exchangeRun struct {
	*fixture
	requests     chan os.Signal
	checks       atomic.Int32
	execs        atomic.Int32
	refuse       atomic.Bool
	stop         context.CancelFunc
	now          chan struct{}
	done         chan error
	registration atomic.Int32
}

// startExchange runs a worker with one session; change may set its
// configuration before the start.
func startExchange(t *testing.T, change ...func(*Config)) *exchangeRun {
	t.Helper()
	f := newFixture(t)
	r := &exchangeRun{fixture: f, requests: make(chan os.Signal, 1), now: make(chan struct{}), done: make(chan error, 1)}
	ctx, stop := context.WithCancel(context.Background())
	r.stop = stop
	// The grace time must not end what an exchange waits for.
	f.worker.config.Grace = Duration(time.Millisecond)
	// The one session leaves a slot free: without the request the worker pulls.
	f.worker.config.Slots = 2
	for _, c := range change {
		c(&f.worker.config)
	}
	f.worker.registered = func() error { r.registration.Add(1); return nil }
	f.worker.exchange = Exchange{
		Requests: r.requests,
		Check: func(context.Context) (string, error) {
			r.checks.Add(1)
			if r.refuse.Load() {
				return "", errors.New("the configuration is refused")
			}
			return "2.0.0", nil
		},
		// The real one does not return; the test ends the worker instead.
		Exec: func(ctx context.Context, _ []string) error {
			r.execs.Add(1)
			stop()
			return ctx.Err()
		},
	}
	first := job("release")
	f.dispatcher.jobs = []protocol.Job{first}
	go func() { r.done <- f.worker.Run(ctx, r.now) }()
	t.Cleanup(func() {
		stop()
		r.release()
	})
	waitFor(t, "session", func() bool { return len(r.sessions()) == 1 })
	return r
}

func (r *exchangeRun) sessions() []string {
	found, _ := filepath.Glob(filepath.Join(r.trace, "running-*"))
	return found
}

func (r *exchangeRun) release() {
	for _, s := range r.sessions() {
		name := strings.TrimPrefix(filepath.Base(s), "running-")
		_ = os.WriteFile(filepath.Join(r.trace, "go-"+name), nil, 0o600)
	}
}

func (r *exchangeRun) ask() {
	r.t.Helper()
	r.requests <- syscall.SIGUSR1
	waitFor(r.t, "request taken", func() bool { return r.logged("exchange asked for") })
}

func (r *exchangeRun) logged(text string) bool {
	r.logsMu.Lock()
	defer r.logsMu.Unlock()
	return strings.Contains(r.logs.String(), text)
}

func (r *exchangeRun) count() (pulls, heartbeats int) {
	r.dispatcher.snapshot(func() { pulls, heartbeats = len(r.dispatcher.pulls), len(r.dispatcher.heartbeats) })
	return pulls, heartbeats
}

func (r *exchangeRun) wait() {
	r.t.Helper()
	select {
	case err := <-r.done:
		if err != nil {
			r.t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		r.t.Fatal("the worker did not end")
	}
}

func TestExchangeWaitsForTheSessions(t *testing.T) {
	r := startExchange(t)
	r.ask()
	pulls, heartbeats := r.count()
	waitFor(t, "heartbeats while it waits", func() bool { _, h := r.count(); return h >= heartbeats+5 })
	if after, _ := r.count(); after != pulls || r.checks.Load() != 0 {
		t.Errorf("%d pulls more, %d checks while a session runs", after-pulls, r.checks.Load())
	}
	r.release()
	r.wait()
	if got := r.result(); got.Outcome != protocol.OutcomeSucceeded {
		t.Errorf("result %+v", got)
	}
	if r.checks.Load() != 1 || r.execs.Load() != 1 || r.registration.Load() != 1 {
		t.Errorf("%d checks, %d execs, %d registrations", r.checks.Load(), r.execs.Load(), r.registration.Load())
	}
}

func TestExchangeThatFailsPullsAgain(t *testing.T) {
	r := startExchange(t)
	r.refuse.Store(true)
	r.ask()
	r.release()
	waitFor(t, "reason", func() bool { return r.logged("the configuration is refused") })
	pulls, _ := r.count()
	waitFor(t, "pulls", func() bool { after, _ := r.count(); return after > pulls+1 })
	r.dispatcher.snapshot(func() {
		next := job("ok")
		next.JobID, next.LeaseID = "job-18", "lease-32"
		r.dispatcher.jobs = []protocol.Job{next}
	})
	waitFor(t, "second result", func() bool {
		var n int
		r.dispatcher.snapshot(func() { n = len(r.dispatcher.results) })
		return n == 2
	})
	if r.execs.Load() != 0 {
		t.Error("exchanged though the check failed")
	}
}

func TestStopWhileItWaitsForTheExchange(t *testing.T) {
	for name, second := range map[string]bool{"grace": false, "second signal": true} {
		t.Run(name, func(t *testing.T) {
			r := startExchange(t, func(c *Config) {
				if second {
					c.Grace = Duration(time.Minute)
				}
			})
			r.ask()
			r.stop()
			if second {
				close(r.now)
			}
			r.wait()
			if got := r.result(); got.Outcome != protocol.OutcomeCancelled {
				t.Errorf("result %+v", got)
			}
			if r.checks.Load() != 0 || r.execs.Load() != 0 {
				t.Error("exchanged though the worker was stopped")
			}
		})
	}
}
