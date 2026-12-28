// What starts something by itself, refine runs, rhythms and patterns, declares
// what it needs of the store and is given it here. So it knows no database, and
// its tests run with a fake in memory.

package dispatcher

import (
	"context"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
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

func (r *Reactor) startTask(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error) {
	return StartTask(ctx, r.store, r.flows, request)
}

// scheduleRefines starts the refine runs that are due.
func (r *Reactor) scheduleRefines(ctx context.Context) error {
	if r.refine == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	return refineSchedule{
		store: r.store, now: r.now, log: r.log, retries: r.scheduleRetries,
		start: func(ctx context.Context, set refineSettings, repo string, why refineRecord) (StartedRefine, error) {
			return startRefine(ctx, r.store, r.refine, set, repo, nil, why)
		},
	}.run(ctx, set, set.Repositories())
}

// startRhythms starts the tasks whose rhythm is due.
func (r *Reactor) startRhythms(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	return rhythmSchedule{
		store: r.store, limits: limitReadsOf(r.store), startTask: r.startTask,
		host: r.rhythmHost, now: r.now, log: r.log, retries: r.rhythmRetries,
		input: func(ctx context.Context, kind, repo string, since, now time.Time) (string, error) {
			if kind == flow.KindLearn {
				return LearnInput(ctx, r.store, repo, since, now)
			}
			return ObserveInput(ctx, r.store, repo, since, now)
		},
	}.run(ctx, set)
}

// observePatterns looks at the patterns of each repository that asks for it.
func (r *Reactor) observePatterns(ctx context.Context) error {
	// Without a tracker no proposal could be written, so no session is spent.
	if r.proposer == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	return patternWatch{
		store: r.store, limits: limitReadsOf(r.store), startTask: r.startTask, comment: r.proposer.CommentProposal, now: r.now, log: r.log,
		input: func(ctx context.Context, repo string, since, now time.Time, lines []string) (string, error) {
			return observeInput(ctx, r.store, repo, since, now, lines)
		},
	}.run(ctx, patternRepositories(set))
}

// RhythmStatuses are the rhythms of the repositories with when each is due next
// and why none starts, as far as the store knows.
func RhythmStatuses(ctx context.Context, s *store.Store, rhythms func(kind string) []config.RepoRhythm,
	now time.Time) ([]protocol.ReadRhythm, error) {
	return rhythmStatuses(ctx, s, limitReadsOf(s), rhythms, now)
}
