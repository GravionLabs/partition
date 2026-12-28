// The figure of a proposal that was carried out (docs/flow.md, "The figure after
// the change"): once its issue is closed as completed and a new version of the
// dispatcher has run for measureSpan, one comment gives the figure before and
// after. Nothing else is done with it.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// EventProposalMeasured records the figure that was written on a proposal.
const EventProposalMeasured = "proposal.measured"

// measureSpan is the length of the periods before and after a change.
const measureSpan = 7 * 24 * time.Hour

const measureMark = "<!-- partition:measured -->"

// proposalMeasure is what the figure of a proposal is compared by.
type proposalMeasure struct {
	Figure    string   `json:"figure"`
	Direction string   `json:"direction"`
	Files     []string `json:"files,omitempty"`
	// Evidence is the time of the last event of the evidence.
	Evidence time.Time `json:"evidence"`
}

type measuredRecord struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	report.Effect
}

// measureOf is the measure of the proposal of an entry without its time, and the
// positions of its evidence. It is nil when the entry names no figure that can
// be compared: that of a rule or a finding names none.
func measureOf(p pendingEntry) (m *proposalMeasure, positions []int64) {
	if p.rule != nil || p.finding != nil {
		return nil, nil
	}
	m = &proposalMeasure{Direction: strings.ToLower(strings.TrimSpace(p.entry.Direction))}
	positions = p.entry.Events
	var ofFiles []string
	if p.pattern != nil {
		positions = nil
		for _, n := range p.pattern {
			positions = append(positions, n.Events...)
			if n.Pattern == patternFile {
				ofFiles = append(ofFiles, n.Files...)
			}
		}
	}
	if len(ofFiles) > 0 {
		m.Figure, m.Direction, m.Files = report.FigureFileConflicts, report.DirectionDown, ofFiles
		return m, positions
	}
	figure, ok := report.FigureOf(p.entry.Figure)
	if !ok || m.Direction != report.DirectionUp && m.Direction != report.DirectionDown {
		return nil, nil
	}
	m.Figure = figure
	return m, positions
}

// readMeasure is measureOf with the time of the evidence, nil also when the log
// has none of it.
func readMeasure(ctx context.Context, s evidenceStore, p pendingEntry) (*proposalMeasure, error) {
	m, positions := measureOf(p)
	if m == nil {
		return nil, nil
	}
	evidence, err := s.EvidenceAt(ctx, positions)
	if err != nil {
		return nil, err
	}
	for _, e := range evidence {
		if e.Time.After(m.Evidence) {
			m.Evidence = e.Time.UTC()
		}
	}
	if m.Evidence.IsZero() {
		return nil, nil
	}
	return m, nil
}

// measureStore is what the figures read and write; *store.Store is one.
type measureStore interface {
	repoEventStore
	appendStore
}

// proposalMeasures writes the figure on each completed proposal that is due.
type proposalMeasures struct {
	store    measureStore
	settings proposalSettings
	// list and comment are Proposals and CommentProposal of ProposalTracker.
	list    func(ctx context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error)
	comment func(ctx context.Context, repo string, issue int, mark, body string) error
	// effect reads the figure before and after a change.
	effect func(ctx context.Context, q report.EffectQuery) (report.Effect, error)
	// retries holds the wait of each proposal whose comment failed.
	retries map[string]retry
	now     func() time.Time
	log     *slog.Logger
}

// measured is what the log says about the figure of one proposal.
type measured struct {
	repo            string
	issue           int
	measure         *proposalMeasure
	completed, done bool
	closedAt        time.Time
}

func readMeasured(ctx context.Context, s repoEventStore) (map[string]*measured, error) {
	all, err := proposalEvents(ctx, s)
	if err != nil {
		return nil, err
	}
	written, err := s.RepoEventsSince(ctx, store.SourceDispatcher, EventProposalMeasured, time.Time{})
	if err != nil {
		return nil, err
	}
	return measuredOf(append(all, written...))
}

// measuredOf is what the events of the proposals say about the figure of each,
// by its repository and issue.
func measuredOf(all []store.Event) (map[string]*measured, error) {
	out := map[string]*measured{}
	for _, ev := range all {
		var p proposalRecord
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		if p.Issue == 0 {
			continue
		}
		key := fmt.Sprintf("%s#%d", strings.ToLower(p.Repo), p.Issue)
		m := out[key]
		if m == nil {
			m = &measured{repo: p.Repo, issue: p.Issue}
			out[key] = m
		}
		switch ev.Type {
		case events.ProposalWritten:
			m.measure = p.Measure
		case events.ProposalState:
			// The last state counts: one opened again is not measured.
			m.completed, m.closedAt = p.Completed, p.ClosedAt
		case EventProposalMeasured:
			m.done = true
		}
	}
	return out, nil
}

// run writes the figures that are due.
func (p proposalMeasures) run(ctx context.Context) error {
	all, err := readMeasured(ctx, p.store)
	if err != nil {
		return err
	}
	starts, err := readVersionStarts(ctx, p.store)
	if err != nil {
		return err
	}
	var failed error
	for _, key := range slices.Sorted(maps.Keys(all)) {
		m := *all[key]
		q, due := m.due(starts, p.now())
		if !due || p.now().Before(p.retries[key].at) {
			continue
		}
		// A repository that left partition.yaml may be unreadable.
		if _, err := p.settings.TaskPolicy(m.repo, flow.KindObserve); errors.Is(err, flow.ErrRepoNotConfigured) {
			continue
		}
		if err := p.measure(ctx, key, m, q); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the figure of %s: %w", key, err))
		}
	}
	return failed
}

// due says whether the figure is written at now: once, when the proposal was
// carried out and a version started after that has run for measureSpan. It
// returns what the figure is read for.
func (m measured) due(starts []versionStart, now time.Time) (report.EffectQuery, bool) {
	if m.measure == nil || !m.completed || m.done {
		return report.EffectQuery{}, false
	}
	installed := installedAfter(starts, m.closedAt)
	if installed == nil || now.Before(installed.at.Add(measureSpan)) {
		return report.EffectQuery{}, false
	}
	return report.EffectQuery{
		Repo: m.repo, Figure: m.measure.Figure, Files: m.measure.Files, Direction: m.measure.Direction,
		// The last event of the evidence is in the period before.
		Before: m.measure.Evidence.Add(time.Microsecond), After: installed.at, Span: measureSpan,
	}, true
}

func (p proposalMeasures) measure(ctx context.Context, key string, m measured, q report.EffectQuery) error {
	// Without a record it is tried again, after a longer wait each time.
	later := func(err error) {
		p.log.Warn("the figure of a proposal was not written", "repo", m.repo, "issue", m.issue, "error", err)
		p.retries[key] = p.retries[key].next(p.now())
	}
	// The issue is read before its figure is written: the states are not read
	// while no proposal of its repository is open (proposalPass.runRepo), so the
	// log may lack that it was opened again. What differs from the log is
	// recorded, and nothing is written now.
	existing, err := p.list(ctx, m.repo, p.settings.ProposalLabels(m.repo), []int{m.issue})
	if err != nil {
		later(err)
		return nil
	}
	if state := m.state(existing); !state.Completed || !state.ClosedAt.Equal(m.closedAt) {
		return recordState(ctx, p.store, state, p.now())
	}
	effect, err := p.effect(ctx, q)
	if err != nil {
		return err
	}
	if err := p.comment(ctx, m.repo, m.issue, measureMark, effect.Markdown()); err != nil {
		later(err)
		return nil
	}
	data, err := json.Marshal(measuredRecord{Repo: m.repo, Issue: m.issue, Effect: effect})
	if err != nil {
		return err
	}
	_, _, err = p.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: EventProposalMeasured, Payload: data,
		Key: "proposal-measured/" + key,
	})
	return err
}

// state is the record of the state the issue was read in. One that is gone
// counts as closed, and not as completed.
func (m measured) state(existing []events.ProposalIssue) proposalRecord {
	open := false
	record := proposalRecord{Repo: m.repo, Issue: m.issue, Open: &open}
	for _, p := range existing {
		if p.Number != m.issue {
			continue
		}
		open, record.Declined = p.Open, p.Declined()
		if !p.Open && p.StateReason == "completed" {
			record.Completed, record.ClosedAt = true, p.ClosedAt
		}
	}
	return record
}
