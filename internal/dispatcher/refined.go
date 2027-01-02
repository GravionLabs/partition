// Whether an open issue is refined (docs/read.md, "Open issues"): its title and
// text are those its last refinement wrote, or those it found fine. It is read
// from the results of the refine tasks and the records of the direct writes.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// refinedMark is what the last refinement left an issue with.
type refinedMark struct {
	position int64
	// sum is the hash of the title and text, empty when it refined nothing.
	sum string
	at  time.Time
	// write is the position of the record with the texts, zero for none.
	write int64
	// splitFrom is the issue a part was split from, zero for none.
	splitFrom int
}

func (m refinedMark) refined(sum string) bool { return m.sum != "" && m.sum == sum }

// refinedStore is what the marks are read from; *store.Store is one.
type refinedStore interface {
	RefineResults(ctx context.Context, repo, flowName, requested, done, closed string) ([]store.RefineResult, error)
	RefineRecords(ctx context.Context, source, repo string, types ...string) ([]store.RefineRecord, error)
	PayloadAt(ctx context.Context, position int64) ([]byte, error)
}

// refinedMarks returns the marks of the issues of a repository, by number.
func refinedMarks(ctx context.Context, s refinedStore, repo string) (map[int]refinedMark, error) {
	results, err := s.RefineResults(ctx, repo, flow.KindRefine, flow.EventTaskRequested, flow.StepDone, protocol.RefinementClosed)
	if err != nil {
		return nil, err
	}
	records, err := s.RefineRecords(ctx, store.SourceDispatcher, repo,
		EventRefineWritePlanned, EventRefineTextWritten, EventRefineWritten, EventRefinePartCreated)
	if err != nil {
		return nil, err
	}
	return marksOf(repo, results, records), nil
}

// marksOf takes for each issue the newest of the results and the writes.
func marksOf(repo string, results []store.RefineResult, records []store.RefineRecord) map[int]refinedMark {
	marks := map[int]refinedMark{}
	set := func(issue int, m refinedMark) {
		if m.position > marks[issue].position {
			marks[issue] = m
		}
	}
	for _, r := range results {
		_, issue, ok := issueName(r.Input, repo)
		if !ok {
			continue
		}
		m := refinedMark{position: r.Position, at: r.At}
		// Any other version counts only once it is written.
		if r.Verdict == protocol.RefinementFine {
			m.sum = r.TextSHA256
		}
		set(issue, m)
	}

	type write struct{ run, issue int }
	plans, wrote := map[write]store.RefineRecord{}, map[write]bool{}
	for _, r := range records {
		of := write{r.Run, r.Issue}
		switch r.Type {
		case EventRefineWritePlanned:
			plans[of] = r
		case EventRefineTextWritten, EventRefineWritten:
			// An outcome with a reason wrote nothing, unless it had started.
			if r.Type == EventRefineWritten && r.Reason != "" && !r.Started {
				continue
			}
			plan, ok := plans[of]
			if !ok || wrote[of] {
				continue
			}
			wrote[of] = true
			set(r.Issue, refinedMark{position: r.Position, sum: plan.TextSHA256, at: r.At, write: plan.Position})
		}
	}
	// The parts of a split that no direct write carried out are not refined.
	for _, r := range records {
		if r.Type == EventRefinePartCreated && wrote[write{r.Run, r.Issue}] {
			set(r.Number, refinedMark{position: r.Position, sum: r.TextSHA256, at: r.At, splitFrom: r.Issue})
		}
	}
	return marks
}

// readRefined is what the answer with the text of an issue says about its
// refinement; nil when it is not refined.
func readRefined(ctx context.Context, s refinedStore, repo string, number int, title, body string) (*protocol.ReadRefined, error) {
	marks, err := refinedMarks(ctx, s, repo)
	if err != nil {
		return nil, err
	}
	m := marks[number]
	if !m.refined(protocol.TextSHA256(title, body)) {
		return nil, nil
	}
	out := &protocol.ReadRefined{At: m.at.UTC(), SplitFrom: m.splitFrom}
	if m.write == 0 {
		return out, nil
	}
	payload, err := s.PayloadAt(ctx, m.write)
	if err != nil {
		return nil, err
	}
	var plan refineWriteRecord
	if err := json.Unmarshal(payload, &plan); err != nil {
		return nil, fmt.Errorf("event %d: %w", m.write, err)
	}
	if plan.Before != nil && plan.After != nil {
		lf := func(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }
		out.TitleChanges = lineDiff(lf(plan.Before.Title), lf(plan.After.Title))
		out.BodyChanges = lineDiff(lf(plan.Before.Body), lf(plan.After.Body))
	}
	return out, nil
}
