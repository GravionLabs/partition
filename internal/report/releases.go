package report

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// Release is one release that was open at some time of the period (ADR 0008).
type Release struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Step is the one at the end of the period.
	Step string `json:"step"`
	// Items, Candidates, Faults and Version are those of the release when the
	// report is made, also what came after the period. Faults counts the fault
	// issues of its tests.
	Items       []int     `json:"items"`
	Candidates  int       `json:"candidates"`
	Faults      int       `json:"faults"`
	Version     string    `json:"version,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
	// ReleasedAt and Lead, the time from the request to the release, are nil
	// for a release that was not released in the period or before.
	ReleasedAt *time.Time `json:"released_at"`
	Lead       *Seconds   `json:"lead_seconds"`
}

// buildReleases gives the releases that had not ended before the period.
func buildReleases(records store.Records, period span) ([]Release, error) {
	out := []Release{}
	for _, record := range records.Releases {
		r := Release{Repo: record.Ref.Repo, Number: record.Ref.Number, Step: flow.StepNew, Items: []int{}}
		var ended *time.Time
		for _, ev := range record.Events {
			switch ev.Type {
			case flow.EventReleaseRequested:
				r.RequestedAt = ev.Time.UTC()
			case flow.EventStepChanged:
				var p struct {
					To string    `json:"to"`
					At time.Time `json:"at"`
				}
				if err := json.Unmarshal(ev.Payload, &p); err != nil {
					return nil, fmt.Errorf("event %d: %w", ev.Position, err)
				}
				r.Step = p.To
				if slices.Contains(flow.ReleaseEndSteps(), p.To) {
					at := ev.Time.UTC()
					ended = &at
				}
			}
		}
		if r.RequestedAt.IsZero() || ended != nil && ended.Before(period.from) {
			continue
		}
		if r.Step == flow.StepReleased {
			lead := Seconds(ended.Sub(r.RequestedAt))
			r.ReleasedAt, r.Lead = ended, &lead
		}
		var st flow.ReleaseState
		if len(record.State) > 0 {
			if err := json.Unmarshal(record.State, &st); err != nil {
				return nil, fmt.Errorf("the state of %s: %w", record.Ref, err)
			}
		}
		r.Items = append(r.Items, st.Items...)
		r.Candidates, r.Faults, r.Version = st.Earlier, len(st.Faults), st.Version
		if st.Candidate != nil {
			r.Candidates++
		}
		out = append(out, r)
	}
	return out, nil
}

func releasesMarkdown(b *strings.Builder, releases []Release) {
	if len(releases) == 0 {
		return
	}
	b.WriteString("\n| Release | Step | Version | Items | Candidates | Faults found | Request to release |\n" +
		"| :-- | :-- | :-- | --: | --: | --: | --: |\n")
	for _, r := range releases {
		fmt.Fprintf(b, "| %s#release-%d | %s | %s | %d | %d | %d | %s |\n", r.Repo, r.Number, cell(r.Step), cell(r.Version),
			len(r.Items), r.Candidates, r.Faults, optional(r.Lead))
	}
}
