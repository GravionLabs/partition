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

// measureOf is the measure of the proposal of an entry, nil when it names no
// figure that can be compared: that of a rule or a finding names none.
func (r *Reactor) measureOf(ctx context.Context, p pendingEntry) (*proposalMeasure, error) {
	if p.rule != nil || p.finding != nil {
		return nil, nil
	}
	m := &proposalMeasure{Direction: strings.ToLower(strings.TrimSpace(p.entry.Direction))}
	positions := p.entry.Events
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
	} else {
		figure, ok := report.FigureOf(p.entry.Figure)
		if !ok || m.Direction != report.DirectionUp && m.Direction != report.DirectionDown {
			return nil, nil
		}
		m.Figure = figure
	}
	evidence, err := r.store.EvidenceAt(ctx, positions)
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

// measured is what the log says about the figure of one proposal.
type measured struct {
	repo            string
	issue           int
	measure         *proposalMeasure
	completed, done bool
	closedAt        time.Time
}

func (r *Reactor) measurable(ctx context.Context) (map[string]*measured, error) {
	all, err := proposalEvents(ctx, r.store)
	if err != nil {
		return nil, err
	}
	written, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, EventProposalMeasured, time.Time{})
	if err != nil {
		return nil, err
	}
	out := map[string]*measured{}
	for _, ev := range append(all, written...) {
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

// measureProposals writes the figure on each completed proposal that is due.
func (r *Reactor) measureProposals(ctx context.Context) error {
	if r.proposer == nil {
		return nil
	}
	ctx, set := r.pin(ctx)
	all, err := r.measurable(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, key := range slices.Sorted(maps.Keys(all)) {
		m := all[key]
		if m.measure == nil || !m.completed || m.done {
			continue
		}
		// A repository that left partition.yaml may be unreadable.
		if _, err := set.TaskPolicy(m.repo, flow.KindObserve); errors.Is(err, flow.ErrRepoNotConfigured) {
			continue
		}
		if err := r.measureProposal(ctx, key, *m); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the figure of %s: %w", key, err))
		}
	}
	return failed
}

func (r *Reactor) measureProposal(ctx context.Context, key string, m measured) error {
	installed, err := r.installedAfter(ctx, m.closedAt)
	if err != nil || installed == nil {
		return err
	}
	now := r.now()
	r.mu.Lock()
	wait := r.measureRetries[key]
	r.mu.Unlock()
	if now.Before(installed.Time.Add(measureSpan)) || now.Before(wait.at) {
		return nil
	}
	// Without a record it is tried again, after a longer wait each time.
	later := func(err error) {
		r.log.Warn("the figure of a proposal was not written", "repo", m.repo, "issue", m.issue, "error", err)
		r.mu.Lock()
		defer r.mu.Unlock()
		next := min(max(2*wait.wait, closeRetry), closeRetryMax)
		r.measureRetries[key] = retry{at: now.Add(next), wait: next}
	}
	if still, err := r.stillCarriedOut(ctx, m, later); err != nil || !still {
		return err
	}
	effect, err := report.ReadEffect(ctx, r.store, report.EffectQuery{
		Repo: m.repo, Figure: m.measure.Figure, Files: m.measure.Files, Direction: m.measure.Direction,
		// The last event of the evidence is in the period before.
		Before: m.measure.Evidence.Add(time.Microsecond), After: installed.Time, Span: measureSpan,
	})
	if err != nil {
		return err
	}
	if err := r.proposer.CommentProposal(ctx, m.repo, m.issue, measureMark, effect.Markdown()); err != nil {
		later(err)
		return nil
	}
	data, err := json.Marshal(measuredRecord{Repo: m.repo, Issue: m.issue, Effect: effect})
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: EventProposalMeasured, Payload: data,
		Key: "proposal-measured/" + key,
	})
	return err
}

// stillCarriedOut reads the issue before its figure is written: the states are
// not read while no proposal of its repository is open (proposeRepo), so the log
// may lack that it was opened again. What differs from the log is recorded, and
// nothing is written now. A failed read is given to later.
func (r *Reactor) stillCarriedOut(ctx context.Context, m measured, later func(error)) (bool, error) {
	ctx, set := r.pin(ctx)
	existing, err := r.proposer.Proposals(ctx, m.repo, set.ProposalLabels(m.repo), []int{m.issue})
	if err != nil {
		later(err)
		return false, nil
	}
	// One that is gone counts as closed, and not as completed.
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
	if record.Completed && record.ClosedAt.Equal(m.closedAt) {
		return true, nil
	}
	return false, r.recordState(ctx, record)
}
