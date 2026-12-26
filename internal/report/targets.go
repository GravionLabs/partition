// The four figures that have a target, held against it (docs/report.md). The
// result is shown and nothing acts on it.

package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// The figures with a target.
const (
	TargetLead           = "lead_p85"
	TargetHandoverRate   = "handover_rate"
	TargetConflicts      = "conflicts_per_merged_item"
	TargetReleaseSuccess = "release_success_rate"
)

// The results of a figure against its target.
const (
	TargetMet    = "met"
	TargetMissed = "missed"
	TargetNoData = "no_data"
	// TargetTooFew is that of a figure of items of a period that says little.
	TargetTooFew = "too_few_items"
)

// Target is one figure with its target and result.
type Target struct {
	Figure string `json:"figure"`
	// Target is the most the value may be, for the success rate of the releases
	// the least. The lead time is in seconds, a rate from 0 to 1.
	Target float64 `json:"target"`
	// Value is the figure as it is, not rounded; null without data.
	Value  *float64 `json:"value"`
	Result string   `json:"result"`
	// Releases is the number behind the success rate, absent for the others.
	Releases *int `json:"releases,omitempty"`
}

// Judge holds the figures of a report against the targets that are set; it is
// empty without one.
func Judge(r Report, t store.Targets) []Target {
	var out []Target
	little := r.Totals.Merged+r.Totals.MergedByHand < fewMerged
	judge := func(figure string, target, value *float64, atLeast, tooFew bool) {
		if target == nil {
			return
		}
		j := Target{Figure: figure, Target: *target, Value: value}
		switch {
		case value == nil:
			j.Result = TargetNoData
		case tooFew:
			j.Result = TargetTooFew
		case atLeast && *value >= *target, !atLeast && *value <= *target:
			j.Result = TargetMet
		default:
			j.Result = TargetMissed
		}
		out = append(out, j)
	}
	var lead *float64
	if p := r.Totals.P85Lead; p != nil {
		seconds := time.Duration(*p).Seconds()
		lead = &seconds
	}
	judge(TargetLead, t.LeadP85Seconds, lead, false, little)
	judge(TargetHandoverRate, t.HandoverRate, r.Rates.HandoverRate, false, little)
	judge(TargetConflicts, t.ConflictsPerItem, r.Totals.ConflictsPerMerged, false, little)
	judge(TargetReleaseSuccess, t.ReleaseSuccessRate, r.ReleaseFigures.SuccessRate, true, false)
	if t.ReleaseSuccessRate != nil {
		f := r.ReleaseFigures
		n := f.Released + f.Failed + f.Stopped
		out[len(out)-1].Releases = &n
	}
	return out
}

var targetNames = map[string]string{
	TargetLead:           "85th percentile of the time from accepted to merged",
	TargetHandoverRate:   "Handover rate",
	TargetConflicts:      "Conflicts per merged item",
	TargetReleaseSuccess: "Success rate of the releases",
}

// bound writes the target with the side it is a limit of.
func (t Target) bound() string {
	if t.Figure == TargetReleaseSuccess {
		return "at least " + t.text(t.Target)
	}
	return "at most " + t.text(t.Target)
}

// text writes a value or target of the figure. A share keeps its decimals, as
// the comparison is with the value itself.
func (t Target) text(v float64) string {
	switch t.Figure {
	case TargetLead:
		return length(Seconds(v * float64(time.Second)))
	case TargetConflicts:
		return fmt.Sprintf("%.2f", v)
	}
	return fmt.Sprintf("%.1f%%", v*100)
}

// outcome writes the value and the result.
func (t Target) outcome() (value, result string) {
	value = "No data"
	if t.Value != nil {
		value = t.text(*t.Value)
	}
	switch t.Result {
	case TargetMet:
		result = "Met"
	case TargetMissed:
		result = "Missed"
	case TargetTooFew:
		result = "too few items to tell"
	default:
		result = "No data"
	}
	if t.Releases != nil {
		result += fmt.Sprintf(" (releases: %d)", *t.Releases)
	}
	return value, result
}

func targetsMarkdown(b *strings.Builder, targets []Target) {
	if len(targets) == 0 {
		return
	}
	b.WriteString("\n| Target | Value | Target is | Result |\n| :-- | --: | --: | :-- |\n")
	for _, t := range targets {
		value, result := t.outcome()
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", targetNames[t.Figure], value, t.bound(), result)
	}
}

// Judge adds to each period of the comparison its figures against the targets.
func (c *Comparison) Judge(t store.Targets) {
	c.Before.Targets, c.After.Targets = Judge(c.Before.report, t), Judge(c.After.report, t)
}

// comparedTargets writes the targets of both periods beside each other; both
// have the same targets in the same order.
func (c Comparison) comparedTargets(b *strings.Builder) {
	if len(c.After.Targets) == 0 {
		return
	}
	b.WriteString("\n| Target | Target is | Before | After |\n| :-- | --: | :-- | :-- |\n")
	for i, after := range c.After.Targets {
		cell := func(t Target) string {
			value, result := t.outcome()
			return value + ", " + result
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", targetNames[after.Figure], after.bound(), cell(c.Before.Targets[i]), cell(after))
	}
}
