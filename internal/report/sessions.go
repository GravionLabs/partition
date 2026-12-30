package report

import (
	"maps"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// countSessions adds the sessions of an item to its figures: a lost lease
// counts whenever the session started, the rest only from a start on.
func (item *Item) countSessions(sessions []store.SessionRecord, from time.Time) {
	for _, s := range sessions {
		if s.Expired {
			item.leaseLosses++
		}
		if s.LeasedAt.Before(from) {
			continue
		}
		item.Sessions[s.Role]++
		if s.Role == flow.RoleReview && s.Outcome == "succeeded" {
			item.ReviewRounds++
		}
		if s.ReleasedAt != nil {
			item.Cost.add(s)
		}
	}
}

// buildWorkers gives the figures of each worker that had a session.
func buildWorkers(workers []store.WorkerRecord, sessions map[string][]store.SessionRecord, period span) []Worker {
	slots := map[string]int{}
	for _, w := range workers {
		slots[w.Worker] = w.Slots
	}
	out := []Worker{}
	for _, name := range slices.Sorted(maps.Keys(sessions)) {
		out = append(out, buildWorker(name, slots[name], sessions[name], period))
	}
	return out
}

func buildWorker(name string, slots int, sessions []store.SessionRecord, period span) Worker {
	w := Worker{Worker: name, Slots: slots}
	var spans []span
	for _, s := range sessions {
		if !s.LeasedAt.Before(period.from) {
			w.Sessions++
		}
		c := spanOf(s, period.to).clip(period)
		spans = append(spans, c)
		w.Busy += Seconds(c.length())
	}
	first, last := spans[0].from, spans[0].to
	for _, s := range spans {
		if s.from.Before(first) {
			first = s.from
		}
		if s.to.After(last) {
			last = s.to
		}
		// The largest number of sessions at a time is reached when one starts.
		n := 0
		for _, o := range spans {
			if !o.from.After(s.from) && o.to.After(s.from) {
				n++
			}
		}
		w.Peak = max(w.Peak, n)
	}
	w.Active = Seconds(last.Sub(first))
	if w.Active > 0 {
		w.Average = float64(w.Busy) / float64(w.Active)
	}
	return w
}
