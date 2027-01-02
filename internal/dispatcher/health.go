package dispatcher

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	// missedPasses is how many intervals of a loop may go by without a good
	// pass before its part is failing.
	missedPasses = 3
	// healthHolds is how long an answer is given again: the route takes no
	// token, so many requests cost one read of the store.
	healthHolds = 5 * time.Second
	// storeCheckTimeout bounds that read, at most half a request's time.
	storeCheckTimeout = 2 * time.Second
)

// Loop is a loop of the dispatcher that GET /healthz judges by the time of its
// last good pass.
type Loop struct {
	// LastGood is when the loop last ended a pass without an error, zero
	// before the first. It must not block on a running pass.
	LastGood func() time.Time
	// Every is the interval of the loop.
	Every time.Duration
	// FailingRoutines names the routines beside the loop that had no good run
	// for too long, for a server that serves since started; nil gives the
	// answer no such part. It must not wait for a run.
	FailingRoutines func(started, now time.Time) []string
	// named are those of the last answer, which the log names already.
	named []string
}

// failing says whether no pass ended well within missedPasses intervals. A
// server that started since the last one counts from its start.
func (l *Loop) failing(started, now time.Time) bool {
	last := l.LastGood()
	if last.Before(started) {
		last = started
	}
	return now.Sub(last) > missedPasses*l.Every
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	parts := s.health()
	status := http.StatusOK
	if slices.ContainsFunc(parts, func(p protocol.HealthPart) bool { return p.State != protocol.PartOK }) {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, parts)
}

// health is the state of the parts, computed at most once within healthHolds.
// Requests that come meanwhile wait for that one.
func (s *Server) health() []protocol.HealthPart {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	if age := s.now().Sub(s.healthAt); s.healthParts != nil && age >= 0 && age < healthHolds {
		return s.healthParts
	}
	// Not the context of the request: a client that leaves must not make the
	// answer of the others "failing".
	ctx, cancel := context.WithTimeout(context.Background(), min(storeCheckTimeout, s.timeout/2))
	defer cancel()
	err := s.pingStore(ctx)
	if err != nil {
		s.log.Warn("health: the store does not answer", "error", err)
	}
	now := s.now()
	var parts []protocol.HealthPart
	add := func(name string, failing bool) {
		state := protocol.PartOK
		if failing {
			state = protocol.PartFailing
		}
		parts = append(parts, protocol.HealthPart{Name: name, State: state})
	}
	add(protocol.PartStore, err != nil)
	if s.reactorLoop != nil {
		add(protocol.PartReactor, s.reactorLoop.failing(s.started, now))
	}
	if loop := s.reactorLoop; loop != nil && loop.FailingRoutines != nil {
		failing := loop.FailingRoutines(s.started, now)
		for _, name := range failing {
			if !slices.Contains(loop.named, name) {
				s.log.Error("health: a routine had no good run for too long", "routine", name)
			}
		}
		loop.named = failing
		add(protocol.PartRoutines, len(failing) > 0)
	}
	if s.readerLoop != nil {
		add(protocol.PartReader, s.readerLoop.failing(s.started, now))
	}
	s.healthParts, s.healthAt = parts, now
	return parts
}
