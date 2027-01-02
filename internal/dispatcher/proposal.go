// The proposals (ADR 0009, step 1): for each entry of the report of a watching
// session, and for each confirmed finding of a published report
// (reportproposal.go) or of a project review (reviewproposal.go), the
// dispatcher writes an issue from a template and releases nothing.
// Title, label, criteria, the Touches: line and the fingerprint come from the
// log; the free text of the session is cut, cleaned and set in a code fence.
// The log records what was written, and the tracker is asked before every
// write, so a failed or interrupted write gives no second issue.
// Each source reads what it needs, decides without I/O and hands a plan to the
// writer.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// Events of the proposals, all of the dispatcher and of no item.
const (
	// EventProposalSkipped records an entry for which nothing is written, and
	// why.
	EventProposalSkipped = "proposal.skipped"
)

const (
	// maxOpenProposals is the number of open proposals with which no watching
	// session starts and no finding of a report is written. Those of project
	// reviews have their own limit and do not count.
	maxOpenProposals = 10
	// proposalSpan is how old a report may be and still be written, so that
	// switching proposals on writes no old news.
	proposalSpan = 7 * 24 * time.Hour
	// proposalStates is the time between two reads of the states of the
	// proposals of a repository.
	proposalStates = 5 * time.Minute
)

const (
	maxEvidenceTokens = 10
	maxProposalPaths  = 10
	maxEvidenceLines  = 20
)

// ProposalTracker reads and writes the issues of proposals.
type ProposalTracker interface {
	// Proposals returns the proposals of the repository that have one of the
	// names of the label, among them those of the known numbers that still
	// exist.
	Proposals(ctx context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error)
	// CreateProposal creates the issue and returns its number.
	CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error)
	// CommentProposal writes a comment that starts with mark on the issue,
	// unless one does already.
	CommentProposal(ctx context.Context, repo string, number int, mark, body string) error
}

// proposalStore is what the pass over the proposals reads and writes;
// *store.Store is one.
type proposalStore interface {
	repoEventStore
	appendStore
	// CanonicalRepo returns the repository as a user was granted it.
	CanonicalRepo(ctx context.Context, repo string) (string, error)
	// OpenProposalRepos returns the repositories with a proposal that is open,
	// each once whatever its case.
	OpenProposalRepos(ctx context.Context, written, state string) ([]string, error)
}

// proposalSettings are those of the repositories that the proposals follow.
type proposalSettings interface {
	ProposalRepositories() []string
	PatternRepositories() []string
	Repositories() []string
	TaskPolicy(repo, kind string) (flow.Policy, error)
	ProposalLabels(repo string) []string
}

// proposalPass writes the proposals that are due and records the states of the
// written ones. Each source has a part of its own.
type proposalPass struct {
	store    proposalStore
	settings proposalSettings
	entries  entryProposals
	findings findingProposals
	reviews  reviewFindings
	points   checkPoints
	patterns patternProposals
	// writeRule writes the proposal of a learn task; written counts the issues
	// of each task.
	writeRule func(ctx context.Context, repo string, p pendingEntry, existing []events.ProposalIssue,
		written map[string]int) (*events.ProposalIssue, error)
	// list is Proposals of ProposalTracker.
	list   func(ctx context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error)
	memory proposalMemory
	now    func() time.Time
	log    *slog.Logger
}

// repoSources says which proposals of a repository are written: with observe
// those of its reports and their findings, with learn those of its rules and
// release checks and with patterns those of its observations of patterns.
type repoSources struct {
	repo                     string
	observe, learn, patterns bool
}

func hasRepo(repos []string, repo string) bool {
	return slices.ContainsFunc(repos, func(on string) bool { return strings.EqualFold(on, repo) })
}

// sourcesOf are the sources of each repository that has one, in the order of
// the settings.
func sourcesOf(observe, learn, patterns []string) []repoSources {
	var out []repoSources
	for _, repo := range slices.Concat(observe, learn, patterns) {
		if slices.ContainsFunc(out, func(s repoSources) bool { return strings.EqualFold(s.repo, repo) }) {
			continue
		}
		out = append(out, repoSources{repo, hasRepo(observe, repo), hasRepo(learn, repo), hasRepo(patterns, repo)})
	}
	return out
}

// proposalsRoutine writes the proposals and then the figures of those that were
// carried out.
func (r *Reactor) proposalsRoutine() routine {
	memory := proposalMemory{mu: &r.mu, retries: map[string]retry{}, read: map[string]time.Time{}, seen: r.proposalSeen}
	figures := map[string]retry{}
	return routine{name: "proposals", every: r.sweep, onEvent: true, run: func(ctx context.Context) error {
		ctx, _ = r.pin(ctx)
		return errors.Join(r.propose(ctx, memory), r.measureProposals(ctx, figures))
	}}
}

// run goes over the repositories. One whose setting was switched off gets no
// new proposals, but its states are read while one is open: the open ones stop
// observations.
func (p proposalPass) run(ctx context.Context) error {
	var failed error
	run := func(of repoSources) {
		if err := p.runRepo(ctx, of); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the proposals of %s: %w", of.repo, err))
		}
	}
	configured := sourcesOf(p.settings.ProposalRepositories(), p.settings.Repositories(), p.settings.PatternRepositories())
	for _, of := range configured {
		run(of)
	}
	open, err := p.store.OpenProposalRepos(ctx, events.ProposalWritten, events.ProposalState)
	if err != nil {
		return errors.Join(failed, err)
	}
	for _, repo := range open {
		if slices.ContainsFunc(configured, func(of repoSources) bool { return strings.EqualFold(of.repo, repo) }) {
			continue
		}
		// One that left partition.yaml is not observed, and may be unreadable.
		if _, err := p.settings.TaskPolicy(repo, flow.KindObserve); errors.Is(err, flow.ErrRepoNotConfigured) {
			continue
		}
		run(repoSources{repo: repo})
	}
	return failed
}

// pendingEntry is an entry of a report nothing is recorded for.
type pendingEntry struct {
	id    string
	entry protocol.ReportEntry
	// rule is set for a proposal of a learn task, entry then not.
	rule *AcceptedRule
	// finding is set for a finding of a report, entry then not.
	finding *reportFinding
	// pattern is set for the entry of an observation of a pattern.
	pattern []patternNote
}

// pending returns the entries of the sources that nothing is recorded for. The
// findings come after the entries and rules, those of reports before those of
// reviews, each the most severe first, and the points of release checks last.
// learn holds for every configured repository, so the points need no setting
// but that of the check.
func (p proposalPass) pending(ctx context.Context, repo string, of repoSources, settled map[string]bool) ([]pendingEntry, error) {
	since := p.now().Add(-proposalSpan)
	var out []pendingEntry
	for _, source := range []struct {
		on   bool
		read func() ([]pendingEntry, error)
	}{
		{of.observe || of.patterns, func() ([]pendingEntry, error) {
			return p.entries.pending(ctx, repo, of.observe, of.patterns, since, settled)
		}},
		{of.learn, func() ([]pendingEntry, error) { return p.entries.pendingRules(ctx, repo, since, settled) }},
		{of.observe, func() ([]pendingEntry, error) { return p.findings.pending(ctx, repo, since, settled) }},
		{of.observe, func() ([]pendingEntry, error) { return p.reviews.pending(ctx, repo, since, settled) }},
		{of.learn, func() ([]pendingEntry, error) { return p.points.pending(ctx, repo, since, settled) }},
	} {
		if !source.on {
			continue
		}
		found, err := source.read()
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// runRepo records the states of the proposals of a repository and writes those
// that are due.
func (p proposalPass) runRepo(ctx context.Context, of repoSources) error {
	repo, err := p.store.CanonicalRepo(ctx, of.repo)
	if err != nil {
		return err
	}
	now := p.now()
	wait, read := p.memory.of(repo)
	if now.Before(wait.at) {
		return nil
	}
	log, err := readProposalLog(ctx, p.store, repo)
	if err != nil {
		return err
	}
	pending, err := p.pending(ctx, repo, of, log.settled)
	if err != nil {
		return err
	}
	if len(pending) == 0 && !log.statesDue(of.observe, now.Sub(read)) {
		return nil
	}
	existing, err := p.list(ctx, repo, p.settings.ProposalLabels(repo), slices.Sorted(maps.Keys(log.open)))
	if err != nil {
		p.failed(repo, err)
		return ctx.Err()
	}
	for _, change := range log.changed(repo, existing) {
		if err := recordState(ctx, p.store, change, p.now()); err != nil {
			return err
		}
	}
	p.memory.saw(repo, existing, now)
	err = p.writeAll(ctx, repo, pending, log.marked(existing), log)
	var tracker *proposalTrackerError
	if errors.As(err, &tracker) {
		// The entry stays without a record and is tried again.
		p.failed(repo, err)
		return ctx.Err()
	}
	if err == nil {
		p.memory.succeeded(repo)
	}
	return err
}

// writeAll writes the proposals of the entries. Each counts for those after it.
func (p proposalPass) writeAll(ctx context.Context, repo string, pending []pendingEntry, existing []events.ProposalIssue, log proposalLog) error {
	for _, e := range pending {
		var written *events.ProposalIssue
		var err error
		switch {
		case e.pattern != nil:
			written, err = p.patterns.write(ctx, repo, e, existing)
		case e.rule != nil:
			written, err = p.writeRule(ctx, repo, e, existing, log.written)
		case e.finding != nil:
			written, err = p.findings.write(ctx, repo, e, existing)
		default:
			written, err = p.entries.write(ctx, repo, e, existing)
		}
		if err != nil {
			return err
		}
		if written != nil {
			existing = append(existing, *written)
		}
	}
	return nil
}

// failed keeps a failure of the tracker, after which the repository waits.
func (p proposalPass) failed(repo string, err error) {
	p.log.Warn("writing proposals failed", "repo", repo, "error", err)
	p.memory.failed(repo, p.now())
}

// proposalMemory is what is kept of the proposals of each repository between
// two passes; mu guards it, as the web API reads seen.
type proposalMemory struct {
	mu *sync.Mutex
	// retries holds the wait after a failure of the tracker, read when the
	// states were last read and seen what that read found, see SeenProposal.
	retries map[string]retry
	read    map[string]time.Time
	seen    map[string]map[int]SeenProposal
}

func (m proposalMemory) of(repo string) (wait retry, read time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.retries[repo], m.read[repo]
}

func (m proposalMemory) saw(repo string, existing []events.ProposalIssue, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read[repo] = now
	m.seen[strings.ToLower(repo)] = seenProposals(existing, now)
}

func (m proposalMemory) failed(repo string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retries[repo] = m.retries[repo].next(now)
}

func (m proposalMemory) succeeded(repo string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.retries, repo)
}

// next is the wait after another failure, twice as long as the last.
func (r retry) next(now time.Time) retry {
	wait := min(max(2*r.wait, closeRetry), closeRetryMax)
	return retry{at: now.Add(wait), wait: wait}
}

// SeenProposal is what the last read of a proposal found beyond its state. It
// is kept in memory only: the log has no text of an issue.
type SeenProposal struct {
	Title     string
	CreatedAt time.Time
	ReadAt    time.Time
	// Refining says that a refine run collects it.
	Refining bool
}

func seenProposals(existing []events.ProposalIssue, now time.Time) map[int]SeenProposal {
	out := map[int]SeenProposal{}
	for _, p := range existing {
		out[p.Number] = SeenProposal{Title: p.IssueTitle, CreatedAt: p.CreatedAt, ReadAt: now.UTC(), Refining: p.Refining}
	}
	return out
}

type proposalTrackerError struct{ err error }

func (e *proposalTrackerError) Error() string { return e.err.Error() }
func (e *proposalTrackerError) Unwrap() error { return e.err }

// proposalPlan is what was decided for an entry: its issue, or the record of
// why there is none or of the one that is there already.
type proposalPlan struct {
	record proposalRecord
	// issue is the one to create, nil for none.
	issue *events.NewProposal
}

// mark is that of the issue of a record.
func (r proposalRecord) mark() events.ProposalMark {
	return events.ProposalMark{Entry: r.Entry, Fingerprints: r.Fingerprints, Phase: r.Phase}
}

func plannedIssue(record proposalRecord, issue events.NewProposal) proposalPlan {
	return proposalPlan{record: record, issue: &issue}
}

// skippedEntry is the plan of an entry that gets no issue; issue is the one that is
// the reason, 0 for none.
func skippedEntry(record proposalRecord, reason string, issue int) proposalPlan {
	record.Reason, record.Issue = reason, issue
	return proposalPlan{record: record}
}

// knownIssue is the plan of an entry whose very issue is there: written before a
// stop cut off its record.
func knownIssue(repo, entry string, existing []events.ProposalIssue) (proposalPlan, bool) {
	for _, e := range existing {
		if e.Mark.Entry == entry {
			return proposalPlan{record: proposalRecord{Repo: repo, Entry: entry, Issue: e.Number,
				Fingerprints: e.Mark.Fingerprints, Phase: e.Mark.Phase}}, true
		}
	}
	return proposalPlan{}, false
}

// proposalWriter carries out what was decided for an entry.
type proposalWriter struct {
	store appendStore
	// create is CreateProposal of ProposalTracker.
	create func(ctx context.Context, repo string, p events.NewProposal) (int, error)
	log    *slog.Logger
}

// explain logs why an entry gets no issue.
func (w proposalWriter) explain(plan proposalPlan) {
	if r := plan.record; r.Reason != "" {
		w.log.Info("no proposal", "repo", r.Repo, "entry", r.Entry, "reason", r.Reason)
	}
}

// carryOut creates the issue of a plan, if it has one, and records what came of
// the entry. It returns the issue it created. A failure of the tracker is a
// proposalTrackerError and leaves no record.
func (w proposalWriter) carryOut(ctx context.Context, plan proposalPlan) (*events.ProposalIssue, error) {
	record := plan.record
	key := keyProposal + record.Repo + "/" + record.Entry
	if plan.issue == nil {
		typ := events.ProposalWritten
		if record.Reason != "" {
			typ = EventProposalSkipped
		}
		return nil, recordProposal(ctx, w.store, typ, key, record)
	}
	var err error
	if record.Issue, err = w.create(ctx, record.Repo, *plan.issue); err != nil {
		return nil, &proposalTrackerError{err}
	}
	w.log.Info("proposal written", "repo", record.Repo, "entry", record.Entry, "issue", record.Issue)
	if err := recordProposal(ctx, w.store, events.ProposalWritten, key, record); err != nil {
		return nil, err
	}
	return &events.ProposalIssue{Number: record.Issue, Open: true, Mark: record.mark()}, nil
}
