package report

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// ItemFigures are the figures of one item over its whole time, counted as the
// page of the item counts them.
type ItemFigures struct {
	Repo   string
	Number int
	// StartedAt is the start of the first session; nil without one.
	StartedAt *time.Time
	// FinishedAt is when the item was last merged, handed over or closed; nil
	// while partition has it.
	FinishedAt *time.Time
	// Wait is the time from an acceptance to the first session after it,
	// Worked the time a session ran, LaterWaits the rest of the time partition
	// had the item.
	Wait, Worked, LaterWaits time.Duration
	ReviewRounds             int
	Cost                     Cost
}

// ItemFigures are the figures of each item the reader may see that partition
// ever had, by repository and number. The period is that of the read, which is
// to reach back to the first event.
func (p *Period) ItemFigures() ([]ItemFigures, error) {
	records := ofItems(p.records, p.visible)
	events := map[store.ItemRef][]store.Event{}
	for _, ev := range records.Events {
		events[*ev.Item] = append(events[*ev.Item], ev)
	}
	sessions := map[store.ItemRef][]store.SessionRecord{}
	for _, s := range records.Sessions {
		sessions[s.Item] = append(sessions[s.Item], asOf(s, p.end))
	}
	waits := newWaitLog(records.JobWaits, records.WaitGaps)
	out := []ItemFigures{}
	for ref, evs := range events {
		item, err := buildItem(ref, evs, sessions[ref], records.Jobs[ref], waits, span{p.since, p.end})
		if err != nil {
			return nil, fmt.Errorf("%s#%d: %w", ref.Repo, ref.Number, err)
		}
		if item.AcceptedAt == nil {
			// An issue no flow ever had.
			continue
		}
		out = append(out, itemFigures(item, sessions[ref], p.end))
	}
	slices.SortFunc(out, func(a, b ItemFigures) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	return out, nil
}

// itemFigures derives the figures of an item built up to end.
func itemFigures(item Item, sessions []store.SessionRecord, end time.Time) ItemFigures {
	out := ItemFigures{
		Repo: item.Repo, Number: item.Number, Worked: time.Duration(item.Working),
		ReviewRounds: item.ReviewRounds, Cost: item.Cost,
	}
	for _, s := range sessions {
		if out.StartedAt == nil || s.LeasedAt.Before(*out.StartedAt) {
			at := s.LeasedAt.UTC()
			out.StartedAt = &at
		}
	}
	switch last := len(item.open) - 1; {
	case item.Step == flow.StepMerged:
		out.FinishedAt = item.MergedAt
	case last >= 0 && item.open[last].to.Before(end):
		out.FinishedAt = &item.open[last].to
	}
	// Until the first session after each acceptance; without one yet, or
	// before the next acceptance, until then.
	first := slices.Clone(item.working)
	for i, from := range item.starts {
		to := end
		if i+1 < len(item.starts) {
			to = item.starts[i+1]
		}
		for _, s := range sessions {
			if !s.LeasedAt.Before(from) && s.LeasedAt.Before(to) {
				to = s.LeasedAt
			}
		}
		for _, o := range item.open {
			first = append(first, span{from, to}.clip(o))
		}
	}
	out.Wait = union(first) - out.Worked
	out.LaterWaits = max(0, time.Duration(item.Waiting)-out.Wait)
	return out
}
