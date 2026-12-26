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
	// EndedAt and Duration, the time from the request to the end, are nil for
	// a release that is open at the end of the period.
	EndedAt  *time.Time `json:"ended_at"`
	Duration *Seconds   `json:"duration_seconds"`
	// URL is that of the published release on GitHub, empty for every release
	// without one.
	URL string `json:"url,omitempty"`
}

// ReleaseFigures count the releases that ended in the period, each once. One
// that is open at its end is in none of them.
type ReleaseFigures struct {
	Released int `json:"released"`
	Failed   int `json:"failed"`
	Stopped  int `json:"stopped"`
	// Empty are those that had nothing to ship; the rate leaves them out.
	Empty int `json:"empty"`
	// SuccessRate is Released by Released, Failed and Stopped; nil without one
	// of these.
	SuccessRate *float64 `json:"success_rate"`
	// MedianLead is the time from the request to the release of the released
	// ones; nil without one.
	MedianLead *Seconds `json:"median_lead_seconds"`
}

// ended says whether any release ended in the period.
func (f ReleaseFigures) ended() int { return f.Released + f.Failed + f.Stopped + f.Empty }

func releaseFigures(releases []Release) ReleaseFigures {
	var f ReleaseFigures
	var leads []time.Duration
	for _, r := range releases {
		if r.EndedAt == nil {
			continue
		}
		switch r.Step {
		case flow.StepReleased:
			f.Released++
			leads = append(leads, time.Duration(*r.Lead))
		case flow.StepFailed:
			f.Failed++
		case flow.StepStopped:
			f.Stopped++
		case flow.StepEmpty:
			f.Empty++
		}
	}
	if n := f.Released + f.Failed + f.Stopped; n > 0 {
		rate := float64(f.Released) / float64(n)
		f.SuccessRate = &rate
	}
	f.MedianLead = median(leads)
	return f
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
		if ended != nil {
			duration := Seconds(ended.Sub(r.RequestedAt))
			r.EndedAt, r.Duration = ended, &duration
			if r.Step == flow.StepReleased {
				r.ReleasedAt, r.Lead = ended, &duration
			}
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
		// Without a version the run published no release, and the address is
		// that of the run.
		if r.Step == flow.StepReleased && st.Version != "" {
			r.URL = st.ReleaseURL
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

func releaseFiguresMarkdown(b *strings.Builder, releases []Release, f ReleaseFigures) {
	if len(releases) == 0 {
		return
	}
	b.WriteString("\n| Releases ended in the period | Value |\n| :-- | --: |\n")
	for _, row := range [][2]string{
		{"Released", fmt.Sprint(f.Released)},
		{"Failed", fmt.Sprint(f.Failed)},
		{"Stopped", fmt.Sprint(f.Stopped)},
		{"Empty, nothing to ship", fmt.Sprint(f.Empty)},
		{"Success rate", percentText(f.SuccessRate)},
		{"Median time from request to release", optional(f.MedianLead)},
	} {
		fmt.Fprintf(b, "| %s | %s |\n", row[0], row[1])
	}
}

// percentText writes a rate in percent.
func percentText(f *float64) string {
	if f == nil {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", *f*100)
}
