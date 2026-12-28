// What a merge took, directly and through a merge train (docs/report.md), so
// that the figures before and after the switch stand beside each other.

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// mergeRequested is dispatcher.EventMergeRequested.
const mergeRequested = "item.merge_requested"

// The ways an item was merged.
const (
	mergedDirectly = "direct"
	mergedByTrain  = "train"
)

// MergeMode are the figures of the items partition merged in the period in one
// way.
type MergeMode struct {
	Mode  string `json:"mode"`
	Items int    `json:"items"`
	// MedianToMerge is the time from the first request of the merge to the
	// merge.
	MedianToMerge *Seconds `json:"median_time_to_merge_seconds"`
	// CIRunsPerItem are the runs of CI per item: one per head of its pull
	// requests, one for the push of the merge unless its train ended with the tree
	// it tested, and of a train its share of the runs of the trains it was on.
	CIRunsPerItem float64 `json:"ci_runs_per_item"`
}

// requestMerge notes a request of the merge. Its payload is that of
// dispatcher.mergeRequest: the fields of the action are at its top level.
func (i *Item) requestMerge(ev store.Event) error {
	var a flow.Action
	if err := json.Unmarshal(ev.Payload, &a); err != nil {
		return fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
	}
	if i.requestedAt == nil {
		at := ev.Time.UTC()
		i.requestedAt = &at
	}
	i.byTrain = i.byTrain || a.Train != nil
	return nil
}

// buildMerges splits the merged items of the period by the way they took.
func buildMerges(records store.Records, items []Item) ([]MergeMode, error) {
	type pull struct {
		repo   string
		number int
	}
	heads := map[store.ItemRef]map[string]bool{}
	pulls := map[store.ItemRef]map[pull]bool{}
	for _, ev := range records.Reviews {
		if ev.Item == nil || ev.Type != events.PullOpened && ev.Type != events.PullHeadChanged {
			continue
		}
		var p events.Pull
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if heads[*ev.Item] == nil {
			heads[*ev.Item], pulls[*ev.Item] = map[string]bool{}, map[pull]bool{}
		}
		heads[*ev.Item][p.Head] = true
		pulls[*ev.Item][pull{ev.Item.Repo, p.Pull}] = true
	}
	shares := map[pull]float64{}
	// spared are the pull requests whose push CI did not test again.
	spared := map[pull]bool{}
	for _, ev := range records.RepoEvents {
		if ev.Type != events.TrainPassed && ev.Type != events.TrainFailed && ev.Type != events.TrainMerged {
			continue
		}
		var p events.Train
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if p.Mismatch || p.KnownFrom != 0 || len(p.Pulls) == 0 {
			continue
		}
		if ev.Type == events.TrainMerged {
			for _, number := range p.Pulls {
				spared[pull{p.Repo, number}] = true
			}
			continue
		}
		// Checks that failed twice, or passed only when repeated, ran twice.
		runs := 1.0
		if p.Flaky || ev.Type == events.TrainFailed {
			runs = 2
		}
		for _, number := range p.Pulls {
			shares[pull{p.Repo, number}] += runs / float64(len(p.Pulls))
		}
	}
	var out []MergeMode
	for _, mode := range []string{mergedDirectly, mergedByTrain} {
		m := MergeMode{Mode: mode}
		var times []time.Duration
		runs := 0.0
		for _, i := range items {
			if i.Outcome != Merged || !i.inPeriod || i.requestedAt == nil || i.byTrain != (mode == mergedByTrain) {
				continue
			}
			ref := store.ItemRef{Repo: i.Repo, Number: i.Number}
			m.Items++
			times = append(times, i.MergedAt.Sub(*i.requestedAt))
			runs += float64(len(heads[ref]))
			push := 1.0
			for p := range pulls[ref] {
				runs += shares[p]
				if spared[p] {
					push = 0
				}
			}
			runs += push
		}
		if m.Items > 0 {
			m.MedianToMerge, m.CIRunsPerItem = median(times), runs/float64(m.Items)
			out = append(out, m)
		}
	}
	return slices.Clip(out), nil
}

func (r Report) mergesMarkdown(w io.Writer) {
	// Without a train there is nothing to compare.
	if !slices.ContainsFunc(r.Merges, func(m MergeMode) bool { return m.Mode == mergedByTrain }) {
		return
	}
	fmt.Fprint(w, "\n| Merge | Items | Median time to merge | CI runs per item |\n| :-- | --: | --: | --: |\n")
	for _, m := range r.Merges {
		fmt.Fprintf(w, "| %s | %d | %s | %.1f |\n", m.Mode, m.Items, optional(m.MedianToMerge), m.CIRunsPerItem)
	}
}
