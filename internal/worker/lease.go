package worker

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

var errLeaseLost = errors.New("the lease is lost")

// lease holds everything that is sent under one lease. Every message carries
// its fencing token, and once it is lost nothing is sent any more.
type lease struct {
	client *client
	ref    protocol.Lease
	// asking takes the settings and the wanted version of an answer, see
	// Worker.asking.
	asking func() func(*protocol.SentSettings, string)
	// ordered takes the orders of an answer about kept worktrees.
	ordered func(protocol.KeptOrders)
	// onLost stops the session.
	onLost func()

	// mu serializes the sends, so none starts after a lease_lost answer.
	mu   sync.Mutex
	lost atomic.Bool
	// ended is set once the result is taken: the lease is over.
	ended bool
}

func (l *lease) lose() {
	if l.lost.CompareAndSwap(false, true) {
		l.onLost()
	}
}

// send runs one exchange of the lease. status reads the lease status of the
// answer.
func (l *lease) send(path string, req, resp protocol.Message, status func() protocol.LeaseStatus) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lost.Load() || l.ended {
		return errLeaseLost
	}
	err := l.client.call(context.Background(), path, req, resp)
	switch {
	// An unknown or revoked token holds no lease.
	case hasStatus(err, http.StatusUnauthorized):
	case err != nil:
		return err
	case status() != protocol.StatusLeaseLost:
		l.ended = l.ended || path == protocol.PathResult
		return nil
	}
	l.lose()
	return errLeaseLost
}

func (l *lease) heartbeat(note string) error {
	var resp protocol.HeartbeatResponse
	answered := func(*protocol.SentSettings, string) {}
	if l.asking != nil {
		answered = l.asking()
	}
	err := l.send(protocol.PathHeartbeat, &protocol.HeartbeatRequest{Header: header, Lease: l.ref, Note: note},
		&resp, func() protocol.LeaseStatus { return resp.Status })
	// Outside the lock of the sends: a path is checked on the disk.
	if err == nil || errors.Is(err, errLeaseLost) {
		answered(resp.Settings, resp.WantedVersion)
		if l.ordered != nil {
			l.ordered(resp.KeptOrders)
		}
	}
	return err
}

// keep sends a heartbeat every interval until stop is closed, then flushes
// the events with each one. One that is not answered is sent again after
// retry, so a dispatcher that exchanges itself is met again in time. Without an
// answer for timeout the lease is taken as lost. A dispatcher that was down
// spares the lease after its start; one that went on has given the job to
// someone else, and refuses the result under this lease.
func (l *lease) keep(stop <-chan struct{}, every, retry, timeout time.Duration, note func() string, flush func()) {
	expired := time.AfterFunc(timeout, l.lose)
	defer expired.Stop()
	next := time.NewTimer(every)
	defer next.Stop()
	for {
		select {
		case <-stop:
			return
		case <-next.C:
		}
		sent := time.Now()
		err := l.heartbeat(note())
		if errors.Is(err, errLeaseLost) {
			return
		}
		if err == nil && !l.lost.Load() {
			expired.Reset(timeout - time.Since(sent))
		}
		wait := every
		if err != nil {
			wait = min(retry, every)
		}
		next.Reset(wait)
		flush()
	}
}
