// Package dispatcher is the HTTPS server of the worker protocol
// (docs/protocol.md) on server in the home LAN. It authenticates each worker by
// its token, answers the five exchanges from the store, turns results and
// session events into events of the log and expires leases in the background.
// Its reaction loop (docs/flow.md) hands the events of each item to the item's
// flow and stores the decisions.
package dispatcher

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// Defaults of Options.
const (
	DefaultRequestTimeout = config.DefaultRequestTimeout
	DefaultExpireEvery    = 10 * time.Second
)

// maxBodyBytes bounds a request body. A batch of events is the largest
// message; each event is at most 16 KiB.
const maxBodyBytes = 8 << 20

// Prefixes of the job and lease ids the protocol carries as strings.
const (
	jobPrefix   = "job-"
	leasePrefix = "lease-"
)

// Options configure a Server.
type Options struct {
	// Store answers every exchange. Required.
	Store *store.Store
	// Now is the clock of the expiry loop; nil is time.Now.
	Now func() time.Time
	// BackupWarnAfter is the age of the last good backup above which the state
	// says it is too old; zero says it never.
	BackupWarnAfter time.Duration
	// Version is that of the running binary. Serve records it at each start
	// and the read side names it; empty records and names none.
	Version string
	// Resumed says that this process served before and goes on, after an
	// exchange that did not happen: Serve records no start.
	Resumed bool
	// RequestTimeout bounds every request, also of a mounted handler.
	RequestTimeout time.Duration
	// ExpireEvery is the interval of the expiry loop.
	ExpireEvery time.Duration
	// Logger receives one line per request and the errors of the expiry
	// loop; nil discards them.
	Logger *slog.Logger
	// RepoUsers is the user of each repository of partition.yaml, who sees an
	// item of it that has no owner yet.
	RepoUsers map[string]string
	// Repositories gives the current repositories; with it RepoUsers and
	// ReleaseRepos are not used. An answer asks once.
	Repositories func() ReadRepositories
	// BlockedOf is Blocked for the repositories the answer is about; with
	// Repositories it replaces Blocked.
	BlockedOf func(repos []string) ([]store.BlockedIssue, []string)
	// UnreadableOf gives those of the repositories whose last read failed, see
	// github.Source.UnreadableOf; nil says that none is read.
	UnreadableOf func(repos []string) []store.UnreadableRepo
	// ReleaseRepos are the repositories with a release section; a start of the
	// dispatcher records them for partition release start.
	ReleaseRepos []string
	// Blocked gives the issues that wait only for open blockers and the
	// repositories not read yet, see github.Source.Blocked; nil says that no
	// repository of RepoUsers was read.
	Blocked func() ([]store.BlockedIssue, []string)
	// KeepAlive is the interval of the comments of an idle event stream.
	KeepAlive time.Duration
	// StreamWriteTimeout bounds each write of an event stream; a reader that
	// does not take it is disconnected.
	StreamWriteTimeout time.Duration
	// PersonStreams is how many event streams a signed-in person may have
	// open on the web listener at once.
	PersonStreams int
	// ReachableRepositories reads the repositories the GitHub App can reach,
	// see github.Client.ReachableRepositories; nil without a GitHub App.
	ReachableRepositories func(context.Context) (protocol.ReachableRepositories, error)
	// RepositoryCheck is what GET /v1/github/repository-check is made of; nil
	// without a GitHub App.
	RepositoryCheck *RepositoryCheckSource
	// Installation reads the installation of the GitHub App on a repository,
	// see github.Client.Installation; nil without a GitHub App, and code
	// scanning issues and secret scanning alerts are then switched on for no
	// repository.
	Installation func(ctx context.Context, repo string) (github.Installation, error)
	// WorkerListener is how a worker reaches this dispatcher, for the steps of
	// a new worker; without it no worker is added on the web listener.
	WorkerListener WorkerListener
	// Held gives the issues of the repositories that have the accept label and
	// are not accepted, and those of them not read yet, see
	// github.Source.HeldOf; nil says that none was read.
	Held func(repos []string) ([]store.HeldIssue, []string)
	// SeenProposal gives what was read of a proposal since the start, see
	// Reactor.SeenProposal; nil knows of none.
	SeenProposal func(repo string, number int) (SeenProposal, bool)
	// Issues carries out the writes of a person on an issue, see
	// Reactor.ReadyIssue; without it they are refused as without a GitHub App.
	Issues IssueWrites
	// OpenIssues reads the open issues on GitHub for GET /v1/open-issues and
	// /v1/open-issue, see github.Client.OpenIssues; nil without a GitHub App.
	OpenIssues OpenIssueReader
	// Web is who signs in to the web app; without it WebHandler serves the
	// app only.
	Web *WebOptions
	// ViewerEvery is how often RunViewer looks for events without a
	// notification.
	ViewerEvery time.Duration
	// Reactor is the reaction loop and Reader the reader of GitHub, as GET
	// /healthz judges them; a nil one is no part of the answer.
	Reactor, Reader *Loop
}

// Server serves the worker protocol and the read side.
type Server struct {
	store       *store.Store
	version     string
	backupWarn  time.Duration
	resumed     bool
	now         func() time.Time
	timeout     time.Duration
	expireEvery time.Duration
	log         *slog.Logger
	mux         *http.ServeMux
	handler     http.Handler
	// web serves the web app; the worker listener does not have it.
	web http.Handler
	// draining is set when the server stops: pull hands out no job.
	draining atomic.Bool

	// repositories gives the current repositories.
	repositories func() ReadRepositories
	blocked      func() ([]store.BlockedIssue, []string)
	blockedOf    func(repos []string) ([]store.BlockedIssue, []string)
	unreadableOf func(repos []string) []store.UnreadableRepo
	// idle is what the server knows of the idle time.
	idle         idleState
	held         func(repos []string) ([]store.HeldIssue, []string)
	seenProposal func(repo string, number int) (SeenProposal, bool)
	// recorded are the release repositories of the last recorded start.
	recorded    releaseRecord
	keepAlive   time.Duration
	streamWrite time.Duration
	wakeup      wakeup
	people      *people
	viewerEvery time.Duration
	flows       *flow.Registry
	kept        totalsCache
	reads       periodReads
	// readPeriod reads the log for the three answers kept above.
	readPeriod readOfPeriod
	costLogged costLogged
	// issueWrites carries out the writes of a person on an issue.
	issueWrites IssueWrites
	// openReader reads GitHub for openLists, listReachable for reachable; nil
	// without a GitHub App.
	openReader     OpenIssueReader
	openLists      openLists
	installation   func(context.Context, string) (github.Installation, error)
	listReachable  func(context.Context) (protocol.ReachableRepositories, error)
	reachable      reachableList
	workerListener WorkerListener
	checkSource    *RepositoryCheckSource
	checks         repositoryChecks
	// stopping ends when the server stops: the open streams end.
	stopping context.Context
	stop     context.CancelFunc

	// What GET /healthz judges. started is when the server was made.
	reactorLoop, readerLoop *Loop
	pingStore               func(context.Context) error
	started                 time.Time
	healthMu                sync.Mutex
	healthParts             []protocol.HealthPart
	healthAt                time.Time
}

// New returns a server with the five exchanges mounted.
func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("dispatcher: a server needs a store")
	}
	if opts.Version != "" && !protocol.ValidVersion(opts.Version) {
		return nil, errors.New("dispatcher: a version is a short text without control characters")
	}
	s := &Server{
		store:        opts.Store,
		version:      opts.Version,
		backupWarn:   opts.BackupWarnAfter,
		resumed:      opts.Resumed,
		now:          opts.Now,
		timeout:      opts.RequestTimeout,
		expireEvery:  opts.ExpireEvery,
		log:          opts.Logger,
		mux:          http.NewServeMux(),
		readPeriod:   report.ReadPeriod,
		repositories: opts.Repositories,
		blocked:      opts.Blocked,
		blockedOf:    opts.BlockedOf,
		unreadableOf: opts.UnreadableOf,
		held:         opts.Held,
		seenProposal: opts.SeenProposal,
		keepAlive:    opts.KeepAlive,
		streamWrite:  opts.StreamWriteTimeout,
		viewerEvery:  opts.ViewerEvery,
		flows:        flow.Builtin(),

		issueWrites:    opts.Issues,
		openReader:     opts.OpenIssues,
		installation:   opts.Installation,
		listReachable:  opts.ReachableRepositories,
		workerListener: opts.WorkerListener,
		checkSource:    opts.RepositoryCheck,

		reactorLoop: opts.Reactor,
		readerLoop:  opts.Reader,
		pingStore:   opts.Store.Ping,
	}
	if s.repositories == nil {
		set := &fixedRead{users: opts.RepoUsers, releases: opts.ReleaseRepos}
		s.repositories = func() ReadRepositories { return set }
	}
	s.stopping, s.stop = context.WithCancel(context.Background())
	if s.keepAlive <= 0 {
		s.keepAlive = DefaultKeepAlive
	}
	if s.streamWrite <= 0 {
		s.streamWrite = DefaultStreamWriteTimeout
	}
	if opts.PersonStreams <= 0 {
		opts.PersonStreams = DefaultPersonStreams
	}
	s.people = newPeople(opts.PersonStreams)
	if s.viewerEvery <= 0 {
		s.viewerEvery = DefaultViewerEvery
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.timeout <= 0 {
		s.timeout = DefaultRequestTimeout
	}
	if s.expireEvery <= 0 {
		s.expireEvery = DefaultExpireEvery
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.kept.log = s.log
	s.started = s.now()
	s.mux.HandleFunc("GET "+protocol.PathHealth, s.healthz)
	s.mux.HandleFunc("POST "+protocol.PathRegister, s.register)
	s.mux.HandleFunc("POST "+protocol.PathPull, s.authenticated(s.pull))
	s.mux.HandleFunc("POST "+protocol.PathHeartbeat, s.authenticated(s.heartbeat))
	s.mux.HandleFunc("POST "+protocol.PathEvents, s.authenticated(s.events))
	s.mux.HandleFunc("POST "+protocol.PathResult, s.authenticated(s.result))
	s.mux.HandleFunc("GET "+protocol.PathState, s.state)
	s.mux.HandleFunc("GET "+protocol.PathFindings, s.findings)
	s.mux.HandleFunc("GET "+protocol.PathItemEvents, s.itemEvents)
	s.mux.HandleFunc("GET "+protocol.PathTotals, s.totals)
	s.mux.HandleFunc("GET "+protocol.PathTrends, s.trends)
	s.mux.HandleFunc("GET "+protocol.PathReport, s.periodReport)
	s.mux.HandleFunc("GET "+protocol.PathFlows, s.flowRead)
	s.mux.HandleFunc("GET "+protocol.PathIntake, s.intake)
	s.mux.HandleFunc("GET "+protocol.PathOpenIssues, s.openIssues)
	s.mux.HandleFunc("GET "+protocol.PathOpenIssue, s.openIssue)
	// The stream stays open, and http.TimeoutHandler cannot flush: it goes
	// around it.
	bounded := http.TimeoutHandler(s.mux, s.timeout, `{"error":"request timeout"}`)
	s.handler = s.logged(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == protocol.PathStream {
			s.stream(w, r)
			return
		}
		bounded.ServeHTTP(w, r)
	}))
	s.web = s.webHandler(opts.Web)
	return s, nil
}

// Mount adds a handler that brings its own authentication, for example the
// GitHub webhook endpoint under /webhooks/github. It gets the request timeout
// and the request log like the exchanges, but no token check.
func (s *Server) Mount(pattern string, h http.Handler) {
	s.mux.Handle(pattern, h)
}

// Handler returns the handler of the server: the exchanges and the mounted
// handlers, each with the request timeout and one log line per request.
func (s *Server) Handler() http.Handler { return s.handler }

// WebHandler returns the handler of the web app embedded in the binary and of
// its API (ADR 0007), with one log line per request. It is for a listener of
// its own: none of it is part of Handler.
func (s *Server) WebHandler() http.Handler { return s.web }

// StopStreams ends the open event streams; new ones end at once. A reader
// reconnects with its last position.
func (s *Server) StopStreams() { s.stop() }

// Serve serves HTTPS, HTTP/1.1 only, on ln until ctx ends and runs the expiry loop meanwhile.
// When ctx ends, pull hands out no job any more, the open event streams end,
// the listener closes, open requests finish and Serve returns. Leases stay as they are.
//
// Before it answers or expires anything, it spares the leases that were live
// when the expiry last ran, see store.SpareLeases: their workers keep their
// sessions while the dispatcher is down, and report after the start.
func (s *Server) Serve(ctx context.Context, ln net.Listener, tlsConfig *tls.Config) error {
	if err := checkTLS(tlsConfig); err != nil {
		return err
	}
	if err := s.spareLeases(ctx); err != nil {
		ln.Close()
		return err
	}
	if err := s.recordStart(ctx); err != nil {
		ln.Close()
		return err
	}
	srv := s.httpServer(s.handler, tlsConfig)
	expiryCtx, stopExpiry := context.WithCancel(context.Background())
	expiryDone := make(chan struct{})
	go func() {
		defer close(expiryDone)
		s.RunExpiry(expiryCtx)
	}()
	listenCtx, stopListening := context.WithCancel(context.Background())
	listenDone := make(chan struct{})
	go func() {
		defer close(listenDone)
		s.RunStream(listenCtx)
	}()
	defer func() {
		s.StopStreams()
		stopListening()
		<-listenDone
	}()
	served := make(chan error, 1)
	go func() { served <- srv.ServeTLS(ln, "", "") }()

	select {
	case err := <-served:
		stopExpiry()
		<-expiryDone
		return err
	case <-ctx.Done():
	}
	s.draining.Store(true)
	s.StopStreams()
	stopExpiry()
	<-expiryDone
	return s.shutdown(srv, served)
}

// spareLeases runs store.SpareLeases at the server's clock.
func (s *Server) spareLeases(ctx context.Context) error {
	spared, err := s.store.SpareLeases(context.WithoutCancel(ctx), s.now())
	if err != nil {
		return fmt.Errorf("dispatcher: spare the leases: %w", err)
	}
	if spared > 0 {
		s.log.Info("leases spared after the start", "leases", spared, "for", store.SparingTime.String())
	}
	return nil
}

// recordStart appends the version of this start to the event log.
func (s *Server) recordStart(ctx context.Context) error {
	if s.version == "" {
		return nil
	}
	// A server that goes on after a refused exchange is no new start: it
	// records only repositories that changed, see recordReleaseRepos.
	if s.resumed {
		return nil
	}
	return s.appendStart(ctx, s.repositories().ReleaseRepositories())
}

// releaseRecord is what the last recorded start says about releases.
type releaseRecord struct {
	mu    sync.Mutex
	known bool
	repos []string
}

// recordReleaseRepos records the start again when the repositories a release
// can start for are not those of the last record: partition release start asks
// the log.
func (s *Server) recordReleaseRepos(ctx context.Context) error {
	if s.version == "" {
		return nil
	}
	repos := s.repositories().ReleaseRepositories()
	if err := s.readRecorded(ctx); err != nil {
		return err
	}
	s.recorded.mu.Lock()
	same := s.recorded.known && slices.Equal(s.recorded.repos, repos)
	s.recorded.mu.Unlock()
	if same {
		return nil
	}
	return s.appendStart(ctx, repos)
}

// readRecorded learns what the last recorded start says, once: a server that
// goes on after a refused exchange did not record one itself.
func (s *Server) readRecorded(ctx context.Context) error {
	s.recorded.mu.Lock()
	defer s.recorded.mu.Unlock()
	if s.recorded.known {
		return nil
	}
	starts, err := s.store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventDispatcherStarted, time.Time{})
	if err != nil || len(starts) == 0 {
		return err
	}
	var last store.DispatcherStart
	if err := json.Unmarshal(starts[len(starts)-1].Payload, &last); err != nil {
		return fmt.Errorf("dispatcher: the last start: %w", err)
	}
	s.recorded.known, s.recorded.repos = true, last.ReleaseRepos
	return nil
}

func (s *Server) appendStart(ctx context.Context, repos []string) error {
	payload, err := json.Marshal(store.DispatcherStart{Version: s.version, ReleaseRepos: repos})
	if err != nil {
		return err
	}
	// A stop that comes while the server starts does not lose the start.
	_, _, err = s.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: "dispatcher_started/" + rand.Text(),
		Type: store.EventDispatcherStarted, Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("dispatcher: record the start: %w", err)
	}
	s.recorded.mu.Lock()
	defer s.recorded.mu.Unlock()
	s.recorded.known, s.recorded.repos = true, slices.Clone(repos)
	return nil
}

// ServeWeb serves HTTPS for the web app and its API on ln until ctx ends. It
// is a listener of its own beside the one of Serve, whose RunStream wakes the
// streams of both.
func (s *Server) ServeWeb(ctx context.Context, ln net.Listener, tlsConfig *tls.Config) error {
	if err := checkTLS(tlsConfig); err != nil {
		return err
	}
	srv := s.httpServer(s.web, tlsConfig)
	served := make(chan error, 1)
	go func() { served <- srv.ServeTLS(ln, "", "") }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	// An open stream would hold the shutdown.
	s.StopStreams()
	return s.shutdown(srv, served)
}

func checkTLS(tlsConfig *tls.Config) error {
	if tlsConfig == nil || (len(tlsConfig.Certificates) == 0 && tlsConfig.GetCertificate == nil) {
		return errors.New("dispatcher: serving needs a TLS certificate")
	}
	return nil
}

// httpServer is a server of one of the two listeners.
func (s *Server) httpServer(handler http.Handler, tlsConfig *tls.Config) *http.Server {
	// No HTTP/2: the write deadline of a stream would not bound the write of
	// the shared connection, and a reader that takes nothing would hold its
	// stream and the stop. In HTTP/1.1 a stream has its connection to itself.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Server{
		Protocols:         protocols,
		Handler:           handler,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       s.timeout,
		WriteTimeout:      s.timeout + 5*time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connKey{}, c)
		},
	}
}

// shutdown closes the listener of srv and lets its open requests finish.
func (s *Server) shutdown(srv *http.Server, served <-chan error) error {
	shutdown, cancel := context.WithTimeout(context.Background(), s.timeout+5*time.Second)
	defer cancel()
	err := srv.Shutdown(shutdown)
	if served := <-served; !errors.Is(served, http.ErrServerClosed) && err == nil {
		err = served
	}
	return err
}

// ExpireOnce runs store.ExpireLeases once at the server's clock. An error is
// logged and returned.
func (s *Server) ExpireOnce(ctx context.Context) error {
	jobs, err := s.store.ExpireLeases(ctx, s.now())
	if err != nil {
		s.log.Error("lease expiry failed", "error", err)
		return err
	}
	for _, job := range jobs {
		s.leaseContext(ctx, job).Info("lease expired", "job", jobPrefix+strconv.FormatInt(job, 10))
	}
	return nil
}

// leaseContext names the expired lease of a job for the viewer.
func (s *Server) leaseContext(ctx context.Context, job int64) *slog.Logger {
	l, err := s.store.ExpiredLease(ctx, job)
	if err != nil {
		s.log.Warn("lease lookup failed", "error", err)
		return s.log
	}
	return logs.Context(s.log,
		slog.String("worker", l.Worker), slog.String("item", l.Item.String()), slog.String("role", l.Session.Role),
		slog.String("lease", leasePrefix+strconv.FormatInt(l.LeaseID, 10)))
}

// RunExpiry runs ExpireOnce every ExpireEvery until ctx ends. An error is
// logged and the loop keeps running.
func (s *Server) RunExpiry(ctx context.Context) {
	ticker := time.NewTicker(s.expireEvery)
	defer ticker.Stop()
	// Apart from the loop, so that a slow read of the queue holds up no expiry.
	var waits sync.WaitGroup
	waits.Go(func() { s.runWaits(ctx) })
	defer waits.Wait()
	s.logCost(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.ExpireOnce(ctx)
			s.logCost(ctx)
			if err := s.followIdle(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("looking for an idle instance failed", "error", err)
			}
			// Also without a request no answer stays past its time.
			s.kept.prune(s.now())
			if err := s.recordReleaseRepos(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("recording the release repositories failed", "error", err)
			}
		}
	}
}

// RecordWaits judges the queue at the server's clock and records why its jobs
// wait (store.RecordWaits).
func (s *Server) RecordWaits(ctx context.Context) error {
	return s.store.RecordWaits(ctx, inWorkOf(s.repositories()), s.now())
}

// runWaits records why jobs wait until ctx ends, also when nobody reads the
// state. It looks as often as the expiry does; the store judges at most once a
// minute.
func (s *Server) runWaits(ctx context.Context) {
	ticker := time.NewTicker(s.expireEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.RecordWaits(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("recording why jobs wait failed", "error", err)
			}
		}
	}
}

// record collects what the log line of a request names. The handler may
// still write it after a timeout answered the request, hence the lock.
type record struct {
	mu      sync.Mutex
	user    string
	worker  string
	job     string
	outcome string
	// item, role and lease are sent to the viewer only.
	item  string
	role  string
	lease string
}

// context is the logger with what the record names beside the request line.
// r.mu must not be held.
func (r *record) context(log *slog.Logger) *slog.Logger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return logs.Context(log,
		slog.String("user", r.user), slog.String("worker", r.worker), slog.String("job", r.job),
		slog.String("item", r.item), slog.String("role", r.role), slog.String("lease", r.lease))
}

func (r *record) set(fn func(r *record)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(r)
}

type recordKey struct{}

func recordOf(ctx context.Context) *record {
	if r, ok := ctx.Value(recordKey{}).(*record); ok {
		return r
	}
	return &record{}
}

// statusWriter remembers the status of a response.
type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController flush and set deadlines.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// logged writes one line per request: user, worker, exchange, job, outcome,
// status and duration. The token is never logged.
func (s *Server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		begin := time.Now()
		rec := &record{}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), recordKey{}, rec)))
		rec.mu.Lock()
		user, worker, job, outcome := rec.user, rec.worker, rec.job, rec.outcome
		rec.mu.Unlock()
		if sw.status == http.StatusServiceUnavailable && outcome == "" {
			outcome = "timeout"
		}
		rec.context(s.log).Info("request",
			"user", user, "worker", worker, "exchange", exchange(r), "job", job,
			"outcome", outcome, "status", sw.status, "duration", time.Since(begin).Round(time.Microsecond))
	})
}

// exchange names a request: register for /v1/register, stream for GET
// /v1/events, else the path itself.
func exchange(r *http.Request) string {
	path := r.URL.Path
	if r.Method == http.MethodGet && path == protocol.PathStream {
		return "stream"
	}
	switch path {
	case protocol.PathState:
		return "state"
	case protocol.PathFindings:
		return "findings"
	case protocol.PathItemEvents:
		return "item_events"
	case protocol.PathFlows:
		return "flows"

	case protocol.PathRegister, protocol.PathPull, protocol.PathHeartbeat, protocol.PathEvents, protocol.PathResult:
		return strings.TrimPrefix(path, "/v1/")
	}
	return path
}

// bearer returns the token of the Authorization header.
func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// authenticated checks the token before the handler runs: a missing, unknown
// or revoked token is 401. User and worker come from the token only.
func (s *Server) authenticated(next func(http.ResponseWriter, *http.Request, store.Identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := recordOf(r.Context())
		token, ok := bearer(r)
		if !ok {
			rec.set(func(r *record) { r.outcome = "no_token" })
			httpError(w, http.StatusUnauthorized, "a bearer token is required")
			return
		}
		id, err := s.store.Authenticate(r.Context(), token)
		switch {
		case errors.Is(err, store.ErrUnknownToken):
			rec.set(func(r *record) { r.outcome = "unknown_token" })
			httpError(w, http.StatusUnauthorized, "unknown token")
			return
		case errors.Is(err, store.ErrRevokedToken):
			rec.set(func(r *record) { r.outcome = "revoked_token" })
			httpError(w, http.StatusUnauthorized, "revoked token")
			return
		case err != nil:
			s.internal(w, r, err)
			return
		}
		rec.set(func(r *record) { r.user, r.worker = id.User, id.Worker })
		next(w, r, id)
	}
}

// decode reads the body as the message m; an invalid message is 400.
func (s *Server) decode(w http.ResponseWriter, r *http.Request, m protocol.Message) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err == nil {
		err = protocol.Decode(body, m)
	}
	if err != nil {
		recordOf(r.Context()).set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

// reply writes a protocol message with a status.
func (s *Server) reply(w http.ResponseWriter, r *http.Request, status int, m protocol.Message) {
	data, err := protocol.Encode(m)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func (s *Server) internal(w http.ResponseWriter, r *http.Request, err error) {
	recordOf(r.Context()).set(func(r *record) { r.outcome = "error" })
	recordOf(r.Context()).context(s.log).Error("request failed", "exchange", exchange(r), "error", err)
	httpError(w, http.StatusInternalServerError, "internal error")
}

func httpError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

var header = protocol.Header{ProtocolVersion: protocol.Version}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	rec := recordOf(r.Context())
	refuse := func(reason string) {
		rec.set(func(r *record) { r.outcome = "refused:" + reason })
		s.reply(w, r, http.StatusOK, &protocol.RegisterResponse{Header: header, Reason: reason})
	}
	token, ok := bearer(r)
	if !ok {
		rec.set(func(r *record) { r.outcome = "no_token" })
		httpError(w, http.StatusUnauthorized, "a bearer token is required")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A worker of another version may send a message this version cannot
	// validate; it still gets the refusal it can read.
	var peek protocol.Header
	if json.Unmarshal(body, &peek) == nil && peek.ProtocolVersion != 0 && peek.ProtocolVersion != protocol.Version {
		refuse(protocol.ReasonProtocolVersion)
		return
	}
	var req protocol.RegisterRequest
	if err := protocol.Decode(body, &req); err != nil {
		var version *protocol.VersionError
		if errors.As(err, &version) {
			refuse(protocol.ReasonProtocolVersion)
			return
		}
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.store.Authenticate(r.Context(), token)
	switch {
	case errors.Is(err, store.ErrUnknownToken):
		refuse(protocol.ReasonUnknownToken)
		return
	case errors.Is(err, store.ErrRevokedToken):
		refuse(protocol.ReasonRevokedToken)
		return
	case err != nil:
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.user, r.worker = id.User, id.Worker })
	// Refused as a revoked token; its live leases go on.
	if id.Disabled {
		refuse(protocol.ReasonRevokedToken)
		return
	}
	// The name in the message is informational: the worker is the token's.
	err = s.store.RegisterWorker(r.Context(), id.WorkerID, store.Registration{
		Tags: req.Tags, Harnesses: req.Harnesses, Slots: req.Slots, Version: req.Version,
		Revision: req.Revision, MaxSlots: req.MaxSlots, Refused: req.Refused,
		KeptWorktrees: req.KeptWorktrees, KeptBytes: req.KeptBytes, Kept: keptLeases(req.Kept), Preconditions: req.Preconditions,
	})
	if errors.Is(err, store.ErrRevokedToken) {
		refuse(protocol.ReasonRevokedToken)
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "accepted" })
	s.reply(w, r, http.StatusOK, &protocol.RegisterResponse{Header: header, Accepted: true, User: id.User, Worker: id.Worker,
		Settings: s.workerSettings(r, id)})
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.PullRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	// The settings are read after the claim, and a job is given also without
	// them.
	answer := func(job *protocol.Job) {
		s.reply(w, r, http.StatusOK, &protocol.PullResponse{Header: header, Job: job, Settings: s.workerSettings(r, id)})
	}
	if s.draining.Load() {
		rec.set(func(r *record) { r.outcome = "draining" })
		answer(nil)
		return
	}
	claimed, err := s.store.ClaimJob(r.Context(), id.WorkerID, store.Capabilities{
		FreeSlots: req.FreeSlots, Accounts: req.Accounts, Repos: req.Repos, Work: inWorkOf(s.repositories()),
	})
	if errors.Is(err, store.ErrRevokedToken) || errors.Is(err, store.ErrNotFound) {
		rec.set(func(r *record) { r.outcome = "revoked_token" })
		httpError(w, http.StatusUnauthorized, "revoked token")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if claimed == nil {
		rec.set(func(r *record) { r.outcome = "no_job" })
		answer(nil)
		return
	}
	job := &protocol.Job{
		JobID:          jobPrefix + strconv.FormatInt(claimed.JobID, 10),
		LeaseID:        leasePrefix + strconv.FormatInt(claimed.LeaseRef.LeaseID, 10),
		FencingToken:   claimed.LeaseRef.FencingToken,
		LeaseExpiresAt: claimed.ExpiresAt,
		User:           claimed.User,
		Session:        claimed.Session,
	}
	rec.set(func(r *record) {
		r.job, r.outcome = job.JobID, "leased"
		r.item, r.role, r.lease = claimed.Item.String(), claimed.Session.Role, job.LeaseID
	})
	answer(job)
}

// leaseRef parses the lease of a message; an id this server never issued is
// false.
func leaseRef(l protocol.Lease) (store.LeaseRef, bool) {
	digits, ok := strings.CutPrefix(l.LeaseID, leasePrefix)
	if !ok {
		return store.LeaseRef{}, false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != digits {
		return store.LeaseRef{}, false
	}
	return store.LeaseRef{LeaseID: id, FencingToken: l.FencingToken}, true
}

// leaseJob looks up the job of a lease of the worker for the log line and
// returns it; a lease that is not the worker's gives none.
func (s *Server) leaseJob(r *http.Request, id store.Identity, ref store.LeaseRef) (store.LeaseInfo, bool) {
	rec := recordOf(r.Context())
	if ref.LeaseID > 0 {
		rec.set(func(r *record) { r.lease = leasePrefix + strconv.FormatInt(ref.LeaseID, 10) })
	}
	info, err := s.store.Lease(r.Context(), id.WorkerID, ref.LeaseID)
	if err != nil {
		if !errors.Is(err, store.ErrLeaseLost) {
			rec.context(s.log).Warn("lease lookup failed", "error", err)
		}
		return store.LeaseInfo{}, false
	}
	rec.set(func(r *record) {
		r.job = jobPrefix + strconv.FormatInt(info.JobID, 10)
		r.item, r.role = info.Item.String(), info.Session.Role
	})
	return info, true
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.HeartbeatRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	lost := func() {
		rec.set(func(r *record) { r.outcome = "lease_lost" })
		s.reply(w, r, http.StatusOK, &protocol.HeartbeatResponse{Header: header, Status: protocol.StatusLeaseLost,
			Settings: s.workerSettings(r, id)})
	}
	ref, ok := leaseRef(req.Lease)
	if !ok {
		lost()
		return
	}
	s.leaseJob(r, id, ref)
	expires, err := s.store.Heartbeat(r.Context(), id.WorkerID, ref)
	if errors.Is(err, store.ErrLeaseLost) {
		lost()
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	s.reply(w, r, http.StatusOK, &protocol.HeartbeatResponse{Header: header, Status: protocol.StatusOK, LeaseExpiresAt: &expires,
		Settings: s.workerSettings(r, id)})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.EventsRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	lost := func() {
		rec.set(func(r *record) { r.outcome = "lease_lost" })
		s.reply(w, r, http.StatusOK, &protocol.EventsResponse{Header: header, Status: protocol.StatusLeaseLost})
	}
	ref, ok := leaseRef(req.Lease)
	if !ok {
		lost()
		return
	}
	s.leaseJob(r, id, ref)
	batch := make([]store.SessionEvent, len(req.Events))
	for i, e := range req.Events {
		batch[i] = store.SessionEvent{ID: e.ID, Event: e.Event}
	}
	accepted, err := s.store.AppendSessionEvents(r.Context(), id.WorkerID, ref, batch)
	if errors.Is(err, store.ErrLeaseLost) {
		lost()
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = fmt.Sprintf("ok:%d", len(accepted)) })
	s.reply(w, r, http.StatusOK, &protocol.EventsResponse{Header: header, Status: protocol.StatusOK, Accepted: accepted})
}

func (s *Server) result(w http.ResponseWriter, r *http.Request, id store.Identity) {
	var req protocol.ResultRequest
	if !s.decode(w, r, &req) {
		return
	}
	rec := recordOf(r.Context())
	// An id this server never issued names no lease; the refusal is still
	// logged as an event, without an item.
	ref, _ := leaseRef(req.Lease)
	ref.FencingToken = req.FencingToken
	info, ok := s.leaseJob(r, id, ref)
	if ok && len(req.Result) > 0 {
		if err := protocol.ValidateResult(info.Session.ResultSchema, req.Result); err != nil {
			rec.set(func(r *record) { r.outcome = "invalid" })
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// The log keeps a bounded list of names, and only of a session that can
	// push a merge.
	var conflicts []string
	if schema := info.Session.ResultSchema; schema == protocol.ResultCommits || schema == protocol.ResultPullRequest {
		conflicts = protocol.ConflictFilesOf(req.Result)
	}
	req.Result = protocol.WithConflictFiles(req.Result, conflicts)
	err := s.store.Complete(r.Context(), id.WorkerID, ref, store.Completion{
		Outcome: req.Outcome, Result: req.Result, Summary: req.Summary, Usage: req.Usage,
	})
	if errors.Is(err, store.ErrLeaseLost) {
		rec.set(func(r *record) { r.outcome = "refused" })
		s.reply(w, r, http.StatusConflict, &protocol.ResultResponse{Header: header, Status: protocol.StatusLeaseLost})
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = string(req.Outcome) })
	s.reply(w, r, http.StatusOK, &protocol.ResultResponse{Header: header, Status: protocol.StatusOK})
}

// keptLeases are the named worktrees by number; the schema holds the form, so
// one that does not parse is left out.
func keptLeases(named []protocol.KeptLease) []store.KeptLease {
	var out []store.KeptLease
	for _, k := range named {
		job, jobOK := strings.CutPrefix(k.Job, jobPrefix)
		lease, leaseOK := strings.CutPrefix(k.Lease, leasePrefix)
		jobID, jobErr := strconv.ParseInt(job, 10, 64)
		leaseID, leaseErr := strconv.ParseInt(lease, 10, 64)
		if jobOK && leaseOK && jobErr == nil && leaseErr == nil {
			out = append(out, store.KeptLease{JobID: jobID, LeaseID: leaseID})
		}
	}
	return out
}
