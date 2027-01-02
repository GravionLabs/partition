package dispatcher

import (
	"context"
	"encoding/json"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// parts are the parts of the API beside the Server, each with what it keeps.
type parts struct {
	// Those that read.
	blocked    blockedReads
	health     *healthCheck
	idle       *idleTime
	figures    *periodFigures
	openIssues *openIssues
	reachable  *reachable
	checks     *repositoryChecks
	// The settings, and the writes of a person by what they change.
	settings *storedSettings
	work     *runningWork
	issues   *issueRequests
	workers  *workerWrites
}

// newParts makes the parts of the API, once s
// has its clock, log and repositories. Each gets what it needs and never s.
func (s *Server) newParts(opts Options) {
	started := s.now()
	s.callers = &callers{store: s.store, log: s.log, people: newPeople(opts.PersonStreams)}
	s.blocked = blockedReads{issues: opts.Blocked, issuesOf: opts.BlockedOf, unreadableOf: opts.UnreadableOf, flows: s.flows}
	s.health = &healthCheck{
		reactor: opts.Reactor, reader: opts.Reader, ping: s.store.Ping,
		now: s.now, started: started, timeout: s.timeout, log: s.log,
	}
	s.idle = &idleTime{
		store: s.store, repositories: s.repositories, flows: s.flows, blocked: s.blocked, now: s.now, started: started,
	}
	s.figures = &periodFigures{
		callers: s.callers, store: s.store, repositories: s.repositories, now: s.now,
		kept: totalsCache{log: s.log}, readPeriod: readLog(s.store),
	}
	s.openIssues = &openIssues{
		callers: s.callers, store: s.store, github: opts.OpenIssues, held: opts.Held, repositories: s.repositories,
		now: s.now, log: s.log, timeout: s.timeout, stopping: s.stopping,
	}
	s.reachable = &reachable{
		callers: s.callers, store: s.store, list: opts.ReachableRepositories,
		now: s.now, log: s.log, timeout: s.timeout, stopping: s.stopping,
	}
	s.checks = &repositoryChecks{
		callers: s.callers, store: s.store, source: opts.RepositoryCheck,
		now: s.now, timeout: s.timeout, stopping: s.stopping,
	}
	s.newWriteParts(opts)
}

// newWriteParts makes the settings and the writes of a person. What needs a
// transaction they get as a function.
func (s *Server) newWriteParts(opts Options) {
	stored, flows := s.store, s.flows
	s.settings = &storedSettings{
		callers: s.callers, store: s.store, repositories: s.repositories, flows: s.flows, log: s.log,
		changeLabel: func(ctx context.Context, name string, value json.RawMessage, by string,
			guard func(context.Context, store.Tx) error) (bool, error) {
			return changeLabel(ctx, stored, name, value, by, guard)
		},
		changeRepository: func(ctx context.Context, repo, by string,
			edit func(context.Context, store.Tx, *config.Repo, bool) error) (bool, config.Repo, error) {
			return changeRepository(ctx, stored, repo, by, edit)
		},
		removeRepository: func(ctx context.Context, repo, by string, guard func(context.Context, store.Tx) error) error {
			return removeRepository(ctx, stored, repo, by, guard)
		},
		backupCommand: func(ctx context.Context) (*bool, error) { return BackupCommandConfigured(ctx, stored) },
	}
	s.work = &runningWork{
		callers: s.callers, store: s.store, repositories: s.repositories,
		take: func(ctx context.Context, ref store.ItemRef, who taker) error {
			return take(ctx, stored, flows, ref, who, nil)
		},
		moveOn: func(ctx context.Context, ref store.ItemRef, who taker, solve *flow.SolveRequested) error {
			return moveOn(ctx, stored, flows, ref, who, solve)
		},
		dismiss: func(ctx context.Context, ref store.ItemRef, who taker) (bool, error) {
			return dismissTask(ctx, stored, ref, who)
		},
	}
	s.issues = &issueRequests{
		callers: s.callers, store: s.store, writes: opts.Issues, repositories: s.repositories, now: s.now, log: s.log,
	}
	s.workers = &workerWrites{callers: s.callers, store: s.store, listener: opts.WorkerListener, log: s.log}
}
