// What the log holds about the proposals: which entries are settled, which
// issues were written, and whether each was open when it was last read.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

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
func proposalEvents(ctx context.Context, s repoEventStore) ([]store.Event, error) {
	var all []store.Event
	for _, typ := range []string{events.ProposalWritten, EventProposalSkipped, events.ProposalState} {
		found, err := s.RepoEventsSince(ctx, store.SourceDispatcher, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	slices.SortFunc(all, func(a, b store.Event) int { return int(a.Position - b.Position) })
	return all, nil
}

func readProposalLog(ctx context.Context, s repoEventStore, repo string) (proposalLog, error) {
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
		case events.ProposalWritten:
			out.open[p.Issue] = true
			out.written[taskOf(p.Entry)]++
			if p.Cause != "" {
				out.causes[p.Issue] = p.Cause
			}
			if p.Through > 0 {
				out.patterns[p.Issue] = patternComments{Issue: p.Issue, Through: p.Through, At: p.At}
			}
			if mark := (events.ProposalMark{Entry: p.Entry}); len(p.Fingerprints) > 0 || ofBreakdown(mark) {
				out.marks[p.Issue] = events.ProposalMark{Entry: p.Entry, Fingerprints: p.Fingerprints, Phase: p.Phase}
			}
		case events.ProposalState:
			out.open[p.Issue] = p.Open == nil || *p.Open
			out.declined[p.Issue] = p.Declined
			if !out.open[p.Issue] {
				out.closed[p.Issue] = ev.Position
			}
		}
	}
	return out, nil
}

// statesDue says whether the states of the proposals are read again, read ago
// after the last time. Without observe they matter only while one is open.
func (l proposalLog) statesDue(observe bool, ago time.Duration) bool {
	matter := len(l.open) > 0 && (observe || slices.Contains(slices.Collect(maps.Values(l.open)), true))
	return matter && ago >= proposalStates
}

// changed returns a record of each proposal that opened or closed since it was
// last seen. One that is gone counts as closed.
func (l proposalLog) changed(repo string, existing []events.ProposalIssue) []proposalRecord {
	seen := map[int]proposalRecord{}
	for n := range l.open {
		seen[n] = proposalRecord{}
	}
	open := map[int]bool{}
	for _, p := range existing {
		record := proposalRecord{Declined: p.Declined()}
		if !p.Open && p.StateReason == "completed" {
			record.Completed, record.ClosedAt = true, p.ClosedAt
		}
		seen[p.Number], open[p.Number] = record, p.Open
	}
	var out []proposalRecord
	for _, n := range slices.Sorted(maps.Keys(seen)) {
		is := open[n]
		if was, known := l.open[n]; known && was == is || !known && !is {
			continue
		}
		record := seen[n]
		record.Repo, record.Issue, record.Open = repo, n, &is
		out = append(out, record)
	}
	return out
}

// marked gives each of the proposals the mark it was recorded with.
func (l proposalLog) marked(existing []events.ProposalIssue) []events.ProposalIssue {
	out := slices.Clone(existing)
	for i := range out {
		if mark, ok := l.marks[out[i].Number]; ok {
			out[i].Mark = mark
		}
	}
	return out
}

func recordProposal(ctx context.Context, s appendStore, typ, key string, record proposalRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, _, err = s.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Key: key, Type: typ, Payload: data,
	})
	return err
}

// recordState records the state a proposal was read in at now.
func recordState(ctx context.Context, s appendStore, record proposalRecord, now time.Time) error {
	// A new key per change: an issue may open and close again and again.
	key := fmt.Sprintf("proposal-state/%s#%d/%d/%t", record.Repo, record.Issue, now.UnixNano(), *record.Open)
	return recordProposal(ctx, s, events.ProposalState, key, record)
}

// taskOf is the task of an entry, the start of its name.
func taskOf(entry string) string {
	task, _, _ := strings.Cut(entry, "/")
	return task
}
