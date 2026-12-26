package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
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
	// EventTrackerWrite asks for a write to the tracker, a handover, a mirror
	// or a close, done after the commit.
	EventTrackerWrite = "tracker.write"
	// EventTrackerWriteDone and EventTrackerWriteFailed are its outcomes. A
	// failed write is tried again after the next event of the item.
	EventTrackerWriteDone   = "tracker.write_done"
	EventTrackerWriteFailed = "tracker.write_failed"
)

// Prefixes of the keys of the outcomes of a merge request; the key of the
// request follows.
const (
	keyMergeDone    = "merged/"
	keyMergeRefused = "refused/"
	keyMergeFailed  = "failed/"
)

// keyReleased is the prefix of the key of the request of a held merge; the key
// of the held one follows.
const keyReleased = "released/"

// keyWriteDone is the prefix of the key of the outcome of a write that is
// done; the id of the write, which is its key, follows.
const keyWriteDone = "done/"

// writeClose is the kind of the tracker write that closes the issue of an item
// whose pull request is merged, whoever merged it. No flow asks for it: it
// follows from the merge.
const writeClose = "close"

// writeDeleteBranch is the kind of the tracker write that deletes the branch
// of the merged pull request of an item. It is tried by time like a close.
const writeDeleteBranch = "delete_branch"

// The wait before a failed close is tried again without an event of its item,
// which a merged item may never get. It doubles with each failure.
const (
	closeRetry    = time.Minute
	closeRetryMax = time.Hour
)

// keyPullRead is the prefix of the key of the answer to a read request.
const keyPullRead = "answer/"

// GitHub works out whether a pull request conflicts only once someone asks,
// so a read right after a push is asked again after a short wait.
const (
	conflictReads        = 3
	DefaultConflictPause = 2 * time.Second
)

// CodeHost is what the merge needs of the code host: one read of a pull
// request right before the merge, whether a person has to do it, and the merge
// of exactly one head commit.
type CodeHost interface {
	PullFacts(ctx context.Context, repo string, number int) (events.PullState, error)
	// NeedsPerson says why only a person may merge the pull request with these
	// facts, empty when the dispatcher may.
	NeedsPerson(ctx context.Context, repo string, number int, facts events.PullState) (string, error)
	// PullFiles returns the paths the pull request touches, a renamed file with
	// both of its own, or why no whole list of them can be had.
	PullFiles(ctx context.Context, repo string, number int, facts events.PullState) (files, gone []string, why string, err error)
	// SyncNeedsPerson is NeedsPerson for the solution of a conflict of a
	// release pull request: it also refuses a pull request that is not the one
	// asked for, and passes workflow files that are those of the default
	// branch. It returns the reason of the refusal and why, both empty when the
	// dispatcher may merge.
	SyncNeedsPerson(ctx context.Context, repo string, number int, facts events.PullState, sync flow.SyncMerge) (string, string, error)
	// MissingPictures says why the pull request with these facts may not be
	// merged for the pictures the change of one of the paths needs, with the
	// reason of the refusal: it links none, or one looked does not name. Both
	// are empty when it may.
	MissingPictures(ctx context.Context, repo string, number int, facts events.PullState, paths, looked []string) (reason, why string, err error)
	// CarriesPictures says why the merge of the pull request would bring
	// something of flow.PicturesBranch into its base, empty when it would not.
	CarriesPictures(ctx context.Context, repo string, number int, facts events.PullState) (string, error)
	// Merge merges the pull request only when head is its head, and returns
	// the commit the merge made.
	Merge(ctx context.Context, repo string, number int, head, method string) (string, error)
	// DeleteMergedBranch deletes the head branch of a merged pull request. It
	// keeps one of another repository, one that is no longer at the merged
	// commit, the default branch, base, a protected branch and one another
	// open pull request is from or into, and says why in kept. A branch that is
	// gone already is no error.
	DeleteMergedBranch(ctx context.Context, repo string, number int, base string) (branch, kept string, err error)
}

// Tracker is what the reaction loop writes to the tracker: a handover, its end
// and the step as a status. A tracker without a status returns nil from Mirror.
type Tracker interface {
	Handover(ctx context.Context, item store.ItemRef, reason string) error
	// Mark adds the mark of a handover again, without a comment; one that is
	// there already is no error.
	Mark(ctx context.Context, item store.ItemRef) error
	// Resume takes back the mark of a handover; one that is gone is no error.
	Resume(ctx context.Context, item store.ItemRef) error
	Mirror(ctx context.Context, item store.ItemRef, step string) error
	// Close closes the issue as completed with a comment that names the merged
	// pull request. One that is closed already is left alone, and a repeated
	// call repeats nothing.
	Close(ctx context.Context, item store.ItemRef, pull int) error
	// PublishReport writes the report as one comment with a mark, which a
	// repeated call changes, and closes the issue as completed. A report with
	// a security flaw of a public repository is withheld: the comment only
	// says that there is one, and the issue stays open.
	PublishReport(ctx context.Context, item store.ItemRef, report protocol.Report) (withheld bool, err error)
}

// InWork tells a claim which items are in work, those whose files the new
// items should stay away from: a merged or handed-over item is not, and nor is
// a withdrawn one.
func InWork() store.InWork {
	return store.InWork{
		Accepted: events.ItemAccepted, Withdrawn: events.ItemWithdrawn,
		Ended: []string{flow.StepMerged, flow.StepHandover, flow.StepClosed, flow.StepDone},
	}
}

// inWorkOf is InWork with the limits of open items of the repositories.
func inWorkOf(repos ReadRepositories) store.InWork {
	work := InWork()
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
	// ProtectedPaths, RedBaseRepos, ProposalRepos and LearnRepos are not used. A decision, and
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
	// Tracker receives the handover and mirror writes; nil fails each write,
	// and the failure is recorded as an event.
	Tracker Tracker
	// CodeHost merges; nil fails each merge, and the failure is recorded as
	// an event.
	CodeHost CodeHost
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
	// Closed is called after such a close with the repository, so that its
	// reader can look for the issues that waited. It must not block. May be nil.
	Closed func(repo string)
	// FlakyIssues says whether a flaky check of this repository gets an issue,
	// which Issues writes; nil, of either, creates none.
	FlakyIssues func(repo string) bool
	Issues      IssueTracker
	// DependencyRepos are the repositories whose red dependency updates and
	// dependency alerts get an issue, which Dependencies writes; nil, of either, writes none.
	// DependencyBase gives their base branch.
	DependencyRepos []string
	DependencyBase  func(repo string) string
	Dependencies    DependencyTracker
	// CodeScanningRepos are the repositories whose old code scanning alerts get
	// an issue, which CodeScanning writes; nil, of either, writes none.
	CodeScanningRepos map[string]config.CodeScanning
	CodeScanning      CodeScanningTracker
	// SecretScanningRepos are the repositories whose secret scanning alerts
	// SecretScanning reads; nil, of either, reads none.
	SecretScanningRepos []string
	SecretScanning      SecretScanningTracker
	// RedBaseRepos are the repositories whose base, when it turns red, gets
	// a task of the kind flow.KindRedBase.
	RedBaseRepos []string
	// ProposalRepos are the repositories for which the report of a watching
	// session and the findings of published reports and of project reviews are
	// written as issues, which Proposals does; nil writes none.
	ProposalRepos []string
	// PatternRepos are the repositories in which a pattern of disturbances
	// starts an observation (observe_patterns).
	PatternRepos []string
	Proposals    ProposalTracker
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
	// milestoneNext is when the milestones of a repository are read again,
	// onDefault the merges seen on the default branch, which stay there.
	milestoneNext map[string]time.Time
	onDefault     map[string]bool
	now           func() time.Time
	sweep         time.Duration
	pause         time.Duration
	log           *slog.Logger

	closeIssues func(repo string) bool
	// deleteBranches is ReactorOptions.DeleteBranches.
	deleteBranches func(repo string) bool
	protectedPaths func(repo string) []string
	closed         func(repo string)
	// passed is when ProcessAll last ended without an error.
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
	flakyRetries map[flakyCheck]retry
	flakyIssues  func(repo string) bool
	issues       IssueTracker
	// dependencyRetries holds the reports of dependency updates that wait.
	dependencyRetries map[dependencyPull]retry
	dependencies      DependencyTracker
	dependencyRepos   []string
	// alertsMissing holds the repositories whose alerts could not be read
	// since the start, for one line in the log each.
	alertsMissing     map[string]bool
	scanning          CodeScanningTracker
	codeScanningRepos map[string]config.CodeScanning
	secrets           SecretScanningTracker
	secretRepos       []string
	dependencyBase    func(repo string) string
	redBaseRepos      []string
	syncHost          SyncHost
	onboardHost       OnboardHost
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
	// releaseMu lets one write of a release run at a time; markRetries holds
	// those that failed, by the key of their record.
	releaseMu   sync.Mutex
	markRetries map[string]retry

	// fault, when set, runs in the transaction of a decision before the
	// commit. Tests use it to fail a decision after its writes.
	fault func(ctx context.Context, tx store.Tx) error
}

// timedWrite names the writes of one kind of an item.
type timedWrite struct {
	ref  store.ItemRef
	kind string
}

// retry is when a failed write is tried again, and the wait that led there.
type retry struct {
	at   time.Time
	wait time.Duration
}

// NewReactor returns a reaction loop.
func NewReactor(opts ReactorOptions) (*Reactor, error) {
	if opts.Store == nil {
		return nil, errors.New("dispatcher: a reaction loop needs a store")
	}
	r := &Reactor{
		store: opts.Store, flows: opts.Flows, route: opts.Route, tasks: opts.TaskPolicy, tracker: opts.Tracker, host: opts.CodeHost,
		now: opts.Now, sweep: opts.Sweep, pause: opts.ConflictPause, log: opts.Logger,
		closeIssues: opts.CloseIssues, protectedPaths: opts.ProtectedPaths, deleteBranches: opts.DeleteBranches, closed: opts.Closed, retries: map[timedWrite]retry{}, mergeWaits: map[string]mergeWait{},
		flakyIssues: opts.FlakyIssues, issues: opts.Issues, flakyRetries: map[flakyCheck]retry{},
		redBaseRepos: opts.RedBaseRepos,
		syncHost:     opts.Sync, onboardHost: opts.Onboard, syncRetries: map[string]retry{},
		dependencyRepos: opts.DependencyRepos, dependencyBase: opts.DependencyBase,
		dependencies: opts.Dependencies, dependencyRetries: map[dependencyPull]retry{},
		alertsMissing: map[string]bool{},
		scanning:      opts.CodeScanning, codeScanningRepos: opts.CodeScanningRepos,
		secrets: opts.SecretScanning, secretRepos: opts.SecretScanningRepos,
		releases: opts.ReleasePolicy, releaseHost: opts.Releases, blockedOf: opts.BlockedOf,
		releaseRepos: opts.ReleaseRepos, milestoneRepos: opts.MilestoneRepos,
		milestoneNext: map[string]time.Time{}, onDefault: map[string]bool{},
		plans: opts.Plans, planRetries: map[string]retry{},
		proposalRepos: opts.ProposalRepos, patternRepos: opts.PatternRepos, learnRepos: opts.LearnRepos, proposer: opts.Proposals,
		proposalRetries: map[string]retry{}, measureRetries: map[string]retry{}, proposalRead: map[string]time.Time{},
		proposalSeen:    map[string]map[int]SeenProposal{},
		reviewProposals: opts.ReviewProposals,
		marks:           opts.Marks, markRetries: map[string]retry{}, writes: opts.Writes,
		refine: opts.Refine, scheduleRetries: map[string]retry{},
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

// Run reacts until ctx ends: after each notification of a new event, and
// every Sweep in case a notification was lost.
func (r *Reactor) Run(ctx context.Context) {
	wake := make(chan struct{}, 1)
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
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
	ticker := time.NewTicker(r.sweep)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-ticker.C:
		}
		if err := r.ProcessAll(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("reaction failed", "error", err)
		}
	}
}

// ProcessAll fires the timers that are due, reports the flaky checks, the
// red dependency updates and the dependency alerts and
// starts or drops the tasks of red bases, starts the sessions of conflicting
// release pull requests, starts the tasks whose rhythm is due, the planning
// tasks that are asked for, the refine runs that are due and the tasks of the
// refine runs and writes the proposals that are due, then
// processes every item with an event after its processed position, a merge
// without an outcome or a close that is not done and whose wait is over, and
// last works the answers of the refine runs in and writes their collecting
// issues that are due. An
// item that fails is logged and skipped; the others go on.
func (r *Reactor) ProcessAll(ctx context.Context) error {
	err := r.processAll(ctx)
	if err == nil {
		now := r.now()
		r.passed.Store(&now)
	}
	return err
}

// Loop is the reaction loop as GET /healthz judges it: by the last ProcessAll
// that ended without an error. It never waits for a running pass.
func (r *Reactor) Loop() *Loop {
	return &Loop{Every: r.sweep, LastGood: func() time.Time {
		if at := r.passed.Load(); at != nil {
			return *at
		}
		return time.Time{}
	}}
}

// processAll is one pass of ProcessAll.
func (r *Reactor) processAll(ctx context.Context) error {
	failed := errors.Join(r.fireTimers(ctx), r.reportFlaky(ctx), r.reportDependencies(ctx), r.reportAlerts(ctx), r.reportCodeScanning(ctx), r.readSecretScanning(ctx), r.redBases(ctx), r.syncReleases(ctx), r.checkOnboards(ctx), r.startPlans(ctx), r.scheduleRefines(ctx), r.advanceRefines(ctx), r.noteWaits(ctx), r.observePatterns(ctx), r.startRhythms(ctx), r.propose(ctx), r.measureProposals(ctx), r.finishReleases(ctx), r.startMilestones(ctx), r.followBlockers(ctx))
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
		writeClose, writeUnmark, writeMark, flow.ActionCloseRelease, flow.ActionPublishReport, writeDeleteBranch,
	} {
		refs, err := r.store.OpenWrites(ctx, EventTrackerWrite, kind, keyWriteDone)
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
	return errors.Join(failed, r.finishPlans(ctx), r.advanceRefines(ctx), r.advanceAnswers(ctx), r.releaseRefines(ctx), r.showRefines(ctx))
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
			due = due || (ev.Type != EventTrackerWriteFailed && ev.Type != EventTrackerWriteDone)
			last = ev.Position
			continue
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

// mergingTask reports whether the task is on a flow that merges.
func (r *Reactor) mergingTask(ctx context.Context, ref store.ItemRef) (bool, error) {
	item, err := r.store.GetItem(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	f, ok := r.flows.Get(item.FlowName, item.FlowVersion)
	if !ok {
		return false, nil
	}
	_, merges := f.(flow.SyncMerger)
	return merges, nil
}

// step decides the next event of an item. The step change, the appended
// events, the enqueued jobs and the processed position are one transaction,
// held under the advisory lock of the item. It returns the event, or nil
// when there is none. An item without a row and without an item.accepted has
// none: its events wait until it is accepted.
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
		labels, err := acceptedLabels(ev)
		if err != nil {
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

// acceptedLabels returns the labels of an item.accepted event, nil for any
// other event. An item accepted before the event carried labels has none.
func acceptedLabels(ev *store.Event) ([]string, error) {
	if ev.Type != events.ItemAccepted {
		return nil, nil
	}
	var item events.Item
	if err := json.Unmarshal(ev.Payload, &item); err != nil {
		return nil, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return item.Labels, nil
}

// policyOf returns the policy of an item: the stored one, else that of its
// route for the labels of its acceptance. It is stored with the item, which it
// then owns, at its item.accepted event; an item that moved before it had one
// stored gets it at its next event. An item no event has moved yet also takes
// the flow of its route, at the version the route names, else the latest. Until
// its item.accepted event, a route without a version leaves it on the version
// it has of that flow.
func (r *Reactor) policyOf(set ReactorRepositories, item *store.Item, eventType string, labels []string) (flow.Policy, error) {
	var policy flow.Policy
	if len(item.Policy) > 0 {
		if err := json.Unmarshal(item.Policy, &policy); err != nil {
			return policy, fmt.Errorf("the stored policy: %w", err)
		}
		return policy, nil
	}
	switch item.Ref.Kind {
	case store.KindTask:
		return r.taskPolicy(set, item)
	case store.KindRelease:
		return r.releasePolicy(set, item)
	}
	name, version, policy, err := set.Route(item.Ref.Repo, labels)
	if err != nil {
		return policy, err
	}
	// Events before item.accepted were routed without the labels, maybe to
	// another version; the item that had such events is routed anew with them.
	routedEarly := eventType == flow.EventItemAccepted && item.ProcessedPosition > 0
	if item.Step == flow.StepNew && (item.FlowName != name || version != 0 || routedEarly) {
		f, ok := r.flows.Latest(name)
		if version != 0 {
			f, ok = r.flows.Get(name, version)
		}
		if !ok {
			return policy, fmt.Errorf("no flow %q of version %d", name, version)
		}
		item.FlowName, item.FlowVersion = f.Name(), f.Version()
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return policy, fmt.Errorf("policy: %w", err)
	}
	if eventType == flow.EventItemAccepted || item.Step != flow.StepNew {
		item.Policy = data
		if item.Owner == "" {
			item.Owner = policy.User
		}
	}
	return policy, nil
}

// taskPolicy returns the policy of the configuration for a task without a
// stored one, and stores it with the task. A repository that is not configured
// gives a policy without a user, which ends the task as failed.
func (r *Reactor) taskPolicy(set ReactorRepositories, item *store.Item) (flow.Policy, error) {
	policy, err := set.TaskPolicy(item.Ref.Repo, item.FlowName)
	if errors.Is(err, flow.ErrRepoNotConfigured) {
		return flow.Policy{}, nil
	}
	if err != nil {
		return policy, err
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return policy, err
	}
	if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
		return policy, fmt.Errorf("policy: %w", err)
	}
	item.Policy, item.Owner = data, policy.User
	return policy, nil
}

// refuseWrites refuses a decision of a task or release that would merge, hand
// over or write to a tracker or code host: a task only runs sessions (ADR
// 0006), but the flow.SyncMerger merges the solution of a conflict, and the writes of a release built so far, the start of the run of its
// candidate and the issues of its faults (ADR 0008), are actions of their own.
func refuseWrites(kind store.Kind, f flow.Flow, d flow.Decision) error {
	_, merges := f.(flow.SyncMerger)
	for _, a := range d.Actions {
		if merges && a.Kind == flow.ActionMerge && a.Sync != nil {
			continue
		}
		switch a.Kind {
		case flow.ActionMerge, flow.ActionReadPull, flow.ActionHandover, flow.ActionResume, flow.ActionMirror, writeClose, writeDeleteBranch, flow.ActionPublishReport:
			return fmt.Errorf("a %s may not %s", kind, a.Kind)
		}
	}
	return nil
}

// withStoredPrompts is the policy with the prompts a person stored in place of
// its own. The policy of the item stays as it is stored, so removing a prompt
// brings back that of the configuration or the default.
func (r *Reactor) withStoredPrompts(ctx context.Context, tx store.Tx, policy flow.Policy) (flow.Policy, error) {
	stored, err := r.store.PromptVersionsTx(ctx, tx)
	if err != nil || len(stored) == 0 {
		return policy, err
	}
	prompts := maps.Clone(policy.Prompts)
	if prompts == nil {
		prompts = map[string]string{}
	}
	versions := map[string]int64{}
	for role, v := range stored {
		prompts[role], versions[role] = *v.Text, v.Version
	}
	policy.Prompts, policy.PromptVersions = prompts, versions
	return policy, nil
}

// decide calls the flow, checks its decision and stores it in tx: the item's
// step, state and sessions, the jobs, the flow's events and the actions.
func (r *Reactor) decide(ctx context.Context, tx store.Tx, f flow.Flow, policy flow.Policy, item *store.Item, ev *store.Event) error {
	_, set := r.pin(ctx)
	in := flow.Item{
		Repo: item.Ref.Repo, Number: item.Ref.Number, Owner: item.Owner,
		Step: item.Step, SessionsUsed: item.SessionsUsed, State: item.State,
	}
	payload := ev.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	paused, err := r.store.PausedTx(ctx, tx, item.Ref.Repo, ev.Time)
	if err != nil {
		return err
	}
	policy, err = r.withStoredPrompts(ctx, tx, policy)
	if err != nil {
		return err
	}
	d := f.Decide(in, flow.Event{
		Position: ev.Position, Source: ev.Source, Key: ev.Key, Type: ev.Type, Time: ev.Time, Payload: payload,
		PausedSeconds: int64(paused / time.Second),
	}, policy)
	kind := item.Ref.Kind
	if flow.IsTask(f) {
		kind = store.KindTask
	}
	if kind != store.KindIssue {
		if err := refuseWrites(kind, f, d); err != nil {
			return err
		}
	}
	// A Sync loosens the guard of workflow files.
	if _, merges := f.(flow.SyncMerger); !merges && slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Sync != nil }) {
		return fmt.Errorf("the flow %s may not merge the solution of a conflict", f.Name())
	}
	if only, ok := f.(flow.Restricted); ok {
		for _, a := range d.Actions {
			if !only.Allows(a.Kind) {
				return fmt.Errorf("the flow %s may not %s", f.Name(), a.Kind)
			}
		}
	}
	if err := flow.Check(in, policy, d); err != nil {
		return err
	}
	if f.Name() == flow.KindObserve && ev.Type == store.EventJobResult && d.Step == flow.StepDone {
		if err := r.checkReport(ctx, tx, item.Ref, ev); err != nil {
			return err
		}
	}
	if f.Name() == flow.KindLearn && ev.Type == store.EventJobResult && d.Step == flow.StepDone {
		if err := r.checkRules(ctx, tx, item.Ref, ev); err != nil {
			return err
		}
	}
	if flow.Subscribed(f, flow.EventItemTakenOver) && ev.Type != flow.EventItemTakenOver {
		taken, err := r.takenOverAfter(ctx, tx, item.Ref, ev.Position)
		if err != nil {
			return err
		}
		if taken {
			startsNothing(&d)
		}
	}
	out := flow.Apply(in, d)
	item.Step, item.State, item.SessionsUsed = out.Step, out.State, out.SessionsUsed

	for _, job := range d.Jobs {
		var accepted events.Item
		if job.Priority >= flow.PriorityStart && item.Ref.Kind == store.KindIssue {
			var err error
			if accepted, err = r.lastAcceptance(ctx, tx, item.Ref); err != nil {
				return err
			}
		}
		id, err := r.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: job.User, Item: item.Ref, Needs: job.RequiredTags, Priority: job.Priority, Waiting: accepted.Waiting,
			Paths:         accepted.Paths,
			Cause:         ev.Position,
			PromptVersion: job.PromptVersion,
			Session: protocol.Session{
				Role: job.Role, Prompt: job.Prompt, Ref: job.Ref, Base: job.Base, Tier: job.Tier,
				Harness: job.Harness, Model: job.Model, ResultSchema: job.ResultSchema,
			},
		})
		if err != nil {
			return err
		}
		r.log.Info("job enqueued", "item", item.Ref.String(), "job", jobPrefix+strconv.FormatInt(id, 10),
			"role", job.Role, "tier", job.Tier, "sessions_used", item.SessionsUsed, "waiting", accepted.Waiting)
	}
	prefix := fmt.Sprintf("flow/%s/%d/", item.Ref, ev.Position)
	for _, e := range d.Events {
		if err := r.appendTx(ctx, tx, item.Ref, e.Type, prefix+e.Key, e.Payload); err != nil {
			return err
		}
	}
	for i, a := range d.Actions {
		action, err := json.Marshal(a)
		if err != nil {
			return err
		}
		switch a.Kind {
		case flow.ActionMerge:
			payload, merr := json.Marshal(mergeRequest{Request: ev.Position, Action: a})
			if merr != nil {
				return merr
			}
			pauses, perr := r.store.PausesTx(ctx, tx)
			if perr != nil {
				return perr
			}
			typ := EventMergeRequested
			if _, paused := pauses.Covering(item.Ref.Repo); paused {
				typ = EventMergeHeld
			}
			err = r.appendTx(ctx, tx, item.Ref, typ, fmt.Sprintf("merge/%s/%d", item.Ref, ev.Position), payload)
		case flow.ActionReadPull:
			payload, merr := json.Marshal(readRequest{Request: ev.Position, Pull: a.Pull, Head: a.Head})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, EventPullReadRequested, fmt.Sprintf("read/%s/%d", item.Ref, ev.Position), payload)
		case flow.ActionTimer:
			at := a.At.UTC().Format(time.RFC3339Nano)
			payload, merr := json.Marshal(timerSet{
				Name: a.Name, At: a.At.UTC(), FiredKey: fmt.Sprintf("fired/%s/%s/%s", item.Ref, a.Name, at),
			})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, store.EventTimerSet, fmt.Sprintf("timer/%s/%s/%s", item.Ref, a.Name, at), payload)
		case flow.ActionReadBase:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			err = r.requestBaseRead(ctx, tx, item.Ref, ev.Position)
		case flow.ActionStartRun, flow.ActionStartCheck, flow.ActionReadRun, flow.ActionReadReleaseRun, flow.ActionWriteFaults, flow.ActionReadFaults,
			flow.ActionOpenRelease, flow.ActionReadRelease, flow.ActionMergeRelease:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			err = r.requestRun(ctx, tx, item.Ref, ev.Position, a)
		case flow.ActionStartTest, flow.ActionDropTest:
			if item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			if a.Kind == flow.ActionDropTest {
				err = r.dropTest(ctx, tx, item.Ref, a.Task)
			} else {
				err = r.requestTest(ctx, tx, item.Ref, ev.Position, a)
			}
		case flow.ActionDropJob:
			err = r.store.DropJobTx(ctx, tx, item.Ref)
		case flow.ActionClaim, flow.ActionRelease:
			err = r.claim(ctx, tx, item.Ref, ev, a, i)
		default:
			if a.Kind == flow.ActionCloseRelease && item.Ref.Kind != store.KindRelease {
				return fmt.Errorf("only a release may %s", a.Kind)
			}
			id := fmt.Sprintf("write/%s/%d/%d", item.Ref, ev.Position, i)
			body, merr := json.Marshal(map[string]any{"id": id, "action": json.RawMessage(action)})
			if merr != nil {
				return merr
			}
			err = r.appendTx(ctx, tx, item.Ref, EventTrackerWrite, id, body)
		}
		if err != nil {
			return err
		}
	}
	// After the close, so that a deletion never holds it up.
	if item.Ref.Kind == store.KindIssue && d.Step == flow.StepMerged && in.Step != flow.StepMerged && set.DeleteBranches(item.Ref.Repo) {
		if err := r.requestBranchDeletion(ctx, tx, item.Ref, ev); err != nil {
			return err
		}
	}
	if f.Name() == flow.KindCandidate && d.Step != in.Step && slices.Contains(flow.TaskSteps(), d.Step) {
		if err := r.tellRelease(ctx, tx, item.Ref, ev, d); err != nil {
			return err
		}
	}
	if d.Step != in.Step {
		r.log.Info("step changed", "item", item.Ref.String(), "from", in.Step, "to", d.Step)
	}
	return nil
}

// closeMerged asks for the close of the issue of an item when its pull request
// is merged, whoever merged it: at the first event of that merge in the log, so
// that the event of GitHub and the outcome of a merge of the dispatcher ask
// once, in either order. before is the item as the event found it: a handover
// ends with whichever pull request of the item a person merges, a step before
// only with the one its flow follows. Nothing is asked for a merge into another
// branch than the base, before the issue was accepted, after it was taken
// back, or for one that was reverted.
func (r *Reactor) closeMerged(ctx context.Context, tx store.Tx, before store.Item, policy flow.Policy, ev *store.Event) error {
	merged, ok, err := mergeOf(ev)
	if err != nil || !ok || merged.Pull == 0 {
		return err
	}
	if merged.BaseRef != "" && policy.Base != "" && merged.BaseRef != policy.Base {
		return nil
	}
	if before.Step != flow.StepHandover && len(before.State) > 0 {
		var st struct {
			Pull   int `json:"pull"`
			Opened *struct {
				Pull int `json:"pull"`
			} `json:"opened"`
		}
		if err := json.Unmarshal(before.State, &st); err != nil {
			return fmt.Errorf("the state of %s: %w", before.Ref, err)
		}
		if st.Pull == 0 && st.Opened != nil {
			st.Pull = st.Opened.Pull
		}
		if st.Pull != 0 && st.Pull != merged.Pull {
			return nil
		}
	}
	all, err := r.store.EventsAfterTx(ctx, tx, before.Ref, 0)
	if err != nil {
		return err
	}
	// A merge the log has before the first acceptance waits for it, and closes
	// nothing then.
	accepted := false
	for _, e := range all {
		switch {
		case e.Source == store.SourceDispatcher && e.Type == events.ItemReverted:
			var p events.Reverted
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return fmt.Errorf("event %d: %w", e.Position, err)
			}
			if p.Pull == merged.Pull {
				return nil
			}
		case e.Position >= ev.Position:
		case e.Source == events.SourceGitHub && e.Type == events.ItemAccepted:
			accepted = true
		case e.Source == events.SourceGitHub && e.Type == events.ItemWithdrawn:
			accepted = false
		default:
			earlier, ok, err := mergeOf(&e)
			if err != nil {
				return err
			}
			if ok && earlier.Pull == merged.Pull {
				return nil
			}
		}
	}
	if !accepted {
		return nil
	}
	w := write{ID: fmt.Sprintf("write/%s/%d/%s", before.Ref, ev.Position, writeClose), Action: flow.Action{Kind: writeClose, Pull: merged.Pull}}
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, before.Ref, EventTrackerWrite, w.ID, body)
}

// mergeNote is what an event of a merge says about it.
type mergeNote struct {
	Pull    int    `json:"pull"`
	BaseRef string `json:"base_ref"`
}

// mergeOf reads an event that says that a pull request is merged: GitHub's, or
// the outcome of a merge of the dispatcher. It reports false for any other.
func mergeOf(ev *store.Event) (mergeNote, bool, error) {
	var m mergeNote
	github := ev.Source == events.SourceGitHub && ev.Type == events.PullMerged
	dispatcher := ev.Source == store.SourceDispatcher && ev.Type == flow.EventMergeDone
	if !github && !dispatcher {
		return m, false, nil
	}
	if err := json.Unmarshal(ev.Payload, &m); err != nil {
		return m, false, fmt.Errorf("event %d: %w", ev.Position, err)
	}
	return m, true, nil
}

// requestBranchDeletion asks for the deletion of the branch of the pull
// request the event reports merged, by the dispatcher or by a person, once per
// pull request.
func (r *Reactor) requestBranchDeletion(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event) error {
	var merged struct {
		Pull int `json:"pull"`
	}
	if err := json.Unmarshal(ev.Payload, &merged); err != nil {
		return err
	}
	if merged.Pull <= 0 {
		return nil
	}
	w := write{
		ID:     fmt.Sprintf("write/%s/%s/%d", ref, writeDeleteBranch, merged.Pull),
		Action: flow.Action{Kind: writeDeleteBranch, Pull: merged.Pull},
	}
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, EventTrackerWrite, w.ID, body)
}

// claim answers a claim of an item on a name in its repository, or ends the one
// it has. The claims are in the log only: the last of the events that grant or
// release a name says which item has it and until when. The lock on the name
// makes the answer hold when two items ask at the same time.
func (r *Reactor) claim(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event, a flow.Action, index int) error {
	last, err := r.store.LastNamedTx(ctx, tx, ref.Repo, a.Name, flow.EventClaimed, EventClaimReleased)
	if err != nil {
		return err
	}
	c := flow.Claim{Request: ev.Position, Name: a.Name, Until: a.At.UTC()}
	typ := flow.EventClaimed
	var held flow.Claim
	if last != nil {
		if err := json.Unmarshal(last.Payload, &held); err != nil {
			return fmt.Errorf("event %d: %w", last.Position, err)
		}
	}
	own := last != nil && *last.Item == ref
	switch {
	case a.Kind == flow.ActionRelease && !own:
		return nil
	case a.Kind == flow.ActionRelease:
		typ = EventClaimReleased
	case last != nil && !own && ev.Time.Before(held.Until):
		typ, c.Until, c.By = flow.EventClaimRefused, held.Until, last.Item.String()
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return err
	}
	r.log.Info("claim", "item", ref.String(), "name", a.Name, "outcome", typ, "until", c.Until, "by", c.By)
	return r.appendTx(ctx, tx, ref, typ, fmt.Sprintf("claim/%s/%d/%d", ref, ev.Position, index), payload)
}

// lastAcceptance returns the payload of the last item.accepted of the item,
// zero when there is none.
func (r *Reactor) lastAcceptance(ctx context.Context, tx store.Tx, ref store.ItemRef) (events.Item, error) {
	var item events.Item
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return item, err
	}
	for _, ev := range slices.Backward(all) {
		if ev.Type != events.ItemAccepted {
			continue
		}
		if err := json.Unmarshal(ev.Payload, &item); err != nil {
			return item, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		break
	}
	return item, nil
}

func (r *Reactor) appendTx(ctx context.Context, tx store.Tx, item store.ItemRef, typ, key string, payload json.RawMessage) error {
	_, _, err := r.store.AppendEventTx(ctx, tx, store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Item: &item, Payload: payload,
	})
	return err
}

// write is a requested tracker write.
type write struct {
	ID     string      `json:"id"`
	Action flow.Action `json:"action"`
}

// act does the merges and the reads of the item without an outcome and, when
// writes are due, the tracker writes that are not done yet; closeDue makes only
// a close due. It records each outcome as
// an event right after its call, in a transaction of its own:
// tracker.write_done, or tracker.write_failed with the error keyed by the
// triggering position; item.merge_done, item.merge_refused or
// item.merge_failed; item.pull_read. The item's lock is held throughout, so no other
// goroutine does the same call meanwhile, but no transaction is open during a
// call to GitHub: a slow call does not run into the query timeout, and a
// recorded outcome is never rolled back by a later one. It reports whether it
// did anything.
func (r *Reactor) act(ctx context.Context, ref store.ItemRef, after int64, writesDue, closeDue bool) (bool, error) {
	ctx, set := r.pin(ctx)
	ran := false
	err := r.store.HoldItem(ctx, ref, func(ctx context.Context, held store.Held) error {
		var writes []write
		var merges []pendingMerge
		var reads []pendingRead
		var bases []pendingBaseRead
		var runs []pendingRun
		var tests []pendingTest
		err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			var holds []pendingMerge
			var err error
			writes, merges, holds, reads, bases, runs, tests, err = r.pending(ctx, tx, ref)
			if err != nil {
				return err
			}
			// A pause leaves every merge open; once it is over, the held
			// ones are asked for.
			pauses, err := r.store.PausesTx(ctx, tx)
			if err != nil {
				return err
			}
			if _, paused := pauses.Covering(ref.Repo); paused {
				merges = nil
				// Nor is a workflow started, or a release merged or opened.
				runs = slices.DeleteFunc(runs, func(q pendingRun) bool {
					return q.typ == EventReleaseStartRequested || q.typ == EventReleaseOpenRequested ||
						q.typ == EventReleaseMergeRequested
				})
				return nil
			}
			for _, h := range holds {
				data, err := json.Marshal(h.mergeRequest)
				if err != nil {
					return err
				}
				h.key = keyReleased + h.key
				if err := r.appendTx(ctx, tx, ref, EventMergeRequested, h.key, data); err != nil {
					return err
				}
				merges = append(merges, h)
			}
			return nil
		})
		if err != nil {
			return err
		}
		// A pass by time does the writes that are tried by time, and a
		// handover that a removal of its label waits for.
		unmarking := slices.ContainsFunc(writes, func(w write) bool { return w.Action.Kind == writeUnmark })
		writes = slices.DeleteFunc(writes, func(w write) bool {
			switch {
			case writesDue:
				return false
			case !closeDue:
				return true
			case timed(w.Action.Kind):
				return r.writeWaits(ref, w.Action.Kind)
			}
			return !unmarking || w.Action.Kind != flow.ActionHandover
		})
		// A merge that waits for another one is no work of this pass, or the
		// passes of the item would not end.
		merges, first, err := r.dueMerges(ctx, held, ref, merges)
		if err != nil {
			return err
		}
		ran = len(writes) > 0 || len(merges) > 0 || len(reads) > 0 || len(bases) > 0 || len(runs) > 0 || len(tests) > 0
		// An outcome that ran out of time is recorded all the same.
		record := func(typ, key string, payload any) error {
			data, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			return held.InTx(context.WithoutCancel(ctx), func(ctx context.Context, tx store.Tx) error {
				return r.appendTx(ctx, tx, ref, typ, key, data)
			})
		}
		for _, m := range merges {
			m.allowed = func(ctx context.Context) (*flow.PathsAllowed, error) { return r.pathsAllowed(ctx, held, ref) }
			m.withdrawn = func(ctx context.Context) (bool, error) { return r.withdrawnSince(ctx, held, ref, m.Request) }
			m.paused = func(ctx context.Context) (bool, error) {
				pauses, err := r.store.Pauses(ctx)
				_, paused := pauses.Covering(ref.Repo)
				return paused, err
			}
			var behind *store.ConflictedItem
			m.waits = func(ctx context.Context, facts events.PullState) bool {
				behind = r.waitsFor(ctx, m.key, ref.Repo, m.Pull, facts, first)
				return behind != nil
			}
			m.listed = r.repositories().ProtectedPaths(ref.Repo)
			typ, outcome := r.merge(ctx, ref, m.mergeRequest)
			if behind != nil && typ == "" {
				r.log.Info("merge waits", "item", ref.String(), "pull", m.Pull, "behind", behind.Item.String())
				if err := record(EventMergeWaits, keyMergeWaits+m.key+"/"+behind.Item.String(), mergeWaits{
					Request: m.Request, Pull: m.Pull, Head: m.Head, Behind: behind.Item.String(),
				}); err != nil {
					return fmt.Errorf("recording the wait of #%d: %w", m.Pull, err)
				}
			}
			if typ == "" {
				// It waits or is paused meanwhile: the request stays open.
				continue
			}
			prefix := map[string]string{
				flow.EventMergeDone: keyMergeDone, flow.EventMergeRefused: keyMergeRefused, flow.EventMergeFailed: keyMergeFailed,
			}[typ]
			r.log.Info("merge", "item", ref.String(), "pull", m.Pull, "head", m.Head, "outcome", typ,
				"reason", outcome.Reason, "error", outcome.Error)
			if err := record(typ, prefix+m.key, outcome); err != nil {
				return fmt.Errorf("recording the merge of #%d: %w", m.Pull, err)
			}
		}
		for _, q := range reads {
			answer := r.readPull(ctx, ref, q.readRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: the request stays open and is done
				// again after the restart.
				return err
			}
			r.log.Info("pull request read", "item", ref.String(), "pull", q.Pull, "head", answer.Head,
				"conflict", answer.Conflict, "error", answer.Error)
			if err := record(flow.EventPullRead, keyPullRead+q.key, answer); err != nil {
				return fmt.Errorf("recording the read of #%d: %w", q.Pull, err)
			}
		}
		for _, q := range bases {
			answer := r.readBase(ctx, held, ref, q.baseReadRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: the request is done again after the
				// restart.
				return err
			}
			r.log.Info("base read", "item", ref.String(), "commits", len(answer.Commits), "error", answer.Error)
			if err := record(flow.EventBaseRead, keyBaseRead+q.key, answer); err != nil {
				return fmt.Errorf("recording the read of the base: %w", err)
			}
		}
		for _, q := range runs {
			var typ, key string
			var answer any
			switch q.typ {
			case EventReleaseCheckRequested:
				started, err := r.startCheck(ctx, held, ref, q.runRequest)
				if err != nil {
					return fmt.Errorf("starting the check of the release: %w", err)
				}
				r.log.Info("release check started", "item", ref.String(), "task", started.Task)
				typ, key, answer = flow.EventCheckStarted, keyCheckStarted+q.key, started
			case EventReleaseOpenRequested:
				opened := r.openRelease(ctx, held, ref, q.runRequest)
				r.log.Info("release pull request", "item", ref.String(), "pull", opened.Pull,
					"refused", opened.Refused, "error", opened.Error)
				typ, key, answer = flow.EventReleaseOpened, keyReleaseOpened+q.key, opened
			case EventReleasePullRequested:
				read := r.readRelease(ctx, ref, q.runRequest)
				r.log.Info("release pull request read", "item", ref.String(), "pull", q.Pull, "merged", read.Merged,
					"checks", read.Checks, "changed", read.Changed, "error", read.Error)
				typ, key, answer = flow.EventReleaseRead, keyReleaseRead+q.key, read
			case EventReleaseMergeRequested:
				read, paused := r.mergeRelease(ctx, held, ref, q.runRequest)
				if paused {
					// The request stays open.
					continue
				}
				r.log.Info("release merge", "item", ref.String(), "pull", q.Pull, "head", q.Commit, "merged", read.Merged,
					"refused", read.Refused, "error", read.Error)
				typ, key, answer = flow.EventReleaseMergeAnswered, keyReleaseMerged+q.key, read
			case EventReleaseFollowRequested:
				read := r.readReleaseRun(ctx, held, ref, q.runRequest)
				r.log.Info("release run read", "item", ref.String(), "status", read.Status,
					"conclusion", read.Conclusion, "error", read.Error)
				typ, key, answer = flow.EventReleaseRunAnswered, keyFollowRead+q.key, read
			case EventReleaseStartRequested:
				started := r.startRun(ctx, held, ref, q.runRequest)
				r.log.Info("run started", "item", ref.String(), "name", q.Name, "found", started.Run != nil, "error", started.Error)
				typ, key, answer = flow.EventRunStarted, keyRunStarted+q.key, started
			case EventReleaseFaultsWriteRequested:
				written := r.writeFaults(ctx, held, ref, q.runRequest)
				r.log.Info("faults written", "item", ref.String(), "faults", len(written.Faults), "error", written.Error)
				typ, key, answer = flow.EventFaultsWritten, keyFaultsWritten+q.key, written
			case EventReleaseFaultsReadRequested:
				read := r.readFaults(ctx, held, ref, q.runRequest)
				r.log.Info("fault issues read", "item", ref.String(), "issues", len(read.Issues), "error", read.Error)
				typ, key, answer = flow.EventFaultsRead, keyFaultsRead+q.key, read
			default:
				read := r.readRun(ctx, held, ref, q.runRequest)
				r.log.Info("run read", "item", ref.String(), "run", q.Run, "status", read.Status,
					"conclusion", read.Conclusion, "error", read.Error)
				typ, key, answer = flow.EventRunRead, keyRunRead+q.key, read
			}
			if err := ctx.Err(); err != nil {
				// A stop is no answer: after the restart a started run is
				// found by its name.
				return err
			}
			if err := record(typ, key, answer); err != nil {
				return fmt.Errorf("recording the run of the candidate: %w", err)
			}
		}
		for _, q := range tests {
			started := r.startTest(ctx, held, ref, q.testRequest)
			if err := ctx.Err(); err != nil {
				// A stop is no answer: after the restart a started task is
				// found by its cause.
				return err
			}
			r.log.Info("test started", "item", ref.String(), "cause", q.Name, "task", started.Task, "error", started.Error)
			if err := record(flow.EventTestStarted, keyTestStarted+q.key, started); err != nil {
				return fmt.Errorf("recording the start of the test: %w", err)
			}
		}
		unlabeled := false
		for _, w := range writes {
			// A handover that is still to be written would set the label
			// again: its removal waits for it.
			if w.Action.Kind == writeUnmark && unlabeled {
				continue
			}
			var failure error
			withheld := false
			outcome := map[string]any{"id": w.ID, "kind": w.Action.Kind}
			switch w.Action.Kind {
			case flow.ActionPublishReport:
				withheld, failure = r.publish(ctx, ref, w.Action)
			case writeDeleteBranch:
				branch, kept, err := r.deleteBranch(ctx, set, ref, w.Action.Pull)
				failure = err
				if kept != "" {
					r.log.Info("branch kept", "item", ref.String(), "pull", w.Action.Pull, "branch", branch, "reason", kept)
					outcome["branch"], outcome["kept"] = branch, kept
				}
			default:
				failure = r.write(ctx, ref, w.Action)
			}
			typ, key := EventTrackerWriteDone, keyWriteDone+w.ID
			unlabeled = unlabeled || (failure != nil && w.Action.Kind == flow.ActionHandover)
			if timed(w.Action.Kind) {
				r.writeTried(ref, w.Action.Kind, failure)
			}
			if failure != nil {
				r.log.Warn("tracker write failed", "item", ref.String(), "kind", w.Action.Kind, "error", failure)
				outcome["error"] = failure.Error()
				typ, key = EventTrackerWriteFailed, fmt.Sprintf("failed/%s/%d", w.ID, after)
			} else {
				r.log.Info("tracker written", "item", ref.String(), "kind", w.Action.Kind)
			}
			var err error
			if w.Action.Kind == flow.ActionPublishReport && failure == nil {
				// One transaction: the item waits for the event, and a done
				// write is not done again.
				err = r.recordPublished(context.WithoutCancel(ctx), held, ref, w.ID, outcome,
					flow.ReportPublished{Report: w.Action.Report, Withheld: withheld})
			} else {
				err = record(typ, key, outcome)
			}
			if err != nil {
				return fmt.Errorf("recording the %s write: %w", w.Action.Kind, err)
			}
			if w.Action.Kind == flow.ActionPublishReport && failure == nil && !withheld {
				r.closed(ref.Repo)
			}
			if w.Action.Kind == writeClose && failure == nil {
				r.closed(ref.Repo)
			}
		}
		return nil
	})
	return ran, err
}

// deleteBranch deletes the branch of a merged pull request, unless the setting
// was switched off since the write was asked for.
func (r *Reactor) deleteBranch(ctx context.Context, set ReactorRepositories, ref store.ItemRef, pull int) (string, string, error) {
	switch {
	case !set.DeleteBranches(ref.Repo):
		return "", "delete_branches is off", nil
	case r.host == nil:
		return "", "", errNoCodeHost
	}
	return r.host.DeleteMergedBranch(ctx, ref.Repo, pull, set.Base(ref.Repo))
}

// writeWaits reports whether a write of the kind of an item failed and its wait
// is not over.
func (r *Reactor) writeWaits(ref store.ItemRef, kind string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now().Before(r.retries[timedWrite{ref, kind}].at)
}

// writeTried sets the wait after a failed write, and forgets it after one that
// is done.
func (r *Reactor) writeTried(ref store.ItemRef, kind string, failure error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := timedWrite{ref, kind}
	if failure == nil {
		delete(r.retries, key)
		return
	}
	wait := min(max(2*r.retries[key].wait, closeRetry), closeRetryMax)
	r.retries[key] = retry{at: r.now().Add(wait), wait: wait}
}

// mergeRequest is the payload of item.merge_requested: the merge action and
// the position of the event whose decision asked for it.
type mergeRequest struct {
	Request int64 `json:"request"`
	flow.Action
	// listed are the paths the configuration protects in the repository, read
	// anew for each merge.
	listed []string
	// allowed, when set, returns the permission of an admin that holds for the
	// item; it is asked for a pull request that changes protected paths.
	allowed func(ctx context.Context) (*flow.PathsAllowed, error)
	// withdrawn, when set, is asked right before the merge call; a withdrawal
	// since the request refuses the merge.
	withdrawn func(ctx context.Context) (bool, error)
	// paused, when set, is asked right before the merge call; a pause leaves
	// the request without an outcome.
	paused func(ctx context.Context) (bool, error)
	// waits, when set, is asked once nothing else is in the way of the merge; a
	// merge that waits for another one leaves the request without an outcome.
	waits func(ctx context.Context, facts events.PullState) bool
}

// withdrawnSince reports whether the issue of an item was taken back after the
// event at the position. It holds also when the issue was accepted again since:
// the merge was asked for under the old acceptance. A flow that does not follow
// withdrawals merges all the same. A task is taken back by task.dropped.
func (r *Reactor) withdrawnSince(ctx context.Context, held store.Held, ref store.ItemRef, position int64) (bool, error) {
	withdrawn := false
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		source, typ := events.SourceGitHub, events.ItemWithdrawn
		if ref.Kind == store.KindTask {
			source, typ = store.SourceDispatcher, flow.EventTaskDropped
		} else if f, ok := r.flows.Get(item.FlowName, item.FlowVersion); !ok || !flow.Subscribed(f, flow.EventItemWithdrawn) {
			return nil
		}
		after, err := r.store.EventsAfterTx(ctx, tx, ref, position)
		withdrawn = slices.ContainsFunc(after, func(ev store.Event) bool {
			return ev.Source == source && ev.Type == typ
		})
		return err
	})
	return withdrawn, err
}

// pendingMerge is a merge request without an outcome and the key of its
// event.
type pendingMerge struct {
	mergeRequest
	key string
}

// readRequest is the payload of item.pull_read_requested.
type readRequest struct {
	Request int64  `json:"request"`
	Pull    int    `json:"pull"`
	Head    string `json:"head"`
}

// pendingRead is a read request without an answer and the key of its event.
type pendingRead struct {
	readRequest
	key string
}

// timerSet is the payload of timer.set.
type timerSet struct {
	Name     string    `json:"name"`
	At       time.Time `json:"at"`
	FiredKey string    `json:"fired_key"`
}

// pending returns the requested writes of the item without a
// tracker.write_done, its merge requests without an outcome, its held merges
// that are not asked for yet and its read
// requests without an answer, each in order. The caller holds the item's lock; whatever an earlier holder
// appended is committed.
func (r *Reactor) pending(ctx context.Context, tx store.Tx, ref store.ItemRef) ([]write, []pendingMerge, []pendingMerge, []pendingRead, []pendingBaseRead, []pendingRun, []pendingTest, error) {
	all, err := r.store.EventsAfterTx(ctx, tx, ref, 0)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, nil, err
	}
	done := map[string]bool{}
	var requested []write
	var merges, holds []pendingMerge
	var reads []pendingRead
	var bases []pendingBaseRead
	var runs []pendingRun
	var tests []pendingTest
	for _, ev := range all {
		var w write
		switch ev.Type {
		case EventTrackerWriteDone:
			if json.Unmarshal(ev.Payload, &w) == nil {
				done[w.ID] = true
			}
		case EventTrackerWrite:
			if err := json.Unmarshal(ev.Payload, &w); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			requested = append(requested, w)
		case EventMergeHeld:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			h := pendingMerge{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &h.mergeRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			holds = append(holds, h)
		case EventMergeRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			done[ev.Key] = true // the held merge it releases
			m := pendingMerge{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &m.mergeRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			merges = append(merges, m)
		case EventPullReadRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingRead{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.readRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			reads = append(reads, q)
		case EventReleaseReadRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingBaseRead{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.baseReadRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			bases = append(bases, q)
		case EventReleaseStartRequested, EventReleaseRunRequested, EventReleaseFollowRequested,
			EventReleaseFaultsWriteRequested, EventReleaseFaultsReadRequested,
			EventReleaseOpenRequested, EventReleasePullRequested, EventReleaseMergeRequested, EventReleaseCheckRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingRun{typ: ev.Type, key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.runRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			runs = append(runs, q)
		case EventReleaseTestRequested:
			if ev.Source != store.SourceDispatcher {
				continue
			}
			q := pendingTest{key: ev.Key}
			if err := json.Unmarshal(ev.Payload, &q.testRequest); err != nil {
				return nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			tests = append(tests, q)
		case flow.EventMergeDone, flow.EventMergeRefused, flow.EventMergeFailed, flow.EventPullRead, flow.EventBaseRead,
			flow.EventRunStarted, flow.EventRunRead, flow.EventTestStarted, flow.EventFaultsWritten, flow.EventFaultsRead,
			flow.EventReleaseOpened, flow.EventReleaseRead, flow.EventReleaseMergeAnswered,
			flow.EventReleaseRunAnswered, flow.EventCheckStarted:
			if ev.Source == store.SourceDispatcher {
				done[ev.Key] = true
			}
		}
	}
	var writes []write
	for _, w := range requested {
		if done[w.ID] {
			continue
		}
		// A later handover or mark sets the label anew: its removal asked for
		// before is over. So is a mark before a later removal.
		var superseded string
		switch w.Action.Kind {
		case flow.ActionHandover, writeMark:
			superseded = writeUnmark
		case flow.ActionResume, writeUnmark:
			superseded = writeMark
		}
		if superseded != "" {
			var over []write
			writes = slices.DeleteFunc(writes, func(o write) bool {
				if o.Action.Kind != superseded {
					return false
				}
				over = append(over, o)
				return true
			})
			for _, o := range over {
				body, err := json.Marshal(map[string]any{"id": o.ID, "kind": o.Action.Kind})
				if err != nil {
					return nil, nil, nil, nil, nil, nil, nil, err
				}
				if err := r.appendTx(ctx, tx, ref, EventTrackerWriteDone, keyWriteDone+o.ID, body); err != nil {
					return nil, nil, nil, nil, nil, nil, nil, err
				}
			}
		}
		writes = append(writes, w)
	}
	var open []pendingMerge
	for _, m := range merges {
		if !done[keyMergeDone+m.key] && !done[keyMergeRefused+m.key] && !done[keyMergeFailed+m.key] {
			open = append(open, m)
		}
	}
	unanswered := slices.DeleteFunc(reads, func(q pendingRead) bool { return done[keyPullRead+q.key] })
	holds = slices.DeleteFunc(holds, func(h pendingMerge) bool { return done[keyReleased+h.key] })
	bases = slices.DeleteFunc(bases, func(q pendingBaseRead) bool { return done[keyBaseRead+q.key] })
	answers := map[string]string{
		EventReleaseStartRequested: keyRunStarted, EventReleaseRunRequested: keyRunRead,
		EventReleaseFaultsWriteRequested: keyFaultsWritten, EventReleaseFaultsReadRequested: keyFaultsRead,
		EventReleaseOpenRequested: keyReleaseOpened, EventReleasePullRequested: keyReleaseRead,
		EventReleaseMergeRequested: keyReleaseMerged, EventReleaseFollowRequested: keyFollowRead,
		EventReleaseCheckRequested: keyCheckStarted,
	}
	runs = slices.DeleteFunc(runs, func(q pendingRun) bool { return done[answers[q.typ]+q.key] })
	tests = slices.DeleteFunc(tests, func(q pendingTest) bool { return done[keyTestStarted+q.key] })
	return writes, open, holds, unanswered, bases, runs, tests, nil
}

var errNoCodeHost = errors.New("no code host is configured")

// waitForAnswer pauses before a pull request is read again. It reports false
// when the context ended.
func (r *Reactor) waitForAnswer(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(r.pause):
		return true
	}
}

// readPull asks whether a pull request conflicts with its base. It asks again
// while the code host does not know or still answers for another head, as it
// may right after a push. A read that
// fails or stays without an answer is reported as such, not tried forever:
// the read before the merge comes later.
func (r *Reactor) readPull(ctx context.Context, ref store.ItemRef, q readRequest) flow.PullRead {
	answer := flow.PullRead{Request: q.Request, Pull: q.Pull}
	if r.host == nil {
		answer.Error = errNoCodeHost.Error()
		return answer
	}
	for i := range conflictReads {
		if i > 0 && !r.waitForAnswer(ctx) {
			answer.Error = ctx.Err().Error()
			return answer
		}
		state, err := r.host.PullFacts(ctx, ref.Repo, q.Pull)
		if err != nil {
			answer.Error = err.Error()
			return answer
		}
		answer.Head, answer.Conflict = state.Head, state.Mergeable == events.Conflicting
		if state.State != events.StateOpen || (state.Head == q.Head && state.Mergeable != events.Unknown) {
			return answer
		}
	}
	answer.Error = "the code host does not know yet whether the pull request conflicts"
	if answer.Head != q.Head {
		answer.Error = "the code host answers for another head"
	}
	return answer
}

// merge does one merge request: one read of the pull request, the gates
// judged by that read, the question whether a person has to merge it, and the
// merge of exactly the approved head. A merge call that fails is followed by a second read, so a merge GitHub did is
// recorded as done, and one it did not is recorded as failed and asked for
// again by the flow; a merge is never done twice or recorded without having
// happened.
func (r *Reactor) merge(ctx context.Context, ref store.ItemRef, m mergeRequest) (string, flow.MergeOutcome) {
	o := flow.MergeOutcome{Request: m.Request, Pull: m.Pull}
	if r.host == nil {
		o.Error = errNoCodeHost.Error()
		return flow.EventMergeFailed, o
	}
	state, err := r.host.PullFacts(ctx, ref.Repo, m.Pull)
	if err != nil {
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	}
	// Without checks it matters whether there is a conflict: GitHub starts none
	// for a pull request with one, and the wait for them would be in vain.
	for i := 1; i < conflictReads && state.State == events.StateOpen && state.Mergeable == events.Unknown && state.Checks == ""; i++ {
		if !r.waitForAnswer(ctx) {
			o.Error = ctx.Err().Error()
			return flow.EventMergeFailed, o
		}
		if state, err = r.host.PullFacts(ctx, ref.Repo, m.Pull); err != nil {
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		}
	}
	if typ, decided := judge(state, m, &o); decided {
		return typ, o
	}
	// Nothing of the branch of the pictures is merged, for any flow or policy.
	switch why, err := r.host.CarriesPictures(ctx, ref.Repo, m.Pull, state); {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case why != "":
		o.Reason, o.Error = flow.RefusedPicturesBranch, why
		return flow.EventMergeRefused, o
	}
	// Before the question whether a person merges: a person sees the pictures too.
	if len(m.Pictures) > 0 {
		switch reason, why, err := r.host.MissingPictures(ctx, ref.Repo, m.Pull, state, m.Pictures, m.Looked); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		case why != "":
			o.Reason, o.Error = reason, why
			return flow.EventMergeRefused, o
		}
	}
	reason, why := flow.RefusedWorkflowFiles, ""
	if m.Sync != nil {
		reason, why, err = r.host.SyncNeedsPerson(ctx, ref.Repo, m.Pull, state, *m.Sync)
	} else {
		why, err = r.host.NeedsPerson(ctx, ref.Repo, m.Pull, state)
	}
	switch {
	case err != nil:
		o.Error = err.Error()
		return flow.EventMergeFailed, o
	case why != "":
		o.Reason, o.Error = reason, why
		return flow.EventMergeRefused, o
	}
	var byPermission []string
	var allowedBy string
	if own := strings.EqualFold(ref.Repo, ownRepo); m.Protected != nil && (own || len(m.listed) > 0) {
		files, gone, why, err := r.host.PullFiles(ctx, ref.Repo, m.Pull, state)
		if err != nil {
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		}
		if why == "" {
			found := protectedFiles(files, gone, m.Protected.Touches, own, m.listed)
			if own && m.allowed != nil && len(found) > 0 && !slices.ContainsFunc(found, neverMerged) {
				permission, err := m.allowed(ctx)
				if err != nil {
					o.Error = err.Error()
					return flow.EventMergeFailed, o
				}
				if permission != nil {
					byPermission, allowedBy, found = found, permission.By, nil
				}
			}
			why = protectedChanges(m.Pull, found, own)
		}
		if why != "" {
			o.Reason, o.Error = flow.RefusedProtectedPath, why
			return flow.EventMergeRefused, o
		}
	}
	if m.waits != nil && m.waits(ctx, state) {
		return "", o
	}
	// The read comes first: a merge that happened is done, also when the issue
	// was taken back after it.
	if m.withdrawn != nil {
		switch withdrawn, err := m.withdrawn(ctx); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		case withdrawn:
			o.Reason = flow.RefusedWithdrawn
			return flow.EventMergeRefused, o
		}
	}
	if m.paused != nil {
		switch paused, err := m.paused(ctx); {
		case err != nil:
			o.Error = err.Error()
			return flow.EventMergeFailed, o
		case paused:
			return "", o
		}
	}
	commit, err := r.host.Merge(ctx, ref.Repo, m.Pull, m.Head, m.Method)
	if err == nil {
		o.Head, o.Commit, o.Allowed, o.AllowedBy = m.Head, commit, byPermission, allowedBy
		return flow.EventMergeDone, o
	}
	failure := err.Error()
	if again, err := r.host.PullFacts(ctx, ref.Repo, m.Pull); err == nil {
		if typ, decided := judge(again, m, &o); decided {
			if typ == flow.EventMergeDone {
				o.Allowed, o.AllowedBy = byPermission, allowedBy
			} else if o.Error == "" {
				o.Error = failure
			}
			return typ, o
		}
	}
	o.Error = failure
	return flow.EventMergeFailed, o
}

// judge decides a merge request by a read of the pull request: done when it
// is merged; refused when it is closed, has another head, conflicts with its
// base or a gate does not hold. The conflict comes before the checks, which
// GitHub does not start for a pull request with one. It reports false when the merge may go
// ahead.
func judge(state events.PullState, m mergeRequest, o *flow.MergeOutcome) (string, bool) {
	o.Head, o.BaseChecks, o.BaseRef = state.Head, state.BaseChecks, state.BaseRef
	refuse := func(reason string) (string, bool) {
		o.Reason = reason
		return flow.EventMergeRefused, true
	}
	switch {
	case state.State == events.StateMerged && m.Sync != nil && state.Head != m.Head:
		// The review approved another commit than was merged.
		return refuse(flow.RefusedHeadChanged)
	case state.State == events.StateMerged:
		return flow.EventMergeDone, true
	case state.State != events.StateOpen:
		return refuse(flow.RefusedClosed)
	case state.Head != m.Head:
		return refuse(flow.RefusedHeadChanged)
	case state.Mergeable == events.Conflicting:
		return refuse(flow.RefusedConflict)
	}
	ok, why, err := flow.CheckGates(m.Gates, flow.Facts{Head: state.Head, Checks: state.Checks, Approved: m.Head})
	switch {
	case err != nil:
		o.Error = err.Error()
		return refuse("gates")
	case !ok && state.Checks == events.ConclusionFailure:
		o.Error = why
		return refuse(flow.RefusedChecksFailed)
	case !ok && state.Checks == "":
		o.Error = why
		return refuse(flow.RefusedChecksPending)
	case !ok:
		o.Error = why
		return refuse("gates")
	}
	return "", false
}

// fireTimers appends timer.fired for every timer that is due, except those of
// a paused repository: they stay due until the pause ends. The flow then moves
// the deadline of its wait by the paused time, so no wait ends because of a
// pause. Its key is
// fixed per item, name and time, so a timer fires once however often this
// runs, and a restart neither loses nor doubles it.
func (r *Reactor) fireTimers(ctx context.Context) error {
	due, err := r.store.DueTimers(ctx, r.now())
	if err != nil {
		return err
	}
	pauses, err := r.store.Pauses(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, ev := range due {
		if ev.Item != nil {
			if _, paused := pauses.Covering(ev.Item.Repo); paused {
				continue
			}
		}
		var set timerSet
		if err := json.Unmarshal(ev.Payload, &set); err != nil || set.FiredKey == "" || ev.Item == nil {
			failed = errors.Join(failed, fmt.Errorf("timer %d: the payload cannot be read", ev.Position))
			continue
		}
		payload, err := json.Marshal(flow.Timer{Name: set.Name, At: set.At})
		if err != nil {
			return err
		}
		_, duplicate, err := r.store.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Key: set.FiredKey, Type: store.EventTimerFired, Item: ev.Item, Payload: payload,
		})
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if !duplicate {
			r.log.Info("timer fired", "item", ev.Item.String(), "name", set.Name, "at", set.At)
		}
	}
	return failed
}

var errNoTracker = errors.New("no tracker is configured")

// publish writes the report of an item, see Tracker.PublishReport.
func (r *Reactor) publish(ctx context.Context, ref store.ItemRef, a flow.Action) (bool, error) {
	if r.tracker == nil {
		return false, errNoTracker
	}
	if a.Report == nil {
		return false, errors.New("the publish has no report")
	}
	return r.tracker.PublishReport(ctx, ref, *a.Report)
}

// recordPublished records a written report: the write as done and the event
// the flow waits for.
func (r *Reactor) recordPublished(ctx context.Context, held store.Held, ref store.ItemRef, id string, outcome map[string]any, p flow.ReportPublished) error {
	done, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	published, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if err := r.appendTx(ctx, tx, ref, EventTrackerWriteDone, keyWriteDone+id, done); err != nil {
			return err
		}
		return r.appendTx(ctx, tx, ref, flow.EventReportPublished, "published/"+id, published)
	})
}

func (r *Reactor) write(ctx context.Context, ref store.ItemRef, a flow.Action) error {
	if a.Kind == flow.ActionCloseRelease {
		if r.releaseHost == nil {
			return errNoCodeHost
		}
		return r.releaseHost.CloseRelease(ctx, ref.Repo, a.Name, a.Reason)
	}
	if r.tracker == nil {
		return errNoTracker
	}
	switch a.Kind {
	case flow.ActionHandover:
		return r.tracker.Handover(ctx, ref, a.Reason)
	case flow.ActionResume, writeUnmark:
		return r.tracker.Resume(ctx, ref)
	case writeMark:
		return r.tracker.Mark(ctx, ref)
	case flow.ActionMirror:
		return r.tracker.Mirror(ctx, ref, a.Step)
	case writeClose:
		return r.tracker.Close(ctx, ref, a.Pull)
	}
	return fmt.Errorf("unknown tracker write %q", a.Kind)
}
