// The first source of the proposals: the entries of the reports of watching
// sessions. What the log says about the evidence of one is read first, then
// planEntry decides from it.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// taskEventStore reads the events of the tasks of a repository.
type taskEventStore interface {
	// TaskEventsSince returns those of a type that the dispatcher stored at
	// since or later, in order.
	TaskEventsSince(ctx context.Context, repo, typ string, since time.Time) ([]store.Event, error)
}

// itemStore reads the state of an item.
type itemStore interface {
	// GetItem returns store.ErrNotFound for one that is not there.
	GetItem(ctx context.Context, ref store.ItemRef) (store.Item, error)
}

// historyStore reads the events of an item.
type historyStore interface {
	EventsAfter(ctx context.Context, item store.ItemRef, position int64) ([]store.Event, error)
}

// evidenceStore reads the events an entry names.
type evidenceStore interface {
	// EvidenceAt returns the events at the positions, in order, and leaves out
	// a position that is not in the log.
	EvidenceAt(ctx context.Context, positions []int64) ([]store.Evidence, error)
}

// entryStore is what the proposals of the entries read; *store.Store is one.
type entryStore interface {
	repoEventStore
	taskEventStore
	itemStore
	historyStore
	evidenceStore
	// EventByKey returns the event of the source with the key, or nil.
	EventByKey(ctx context.Context, source, key string) (*store.Event, error)
}

// entryProposals are the proposals of the entries of the reports of watching
// sessions. It also reads the entries that the patterns and the learn tasks
// write their proposals for.
type entryProposals struct {
	store entryStore
	// patternTasks are, by number, the notes of each observation of a pattern.
	patternTasks func(ctx context.Context, repo string) (map[int][]patternNote, error)
	writer       proposalWriter
	protected    func(repo string) []string
}

// pending returns, with observe, the entries of the reports of watching sessions
// and, with patterns, those of the observations of patterns that nothing is
// recorded for.
func (e entryProposals) pending(ctx context.Context, repo string, observe, patterns bool, since time.Time,
	settled map[string]bool) ([]pendingEntry, error) {
	reports, err := e.store.TaskEventsSince(ctx, repo, EventReportAccepted, since)
	if err != nil {
		return nil, err
	}
	ofPattern, err := e.patternTasks(ctx, repo)
	if err != nil {
		return nil, err
	}
	return pendingReports(reports, ofPattern, observe, patterns, settled)
}

// pendingRules returns the proposals of learn tasks that nothing is recorded
// for.
func (e entryProposals) pendingRules(ctx context.Context, repo string, since time.Time, settled map[string]bool) ([]pendingEntry, error) {
	accepted, err := e.store.TaskEventsSince(ctx, repo, EventRulesAccepted, since)
	if err != nil {
		return nil, err
	}
	return pendingRules(accepted, settled)
}

// entryID names an entry of the report of a task by its number from 1.
func entryID(ev store.Event, number int) string {
	return fmt.Sprintf("task-%d/%d/%d", ev.Item.Number, ev.Position, number)
}

func pendingReports(reports []store.Event, ofPattern map[int][]patternNote, observe, patterns bool, settled map[string]bool) ([]pendingEntry, error) {
	var out []pendingEntry
	for _, ev := range reports {
		var p protocol.ReportResult
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		notes, isPattern := ofPattern[ev.Item.Number]
		switch {
		case isPattern && (!patterns || len(notes) == 0), !isPattern && !observe:
			continue
		case isPattern:
			// A pattern has one proposal: that of the first entry.
			p.Entries = p.Entries[:min(len(p.Entries), 1)]
		}
		for i, entry := range p.Entries {
			if id := entryID(ev, i+1); !settled[id] {
				out = append(out, pendingEntry{id: id, entry: entry, pattern: notes})
			}
		}
	}
	return out, nil
}

func pendingRules(accepted []store.Event, settled map[string]bool) ([]pendingEntry, error) {
	var out []pendingEntry
	for _, ev := range accepted {
		var p struct {
			Proposals []AcceptedRule `json:"proposals"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		for i := range p.Proposals {
			if id := entryID(ev, i+1); !settled[id] {
				out = append(out, pendingEntry{id: id, rule: &p.Proposals[i]})
			}
		}
	}
	return out, nil
}

// write writes the issue of an entry, or records why there is none. It returns
// the issue it created.
func (e entryProposals) write(ctx context.Context, repo string, p pendingEntry, existing []events.ProposalIssue) (*events.ProposalIssue, error) {
	plan, known := knownIssue(repo, p.id, existing)
	if known {
		var err error
		if plan.record.Measure, err = readMeasure(ctx, e.store, p); err != nil {
			return nil, err
		}
		return e.writer.carryOut(ctx, plan)
	}
	facts, err := e.read(ctx, repo, p)
	if err != nil {
		return nil, err
	}
	plan = planEntry(repo, p, facts, existing, e.protected(repo))
	e.writer.explain(plan)
	return e.writer.carryOut(ctx, plan)
}

// entryFacts are what the log says about an entry. read reads them, planEntry
// decides from them.
type entryFacts struct {
	grounds
	// redTasks are the tasks that were started for the red phases, defects the
	// bug issues that name an item, read for a fault only.
	redTasks []store.Item
	defects  []defect
	// starts are those of the dispatcher.
	starts  []versionStart
	paths   []string
	measure *proposalMeasure
}

func (e entryProposals) read(ctx context.Context, repo string, p pendingEntry) (entryFacts, error) {
	var f entryFacts
	all, err := e.store.EvidenceAt(ctx, p.entry.Events)
	if err != nil {
		return f, err
	}
	phases, err := readHandoverPhases(ctx, e.store, repo, all)
	if err != nil {
		return f, err
	}
	if f.grounds, err = readEvidence(all, phases); err != nil || len(f.tokens) == 0 {
		return f, err
	}
	for _, phase := range f.redKeys {
		requested, err := e.store.EventByKey(ctx, store.SourceDispatcher, "task/"+repo+"/"+flow.KindRedBase+"/"+phase)
		if err != nil {
			return f, err
		}
		if requested == nil || requested.Item == nil {
			continue
		}
		task, err := e.store.GetItem(ctx, *requested.Item)
		if err != nil {
			return f, err
		}
		f.redTasks = append(f.redTasks, task)
	}
	var histories [][]store.Event
	for _, item := range f.issues() {
		history, err := e.store.EventsAfter(ctx, item, 0)
		if err != nil {
			return f, err
		}
		histories = append(histories, history)
	}
	if f.paths, err = acceptedPaths(histories...); err != nil {
		return f, err
	}
	if p.entry.Kind == "fault" && len(histories) > 0 {
		if f.defects, err = readDefects(ctx, e.store, repo); err != nil {
			return f, err
		}
	}
	if f.starts, err = readVersionStarts(ctx, e.store); err != nil {
		return f, err
	}
	f.measure, err = readMeasure(ctx, e.store, p)
	return f, err
}

// planEntry decides what becomes of an entry that has no issue yet.
func planEntry(repo string, p pendingEntry, f entryFacts, existing []events.ProposalIssue, protected []string) proposalPlan {
	record := proposalRecord{Repo: repo, Entry: p.id}
	if len(f.tokens) == 0 {
		return skippedEntry(record, "the log has none of its events", 0)
	}
	record.Fingerprints = f.fingerprints()
	if reason := f.handled(); reason != "" {
		return skippedEntry(record, reason, 0)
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
		declined := e.Declined() && (f.phase == "" || e.Mark.Phase == f.phase)
		switch {
		case e.Open:
			return skippedEntry(record, "an open proposal has its fingerprint", e.Number)
		case declined:
			return skippedEntry(record, "its fingerprint is declined", e.Number)
		case !e.Declined():
			completed = append(completed, e)
		}
	}
	for _, e := range completed {
		if f.fixHeld(e) {
			return skippedEntry(record, "its evidence is from before the fix of a completed proposal", e.Number)
		}
		if f.phase == "" || f.phaseStart.Sub(e.ClosedAt) <= proposalSpan {
			failedBefore = append(failedBefore, e.Number)
		}
	}
	record.Phase, record.Measure = f.phase, f.measure
	return plannedIssue(record, proposalIssue(record.mark(), p.entry, f.grounds, f.paths, failedBefore, protected...))
}

// handled says why the evidence has its issue from elsewhere: a task of a red
// base, an acceptance or a bug issue.
func (f entryFacts) handled() string {
	for _, task := range f.redTasks {
		// One that was dropped ran no session and wrote nothing.
		if task.Step != flow.StepDropped {
			return fmt.Sprintf("%s handles its red phase", task.Ref)
		}
	}
	for _, e := range f.all {
		if e.Flow == flow.KindAcceptance {
			return fmt.Sprintf("it rests on the acceptance %s, which writes its own issues", e.Item)
		}
	}
	for _, d := range f.defects {
		if slices.ContainsFunc(f.issues(), func(item store.ItemRef) bool { return item.Number == d.item }) {
			return fmt.Sprintf("the bug issue #%d names item #%d as its cause", d.issue, d.item)
		}
	}
	return ""
}

// fixHeld reports whether the evidence is from before the fix of a completed
// proposal: for a red phase one that began before it was closed, else any event
// that is not of a version of the dispatcher started after the close.
func (f entryFacts) fixHeld(closed events.ProposalIssue) bool {
	if f.phase != "" {
		return f.phase == closed.Mark.Phase || !f.phaseStart.After(closed.ClosedAt)
	}
	installed := installedAfter(f.starts, closed.ClosedAt)
	return installed == nil || slices.ContainsFunc(f.all, func(e store.Evidence) bool { return e.Position < installed.position })
}

// issues are the issues among the items of the evidence.
func (e grounds) issues() []store.ItemRef {
	var out []store.ItemRef
	for _, of := range e.all {
		if of.Item != nil && of.Item.Kind == store.KindIssue && !slices.Contains(out, *of.Item) {
			out = append(out, *of.Item)
		}
	}
	return out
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
