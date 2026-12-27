package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// buildFlaky lists the flaky checks seen in the period, with the fix sessions
// that ran between the failure of a head and its pass.
func buildFlaky(records store.Records, period span) ([]Flaky, error) {
	out := []Flaky{}
	index := map[[2]string]int{}
	// counted keeps a session from counting twice for a check.
	counted := map[[2]string]map[int64]bool{}
	for _, ev := range records.RepoEvents {
		if ev.Type != events.CheckFlaky || ev.Time.Before(period.from) {
			continue
		}
		var p events.FlakyCheck
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		key := [2]string{p.Repo, p.Check}
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key], counted[key] = i, map[int64]bool{}
			out = append(out, Flaky{Repo: p.Repo, Check: p.Check})
		}
		out[i].Commits = append(out[i].Commits, p.Commit)
		for _, s := range records.Sessions {
			if p.Item != 0 && s.Role == flow.RoleFix && s.Item == (store.ItemRef{Repo: p.Repo, Number: p.Item}) &&
				!s.LeasedAt.Before(p.FailedAt) && !s.LeasedAt.After(ev.Time) && !s.LeasedAt.Before(period.from) &&
				!counted[key][s.Lease] {
				counted[key][s.Lease] = true
				out[i].FixSessions++
			}
		}
	}
	slices.SortFunc(out, func(a, b Flaky) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Check, b.Check))
	})
	return out, nil
}
