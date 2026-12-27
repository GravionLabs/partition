package report

// The repairs of a red base that the dispatcher released itself (ADR 0017).

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// selfRepairs counts into out.Totals the repairs released in the period, how
// long the base was red in their phases, and of all repairs those merged and
// those taken back in the period. A proposed one, and one taken back because
// the base was green before it started, is none.
func selfRepairs(out *Report, records store.Records, period span) error {
	var released []store.Event
	withdrawn := map[string]bool{}
	for _, ev := range records.RepoEvents {
		if ev.Type != events.RedRepairReleased && ev.Type != events.RedRepairWithdrawn {
			continue
		}
		var p events.RedRepair
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if ev.Type == events.RedRepairWithdrawn {
			withdrawn[p.Phase] = true
		} else if !p.Proposed {
			released = append(released, ev)
		}
	}
	items := map[store.ItemRef]Item{}
	for _, i := range out.Items {
		items[store.ItemRef{Repo: i.Repo, Number: i.Number}] = i
	}
	for _, ev := range released {
		var p events.RedRepair
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if withdrawn[p.Phase] {
			continue
		}
		if !ev.Time.Before(period.from) {
			out.Totals.SelfRepairs++
			out.Totals.SelfRepairRed += Seconds(phaseSpan(records.RepoEvents, p, period).clip(period).length())
		}
		item, ok := items[store.ItemRef{Repo: p.Repo, Number: p.Issue}]
		if !ok {
			continue
		}
		if item.MergedWithin() != nil {
			out.Totals.SelfRepairsMerged++
		}
		if item.TakenBack() {
			out.Totals.SelfRepairsTakenBack++
		}
	}
	return nil
}

// phaseSpan is the red phase of a repair: from its base.red to the next
// base.green of the repository, or to the end of the period.
func phaseSpan(evs []store.Event, p events.RedRepair, period span) span {
	var from time.Time
	for _, ev := range evs {
		if ev.Key == p.Phase {
			from = ev.Time.UTC()
			continue
		}
		var of struct {
			Repo string `json:"repo"`
		}
		if from.IsZero() || ev.Type != events.BaseGreen || json.Unmarshal(ev.Payload, &of) != nil || of.Repo != p.Repo {
			continue
		}
		return span{from, ev.Time.UTC()}
	}
	if from.IsZero() {
		return span{period.to, period.to}
	}
	return span{from, period.to}
}
