package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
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
	// Version is that of the running binary, sent with register. One that is
	// not protocol.ValidVersion is left out.
	Version string
	// Logger receives the log of the worker; nil discards it.
	Logger *slog.Logger
	// Registered, when set, runs once the worker is registered; its error
	// ends Run.
	Registered func() error
	// Exchange lets the worker exchange itself for the installed binary; the
	// zero value does not.
	Exchange Exchange
}

// Exchange is how a worker goes on as the installed binary.
type Exchange struct {
	// Requests asks for the exchange.
	Requests <-chan os.Signal
	// Check tries the installed binary and returns its version.
	Check func(context.Context) (string, error)
	// Exec replaces the process. It returns only when it did not.
	Exec func(context.Context) error
	// Waiting, when set, gets the number of sessions the exchange waits for.
	Waiting func(sessions int)
	// Failed, when set, gets why the worker goes on as before.
	Failed func(error)
}

// timing holds the intervals of a worker; tests shorten them.
type timing struct {
	// heartbeat is the interval between the heartbeats of a lease.
	heartbeat time.Duration
	// leaseTimeout is how long a session is kept without an answered
	// heartbeat (ADR 0004). It outlasts the dispatcher's two minutes, so that a
	// session survives an outage of the dispatcher.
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
	// recount is how often the kept worktrees are counted without a cleanup, so
	// that one a person removed leaves the report; 0 is never.
	recount time.Duration
}

var defaultTiming = timing{
	heartbeat:    30 * time.Second,
	leaseTimeout: 15 * time.Minute,
	killAfter:    30 * time.Second,
	pull:         10 * time.Second,
	retry:        5 * time.Second,
	quota:        5 * time.Minute,
	quotaTimeout: 5 * time.Second,
	recount:      15 * time.Minute,
}

// Worker pulls and runs jobs.
type Worker struct {
	// agents are the coding agents by the name of their harness.
	agents map[string]codingAgent

	config     Config
	version    string
	registered func() error
	exchange   Exchange
	client     *client
	log        *slog.Logger
	settings   *settings
	repos      *repositories
	limits     limits
	// runID tells this run of the worker from others in the marks of its
	// sessions; processes and readProcess read those of the machine.
	runID       string
	processes   func() ([]process, error)
	readProcess func(int) (process, bool)
	// kept is the count of the kept worktrees, and measure the size of one.
	kept    *keptReport
	measure func(context.Context, string) int64
	// pulling is held during a pull. A session that met the limit waits for it
	// before it marks the account and reports, so no pull that still calls the
	// account available can take the job its result frees.
	pulling sync.Mutex
	// ignored logs once that the dispatcher does not filter by repository.
	ignored sync.Once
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
		config: opts.Config, version: opts.Version, client: c, log: log, timing: defaultTiming,
		registered: opts.Registered, exchange: opts.Exchange, settings: newSettings(),
		kept: newKeptReport(), measure: size,
		agents: codingAgents,
		runID:  newWorkerRun(), processes: listProcesses, readProcess: readProcess,
		repos: &repositories{
			git: "git", gh: "gh", docker: dockerCommand,
			worker: workerID(opts.Dispatcher, "", opts.Config.Name), timeout: gitTimeout, clone: 10 * time.Minute, log: log,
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
// more, gives each running session the grace time it started with, or until
// now is closed, stops the rest and returns. The settings the dispatcher sends
// hold from the next session on, and the worker registers again after a change.
// It counts its kept worktrees beside all that and registers again when their
// number or size changed.
//
// On a request for the exchange it pulls no more, waits for its sessions, each
// at most its time limit, tries the installed binary and replaces itself with
// it. When that fails it pulls jobs again.
func (w *Worker) Run(ctx context.Context, now <-chan struct{}) error {
	w.logInherited()
	if err := w.register(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if w.registered != nil {
		if err := w.registered(); err != nil {
			return err
		}
	}
	sessions, stopSessions := context.WithCancelCause(context.Background())
	defer stopSessions(nil)

	var running sync.WaitGroup
	// swept is closed when the cleanup at the start has ended: an exchange
	// must not leave its git behind.
	swept := make(chan struct{})
	start := w.inForce().places
	running.Go(func() {
		defer close(swept)
		// Processes first: they may hold the worktrees and start containers.
		w.sweepProcesses(start)
		w.repos.sweep(sessions, start)
		w.logLeft(sessions, start, true)
	})
	announcing, stopAnnouncing := context.WithCancel(ctx)
	var announcer sync.WaitGroup
	announcer.Go(func() { w.announce(announcing, start) })
	defer func() {
		stopAnnouncing()
		announcer.Wait()
	}()
	stopCounting := w.startCounting(ctx, swept)
	defer func() { stopCounting() }()

	// ended takes the sessions that ended. A session never waits there, however
	// the number of slots changes.
	ended := &endings{signal: make(chan struct{}, 1)}
	// live holds the running sessions by their number.
	live := map[int]session{}
	number := 0
	// sessions per repository, in lower case, for the shares.
	perRepo := map[string]int{}
	var failure error
	// exchanging is true from the request for the exchange until it failed.
	exchanging := false
	asked := func() {
		if !exchanging {
			exchanging = true
			w.log.Info("exchange asked for, no more jobs are pulled", "sessions", len(live))
		}
		w.waiting(len(live))
	}
	for failure == nil && ctx.Err() == nil {
		select {
		case <-w.exchange.Requests:
			asked()
		default:
		}
		if exchanging && len(live) == 0 && isClosed(swept) {
			// The binary that follows must not inherit a count that runs.
			stopCounting()
			w.replace(ctx)
			stopCounting = w.startCounting(ctx, swept)
			exchanging = false
			continue
		}
		var wait <-chan time.Time
		if before := w.inForce(); !exchanging && len(live) < before.slots {
			job, err := w.pullShared(ctx, before, before.slots-len(live), perRepo)
			switch {
			case hasStatus(err, http.StatusUnauthorized):
				failure = fmt.Errorf("pull: %w", err)
				continue
			case err != nil:
				w.log.Warn("pull failed", "error", err)
			case job != nil:
				w.jobLog(*job).Info("job leased", "job", job.JobID, "repo", job.Session.Repo, "item", job.Session.Item, "role", job.Session.Role)
				// What holds now holds for the whole session.
				in := w.inForce()
				repo := strings.ToLower(job.Session.Repo)
				perRepo[repo]++
				number++
				id := number
				one, stop := context.WithCancelCause(sessions)
				live[id] = session{repo: repo, grace: in.grace, stop: stop}
				running.Go(func() {
					defer ended.add(id)
					w.runJob(one, *job, in)
				})
				continue
			}
			wait = time.After(w.timing.pull)
		}
		var cleaned <-chan struct{}
		if exchanging && len(live) == 0 {
			cleaned = swept
		}
		select {
		case <-ctx.Done():
		case <-w.exchange.Requests:
			asked()
		case <-ended.signal:
			for _, id := range ended.take() {
				perRepo[live[id].repo]--
				live[id].stop(nil)
				delete(live, id)
			}
			if exchanging {
				w.waiting(len(live))
			}
		case <-w.settings.wake:
		case <-wait:
		case <-cleaned:
		}
	}

	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	grace := time.Duration(0)
	for _, s := range live {
		grace = max(grace, s.grace)
		timer := time.AfterFunc(s.grace, func() { s.stop(errShutdown) })
		defer timer.Stop()
	}
	if len(live) == 0 {
		grace = w.inForce().grace
	} else {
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

// session is one that runs.
type session struct {
	repo  string
	grace time.Duration
	stop  context.CancelCauseFunc
}

// endings collects the numbers of the sessions that ended.
type endings struct {
	mu     sync.Mutex
	ids    []int
	signal chan struct{}
}

func (e *endings) add(id int) {
	e.mu.Lock()
	e.ids = append(e.ids, id)
	e.mu.Unlock()
	signalOn(e.signal)
}

func (e *endings) take() []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := e.ids
	e.ids = nil
	return ids
}

// replace exchanges the process for the installed binary. It returns when the
// worker goes on as it is, or stops.
func (w *Worker) replace(ctx context.Context) {
	version, err := w.exchange.Check(ctx)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		w.log.Info("exchanging for the installed binary", "version", version)
		err = w.exchange.Exec(ctx)
	}
	if err != nil && ctx.Err() == nil {
		w.log.Error("not exchanged, the worker goes on as before", "version", w.version, "error", err)
		if w.exchange.Failed != nil {
			w.exchange.Failed(err)
		}
	}
}

func (w *Worker) waiting(sessions int) {
	if w.exchange.Waiting != nil {
		w.exchange.Waiting(sessions)
	}
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// registration is the message that says what holds.
func (w *Worker) registration() *protocol.RegisterRequest {
	in := w.inForce()
	req := &protocol.RegisterRequest{
		Header: header, Name: w.config.Name, Tags: w.config.Tags, Slots: in.slots,
		Revision: &in.revision, Refused: in.refused,
	}
	if m := w.config.MaxSlots; m != nil {
		req.MaxSlots = *m
	}
	if protocol.ValidVersion(w.version) {
		req.Version = w.version
	}
	if k := w.kept.figures(); k != nil {
		req.KeptWorktrees, req.KeptBytes, req.Kept = &k.worktrees, &k.bytes, k.leases
	}
	for _, h := range w.config.Harnesses {
		req.Harnesses = append(req.Harnesses, protocol.Harness{Harness: h.Harness, Accounts: h.Accounts})
	}
	return req
}

// register announces the worker, again while the dispatcher cannot be
// reached. A refusal is an error.
func (w *Worker) register(ctx context.Context) error {
	for {
		var resp protocol.RegisterResponse
		answered := w.asking()
		err := w.client.call(ctx, protocol.PathRegister, w.registration(), &resp)
		var status *statusError
		switch {
		case err == nil && resp.Accepted:
			// Nothing else runs yet. The dispatcher names the worker of the
			// token, and the viewer finds it by that name.
			w.log = logs.Context(w.log, slog.String("worker", resp.Worker))
			w.repos.log = w.log
			w.repos.worker = workerID(w.client.base, resp.User, resp.Worker)
			w.log.Info("registered", "user", resp.User, "worker", resp.Worker)
			answered(resp.Settings)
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

// registerAgain says once what holds after a change. The leases stay.
func (w *Worker) registerAgain(ctx context.Context) error {
	var resp protocol.RegisterResponse
	answered := w.asking()
	if err := w.client.call(ctx, protocol.PathRegister, w.registration(), &resp); err != nil {
		return err
	}
	if !resp.Accepted {
		return fmt.Errorf("the dispatcher refused the worker: %s", resp.Reason)
	}
	answered(resp.Settings)
	return nil
}

// pullShared asks for one job as the shares of in say: first for the
// repositories whose share is not used up, then, when a slot may go to any
// repository, once more for every one. When other settings came with the first
// answer, it does not ask again: the caller decides anew with them. free are
// the free slots of in, running counts the sessions per repository in lower
// case.
func (w *Worker) pullShared(ctx context.Context, in inForce, free int, running map[string]int) (*protocol.Job, error) {
	if len(in.shares) == 0 {
		return w.pull(free)
	}
	var repos []string
	// unshared is how many slots without a share are free; slots in use beyond
	// the shares take them.
	unshared, over := in.slots, 0
	for _, n := range running {
		over += n
	}
	for _, s := range in.shares {
		used := running[strings.ToLower(s.Repo)]
		if used < s.Slots {
			repos = append(repos, s.Repo)
		}
		unshared -= s.Slots
		over -= min(used, s.Slots)
	}
	unshared -= over
	lend := in.lend
	// Without lending, the shares are kept by what is not asked for: with a
	// slot without a share free, one pull for every repository is enough.
	if len(repos) == 0 || (!lend && unshared > 0) {
		return w.pull(free)
	}
	job, err := w.pull(free, repos...)
	// The answer may have brought new settings, which also wakes the caller.
	if err != nil || job != nil || !lend || ctx.Err() != nil || w.inForce().revision != in.revision {
		return job, err
	}
	return w.pull(free)
}

// pull asks for one job, of repos only when any are given. It is not cut off when the worker stops: a lease the
// dispatcher gave out would be left to expire.
func (w *Worker) pull(free int, repos ...string) (*protocol.Job, error) {
	w.pulling.Lock()
	defer w.pulling.Unlock()
	var resp protocol.PullResponse
	answered := w.asking()
	err := w.client.call(context.Background(), protocol.PathPull, &protocol.PullRequest{
		Header: header, FreeSlots: free, Accounts: w.limits.accounts(w.config.Harnesses, time.Now()),
		Repos: repos,
	}, &resp)
	if err != nil {
		return nil, err
	}
	answered(resp.Settings)
	// An older dispatcher ignores repos. Its job is leased, so it runs.
	if job := resp.Job; job != nil && len(repos) > 0 &&
		!slices.ContainsFunc(repos, func(r string) bool { return strings.EqualFold(r, job.Session.Repo) }) {
		w.ignored.Do(func() {
			w.log.Warn("the dispatcher handed out a job of a repository that was not asked for; update it, the shares do not hold until then",
				"repo", job.Session.Repo)
		})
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
