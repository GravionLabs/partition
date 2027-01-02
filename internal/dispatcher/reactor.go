package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Defaults of ReactorOptions.
const (
	DefaultSweep = 30 * time.Second
	// listenRetry is the pause before a lost listen connection is opened
	// again; the sweep covers the gap.
	listenRetry = 5 * time.Second
)

// Types of the events the reaction loop writes.
const (
	// EventMergeRequested records a merge action of a flow; the merge itself
	// reacts to it.
	EventMergeRequested = "item.merge_requested"
	// EventMergeHeld records a merge action of a flow during a pause. Once
	// the pause ends, the merge is asked for with its payload.
	EventMergeHeld = "item.merge_held"
	// EventPullReadRequested records a read action of a flow; its outcome is
	// flow.EventPullRead.
	EventPullReadRequested = "item.pull_read_requested"
	// EventClaimReleased records the end of a claim a flow gave back; its
	// payload is a flow.Claim.
	EventClaimReleased = "item.claim_released"
)

// InWork tells a claim which items are in work, those whose files the new
// items should stay away from: a merged or handed-over item is not, and nor is
// a withdrawn one. One at merge is, but takes no place of the limit.
func InWork() store.InWork {
	return store.InWork{
		Accepted: events.ItemAccepted, Withdrawn: events.ItemWithdrawn,
		Ended:   []string{flow.StepMerged, flow.StepHandover, flow.StepClosed, flow.StepDone},
		Merging: flow.StepMerge,
	}
}

// inWorkOf is InWork with the limits of open items of the repositories, without
// the items on a version of the flows that is gone.
func inWorkOf(repos ReadRepositories, flows *flow.Registry) store.InWork {
	work := InWork()
	work.Oldest = flows.Oldest()
	work.Limits = repos.OpenItemsLimits()
	return work
}

// ReactorOptions configure a Reactor.
type ReactorOptions struct {
	// Store holds the log, the items and the jobs. Required.
	Store *store.Store
	// Flows are the flows items are decided by; nil is flow.Builtin().
	Flows *flow.Registry
	// Route gives the flow, its version and the policy of the items of a
	// repository whose issue has the labels at its acceptance; version zero is
	// the latest. It is asked until an item is accepted; the item keeps the
	// version and policy of then. Required.
	Route func(repo string, labels []string) (flowName string, version int, policy flow.Policy, err error)
	// Repositories gives the current repositories and their settings; with it
	// Route, TaskPolicy, ReleasePolicy, CloseIssues, FlakyIssues,
	// ProtectedPaths, RedBaseRepos, RedRepairRepos, ProposalRepos, LearnRepos and
	// BreakdownRepos are not used. A decision, and
	// each other piece of work of a pass, asks once.
	Repositories func() ReactorRepositories
	// TaskPolicy gives the policy of a task of a kind in a repository,
	// flow.ErrRepoNotConfigured for one that is not configured; nil
	// configures none. It is asked until the task has one.
	TaskPolicy func(repo, kind string) (flow.Policy, error)
	// ReleasePolicy gives the policy of a release of a repository,
	// flow.ErrRepoNotConfigured for one without a release section; nil
	// configures none. It is asked until the release has one.
	ReleasePolicy func(repo string) (flow.Policy, error)
	// Releases is what a release asks of the code host; nil fails each call.
	Releases ReleaseHost
	// ReleaseRepos are the repositories whose milestones are read,
	// MilestoneRepos those where a done one starts a release and a released one
	// is closed.
	ReleaseRepos   []string
	MilestoneRepos []string
	// BlockedOf gives the issues of the repositories that wait only for open
	// blockers, and the repositories that were not read yet, see
	// followBlockers; nil knows of none, and then no label is changed.
	BlockedOf func(repos []string) ([]store.BlockedIssue, []string)
	// Tracker receives the writes to the tracker; nil fails each write,
	// and the failure is recorded as an event.
	Tracker Tracker
	// CodeHost merges; nil fails each merge, and the failure is recorded as
	// an event.
	CodeHost CodeHost
	// Trains builds the branches of merge trains; nil refuses every train.
	Trains TrainHost
	// Gate has the two steps of CI of partition's own repository; nil fails each
	// merge of a head that has only the light check.
	Gate GateHost
	// CloseIssues says whether the merge of the pull request of an item, by the
	// dispatcher or a person, closes its issue in this repository; nil closes
	// none.
	CloseIssues func(repo string) bool
	// DeleteBranches says whether the branch of the merged pull request of an
	// item is deleted in this repository; nil deletes none.
	DeleteBranches func(repo string) bool
	// ProtectedPaths are the paths protected in a repository on top of the list
	// of the binary; nil protects none.
	ProtectedPaths func(repo string) []string
	// RequiredChecksOnly says whether a merge waits only for the required checks
	// in this repository; nil waits for every check.
	RequiredChecksOnly func(repo string) bool
	// Closed is called after such a close with the repository, so that its
	// reader can look for the issues that waited. It must not block. May be nil.
	Closed func(repo string)
	// FlakyIssues says whether a flaky check of this repository gets an issue,
	// which Issues writes; nil, of either, creates none.
	FlakyIssues func(repo string) bool
	Issues      IssueTracker
	// DependencyRepos are the repositories whose dependency alerts get an
	// issue, which Dependencies writes; nil, of either, writes none.
	// DependencyBase gives their base branch.
	DependencyRepos []string
	DependencyBase  func(repo string) string
	Dependencies    DependencyTracker
	// RedBaseRepos are the repositories whose base, when it turns red, gets
	// a task of the kind flow.KindRedBase.
	RedBaseRepos []string
	// RedRepairRepos are those of RedBaseRepos whose repair the dispatcher
	// releases itself; it needs Marks and RedRepairs.
	RedRepairRepos []string
	// RedRepairs writes the issues of those repairs.
	RedRepairs RedRepairTracker
	// ProposalRepos are the repositories for which the report of a watching
	// session and the findings of published reports and of project reviews are
	// written as issues, which Proposals does; nil writes none.
	ProposalRepos []string
	// PatternRepos are the repositories in which a pattern of disturbances
	// starts an observation (observe_patterns).
	PatternRepos []string
	Proposals    ProposalTracker
	// BreakdownRepos are the repositories in which the issues of a done
	// breakdown are written as sub-issues, which Refinements does.
	BreakdownRepos []string
	// ReviewProposals are the limit and labels of the proposals of project
	// reviews; nil uses the defaults.
	ReviewProposals func(repo string) config.ReviewProposals
	// Refinements reads the issues of a refine run and writes its collecting
	// issue; nil writes none.
	Refinements RefinementTracker
	// LearnRepos are the repositories whose proposals of learn tasks are
	// written as issues with Proposals, whatever ProposalRepos says.
	LearnRepos []string
	// Sync is what the sessions that resolve a conflict of a release pull
	// request ask of the code host; nil fails each call.
	Sync SyncHost
	// Onboard reads the pull request of a done onboard task, to hold it to
	// what it has to say; nil checks none.
	Onboard OnboardHost
	// Plans takes the plan label off an issue whose planning task is done; nil
	// leaves it.
	Plans PlanTracker
	// Breakdowns reads the Features with the breakdown label and takes the
	// label off; without it no label starts a breakdown.
	Breakdowns BreakdownTracker
	// AcceptedLabels writes the comment about an accepted label and takes the
	// label off; without it, Marks or Writes the label accepts nothing.
	AcceptedLabels AcceptedLabelHost
	// Marks writes the ready mark of a recorded release (ReleaseIssue); nil
	// writes none.
	Marks MarkTracker
	// Writes is what the writes of the web app on an issue ask of GitHub
	// (ReadyIssue, GiveToRefinement); nil refuses them.
	Writes IssueWriteHost
	// Refine reads the issues of the refine runs that start by themselves; nil
	// starts none.
	Refine RefineSource
	// Rhythms is what a start by a rhythm reads of GitHub; without it none
	// starts.
	Rhythms RhythmHost
	// Replays writes the branches and issues of replay runs; nil writes none.
	Replays ReplayHost
	// Version is that of the running binary; an update of the instance goes on
	// only with it (updateworkers.go).
	Version string
	// Now is the clock of the timers, of those runs and of the rhythms; nil is
	// time.Now.
	Now func() time.Time
	// Sweep is the interval of the sweep that covers lost notifications.
	Sweep time.Duration
	// ConflictPause is the wait before a pull request is read again whose
	// conflicts are not known yet; zero is DefaultConflictPause.
	ConflictPause time.Duration
	// Logger receives the errors and decisions; nil discards them.
	Logger *slog.Logger
}

// Reactor is the reaction loop: it hands the events of each item, in order,
// to the item's flow and stores each decision with its jobs in one
// transaction.
type Reactor struct {
	// trainMu guards the stored merge trains, trainCI when the answer that a
	// base runs CI for trains is asked for again, under mu.
	trainMu sync.Mutex
	trainCI map[string]time.Time
	trains  TrainHost
	gate    GateHost
	// gateWaits holds the merges that wait for the whole gate, by the key of their
	// request, and statusMissing that the log named the missing right. Both are
	// under mu; after a restart each merge is read at once.
	gateWaits     map[string]gateWait
	statusMissing bool
	// repositories gives the current repositories, see state.
	repositories func() ReactorRepositories

	store   *store.Store
	flows   *flow.Registry
	route   func(repo string, labels []string) (string, int, flow.Policy, error)
	tasks   func(repo, kind string) (flow.Policy, error)
	tracker Tracker
	host    CodeHost
	// blockedOf is ReactorOptions.BlockedOf, nil without it.
	blockedOf func(repos []string) ([]store.BlockedIssue, []string)

	releases                     func(repo string) (flow.Policy, error)
	releaseHost                  ReleaseHost
	releaseRepos, milestoneRepos []string
	// onDefault holds the merges seen on the default branch, which stay there.
	// Only the routine of the milestones uses it.
	onDefault map[string]bool
	// runner runs the routines beside the loop.
	runner *runner
	now    func() time.Time
	// started is when this loop was made, version that of the binary.
	started time.Time
	version string
	sweep   time.Duration
	pause   time.Duration
	log     *slog.Logger

	closeIssues func(repo string) bool
	// deleteBranches is ReactorOptions.DeleteBranches.
	deleteBranches func(repo string) bool
	protectedPaths func(repo string) []string
	// requiredChecksOnly is that of ReactorOptions.
	requiredChecksOnly func(repo string) bool
	closed             func(repo string)
	// passed is when a pass last ended without an error.
	passed atomic.Pointer[time.Time]
	mu     sync.Mutex
	// retries holds the writes tried by time that failed in this process, each
	// kind of an item by itself. After a restart each open one is tried at once.
	retries map[timedWrite]retry
	// mergeWaits holds the merges that wait for that of another item, by the
	// key of their request. After a restart each is read at once.
	mergeWaits map[string]mergeWait
	// flakyRetries holds the reports of flaky checks that wait, by repository
	// and check.
	flakyRetries    map[flakyCheck]retry
	flakyIssues     func(repo string) bool
	issues          IssueTracker
	dependencies    DependencyTracker
	dependencyRepos []string
	// alertsMissing holds the repositories whose alerts could not be read
	// since the start, for one line in the log each.
	alertsMissing  map[string]bool
	dependencyBase func(repo string) string
	redBaseRepos   []string
	redRepairRepos []string
	redRepairs     RedRepairTracker
	syncHost       SyncHost
	onboardHost    OnboardHost
	// syncRetries holds the calls of the sync of releases that failed, by the
	// key of what is owed.
	syncRetries     map[string]retry
	plans           PlanTracker
	proposalRepos   []string
	reviewProposals func(repo string) config.ReviewProposals
	learnRepos      []string
	patternRepos    []string
	// waits is what the log last said of each released issue that waits for a
	// blocker, by ref in lower case; nil before it was read.
	waits       map[string]issueWait
	proposer    ProposalTracker
	refinements RefinementTracker
	// refineRetries holds the wait of each run whose collecting issue could
	// not be written, refineRead when its issues were last read.
	refineRetries map[string]retry
	refineRead    map[string]time.Time
	// refineIdle holds, for each run, the numbers of its answers and of their
	// tasks when there was nothing to do with them.
	refineIdle map[string]string
	// proposalRetries holds the wait of each repository whose proposals could
	// not be read or written, proposalRead when its states were last read.
	proposalRetries map[string]retry
	// breakdownRetries holds the wait of each breakdown whose issues could not
	// be written, breakdownRepos is ReactorOptions.BreakdownRepos.
	breakdownRetries map[string]retry
	breakdownRepos   []string
	// measureRetries holds the wait of each proposal whose comment with the
	// figure could not be written.
	measureRetries map[string]retry
	proposalRead   map[string]time.Time
	// proposalSeen holds what that read found of each proposal, by repository
	// in lower case and number, see SeenProposal.
	proposalSeen map[string]map[int]SeenProposal
	// planRetries holds the removals of a plan label that failed, by the key
	// of their request.
	planRetries map[string]retry
	// labels is ReactorOptions.Breakdowns; labelRetries holds the reads and
	// removals that failed, by the key of their request.
	labels       BreakdownTracker
	labelRetries map[string]retry

	refine RefineSource
	// scheduleRetries holds the wait of each repository whose run that was due
	// could not be started.
	scheduleRetries map[string]retry
	rhythmHost      RhythmHost
	// rhythmRetries holds the wait of each repository that could not be read
	// for its rhythm.
	rhythmRetries map[string]retry

	marks  MarkTracker
	writes IssueWriteHost
	// accepted is ReactorOptions.AcceptedLabels; its failed calls are in
	// labelRetries too.
	accepted AcceptedLabelHost
	replays  ReplayHost

	// releaseMu lets one write of a release run at a time; markRetries holds
	// those that failed, by the key of their record.
	releaseMu   sync.Mutex
	markRetries map[string]retry

	// fault, when set, runs in the transaction of a decision before the
	// commit. Tests use it to fail a decision after its writes.
	fault func(ctx context.Context, tx store.Tx) error
}

// NewReactor returns a reaction loop.
func NewReactor(opts ReactorOptions) (*Reactor, error) {
	if opts.Store == nil {
		return nil, errors.New("dispatcher: a reaction loop needs a store")
	}
	r := &Reactor{
		store: opts.Store, flows: opts.Flows, route: opts.Route, tasks: opts.TaskPolicy, tracker: opts.Tracker, host: opts.CodeHost,
		trains: opts.Trains, gate: opts.Gate, gateWaits: map[string]gateWait{}, version: opts.Version, trainCI: map[string]time.Time{}, now: opts.Now, sweep: opts.Sweep, pause: opts.ConflictPause, log: opts.Logger,
		closeIssues: opts.CloseIssues, protectedPaths: opts.ProtectedPaths, requiredChecksOnly: opts.RequiredChecksOnly, deleteBranches: opts.DeleteBranches, closed: opts.Closed, retries: map[timedWrite]retry{}, mergeWaits: map[string]mergeWait{},
		flakyIssues: opts.FlakyIssues, issues: opts.Issues, flakyRetries: map[flakyCheck]retry{},
		redBaseRepos: opts.RedBaseRepos, redRepairRepos: opts.RedRepairRepos, redRepairs: opts.RedRepairs,
		syncHost: opts.Sync, onboardHost: opts.Onboard, syncRetries: map[string]retry{},
		dependencyRepos: opts.DependencyRepos, dependencyBase: opts.DependencyBase,
		dependencies: opts.Dependencies, alertsMissing: map[string]bool{},
		releases: opts.ReleasePolicy, releaseHost: opts.Releases, blockedOf: opts.BlockedOf,
		releaseRepos: opts.ReleaseRepos, milestoneRepos: opts.MilestoneRepos,
		onDefault: map[string]bool{},
		plans:     opts.Plans, planRetries: map[string]retry{},
		labels: opts.Breakdowns, labelRetries: map[string]retry{},
		proposalRepos: opts.ProposalRepos, patternRepos: opts.PatternRepos, learnRepos: opts.LearnRepos, proposer: opts.Proposals,
		proposalRetries: map[string]retry{}, breakdownRetries: map[string]retry{}, breakdownRepos: opts.BreakdownRepos, measureRetries: map[string]retry{}, proposalRead: map[string]time.Time{},
		proposalSeen:    map[string]map[int]SeenProposal{},
		reviewProposals: opts.ReviewProposals,
		marks:           opts.Marks, markRetries: map[string]retry{}, writes: opts.Writes, accepted: opts.AcceptedLabels,
		refine: opts.Refine, scheduleRetries: map[string]retry{},
		replays:    opts.Replays,
		rhythmHost: opts.Rhythms, rhythmRetries: map[string]retry{},
		refinements: opts.Refinements, refineRetries: map[string]retry{}, refineRead: map[string]time.Time{}, refineIdle: map[string]string{},
	}
	r.repositories = opts.Repositories
	if r.repositories == nil {
		r.repositories = func() ReactorRepositories { return fixedReactor{r} }
	}
	if r.route == nil && opts.Repositories == nil {
		return nil, errors.New("dispatcher: a reaction loop needs a route to policies")
	}
	if r.tasks == nil {
		r.tasks = func(string, string) (flow.Policy, error) { return flow.Policy{}, flow.ErrRepoNotConfigured }
	}
	if r.releases == nil {
		r.releases = func(string) (flow.Policy, error) { return flow.Policy{}, flow.ErrRepoNotConfigured }
	}
	if r.now == nil {
		r.now = time.Now
	}
	r.started = r.now()
	if r.flows == nil {
		r.flows = flow.Builtin()
	}
	if r.sweep <= 0 {
		r.sweep = DefaultSweep
	}
	if r.pause <= 0 {
		r.pause = DefaultConflictPause
	}
	if r.log == nil {
		r.log = slog.New(slog.DiscardHandler)
	}
	if r.closeIssues == nil {
		r.closeIssues = func(string) bool { return false }
	}
	if r.closed == nil {
		r.closed = func(string) {}
	}
	r.runner = newRunner(r.routines(), r.now, r.sweep, r.log)
	return r, nil
}

type reactorStateKey struct{ reactor *Reactor }

// pin returns the state of the repositories that the work of ctx sees: the one
// pinned before, else the current one, which it pins.
func (r *Reactor) pin(ctx context.Context) (context.Context, ReactorRepositories) {
	if set, ok := ctx.Value(reactorStateKey{r}).(ReactorRepositories); ok {
		return ctx, set
	}
	set := r.repositories()
	return context.WithValue(ctx, reactorStateKey{r}, set), set
}

// slowAfter is the time after which a pass of the loop, a run of a routine and a
// read of the milestones of a repository are in the log with their duration.
const slowAfter = 10 * time.Second

// Run reacts until ctx ends: after each notification of a new event, and
// every Sweep in case a notification was lost. The routines run beside it, and
// the same notification wakes those that ask for it; Run returns once they have
// ended too.
func (r *Reactor) Run(ctx context.Context) {
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
		r.runner.wake()
	}
	if err := r.logHeldBack(ctx); err != nil && ctx.Err() == nil {
		r.log.Error("reading the open items on a version that is gone failed", "error", err)
	}
	go func() {
		for ctx.Err() == nil {
			if err := r.store.Listen(ctx, notify); err != nil && ctx.Err() == nil {
				r.log.Warn("listening for events failed", "error", err)
				select {
				case <-ctx.Done():
				case <-time.After(listenRetry):
				}
			}
		}
	}()
	waitForRoutines := r.runner.start(ctx)
	ticker := time.NewTicker(r.sweep)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			waitForRoutines()
			return
		case <-wake:
		case <-ticker.C:
		}
		if err := r.pass(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("reaction failed", "error", err)
		}
	}
}

// ProcessAll runs the routines that are due once, in the order of their list, and
// then does one pass of the loop. Run does them beside each other.
func (r *Reactor) ProcessAll(ctx context.Context) error {
	return errors.Join(r.runner.runAllDue(ctx), r.pass(ctx))
}

// pass is one pass of the loop: it fires the timers that are due, reports the flaky checks, the
// dependency alerts and
// starts or drops the tasks of red bases, starts the sessions of conflicting
// release pull requests, notes for the items that wait for their checks that
// their base has moved, starts the tasks whose rhythm is due, the planning
// tasks that are asked for, the refine runs that are due and the tasks of the
// refine runs and writes the proposals that are due, then
// processes every item with an event after its processed position, a merge
// without an outcome or a close that is not done and whose wait is over, and
// last works the answers of the refine runs in, writes the refined issues that
// need no person and writes the collecting issues that are due. An
// item that fails is logged and skipped; the others go on.
func (r *Reactor) pass(ctx context.Context) error {
	begin := r.now()
	err := errors.Join(r.processAll(ctx), r.trainDriver().run(ctx))
	if took := r.now().Sub(begin); took > slowAfter {
		r.log.Warn("a pass of the reaction loop was slow", "duration", took)
	}
	if err == nil {
		now := r.now()
		r.passed.Store(&now)
	}
	return err
}

// Loop is the reaction loop as GET /healthz judges it: by the last pass
// that ended without an error, and the routines beside it. It never waits for
// a running pass or a run.
func (r *Reactor) Loop() *Loop {
	return &Loop{Every: r.sweep, FailingRoutines: r.runner.failing, LastGood: func() time.Time {
		if at := r.passed.Load(); at != nil {
			return *at
		}
		return time.Time{}
	}}
}

// processAll is a pass without the merge trains.
func (r *Reactor) processAll(ctx context.Context) error {
	failed := errors.Join(r.fireTimers(ctx), r.reportFlaky(ctx), r.reportAlerts(ctx), r.redBases(ctx), r.redRepairsDue(ctx), r.syncReleases(ctx), r.checkOnboards(ctx), r.startPlans(ctx), r.runReplay(ctx), r.cleanReplays(ctx), r.scheduleRefines(ctx), r.advanceRefines(ctx), r.noteWaits(ctx), r.observePatterns(ctx), r.startRhythms(ctx), r.propose(ctx), r.writeBreakdowns(ctx), r.startBreakdowns(ctx), r.measureProposals(ctx), r.finishReleases(ctx), r.acceptByLabel(ctx), r.followBlockers(ctx), r.noteBaseMoves(ctx))
	items, err := r.store.ItemsBehind(ctx)
	if err != nil {
		return errors.Join(failed, err)
	}
	// A merge whose outcome a stop cut off is done again: its read comes
	// first, so a merge that happened is recorded, not repeated.
	open, err := r.store.OpenRequests(ctx, EventMergeRequested, keyMergeDone, keyMergeRefused, keyMergeFailed)
	if err != nil {
		return errors.Join(failed, err)
	}
	held, err := r.store.OpenRequests(ctx, EventMergeHeld, keyReleased)
	if err != nil {
		return errors.Join(failed, err)
	}
	reads, err := r.store.OpenRequests(ctx, EventPullReadRequested, keyPullRead)
	if err != nil {
		return errors.Join(failed, err)
	}
	bases, err := r.store.OpenRequests(ctx, EventReleaseReadRequested, keyBaseRead)
	if err != nil {
		return errors.Join(failed, err)
	}
	starts, err := r.store.OpenRequests(ctx, EventReleaseStartRequested, keyRunStarted)
	if err != nil {
		return errors.Join(failed, err)
	}
	runs, err := r.store.OpenRequests(ctx, EventReleaseRunRequested, keyRunRead)
	if err != nil {
		return errors.Join(failed, err)
	}
	follows, err := r.store.OpenRequests(ctx, EventReleaseFollowRequested, keyFollowRead)
	if err != nil {
		return errors.Join(failed, err)
	}
	runs = append(runs, follows...)
	tests, err := r.store.OpenRequests(ctx, EventReleaseTestRequested, keyTestStarted)
	if err != nil {
		return errors.Join(failed, err)
	}
	checks, err := r.store.OpenRequests(ctx, EventReleaseCheckRequested, keyCheckStarted)
	if err != nil {
		return errors.Join(failed, err)
	}
	runs = append(runs, checks...)
	faultWrites, err := r.store.OpenRequests(ctx, EventReleaseFaultsWriteRequested, keyFaultsWritten)
	if err != nil {
		return errors.Join(failed, err)
	}
	faultReads, err := r.store.OpenRequests(ctx, EventReleaseFaultsReadRequested, keyFaultsRead)
	if err != nil {
		return errors.Join(failed, err)
	}
	var pulls []store.ItemRef
	for typ, prefix := range map[string]string{
		EventReleaseOpenRequested: keyReleaseOpened, EventReleasePullRequested: keyReleaseRead,
		EventReleaseMergeRequested: keyReleaseMerged,
	} {
		refs, err := r.store.OpenRequests(ctx, typ, prefix)
		if err != nil {
			return errors.Join(failed, err)
		}
		pulls = append(pulls, refs...)
	}
	var closes []store.ItemRef
	for _, kind := range []string{
		writeClose, writeUnmark, writeMark, flow.ActionCloseRelease, flow.ActionPublishReport, flow.ActionFileFaults, writeDeleteBranch, writeFullGate, writeMirror,
	} {
		refs, err := r.store.OpenWrites(ctx, events.TrackerWrite, kind, keyWriteDone)
		if err != nil {
			return errors.Join(failed, err)
		}
		closes = append(closes, slices.DeleteFunc(refs, func(ref store.ItemRef) bool { return r.writeWaits(ref, kind) })...)
	}
	for _, ref := range slices.Concat(open, held, reads, bases, starts, runs, tests, faultWrites, faultReads, pulls, closes) {
		if !slices.Contains(items, ref) {
			items = append(items, ref)
		}
	}
	for _, ref := range items {
		if err := r.processItem(ctx, ref, slices.Contains(closes, ref)); err != nil {
			r.log.Error("reaction failed", "item", ref.String(), "error", err)
			failed = errors.Join(failed, fmt.Errorf("%s: %w", ref, err))
		}
	}
	return errors.Join(failed, r.finishPlans(ctx), r.finishBreakdowns(ctx), r.advanceRefines(ctx), r.advanceAnswers(ctx), r.writeRefines(ctx), r.releaseRefines(ctx), r.showRefines(ctx))
}

// ProcessItem decides every event of the item after its processed position,
// one transaction per event. Once it has caught up, it does the merges
// without an outcome and the tracker writes that are due: those of this pass
// and those that failed before. A pass that handled only recorded outcomes of
// writes does no writes, so a tracker that is down is tried again on the next
// event, not in a loop. The outcomes are events of the item; the loop decides
// them in turn.
func (r *Reactor) ProcessItem(ctx context.Context, ref store.ItemRef) error {
	return r.processItem(ctx, ref, false)
}

// processItem is ProcessItem; with closeDue an open close of the item is done
// even when there is no new event.
func (r *Reactor) processItem(ctx context.Context, ref store.ItemRef, closeDue bool) error {
	due, last := false, int64(0)
	for {
		ev, err := r.step(ctx, ref)
		if err != nil {
			return err
		}
		if ev != nil {
			// The outcome of a write is no new event for the writes: a
			// done write of one pass would else try the failed write of
			// the same pass again.
			due = due || !outcomeOfWrite(ev.Type)
			last = ev.Position
			continue
		}
		if held, err := r.isHeldBack(ctx, ref); err != nil || held {
			return err
		}
		// No call to the tracker or code host is ever made for a task, but the
		// merge of the solution of a conflict.
		if ref.Kind == store.KindTask {
			if merges, err := r.mergingTask(ctx, ref); err != nil || !merges {
				return err
			}
		}
		// The outcomes of the writes are events of the item: the loop
		// handles them without writing again.
		ran, err := r.act(ctx, ref, last, due, closeDue)
		if err != nil || !ran {
			return err
		}
		due, closeDue = false, false
	}
}

// step decides the next event of an item. The step change, the appended
// events, the enqueued jobs and the processed position are one transaction,
// held under the advisory lock of the item. It returns the event, or nil
// when there is none. An item without a row and without an item.accepted has
// none: its events wait until it is accepted. Nor has an open item on a version
// that is gone, see stepGone.
func (r *Reactor) step(ctx context.Context, ref store.ItemRef) (*store.Event, error) {
	// One decision sees one state of the repositories.
	ctx, set := r.pin(ctx)
	var handled *store.Event
	err := r.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		handled = nil
		if err := r.store.LockItem(ctx, tx, ref); err != nil {
			return err
		}
		item, err := r.store.GetItemTx(ctx, tx, ref)
		stored := err == nil
		if errors.Is(err, store.ErrNotFound) {
			item = store.Item{Ref: ref, Step: flow.StepNew}
		} else if err != nil {
			return err
		}
		ev, err := r.store.NextEventTx(ctx, tx, ref, item.ProcessedPosition)
		if err != nil || ev == nil {
			return err
		}
		if !stored {
			all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
			if err != nil || !slices.ContainsFunc(all, func(e store.Event) bool { return e.Type == events.ItemAccepted }) {
				return err
			}
		}
		if ev.Source == store.SourceDispatcher && ev.Type == events.ItemReverted {
			if err := r.startAnew(ctx, tx, item, ev.Position); err != nil {
				return err
			}
			handled = ev
			return nil
		}
		if r.flows.Gone(item.FlowName, item.FlowVersion) {
			if handled, ev, err = r.stepGone(ctx, tx, &item, ev); err != nil || ev == nil {
				return err
			}
		}
		labels, err := acceptedLabels(ev)
		if err != nil {
			return fmt.Errorf("item %s: %w", ref, err)
		}
		// Before a replay run names its own.
		owner := item.Owner
		if err := r.replayPolicy(ctx, tx, &item); err != nil {
			return fmt.Errorf("item %s: %w", ref, err)
		}
		policy, err := r.policyOf(set, &item, ev.Type, labels)
		if err != nil {
			return fmt.Errorf("item %s: %w", ref, err)
		}
		f, ok := r.flows.Get(item.FlowName, item.FlowVersion)
		if !ok {
			return fmt.Errorf("item %s is on flow %s v%d, which is not registered", ref, item.FlowName, item.FlowVersion)
		}
		if ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted && item.Ref.Kind == store.KindIssue {
			if err := r.giveToReleaser(ctx, tx, f, policy, &item, owner, ev); err != nil {
				return fmt.Errorf("item %s: %w", ref, err)
			}
		}
		if ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted && item.Step == flow.StepHandover {
			if err := r.noteRestart(ctx, tx, item.Ref, ev.Position); err != nil {
				return err
			}
		}
		before := item
		if ev.Source == events.SourceGitHub && ev.Type == events.ItemAccepted && item.Step == flow.StepClosed {
			err = r.restart(ctx, tx, f, policy, &item, ev)
		} else if flow.Subscribed(f, ev.Type) {
			err = r.decide(ctx, tx, f, policy, &item, ev)
		}
		if err == nil && item.Ref.Kind == store.KindIssue {
			err = r.settleClosed(ctx, tx, f, policy, &item, ev)
		}
		if err == nil && item.Ref.Kind == store.KindIssue && set.CloseIssues(item.Ref.Repo) {
			err = r.closeMerged(ctx, tx, before, policy, ev)
		}
		if err != nil {
			return fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if err := r.store.PutItem(ctx, tx, item); err != nil {
			return err
		}
		if err := r.store.MarkProcessed(ctx, tx, ref, ev.Position); err != nil {
			return err
		}
		if r.fault != nil {
			if err := r.fault(ctx, tx); err != nil {
				return err
			}
		}
		handled = ev
		return nil
	})
	return handled, err
}

// outcomeOfWrite says whether events of the type only record what came of a
// tracker write.
func outcomeOfWrite(typ string) bool {
	return typ == events.TrackerWriteFailed || typ == events.TrackerWriteDone || typ == EventRepairFaultRecorded
}

// startAnew takes an item whose merge was taken back to where it was before
// its first acceptance: no step, no sessions used and no policy. No flow is
// asked; an item of any version of any flow starts anew alike.
func (r *Reactor) startAnew(ctx context.Context, tx store.Tx, item store.Item, position int64) error {
	from := item.Step
	item.Step, item.SessionsUsed, item.State, item.Policy = flow.StepNew, 0, nil, nil
	if err := r.store.ForgetPolicyTx(ctx, tx, item.Ref); err != nil {
		return err
	}
	if err := r.store.PutItem(ctx, tx, item); err != nil {
		return err
	}
	r.log.Info("step changed", "item", item.Ref.String(), "from", from, "to", flow.StepNew)
	return r.store.MarkProcessed(ctx, tx, item.Ref, position)
}

func (r *Reactor) appendTx(ctx context.Context, tx store.Tx, item store.ItemRef, typ, key string, payload json.RawMessage) error {
	_, _, err := r.store.AppendEventTx(ctx, tx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Item: &item, Payload: payload,
	})
	return err
}
