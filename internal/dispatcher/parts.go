package dispatcher

// newParts makes the parts of the API that have a state of their own, once s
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
}
