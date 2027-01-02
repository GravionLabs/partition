// What starts something by itself, refine runs, rhythms and patterns, and what
// writes the proposals declares what it needs of the store. The routines are
// given it in routines.go, the refine runs here. So they know no database, and
// their tests run with a fake in memory.

package dispatcher

import (
	"context"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// repoEventStore reads the events of no item.
type repoEventStore interface {
	// RepoEventsSince returns those of a source and type that were stored at
	// since or later, in order.
	RepoEventsSince(ctx context.Context, source, typ string, since time.Time) ([]store.Event, error)
}

// appendStore writes to the log.
type appendStore interface {
	// AppendEvent stores an event once by its source and key; for one that is
	// there already it returns that one's position and true.
	AppendEvent(ctx context.Context, ev store.NewEvent) (position int64, duplicate bool, err error)
}

// eventByKeyStore reads one event of the log.
type eventByKeyStore interface {
	// EventByKey returns the event of a source with the key, nil without one.
	EventByKey(ctx context.Context, source, key string) (*store.Event, error)
}

// observations lets one routine at a time look at the running observations and
// start one: both the patterns and the rhythms start them, and only one runs. It
// is held from the look to the start.
type observations struct{ sync.Mutex }

// scheduleRefines starts the refine runs that are due. retries holds the wait
// of each repository whose run could not be started.
func (r *Reactor) scheduleRefines(ctx context.Context, retries map[string]retry) error {
	if r.refine == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	return refineSchedule{
		store: r.store, now: r.now, log: r.log, retries: retries,
		start: func(ctx context.Context, set refineSettings, repo string, why refineRecord) (StartedRefine, error) {
			return startRefine(ctx, r.store, r.refine, set, repo, nil, why)
		},
	}.run(ctx, set, set.Repositories())
}

// RhythmStatuses are the rhythms of the repositories with when each is due next
// and why none starts, as far as the store knows.
func RhythmStatuses(ctx context.Context, s *store.Store, rhythms func(kind string) []config.RepoRhythm,
	now time.Time) ([]protocol.ReadRhythm, error) {
	return rhythmStatuses(ctx, s, limitReadsOf(s), rhythms, now)
}
