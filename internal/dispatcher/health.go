package dispatcher

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"sync"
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

// healthCheck answers GET /healthz.
type healthCheck struct {
	// reactor and reader are the loops it judges, nil for none.
	reactor, reader *Loop
	ping            func(context.Context) error
	now             func() time.Time
	// started is when the server was made.
	started time.Time
	// timeout is that of a request.
	timeout time.Duration
	log     *slog.Logger

	mu sync.Mutex
	// kept is the last answer, nil before the first, and keptAt its time.
	kept   []protocol.HealthPart
	keptAt time.Time
}

func (h *healthCheck) healthz(w http.ResponseWriter, _ *http.Request) {
	parts := h.parts()
	status := http.StatusOK
	if slices.ContainsFunc(parts, func(p protocol.HealthPart) bool { return p.State != protocol.PartOK }) {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, parts)
}

// parts is the state of the parts, computed at most once within healthHolds.
// Requests that come meanwhile wait for that one.
func (h *healthCheck) parts() []protocol.HealthPart {
	h.mu.Lock()
	defer h.mu.Unlock()
	if age := h.now().Sub(h.keptAt); h.kept != nil && age >= 0 && age < healthHolds {
		return h.kept
	}
	// Not the context of the request: a client that leaves must not make the
	// answer of the others "failing".
	ctx, cancel := context.WithTimeout(context.Background(), min(storeCheckTimeout, h.timeout/2))
	defer cancel()
	err := h.ping(ctx)
	if err != nil {
		h.log.Warn("health: the store does not answer", "error", err)
	}
	now := h.now()
	var parts []protocol.HealthPart
	add := func(name string, failing bool) {
		state := protocol.PartOK
		if failing {
			state = protocol.PartFailing
		}
		parts = append(parts, protocol.HealthPart{Name: name, State: state})
	}
	add(protocol.PartStore, err != nil)
	if h.reactor != nil {
		add(protocol.PartReactor, h.reactor.failing(h.started, now))
	}
	if loop := h.reactor; loop != nil && loop.FailingRoutines != nil {
		failing := loop.FailingRoutines(h.started, now)
		for _, name := range failing {
			if !slices.Contains(loop.named, name) {
				h.log.Error("health: a routine had no good run for too long", "routine", name)
			}
		}
		loop.named = failing
		add(protocol.PartRoutines, len(failing) > 0)
	}
	if h.reader != nil {
		add(protocol.PartReader, h.reader.failing(h.started, now))
	}
	h.kept, h.keptAt = parts, now
	return parts
}
