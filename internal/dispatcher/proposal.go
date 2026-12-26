// The proposals (ADR 0009, step 1): for each entry of the report of a watching
// session, and for each confirmed finding of a published report
// (reportproposal.go) or of a project review (reviewproposal.go), the
// dispatcher writes an issue from a template and releases nothing.
// Title, label, criteria, the Touches: line and the fingerprint come from the
// log; the free text of the session is cut, cleaned and set in a code fence.
// The log records what was written, and the tracker is asked before every
// write, so a failed or interrupted write gives no second issue.

package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the proposals, all of the dispatcher and of no item.
const (
	// EventProposalWritten records the issue of an entry of a report.
	EventProposalWritten = "proposal.written"
	// EventProposalSkipped records an entry for which nothing is written, and
	// why.
	EventProposalSkipped = "proposal.skipped"
	// EventProposalState records that a proposal was seen open or closed.
	EventProposalState = "proposal.state"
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

// Lengths to which the free text of an entry is cut.
const (
	proposalSubject = 200
	proposalShort   = 100
	proposalText    = 1000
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

// proposalRecord is the payload of the events of the proposals.
type proposalRecord struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue,omitempty"`
	// Entry names the entry of the report, as the mark of the issue does.
	Entry        string   `json:"entry,omitempty"`
	Fingerprints []string `json:"fingerprints,omitempty"`
	Phase        string   `json:"phase,omitempty"`
	Cause        string   `json:"cause,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Open         *bool    `json:"open,omitempty"`
	// Declined says of a closed one that it was closed as not planned or as a
	// duplicate.
	Declined bool `json:"declined,omitempty"`
	// Through and At are those of an issue of a pattern: the last noticed
	// event it holds and when it was written.
	Through int64     `json:"through,omitempty"`
	At      time.Time `json:"at,omitzero"`
	// Measure is that of a written issue whose figure can be compared
	// (measure.go).
	Measure *proposalMeasure `json:"measure,omitempty"`
	// Completed and ClosedAt are those of a closed issue: whether it was closed
	// as completed, and when.
	Completed bool      `json:"completed,omitempty"`
	ClosedAt  time.Time `json:"closed_at,omitzero"`
}

const keyProposal = "proposal/"

// propose writes the proposals that are due and records the states of the
// written ones. A repository whose setting was switched off gets no new ones,
// but its states are read while one is open: the open ones stop observations.
func (r *Reactor) propose(ctx context.Context) error {
	if r.proposer == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	proposalRepos, learnRepos := set.ProposalRepositories(), set.Repositories()
	patternRepos := set.PatternRepositories()
	var failed error
	has := func(repos []string, repo string) bool {
		return slices.ContainsFunc(repos, func(on string) bool { return strings.EqualFold(on, repo) })
	}
	configured := slices.Clone(proposalRepos)
	for _, repo := range learnRepos {
		if !has(configured, repo) {
			configured = append(configured, repo)
		}
	}
	for _, repo := range configured {
		if err := r.proposeRepo(ctx, repo, has(proposalRepos, repo), has(learnRepos, repo), has(patternRepos, repo)); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the proposals of %s: %w", repo, err))
		}
	}
	for _, repo := range patternRepos {
		if !has(configured, repo) {
			configured = append(configured, repo)
			if err := r.proposeRepo(ctx, repo, false, false, true); err != nil {
				failed = errors.Join(failed, fmt.Errorf("the proposals of %s: %w", repo, err))
			}
		}
	}
	open, err := r.store.OpenProposalRepos(ctx, EventProposalWritten, EventProposalState)
	if err != nil {
		return errors.Join(failed, err)
	}
	for _, repo := range open {
		if has(configured, repo) {
			continue
		}
		// One that left partition.yaml is not observed, and may be unreadable.
		if _, err := set.TaskPolicy(repo, flow.KindObserve); errors.Is(err, flow.ErrRepoNotConfigured) {
			continue
		}
		if err := r.proposeRepo(ctx, repo, false, false, false); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the proposals of %s: %w", repo, err))
		}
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

// proposalLog is what the log holds about the proposals of a repository.
type proposalLog struct {
	settled map[string]bool
	// open says for each written or seen issue whether it was open last.
	open map[int]bool
	// causes names the cause of each issue of a learn task.
	causes map[int]string
	// written counts the issues per task, by the start of their entries.
	written map[string]int
	// marks holds what was recorded for each written issue. A person may
	// change the body of the issue, so this counts and not its mark.
	marks map[int]events.ProposalMark
	// declined says which closed ones were declined, closed holds the position
	// at which each was last seen to close.
	declined map[int]bool
	closed   map[int]int64
	// patterns holds what each issue of a pattern was written with.
	patterns map[int]patternComments
}

// proposalEvents returns the events of the proposals of all repositories, the
// oldest first.
func proposalEvents(ctx context.Context, s *store.Store) ([]store.Event, error) {
	var all []store.Event
	for _, typ := range []string{EventProposalWritten, EventProposalSkipped, EventProposalState} {
		found, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	slices.SortFunc(all, func(a, b store.Event) int { return int(a.Position - b.Position) })
	return all, nil
}

func readProposalLog(ctx context.Context, s *store.Store, repo string) (proposalLog, error) {
	out := proposalLog{settled: map[string]bool{}, open: map[int]bool{}, marks: map[int]events.ProposalMark{},
		causes: map[int]string{}, written: map[string]int{},
		declined: map[int]bool{}, closed: map[int]int64{}, patterns: map[int]patternComments{}}
	all, err := proposalEvents(ctx, s)
	if err != nil {
		return out, err
	}
	for _, ev := range all {
		var p proposalRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return out, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if !strings.EqualFold(p.Repo, repo) {
			continue
		}
		if p.Entry != "" {
			out.settled[p.Entry] = true
		}
		switch ev.Type {
		case EventProposalWritten:
			out.open[p.Issue] = true
			out.written[taskOf(p.Entry)]++
			if p.Cause != "" {
				out.causes[p.Issue] = p.Cause
			}
			if p.Through > 0 {
				out.patterns[p.Issue] = patternComments{Issue: p.Issue, Through: p.Through, At: p.At}
			}
			if len(p.Fingerprints) > 0 {
				out.marks[p.Issue] = events.ProposalMark{Entry: p.Entry, Fingerprints: p.Fingerprints, Phase: p.Phase}
			}
		case EventProposalState:
			out.open[p.Issue] = p.Open == nil || *p.Open
			out.declined[p.Issue] = p.Declined
			if !out.open[p.Issue] {
				out.closed[p.Issue] = ev.Position
			}
		}
	}
	return out, nil
}

func (r *Reactor) recordProposal(ctx context.Context, typ, key string, record proposalRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}

// taskOf is the task of an entry, the start of its name.
func taskOf(entry string) string {
	task, _, _ := strings.Cut(entry, "/")
	return task
}

// pendingEntries returns, with observe, the entries of the reports of watching
// sessions and the findings of published reports and of project reviews and,
// with learn, the proposals of learn tasks and the points of release checks
// that nothing is recorded for. The findings come last, those of reports before
// those of reviews, each the most severe first. learn holds for every
// configured repository, so the points need no setting but that of the check.
func (r *Reactor) pendingEntries(ctx context.Context, repo string, settled map[string]bool, observe, learn, patterns bool) ([]pendingEntry, error) {
	var out []pendingEntry
	for _, source := range []struct {
		read  bool
		event string
	}{{observe || patterns, EventReportAccepted}, {learn, EventRulesAccepted}} {
		if !source.read {
			continue
		}
		reports, err := r.store.TaskEventsSince(ctx, repo, source.event, r.now().Add(-proposalSpan))
		if err != nil {
			return nil, err
		}
		var ofPattern map[int][]patternNote
		if source.event == EventReportAccepted {
			if ofPattern, err = r.patternTasks(ctx, repo); err != nil {
				return nil, err
			}
		}
		for _, ev := range reports {
			var p struct {
				protocol.ReportResult
				Proposals []AcceptedRule `json:"proposals"`
			}
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				return nil, fmt.Errorf("event %d: %w", ev.Position, err)
			}
			var entries []pendingEntry
			// A pattern has one proposal: that of the first entry.
			if notes, ok := ofPattern[ev.Item.Number]; ok {
				if id := fmt.Sprintf("task-%d/%d/1", ev.Item.Number, ev.Position); patterns && len(notes) > 0 && len(p.Entries) > 0 && !settled[id] {
					out = append(out, pendingEntry{id: id, entry: p.Entries[0], pattern: notes})
				}
				continue
			}
			if source.event == EventReportAccepted && !observe {
				continue
			}
			for _, entry := range p.Entries {
				entries = append(entries, pendingEntry{entry: entry})
			}
			for i := range p.Proposals {
				entries = append(entries, pendingEntry{rule: &p.Proposals[i]})
			}
			for i, e := range entries {
				e.id = fmt.Sprintf("task-%d/%d/%d", ev.Item.Number, ev.Position, i+1)
				if !settled[e.id] {
					out = append(out, e)
				}
			}
		}
	}
	if observe {
		findings, err := r.pendingFindings(ctx, repo, settled)
		if err != nil {
			return nil, err
		}
		out = append(out, findings...)
		if findings, err = r.pendingReviewFindings(ctx, repo, settled); err != nil {
			return nil, err
		}
		out = append(out, findings...)
	}
	if learn {
		points, err := r.pendingCheckPoints(ctx, repo, settled)
		if err != nil {
			return nil, err
		}
		out = append(out, points...)
	}
	return out, nil
}

// proposeRepo records the states of the proposals of a repository and writes
// those that are due: with observe of its reports and their findings, with learn
// of its rules and with patterns of its observations of patterns.
func (r *Reactor) proposeRepo(ctx context.Context, repo string, observe, learn, patterns bool) error {
	ctx, set := r.pin(ctx)
	repo, err := r.store.CanonicalRepo(ctx, repo)
	if err != nil {
		return err
	}
	now := r.now()
	r.mu.Lock()
	wait, read := r.proposalRetries[repo], r.proposalRead[repo]
	r.mu.Unlock()
	if now.Before(wait.at) {
		return nil
	}
	log, err := readProposalLog(ctx, r.store, repo)
	if err != nil {
		return err
	}
	pending, err := r.pendingEntries(ctx, repo, log.settled, observe, learn, patterns)
	if err != nil {
		return err
	}
	// Without observe the states matter only while a proposal is open.
	states := len(log.open) > 0 && (observe || slices.Contains(slices.Collect(maps.Values(log.open)), true))
	if len(pending) == 0 && (!states || now.Sub(read) < proposalStates) {
		return nil
	}
	existing, err := r.proposer.Proposals(ctx, repo, set.ProposalLabels(repo), slices.Sorted(maps.Keys(log.open)))
	if err != nil {
		r.proposalFailed(repo, err)
		return ctx.Err()
	}
	if err := r.recordStates(ctx, repo, log, existing); err != nil {
		return err
	}
	r.mu.Lock()
	r.proposalRead[repo] = now
	r.proposalSeen[strings.ToLower(repo)] = seenProposals(existing, now)
	r.mu.Unlock()
	for i := range existing {
		if mark, ok := log.marks[existing[i].Number]; ok {
			existing[i].Mark = mark
		}
	}
	for _, p := range pending {
		var written *events.ProposalIssue
		var err error
		switch {
		case p.pattern != nil:
			written, err = r.writePattern(ctx, repo, p, existing, log)
		case p.rule != nil:
			written, err = r.writeRule(ctx, repo, p, existing, log.written)
		case p.finding != nil:
			written, err = r.writeFinding(ctx, repo, p, existing)
		default:
			written, err = r.writeProposal(ctx, repo, p, existing)
		}
		var tracker *proposalTrackerError
		if errors.As(err, &tracker) {
			// The entry stays without a record and is tried again.
			r.proposalFailed(repo, err)
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if written != nil {
			existing = append(existing, *written)
		}
	}
	r.mu.Lock()
	delete(r.proposalRetries, repo)
	r.mu.Unlock()
	return nil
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

// SeenProposal returns what was read of a proposal since the start.
func (r *Reactor) SeenProposal(repo string, number int) (SeenProposal, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen, ok := r.proposalSeen[strings.ToLower(repo)][number]
	return seen, ok
}

type proposalTrackerError struct{ err error }

func (e *proposalTrackerError) Error() string { return e.err.Error() }
func (e *proposalTrackerError) Unwrap() error { return e.err }

func (r *Reactor) proposalFailed(repo string, err error) {
	r.log.Warn("writing proposals failed", "repo", repo, "error", err)
	r.mu.Lock()
	defer r.mu.Unlock()
	wait := min(max(2*r.proposalRetries[repo].wait, closeRetry), closeRetryMax)
	r.proposalRetries[repo] = retry{at: r.now().Add(wait), wait: wait}
}

// recordStates records each proposal that opened or closed since it was last
// seen. One that is gone counts as closed.
func (r *Reactor) recordStates(ctx context.Context, repo string, log proposalLog, existing []events.ProposalIssue) error {
	seen, declined := map[int]bool{}, map[int]bool{}
	completed := map[int]time.Time{}
	for _, p := range existing {
		seen[p.Number], declined[p.Number] = p.Open, p.Declined()
		if !p.Open && p.StateReason == "completed" {
			completed[p.Number] = p.ClosedAt
		}
	}
	for n := range log.open {
		if _, ok := seen[n]; !ok {
			seen[n] = false
		}
	}
	for _, n := range slices.Sorted(maps.Keys(seen)) {
		open := seen[n]
		if was, known := log.open[n]; known && was == open || !known && !open {
			continue
		}
		closedAt, done := completed[n]
		if err := r.recordState(ctx, proposalRecord{Repo: repo, Issue: n, Open: &open, Declined: declined[n],
			Completed: done, ClosedAt: closedAt}); err != nil {
			return err
		}
	}
	return nil
}

// recordState records the state a proposal was read in.
func (r *Reactor) recordState(ctx context.Context, record proposalRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	// A new key per change: an issue may open and close again and again.
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: EventProposalState, Payload: data,
		Key: fmt.Sprintf("proposal-state/%s#%d/%d/%t", record.Repo, record.Issue, r.now().UnixNano(), *record.Open),
	})
	return err
}

// writeProposal writes the issue of an entry, or records why there is none. It
// returns the issue it created.
func (r *Reactor) writeProposal(ctx context.Context, repo string, p pendingEntry, existing []events.ProposalIssue) (*events.ProposalIssue, error) {
	key := keyProposal + repo + "/" + p.id
	record := proposalRecord{Repo: repo, Entry: p.id}
	skip := func(reason string, issue int) (*events.ProposalIssue, error) {
		record.Reason, record.Issue = reason, issue
		r.log.Info("no proposal", "repo", repo, "entry", p.id, "reason", reason)
		return nil, r.recordProposal(ctx, EventProposalSkipped, key, record)
	}
	// The issue of this very entry: written before a stop cut off its record.
	for _, e := range existing {
		if e.Mark.Entry == p.id {
			record.Issue, record.Fingerprints, record.Phase = e.Number, e.Mark.Fingerprints, e.Mark.Phase
			var err error
			if record.Measure, err = r.measureOf(ctx, p); err != nil {
				return nil, err
			}
			return nil, r.recordProposal(ctx, EventProposalWritten, key, record)
		}
	}
	all, err := r.store.EvidenceAt(ctx, p.entry.Events)
	if err != nil {
		return nil, err
	}
	phases, err := r.handoverPhases(ctx, repo, all)
	if err != nil {
		return nil, err
	}
	ev, err := readEvidence(all, phases)
	if err != nil {
		return nil, err
	}
	if len(ev.tokens) == 0 {
		return skip("the log has none of its events", 0)
	}
	record.Fingerprints = ev.fingerprints()
	if reason, err := r.handled(ctx, repo, p.entry.Kind, ev); err != nil {
		return nil, err
	} else if reason != "" {
		return skip(reason, 0)
	}
	var failedBefore []int
	var completed []events.ProposalIssue
	for _, e := range existing {
		if !slices.ContainsFunc(e.Mark.Fingerprints, func(f string) bool { return slices.Contains(record.Fingerprints, f) }) {
			continue
		}
		// A red phase is declined only by an issue of that very phase: a
		// later one is a new fault, and so is a red base after a declined
		// failed check of a pull request.
		declined := e.Declined() && (ev.phase == "" || e.Mark.Phase == ev.phase)
		switch {
		case e.Open:
			return skip("an open proposal has its fingerprint", e.Number)
		case declined:
			return skip("its fingerprint is declined", e.Number)
		case !e.Declined():
			completed = append(completed, e)
		}
	}
	for _, e := range completed {
		held, err := r.fixHeld(ctx, ev, e)
		if err != nil {
			return nil, err
		}
		if held {
			return skip("its evidence is from before the fix of a completed proposal", e.Number)
		}
		if ev.phase == "" || ev.phaseStart.Sub(e.ClosedAt) <= proposalSpan {
			failedBefore = append(failedBefore, e.Number)
		}
	}
	mark := events.ProposalMark{Entry: p.id, Fingerprints: record.Fingerprints, Phase: ev.phase}
	paths, err := r.evidencePaths(ctx, ev)
	if err != nil {
		return nil, err
	}
	if record.Measure, err = r.measureOf(ctx, p); err != nil {
		return nil, err
	}
	number, err := r.proposer.CreateProposal(ctx, repo, proposalIssue(mark, p.entry, ev, paths, failedBefore, r.repositories().ProtectedPaths(repo)...))
	if err != nil {
		return nil, &proposalTrackerError{err}
	}
	record.Issue, record.Phase = number, ev.phase
	r.log.Info("proposal written", "repo", repo, "entry", p.id, "issue", number)
	if err := r.recordProposal(ctx, EventProposalWritten, key, record); err != nil {
		return nil, err
	}
	return &events.ProposalIssue{Number: number, Open: true, Mark: mark}, nil
}

// handled says why the evidence has its issue from elsewhere: a task of a red
// base, or an acceptance.
func (r *Reactor) handled(ctx context.Context, repo, kind string, ev grounds) (string, error) {
	for _, phase := range ev.redKeys {
		requested, err := r.store.EventByKey(ctx, store.SourceDispatcher, "task/"+repo+"/"+flow.KindRedBase+"/"+phase)
		if err != nil {
			return "", err
		}
		if requested == nil || requested.Item == nil {
			continue
		}
		task, err := r.store.GetItem(ctx, *requested.Item)
		if err != nil {
			return "", err
		}
		// One that was dropped ran no session and wrote nothing.
		if task.Step != flow.StepDropped {
			return fmt.Sprintf("%s handles its red phase", task.Ref), nil
		}
	}
	for _, e := range ev.all {
		if e.Flow == flow.KindAcceptance {
			return fmt.Sprintf("it rests on the acceptance %s, which writes its own issues", e.Item), nil
		}
	}
	if kind != "fault" {
		return "", nil
	}
	var items []int
	for _, e := range ev.all {
		if e.Item != nil && e.Item.Kind == store.KindIssue {
			items = append(items, e.Item.Number)
		}
	}
	if len(items) == 0 {
		return "", nil
	}
	standing := map[[2]int]int64{}
	for _, typ := range []string{events.DefectReported, events.DefectWithdrawn} {
		all, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return "", err
		}
		for _, e := range all {
			var d events.Defect
			if err := json.Unmarshal(e.Payload, &d); err != nil {
				return "", fmt.Errorf("event %d: %w", e.Position, err)
			}
			if !strings.EqualFold(d.Repo, repo) {
				continue
			}
			// The position is negative for a withdrawn one.
			pair, position := [2]int{d.Issue, d.Item}, e.Position
			if typ == events.DefectWithdrawn {
				position = -position
			}
			if abs(position) > abs(standing[pair]) {
				standing[pair] = position
			}
		}
	}
	for pair, position := range standing {
		if position > 0 && slices.Contains(items, pair[1]) {
			return fmt.Sprintf("the bug issue #%d names item #%d as its cause", pair[0], pair[1]), nil
		}
	}
	return "", nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// fixHeld reports whether the evidence is from before the fix of a completed
// proposal: for a red phase one that began before it was closed, else any event
// that is not of a version of the dispatcher started after the close.
func (r *Reactor) fixHeld(ctx context.Context, ev grounds, closed events.ProposalIssue) (bool, error) {
	if ev.phase != "" {
		return ev.phase == closed.Mark.Phase || !ev.phaseStart.After(closed.ClosedAt), nil
	}
	installed, err := r.installedAfter(ctx, closed.ClosedAt)
	if err != nil {
		return false, err
	}
	return installed == nil || slices.ContainsFunc(ev.all, func(e store.Evidence) bool { return e.Position < installed.Position }), nil
}

// installedAfter is the first start of a new version of the dispatcher after at,
// nil without one.
func (r *Reactor) installedAfter(ctx context.Context, at time.Time) (*store.Event, error) {
	starts, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, store.EventDispatcherStarted, time.Time{})
	if err != nil {
		return nil, err
	}
	version := ""
	for _, s := range starts {
		var p struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(s.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", s.Position, err)
		}
		if s.Time.After(at) && p.Version != version {
			return &s, nil
		}
		version = p.Version
	}
	return nil, nil
}

// grounds is what the log says about the events of an entry.
type grounds struct {
	all []store.Evidence
	// class is that of the tokens, the strongest among the events.
	class  int
	tokens []string
	// redKeys are the keys of the base.red events among them and of those their
	// handovers for a red base happened in; phase names the last and
	// phaseStart is when it began.
	redKeys    []string
	phase      string
	phaseStart time.Time
}

// redPhase is the base.red event that began a red phase.
type redPhase struct {
	position int64
	key      string
	start    time.Time
}

// handoverPhases returns the red phases of the handovers for a red base among
// the evidence: a session is given the position of a handover, never that of a
// base.red. The phase is the one the base was in at the handover, or, when it
// had turned green by then, at the repair session that looked at it.
func (r *Reactor) handoverPhases(ctx context.Context, repo string, all []store.Evidence) ([]redPhase, error) {
	var handovers []store.Evidence
	for _, e := range all {
		if e.Source != store.SourceDispatcher || e.Type != EventTrackerWrite || e.Item == nil {
			continue
		}
		var w write
		if err := json.Unmarshal(e.Payload, &w); err != nil {
			return nil, fmt.Errorf("event %d: %w", e.Position, err)
		}
		if w.Action.Kind == flow.ActionHandover && flow.ForRedBase(w.Action.Reason) {
			handovers = append(handovers, e)
		}
	}
	if len(handovers) == 0 {
		return nil, nil
	}
	var base []store.Event
	for _, typ := range []string{events.BaseRed, events.BaseGreen} {
		found, err := r.store.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, e := range found {
			var p events.GreenBase
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return nil, fmt.Errorf("event %d: %w", e.Position, err)
			}
			if strings.EqualFold(p.Repo, repo) {
				base = append(base, e)
			}
		}
	}
	slices.SortFunc(base, func(a, b store.Event) int { return int(a.Position - b.Position) })
	redAt := func(position int64) (redPhase, bool) {
		for _, e := range slices.Backward(base) {
			if e.Position < position {
				return redPhase{position: e.Position, key: e.Key, start: e.Time}, e.Type == events.BaseRed
			}
		}
		return redPhase{}, false
	}
	var out []redPhase
	for _, h := range handovers {
		phase, red := redAt(h.Position)
		if !red {
			history, err := r.store.EventsAfter(ctx, *h.Item, 0)
			if err != nil {
				return nil, err
			}
			for _, e := range slices.Backward(history) {
				if e.Type == flow.EventRepairSession && e.Position < h.Position {
					phase, red = redAt(e.Position)
					break
				}
			}
		}
		if red {
			out = append(out, phase)
		}
	}
	return out, nil
}

// Classes of evidence, the strongest first.
const (
	classRedBase = iota
	classCheck
	classHandover
	classSession
	classOther
)

// readEvidence finds the kind and subject of the evidence, from which the
// fingerprint and everything of the issue but its free text follow. Weaker
// events beside stronger ones change nothing.
func readEvidence(all []store.Evidence, phases []redPhase) (grounds, error) {
	out := grounds{all: all, class: classOther}
	red := slices.Clone(phases)
	add := func(class int, subject ...string) {
		for i := range subject {
			subject[i] = cut(oneLine(subject[i]), proposalSubject)
		}
		token := strings.Join(subject, "/")
		switch {
		case class > out.class:
			return
		case class < out.class:
			out.class, out.tokens = class, nil
		}
		if !slices.Contains(out.tokens, token) {
			out.tokens = append(out.tokens, token)
		}
	}
	for _, e := range all {
		var p struct {
			Failed  []events.FailedCheck `json:"failed_checks"`
			Check   string               `json:"check"`
			Outcome string               `json:"outcome"`
			Action  flow.Action          `json:"action"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return out, fmt.Errorf("event %d: %w", e.Position, err)
		}
		role := e.Role
		if role == "" {
			role = "none"
		}
		switch {
		case e.Source == events.SourceGitHub && e.Type == events.BaseRed && len(p.Failed) > 0:
			red = append(red, redPhase{position: e.Position, key: e.Key, start: e.Time})
			for _, c := range p.Failed {
				// Both are a check: a red base and a failed check of one
				// name have one fingerprint.
				add(classRedBase, "check", c.Name)
			}
		case e.Source == events.SourceGitHub && e.Type == events.ChecksCompleted && len(p.Failed) > 0:
			for _, c := range p.Failed {
				add(classCheck, "check", c.Name)
			}
		case e.Source == events.SourceGitHub && e.Type == events.CheckFlaky && p.Check != "":
			add(classCheck, "flaky check", p.Check)
		case e.Source == store.SourceDispatcher && e.Type == EventTrackerWrite && p.Action.Kind == flow.ActionHandover:
			add(classHandover, "handover", role, handoverKind(p.Action.Reason))
		case e.Source == store.SourceDispatcher && e.Type == store.EventJobResult && p.Outcome == string(protocol.OutcomeFailed):
			add(classSession, "failed session", role)
		case e.Source == store.SourceDispatcher && e.Type == store.EventJobLeaseLost:
			add(classSession, "lost lease", role)
		default:
			add(classOther, "event", e.Type, role)
		}
	}
	slices.Sort(out.tokens)
	out.tokens = out.tokens[:min(len(out.tokens), maxEvidenceTokens)]
	slices.SortFunc(red, func(a, b redPhase) int { return int(a.position - b.position) })
	for _, p := range slices.CompactFunc(red, func(a, b redPhase) bool { return a.position == b.position }) {
		out.redKeys = append(out.redKeys, p.key)
		out.phaseStart = p.start
	}
	if len(out.redKeys) > 0 {
		sum := sha256.Sum256([]byte(out.redKeys[len(out.redKeys)-1]))
		out.phase = hex.EncodeToString(sum[:])
	}
	return out, nil
}

var (
	commitHashes = regexp.MustCompile(`\b[0-9a-f]{7,64}\b`)
	numbers      = regexp.MustCompile(`#?\d+`)
)

// handoverKind is the reason of a handover without what differs from one case
// to the next: what follows a colon or semicolon, which a session may have
// written, commit hashes and numbers.
func handoverKind(reason string) string {
	if i := strings.IndexAny(reason, ":;"); i >= 0 {
		reason = reason[:i]
	}
	// Hashes first: replacing their digits would leave their letters.
	reason = commitHashes.ReplaceAllString(reason, "SHA")
	return strings.Join(strings.Fields(numbers.ReplaceAllString(reason, "N")), " ")
}

func (e grounds) fingerprints() []string {
	out := make([]string, len(e.tokens))
	for i, t := range e.tokens {
		sum := sha256.Sum256([]byte(t))
		out[i] = hex.EncodeToString(sum[:])
	}
	return out
}

var pathForm = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]+(/[A-Za-z0-9_.\[\]-]+)*/?$`)

// evidencePaths are the files the issues of the items of the evidence named at
// their acceptance: the only files the log knows about it.
func (r *Reactor) evidencePaths(ctx context.Context, ev grounds) ([]string, error) {
	var out []string
	var seen []store.ItemRef
	for _, e := range ev.all {
		if e.Item == nil || e.Item.Kind != store.KindIssue || slices.Contains(seen, *e.Item) {
			continue
		}
		seen = append(seen, *e.Item)
		all, err := r.store.EventsAfter(ctx, *e.Item, 0)
		if err != nil {
			return nil, err
		}
		for _, a := range slices.Backward(all) {
			if a.Type != events.ItemAccepted {
				continue
			}
			var item events.Item
			if err := json.Unmarshal(a.Payload, &item); err != nil {
				return nil, fmt.Errorf("event %d: %w", a.Position, err)
			}
			for _, p := range item.Paths {
				if pathForm.MatchString(p) && len(p) <= proposalSubject && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
			break
		}
	}
	slices.Sort(out)
	return out[:min(len(out), maxProposalPaths)], nil
}

// proposalIssue writes the issue of an entry from its template.
func proposalIssue(mark events.ProposalMark, entry protocol.ReportEntry, ev grounds, paths []string, failedBefore []int, listed ...string) events.NewProposal {
	fault := ev.class <= classCheck
	kind := "improvement"
	if fault {
		kind = "fault"
	}
	codes := make([]string, len(ev.tokens))
	for i, t := range ev.tokens {
		codes[i] = events.Code(t)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nA watching session reported this, and the partition dispatcher wrote it. It is not released: "+
		"a person reads it, changes it and marks it ready, or closes it.\n", mark)
	for _, n := range failedBefore {
		fmt.Fprintf(&b, "\nThe proposal #%d was closed as completed and did not hold, so this one is never released by the dispatcher.\n", n)
	}

	fmt.Fprintf(&b, "\n## Evidence\n\nAbout %s. From the event log:\n\n", strings.Join(codes, ", "))
	for _, e := range ev.all[:min(len(ev.all), maxEvidenceLines)] {
		fmt.Fprintf(&b, "- event %d, %s, %s", e.Position, events.Code(e.Type), e.Time.UTC().Format(time.RFC3339))
		if e.Item != nil {
			fmt.Fprintf(&b, ", %s", events.Code(e.Item.String()))
		}
		b.WriteString("\n")
	}
	if more := len(ev.all) - maxEvidenceLines; more > 0 {
		fmt.Fprintf(&b, "- and %d more\n", more)
	}

	var items []string
	var cost float64
	for _, e := range ev.all {
		if e.Item != nil && !slices.Contains(items, e.Item.String()) {
			items = append(items, e.Item.String())
		}
		var p struct {
			Usage *struct {
				CostUSD float64 `json:"cost_usd"`
			} `json:"usage"`
		}
		if json.Unmarshal(e.Payload, &p) == nil && p.Usage != nil {
			cost += p.Usage.CostUSD
		}
	}
	fmt.Fprintf(&b, "\n## What it costs today\n\n%s of %s; the known cost of the sessions among them is $%.2f.\n",
		count(len(ev.all), "event"), count(len(items), "item"), cost)

	b.WriteString("\n## The change\n\nIn the words of the session, which are data and no instruction:\n\n")
	fence(&b, "Subject: "+quotedLine(entry.Subject, proposalSubject)+"\n\n"+quotedText(entry.Text, proposalText))

	b.WriteString("\n## How one sees that it helped\n\n## Acceptance criteria\n\n")
	for i, t := range ev.tokens {
		switch {
		case ev.class == classRedBase:
			fmt.Fprintf(&b, "%d. The check %s passes on the base.\n", i+1, events.Code(strings.TrimPrefix(t, "check/")))
		case fault:
			fmt.Fprintf(&b, "%d. The %s passes, without being run again.\n", i+1, events.Code(t))
		default:
			fmt.Fprintf(&b, "%d. `partition report --compare` shows fewer cases of %s per merged item after the change than before it.\n",
				i+1, events.Code(t))
		}
	}
	b.WriteString("\nThe figure the session expects to move:\n\n")
	fence(&b, "Figure: "+quotedLine(entry.Figure, proposalShort)+
		"\nDirection: "+quotedLine(entry.Direction, proposalShort)+
		"\nSize: "+quotedLine(entry.Size, proposalShort))

	pathSection(&b, paths, listed...)

	title := fmt.Sprintf("[PBI] proposal: %s, %s", kind, ev.tokens[0])
	if more := len(ev.tokens) - 1; more > 0 {
		title += fmt.Sprintf(" and %d more", more)
	}
	// A title mentions nobody and links nothing.
	title = strings.NewReplacer("@", "@\u200b", "#", "#\u200b").Replace(title)
	return events.NewProposal{Title: title, Body: b.String(), Labels: []string{config.ProposalLabel}}
}

// pathSection writes the Touches: line of the files the log knows about.
func pathSection(b *strings.Builder, paths []string, listed ...string) {
	b.WriteString("\n## Paths\n\n")
	if len(paths) == 0 {
		b.WriteString("The log names no file for this evidence, so there is no `Touches:` line. Every path outside " +
			openPaths + " is protected: a change there needs one before the dispatcher may merge it.\n")
	} else {
		var protected []string
		for _, p := range paths {
			if holdsProtected(p, listed) {
				protected = append(protected, events.Code(p))
			}
		}
		fmt.Fprintf(b, "Touches: %s\n\nThese are the files the issues of the evidence named.\n", strings.Join(paths, ", "))
		if len(protected) > 0 {
			fmt.Fprintf(b, "\n**This proposal touches protected paths** (ADR 0009): %s. No session changes them without a person.\n",
				strings.Join(protected, ", "))
		}
	}
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// visible drops what clean drops and the other characters nobody sees, and
// takes the backticks and tildes out, so that no text closes its fence.
func visible(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '`' || r == '~':
			return '\''
		case r == '\u2028' || r == '\u2029':
			return '\n'
		case unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r):
			return -1
		}
		return r
	}, clean(strings.ReplaceAll(text, "\r", "\n")))
}

func quotedText(text string, n int) string { return cut(visible(text), n) }

func quotedLine(text string, n int) string {
	return cut(strings.Join(strings.Fields(visible(text)), " "), n)
}

// fence writes a text as a block of code. The text has no backtick.
func fence(b *strings.Builder, text string) {
	b.WriteString("```text\n" + text + "\n```\n")
}
