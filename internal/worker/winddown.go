package worker

import (
	"context"
	"sync"
	"time"
)

// windDown ends what still runs when Run leaves its loop: the sessions, and the
// helper with them, get their grace time, which now cuts short.
func (w *Worker) windDown(other *Peer, live map[int]session, running *sync.WaitGroup, stopSessions context.CancelCauseFunc, now <-chan struct{}) {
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
}
