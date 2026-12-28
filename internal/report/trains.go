// The figures of the merge trains of a period (docs/report.md), so that a
// person sees whether a train is worth its waiting time.

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// TrainFigures count the merge trains of the period.
type TrainFigures struct {
	// Trains are the builds of trains, also those built anew and the halves of
	// a split.
	Trains int `json:"trains"`
	// Repeats are the builds whose checks ran a second time.
	Repeats int `json:"repeats"`
	// Splits are the builds of several pull requests that failed twice.
	Splits int `json:"splits"`
	// PullsAtFault are the pull requests whose checks failed twice by
	// themselves.
	PullsAtFault int `json:"pulls_at_fault"`
	// MedianWait is the time from getting on to the departure.
	MedianWait *Seconds `json:"median_wait_seconds"`
}

// buildMergeFigures are the figures of the merges and of the trains.
func buildMergeFigures(records store.Records, period span, items []Item) ([]MergeMode, *TrainFigures, error) {
	merges, err := buildMerges(records, items)
	if err != nil {
		return nil, nil, err
	}
	trains, err := buildTrains(records.RepoEvents, period)
	return merges, trains, err
}

func (r Report) mergeFiguresMarkdown(w io.Writer) {
	r.mergesMarkdown(w)
	r.trainsMarkdown(w)
}

// buildTrains counts the train events of the period. It is nil without one.
func buildTrains(repoEvents []store.Event, period span) (*TrainFigures, error) {
	type pull struct {
		repo   string
		number int
	}
	out := TrainFigures{}
	seen := false
	atFault := map[pull]bool{}
	var waits []time.Duration
	for _, ev := range repoEvents {
		switch ev.Type {
		case events.TrainCreated, events.TrainPassed, events.TrainFailed:
		default:
			continue
		}
		if ev.Time.Before(period.from) || !ev.Time.Before(period.to) {
			continue
		}
		var p events.Train
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		seen = true
		switch {
		case ev.Type == events.TrainCreated:
			out.Trains++
			for _, s := range p.Waited {
				waits = append(waits, time.Duration(s)*time.Second)
			}
		case p.Mismatch:
			// The base has another tree than tested: no run of checks.
		case ev.Type == events.TrainPassed:
			if p.Flaky {
				out.Repeats++
			}
		default:
			// A tree that had failed twice already was not tested again.
			if p.KnownFrom == 0 {
				out.Repeats++
			}
			switch {
			case len(p.Pulls) > 1:
				out.Splits++
			case len(p.Pulls) == 1:
				atFault[pull{p.Repo, p.Pulls[0]}] = true
			}
		}
	}
	if !seen {
		return nil, nil
	}
	out.PullsAtFault = len(atFault)
	if len(waits) > 0 {
		out.MedianWait = median(waits)
	}
	return &out, nil
}

func (r Report) trainsMarkdown(w io.Writer) {
	t := r.Trains
	if t == nil {
		return
	}
	fmt.Fprint(w, "\n| Trains | Repeats | Splits | Pull requests at fault | Median wait for a train |\n| --: | --: | --: | --: | --: |\n")
	fmt.Fprintf(w, "| %d | %d | %d | %d | %s |\n", t.Trains, t.Repeats, t.Splits, t.PullsAtFault, optional(t.MedianWait))
}
