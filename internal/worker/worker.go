package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Options configure a Worker.
type Options struct {
	// Dispatcher is the https URL of the dispatcher.
	Dispatcher string
	// Token is the worker token, see ReadToken.
	Token string
	// Config is a loaded configuration, see LoadConfig.
	Config Config
	// Logger receives the log of the worker; nil discards it.
	Logger *slog.Logger
}

// timing holds the intervals of a worker; tests shorten them.
type timing struct {
	// heartbeat is the interval between the heartbeats of a lease.
	heartbeat time.Duration
	// leaseTimeout is how long a lease holds without an answered heartbeat.
	// It leaves killAfter before the dispatcher's two minutes end.
	leaseTimeout time.Duration
	// killAfter is the time between SIGTERM and SIGKILL.
	killAfter time.Duration
	// pull is the wait after a pull without a job.
	pull time.Duration
	// retry is the wait before a message is sent again.
	retry time.Duration
	// quota is the interval between the readings of the quota during a
	// session, quotaTimeout bounds each.
	quota        time.Duration
	quotaTimeout time.Duration
}

var defaultTiming = timing{
	heartbeat:    30 * time.Second,
	leaseTimeout: 90 * time.Second,
	killAfter:    30 * time.Second,
	pull:         10 * time.Second,
	retry:        5 * time.Second,
	quota:        5 * time.Minute,
	quotaTimeout: 5 * time.Second,
}

// Worker pulls and runs jobs.
type Worker struct {
	config Config
	client *client
	log    *slog.Logger
	repos  *repositories
	limits limits
	// pulling is held during a pull. A session that met the limit waits for it
	// before it marks the account and reports, so no pull that still calls the
	// account available can take the job its result frees.
	pulling sync.Mutex
	timing  timing
}

// New returns a worker. It contacts nobody until Run.
func New(opts Options) (*Worker, error) {
	c, err := newClient(opts.Dispatcher, opts.Token, opts.Config.Fingerprint)
	if err != nil {
		return nil, err
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// The name of the token replaces this once the worker is registered.
	log = logs.Context(log, slog.String("worker", opts.Config.Name))
	return &Worker{
		config: opts.Config, client: c, log: log, timing: defaultTiming,
		repos: &repositories{
			pattern: opts.Config.Repositories, worktreeDir: opts.Config.WorktreeDir,
			git: "git", gh: "gh", timeout: 2 * time.Minute, clone: 10 * time.Minute, log: log,
		},
	}, nil
}

func (w *Worker) harness(name string) (Harness, bool) {
	for _, h := range w.config.Harnesses {
		if h.Harness == name {
			return h, true
		}
	}
	return Harness{}, false
}

// Run registers the worker and pulls jobs until ctx ends. Then it pulls no
// more, gives the running sessions the grace time of the configuration, or
// until now is closed, stops the rest and returns.
func (w *Worker) Run(ctx context.Context, now <-chan struct{}) error {
	if err := w.register(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	sessions, stopSessions := context.WithCancelCause(context.Background())
	defer stopSessions(nil)

	var running sync.WaitGroup
	running.Go(func() { w.repos.sweep(sessions) })

	finished := make(chan struct{}, w.config.Slots)
	busy := 0
	var failure error
	for failure == nil && ctx.Err() == nil {
		var wait <-chan time.Time
		if busy < w.config.Slots {
			job, err := w.pull(w.config.Slots - busy)
			switch {
			case hasStatus(err, http.StatusUnauthorized):
				failure = fmt.Errorf("pull: %w", err)
				continue
			case err != nil:
				w.log.Warn("pull failed", "error", err)
			case job != nil:
				w.jobLog(*job).Info("job leased", "job", job.JobID, "repo", job.Session.Repo, "item", job.Session.Item, "role", job.Session.Role)
				busy++
				running.Go(func() {
					defer func() { finished <- struct{}{} }()
					w.runJob(sessions, *job)
				})
				continue
			}
			wait = time.After(w.timing.pull)
		}
		select {
		case <-ctx.Done():
		case <-finished:
			busy--
		case <-wait:
		}
	}

	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	grace := time.Duration(w.config.Grace)
	if busy > 0 {
		w.log.Info("waiting for the running sessions", "grace", grace)
	}
	select {
	case <-done:
	case <-now:
	case <-time.After(grace):
	}
	stopSessions(errShutdown)
	<-done
	return failure
}

// register announces the worker, again while the dispatcher cannot be
// reached. A refusal is an error.
func (w *Worker) register(ctx context.Context) error {
	req := &protocol.RegisterRequest{
		Header: header, Name: w.config.Name, Tags: w.config.Tags, Slots: w.config.Slots,
	}
	for _, h := range w.config.Harnesses {
		req.Harnesses = append(req.Harnesses, protocol.Harness{Harness: h.Harness, Accounts: h.Accounts})
	}
	for {
		var resp protocol.RegisterResponse
		err := w.client.call(ctx, protocol.PathRegister, req, &resp)
		var status *statusError
		switch {
		case err == nil && resp.Accepted:
			// Nothing else runs yet. The dispatcher names the worker of the
			// token, and the viewer finds it by that name.
			w.log = logs.Context(w.log, slog.String("worker", resp.Worker))
			w.repos.log = w.log
			w.log.Info("registered", "user", resp.User, "worker", resp.Worker)
			return nil
		case err == nil:
			return fmt.Errorf("the dispatcher refused the worker: %s", resp.Reason)
		case errors.As(err, &status) && status.status < http.StatusInternalServerError:
			return fmt.Errorf("register: %w", err)
		}
		w.log.Warn("register failed, tried again", "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(w.timing.pull):
		}
	}
}

// pull asks for one job. It is not cut off when the worker stops: a lease the
// dispatcher gave out would be left to expire.
func (w *Worker) pull(free int) (*protocol.Job, error) {
	w.pulling.Lock()
	defer w.pulling.Unlock()
	var resp protocol.PullResponse
	err := w.client.call(context.Background(), protocol.PathPull, &protocol.PullRequest{
		Header: header, FreeSlots: free, Accounts: w.limits.accounts(w.config.Harnesses, time.Now()),
	}, &resp)
	if err != nil {
		return nil, err
	}
	return resp.Job, nil
}

// limits remembers per harness when its account's limit ends, from the limit
// messages of its sessions. An account nothing is known of is available.
type limits struct {
	mu     sync.Mutex
	resets map[string]time.Time
}

// set marks the account of h as at its limit until resetsAt, or longer when a
// later time is known. A session that succeeds does not lift the mark: it may
// have begun before the limit.
func (l *limits) set(h Harness, resetsAt time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.resets == nil {
		l.resets = map[string]time.Time{}
	}
	if resetsAt.After(l.resets[h.Harness]) {
		l.resets[h.Harness] = resetsAt
	}
}

func (l *limits) accounts(harnesses []Harness, now time.Time) []protocol.Account {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []protocol.Account{}
	for _, h := range harnesses {
		for _, name := range h.Accounts {
			account := protocol.Account{Harness: h.Harness, Account: name}
			if reset, ok := l.resets[h.Harness]; ok && reset.After(now) {
				account.AtLimit, account.ResetsAt = true, &reset
			}
			out = append(out, account)
		}
	}
	return out
}
