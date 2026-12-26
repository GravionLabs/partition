package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	// Helps is the worker this one is the helper of, see Inherited.
	Helps *Peer
	// From is what the version before handed over, see Inherited.
	From *Handover
}

// Exchange is how a worker goes on as the installed binary.
type Exchange struct {
	// Requests asks for the exchange.
	Requests <-chan os.Signal
	// Check tries the installed binary and returns its version.
	Check func(context.Context) (string, error)
	// Start, when set, starts the installed binary as a helper, see
	// StartHelper, which pulls jobs while this worker ends its sessions.
	Start func() (*Peer, error)
	// Exec replaces the process, with env added to its environment. It returns
	// only when it did not.
	Exec func(ctx context.Context, env []string) error
	// Waiting, when set, gets the number of sessions the exchange waits for and
	// the version that takes new jobs meanwhile, empty when none does.
	Waiting func(sessions int, newWork string)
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
	// helperStart is how long a helper has to register.
	helperStart time.Duration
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
	helperStart:  30 * time.Second,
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
	helps   *Peer
	from    *Handover
	// peer is the other process of an exchange; shareMu guards sessionCounts,
	// which it is told.
	peer          atomic.Pointer[Peer]
	shareMu       sync.Mutex
	sessionCounts map[string]int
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
		helps: opts.Helps, from: opts.From,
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
// On a request for the exchange it pulls no more, tries the installed binary,
// starts it as a helper, which pulls jobs in its place, and waits for its
// sessions, each at most its time limit. Then the helper pulls no more and the
// worker replaces itself with the installed binary. Without a helper it only
// waits; when the installed binary does not pass it pulls jobs again.
//
// A helper (Options.Helps) pulls until the worker says so, stops as it says and
// stops when it is gone.
func (w *Worker) Run(ctx context.Context, now <-chan struct{}) error {
	// other is the helper of this worker, theirs counts the sessions of the
	// other process.
	var other *Peer
	theirs := map[string]int{}
	// drainAsked and drained are about the helper: it was told to pull no more,
	// and said that it does not.
	drainAsked, drained := false, false
	// unheard is true until the helper that was handed over said again what it
	// holds.
	unheard := false
	// heard takes what the helper says. With the note that it pulls no more, its
	// settings and count of kept worktrees are the newest: it takes over from
	// this process, which hands them on.
	heard := func(n note) {
		w.learn(*n.State, n.Kind == noteDrained)
		theirs = n.State.Sessions
		drained = drained || n.Kind == noteDrained
		w.recountKept()
	}
	var fromWorker <-chan note
	if w.from != nil {
		w.learn(w.from.state, true)
		if other = w.from.Helper; other != nil {
			theirs, drainAsked, drained = w.from.state.Sessions, true, true
			w.peer.Store(other)
			// Read from now on: the registration may take long, and the
			// helper must not wait with what it tells.
			other.receive()
			// What it told between the handover and now went with the
			// process before.
			other.send(note{Kind: noteAsk})
			unheard = true
		}
	}
	// Also on a failure or a stop before the loop.
	defer func() {
		if other != nil {
			w.dismiss(other, now)
		}
	}()
	if w.helps != nil {
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		// Says the worker that this helper ended.
		defer w.helps.end()
		// The first note says what the worker holds, before anything is sent.
		first, ok := <-w.helps.receive()
		if !ok || first.State == nil {
			return errors.New("the worker of this helper is gone")
		}
		w.learn(*first.State, true)
		theirs = first.State.Sessions
		hurry, both := make(chan struct{}), make(chan struct{})
		fromWorker = w.follow(ctx, w.helps, stop, hurry)
		go func(outer <-chan struct{}) {
			select {
			case <-outer:
			case <-hurry:
			}
			close(both)
		}(now)
		now = both
	}
	w.logInherited()
	if err := w.register(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		if w.helps != nil {
			w.helps.send(note{Kind: noteFailed, Why: err.Error()})
		}
		return err
	}
	if w.helps != nil {
		w.peer.Store(w.helps)
		w.helps.send(note{Kind: noteReady})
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
	// The announcer and the count say what this process knows. They rest while
	// another one registers in its place.
	var stopAnnouncing, stopCounting func()
	speaking := false
	speak := func() {
		if speaking {
			return
		}
		speaking = true
		announcing, stop := context.WithCancel(ctx)
		var announcer sync.WaitGroup
		logged := w.inForce().places
		announcer.Go(func() { w.announce(announcing, logged) })
		stopAnnouncing = func() {
			stop()
			announcer.Wait()
		}
		stopCounting = w.startCounting(ctx, swept)
	}
	hush := func() {
		if speaking {
			speaking = false
			stopAnnouncing()
			stopCounting()
		}
	}
	speak()
	defer hush()
	// ended takes the sessions that ended. A session never waits there, however
	// the number of slots changes.
	ended := &endings{signal: make(chan struct{}, 1)}
	// live holds the running sessions by their number.
	live := map[int]session{}
	number := 0
	// sessions per repository, in lower case, for the shares.
	perRepo := map[string]int{}
	var failure error
	// exchanging is true from the request for the exchange until it failed or
	// the process was replaced; pending is a request that came while the helper
	// of the exchange before still runs.
	exchanging, pending := false, false
	// newWork is the version of the helper that pulls.
	newWork := ""
	asked := func() {
		switch {
		case exchanging:
		case drained && other != nil:
			if !pending {
				w.log.Info("exchange asked for, it follows the one that still runs")
			}
			pending = true
			w.waiting(total(theirs), w.version)
			return
		default:
			exchanging, newWork, drainAsked, drained = true, "", false, false
			w.log.Info("exchange asked for, no more jobs are pulled", "sessions", len(live))
			if w.exchange.Start == nil {
				break
			}
			version, err := w.exchange.Check(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				w.refused(err)
				exchanging = false
				return
			}
			// Nothing of this version must follow what the helper says.
			hush()
			w.publish(perRepo)
			helper, err := w.startPeer(ctx)
			if err != nil {
				if ctx.Err() == nil {
					w.log.Error("no helper runs, no job is pulled until the sessions ended", "error", err)
				}
				speak()
				// It may have registered.
				signalOn(w.settings.changed)
				break
			}
			other, newWork = helper, version
			w.peer.Store(other)
			w.tell()
			w.log.Info("the new version takes new jobs", "version", version, "helper", other.PID)
		}
		w.waiting(len(live), newWork)
	}
	// answer ends the wait for what the helper holds; until then no job is
	// pulled.
	var answer <-chan time.Time
	if unheard {
		answer = time.After(w.timing.helperStart)
	}
	for failure == nil && ctx.Err() == nil {
		select {
		case <-w.exchange.Requests:
			asked()
			continue
		default:
		}
		leaving := drainAsked && w.helps != nil
		if leaving && len(live) == 0 {
			break
		}
		if exchanging && len(live) == 0 && isClosed(swept) {
			switch {
			case other != nil && !drainAsked:
				// The helper stops pulling before the new main process starts.
				drainAsked = true
				other.send(note{Kind: noteDrain})
				continue
			case other == nil || drained:
				// The binary that follows must not inherit a count that runs.
				hush()
				w.replace(ctx, func() Handover {
					// What the helper said during the check.
					for pending := other != nil; pending; {
						select {
						case n, ok := <-other.receive():
							if pending = ok; ok && n.State != nil {
								heard(n)
							}
						default:
							pending = false
						}
					}
					return Handover{Helper: other, state: w.handedOver(theirs)}
				})
				speak()
				signalOn(w.settings.changed)
				exchanging = false
				continue
			}
		}
		var wait <-chan time.Time
		if before := w.inForce(); !exchanging && !leaving && answer == nil && len(live)+total(theirs) < before.slots {
			counts := maps.Clone(perRepo)
			for repo, n := range theirs {
				counts[repo] += n
			}
			job, err := w.pullShared(ctx, before, before.slots-len(live)-total(theirs), counts)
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
				w.publish(perRepo)
				running.Go(func() {
					defer ended.add(id)
					w.runJob(one, *job, in)
				})
				continue
			}
			wait = time.After(w.timing.pull)
		}
		var cleaned <-chan struct{}
		if exchanging && len(live) == 0 && !isClosed(swept) {
			cleaned = swept
		}
		var fromHelper <-chan note
		if other != nil {
			fromHelper = other.receive()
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
			w.publish(perRepo)
			if exchanging {
				w.waiting(len(live), newWork)
			}
		case n := <-fromWorker:
			switch {
			case n.Kind == noteState && n.State != nil:
				w.learn(*n.State, false)
				theirs = n.State.Sessions
				w.recountKept()
			case n.Kind == noteDrain:
				drainAsked = true
				// The new main process registers from now on.
				hush()
				w.log.Info("no more jobs are pulled, the helper ends its sessions", "sessions", len(live))
				state := w.snapshot()
				w.helps.send(note{Kind: noteDrained, State: &state})
			case n.Kind == noteAsk:
				state := w.snapshot()
				w.helps.send(note{Kind: noteAnswer, State: &state})
			}
		case n, ok := <-fromHelper:
			switch {
			case !ok:
				w.log.Info("the helper ended", "state", other.end())
				w.peer.Store(nil)
				other, theirs, newWork, answer = nil, map[string]int{}, "", nil
				w.recountKept()
				if !speaking {
					speak()
					signalOn(w.settings.changed)
				}
				if pending {
					pending, drained = false, false
					asked()
				}
			case n.State != nil:
				heard(n)
				if n.Kind == noteAnswer {
					answer = nil
				}
				if pending {
					w.waiting(total(theirs), w.version)
				}
			}
		case <-answer:
			w.log.Warn("the helper does not say what it holds, jobs are pulled with what was handed over")
			answer = nil
		case <-w.settings.wake:
		case <-wait:
		case <-cleaned:
		}
	}

	if other != nil {
		// At once, so both stop in the same grace time.
		other.send(note{Kind: noteStop})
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
	if other != nil {
		hurried := make(chan struct{})
		defer close(hurried)
		go func(p *Peer) {
			select {
			case <-now:
				p.send(note{Kind: noteNow})
			case <-hurried:
			}
		}(other)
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

// handedOver is what the binary that follows gets; theirs counts the sessions
// of the helper.
func (w *Worker) handedOver(theirs map[string]int) shared {
	state := w.snapshot()
	state.Sessions = theirs
	return state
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

// replace exchanges the process for the installed binary; hand is asked for
// what it gets right before. It returns when the worker goes on as it is, or
// stops.
func (w *Worker) replace(ctx context.Context, hand func() Handover) {
	version, err := w.exchange.Check(ctx)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		w.log.Info("exchanging for the installed binary", "version", version)
		var env []string
		var undo func()
		env, undo, err = hand().environment()
		if err == nil {
			err = w.exchange.Exec(ctx, env)
		}
		undo()
	}
	if err != nil && ctx.Err() == nil {
		w.refused(err)
	}
}

func (w *Worker) refused(err error) {
	w.log.Error("not exchanged, the worker goes on as before", "version", w.version, "error", err)
	if w.exchange.Failed != nil {
		w.exchange.Failed(err)
	}
}

func (w *Worker) waiting(sessions int, newWork string) {
	if w.exchange.Waiting != nil {
		w.exchange.Waiting(sessions, newWork)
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
