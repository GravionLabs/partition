// What starts something by itself, refine runs, rhythms and patterns, and what
// writes the proposals declares what it needs of the store and is given it here.
// So it knows no database, and its tests run with a fake in memory.

package dispatcher

import (
	"context"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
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

// startRhythms starts the tasks whose rhythm is due. retries holds the wait of
// each repository that could not be read.
func (r *Reactor) startRhythms(ctx context.Context, retries map[string]retry) error {
	ctx, set := r.pin(ctx)
	return rhythmSchedule{
		store: r.store, limits: limitReadsOf(r.store), startTask: r.startTask,
		host: r.rhythmHost, now: r.now, log: r.log, retries: retries, observing: &r.observing,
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
		store: r.store, limits: limitReadsOf(r.store), startTask: r.startTask, comment: r.proposer.CommentProposal, now: r.now, log: r.log, observing: &r.observing,
		input: func(ctx context.Context, repo string, since, now time.Time, lines []string) (string, error) {
			return observeInput(ctx, r.store, repo, since, now, lines)
		},
	}.run(ctx, patternRepositories(set))
}

// propose writes the proposals that are due and records the states of the
// written ones.
func (r *Reactor) propose(ctx context.Context, memory proposalMemory) error {
	if r.proposer == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	writer := proposalWriter{store: r.store, create: r.proposer.CreateProposal, log: r.log}
	protected := func(repo string) []string { return r.repositories().ProtectedPaths(repo) }
	return proposalPass{
		store: r.store, settings: set, list: r.proposer.Proposals, writeRule: r.writeRule, now: r.now, log: r.log,
		memory: memory,
		entries: entryProposals{store: r.store, writer: writer, protected: protected,
			patternTasks: func(ctx context.Context, repo string) (map[int][]patternNote, error) {
				return patternTasks(ctx, r.store, repo)
			}},
		findings: findingProposals{store: r.store, writer: writer, protected: protected, reviews: set.ReviewProposals},
		reviews:  reviewFindings{r.store},
		points:   checkPoints{r.store},
		patterns: patternProposals{store: r.store, writer: writer, protected: protected, now: r.now},
	}.run(ctx)
}

// recordProposal writes a record of a proposal to the log.
func (r *Reactor) recordProposal(ctx context.Context, typ, key string, record proposalRecord) error {
	return recordProposal(ctx, r.store, typ, key, record)
}

// SeenProposal returns what was read of a proposal since the start.
func (r *Reactor) SeenProposal(repo string, number int) (SeenProposal, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen, ok := r.proposalSeen[strings.ToLower(repo)][number]
	return seen, ok
}

// measureProposals writes the figure on each completed proposal that is due.
// retries holds the wait of each whose comment failed.
func (r *Reactor) measureProposals(ctx context.Context, retries map[string]retry) error {
	if r.proposer == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	return proposalMeasures{
		store: r.store, settings: set, list: r.proposer.Proposals, comment: r.proposer.CommentProposal,
		effect: func(ctx context.Context, q report.EffectQuery) (report.Effect, error) {
			return report.ReadEffect(ctx, r.store, q)
		},
		retries: retries, now: r.now, log: r.log,
	}.run(ctx)
}

// RhythmStatuses are the rhythms of the repositories with when each is due next
// and why none starts, as far as the store knows.
func RhythmStatuses(ctx context.Context, s *store.Store, rhythms func(kind string) []config.RepoRhythm,
	now time.Time) ([]protocol.ReadRhythm, error) {
	return rhythmStatuses(ctx, s, limitReadsOf(s), rhythms, now)
}
