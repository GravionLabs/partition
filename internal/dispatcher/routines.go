package dispatcher

import (
	"context"
	"log/slog"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// RoutineOptions are what only the routines beside the loop need. What is nil is
// not done.
type RoutineOptions struct {
	// BlockedOf gives the issues of the repositories that wait only for open
	// blockers, and the repositories that were not read yet, see
	// followBlockers; nil knows of none, and then no label is changed.
	BlockedOf func(repos []string) ([]store.BlockedIssue, []string)
	// Issues writes the issues of flaky checks, Dependencies those of
	// dependency alerts and Proposals the proposals.
	Issues       IssueTracker
	Dependencies DependencyTracker
	Proposals    ProposalTracker
	// Seen gets what was read of the proposals, for the web app; nil is one of
	// its own.
	Seen *SeenProposals
	// Onboard reads the pull request of a done onboard task, to hold it to
	// what it has to say.
	Onboard OnboardHost
	// Rhythms is what a start by a rhythm reads of GitHub; without it none
	// about a base starts.
	Rhythms RhythmHost
	// Plans takes the plan label off an issue whose planning task is done; nil
	// leaves it.
	Plans PlanTracker
	// Breakdowns reads the Features with the breakdown label and takes the
	// label off; without it no label starts a breakdown.
	Breakdowns BreakdownTracker
	// Refine reads the issues of the refine runs that start by themselves; nil
	// starts none.
	Refine RefineSource
	// Version is that of the running binary; an update of the instance goes on
	// only with it (updateworkers.go).
	Version string

	// The settings below are used only without ReactorOptions.Repositories.

	// ReleaseRepos are the repositories whose milestones are read,
	// MilestoneRepos those where a done one starts a release and a released one
	// is closed.
	ReleaseRepos   []string
	MilestoneRepos []string
	// FlakyIssues says whether a flaky check of this repository gets an issue;
	// nil creates none.
	FlakyIssues func(repo string) bool
	// DependencyRepos are the repositories whose dependency alerts get an
	// issue.
	DependencyRepos []string
	// ProposalRepos are the repositories for which the report of a watching
	// session and the findings of published reports and of project reviews are
	// written as issues.
	ProposalRepos []string
	// BreakdownRepos are the repositories in which the issues of a done
	// breakdown are written as sub-issues, which ReactorOptions.Refinements
	// does.
	BreakdownRepos []string
	// PatternRepos are the repositories in which a pattern of disturbances
	// starts an observation (observe_patterns).
	PatternRepos []string
	// ReviewProposals are the limit and labels of the proposals of project
	// reviews; nil uses the defaults.
	ReviewProposals func(repo string) config.ReviewProposals
}

// routines is the list of the recurring work beside the loop, in the order in
// which ProcessAll runs it. Each is a struct that names what it needs and is
// given it here, and none holds the loop. Those built from r are still to be
// taken apart; TestTheRoutinesNameWhatTheyNeed lists them. State in memory
// belongs to one routine, or is a type with a lock of its own.
func routines(r *Reactor, of RoutineOptions) []routine {
	s, flows, repos, now, log, every := r.store, r.flows, r.repositories, r.now, r.log, r.sweep
	observing, reads := &observations{}, &refineReads{}
	startTask := func(ctx context.Context, request TaskRequest) (store.ItemRef, bool, error) {
		return StartTask(ctx, s, flows, request)
	}
	return []routine{
		(&milestoneReads{
			store: s, settings: func() milestoneSettings { return repos.current() }, host: r.releaseHost, flows: flows,
			now: now, log: log, onDefault: map[string]bool{},
		}).routine(),
		flakyReports{store: s, issues: of.Issues, now: now, log: log, retries: map[flakyCheck]retry{}}.
			routine(every, func() flakySettings { return repos.current() }),
		alertReports{
			store: s, settings: func() alertSettings { return repos.current() }, tracker: of.Dependencies,
			now: now, log: log, missing: map[string]bool{},
		}.routine(every),
		r.redBaseRoutine(),
		r.releaseSyncRoutine(),
		onboardChecks{store: s, host: of.Onboard, log: log, calls: newCallRetries(now)}.routine(every),
		r.replayRoutine(),
		plans{
			store: s, settings: func() planSettings { return repos.current() }, tracker: of.Plans, startTask: startTask,
			log: log, calls: newCallRetries(now),
		}.routine(every),
		breakdowns{
			store: s, settings: func() breakdownSettings { return repos.current() }, tracker: of.Breakdowns, issues: r.refinements,
			limits: limitReadsOf(s), startTask: startTask, now: now, log: log, writes: newCallRetries(now), calls: newCallRetries(now),
		}.routine(every),
		acceptanceOf(s, repos, r.accepted, r.issueReleases, reads, now, log).routine(every),
		newRefiner(s, flows, of.Refine, r.accepted != nil, refiner{
			pin:     func(ctx context.Context) (context.Context, refineRunSettings) { return repos.pin(ctx) },
			tracker: r.refinements, releases: r.issueReleases, reads: reads, now: now, log: log,
		}).routine(every),
		(&waitsFollower{
			store: s, settings: func() waitSettings { return repos.current() }, flows: flows, blockedOf: of.BlockedOf,
		}).routine(every),
		baseMoves{store: s, flows: flows}.routine(every),
		patternWatch{
			store: s, limits: limitReadsOf(s), startTask: startTask, tracker: of.Proposals, now: now, log: log, observing: observing,
			input: func(ctx context.Context, repo string, since, now time.Time, lines []string) (string, error) {
				return observeInput(ctx, s, repo, since, now, lines)
			},
		}.routine(every, func() patternSettings { return repos.current() }),
		rhythmSchedule{
			store: s, limits: limitReadsOf(s), startTask: startTask, host: of.Rhythms, now: now, log: log,
			retries: map[string]retry{}, observing: observing,
			input: func(ctx context.Context, kind, repo string, since, now time.Time) (string, error) {
				if kind == flow.KindLearn {
					return LearnInput(ctx, s, repo, since, now)
				}
				return ObserveInput(ctx, s, repo, since, now)
			},
		}.routine(every, func() rhythmSettings { return repos.current() }),
		proposalRunOf(s, repos, of, now, log).routine(every),
		workersUpdate{store: s, version: of.Version, started: now(), now: now, log: log}.routine(every),
	}
}

// acceptanceOf gives the routine of the accepted label what it uses of the refine
// runs.
func acceptanceOf(s *store.Store, repos *repositoryStates, host AcceptedLabelHost, releases *IssueReleases, reads *refineReads,
	now func() time.Time, log *slog.Logger) acceptance {
	collecting := collectingLabel{store: s, reads: reads}
	return acceptance{
		store: s, pin: func(ctx context.Context) (context.Context, acceptSettings) { return repos.pin(ctx) },
		host: host, releases: releases, judgeCollecting: collecting.judge, releaseOver: collecting.over,
		log: log, calls: newCallRetries(now),
	}
}

// proposalRunOf gives the routine of the proposals the parts of its sources.
func proposalRunOf(s *store.Store, repos *repositoryStates, of RoutineOptions, now func() time.Time, log *slog.Logger) proposalRun {
	seen := of.Seen
	if seen == nil {
		seen = &SeenProposals{}
	}
	writer := proposalWriter{store: s, tracker: of.Proposals, log: log}
	protected := func(repo string) []string { return repos.current().ProtectedPaths(repo) }
	return proposalRun{
		tracker: of.Proposals, settings: func() proposalRunSettings { return repos.current() },
		pass: proposalPass{
			store: s, tracker: of.Proposals, now: now, log: log, memory: newProposalMemory(seen),
			entries: entryProposals{store: s, writer: writer, protected: protected,
				patternTasks: func(ctx context.Context, repo string) (map[int][]patternNote, error) {
					return patternTasks(ctx, s, repo)
				}},
			rules:    ruleProposals{writer: writer, protected: protected},
			findings: findingProposals{store: s, writer: writer, protected: protected},
			reviews:  reviewFindings{s},
			points:   checkPoints{s},
			patterns: patternProposals{store: s, writer: writer, protected: protected, now: now},
		},
		figures: proposalMeasures{
			store: s, tracker: of.Proposals,
			effect: func(ctx context.Context, q report.EffectQuery) (report.Effect, error) {
				return report.ReadEffect(ctx, s, q)
			},
			retries: map[string]retry{}, now: now, log: log,
		},
	}
}
