// The figure of a proposal before and after its change (docs/report.md, "The
// figure of a proposal"). The figures are those of a comparison of two periods.

package report

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The results of an Effect.
const (
	EffectBetter = "better"
	EffectWorse  = "worse"
	EffectTooFew = "too few items to tell"
)

// The directions a figure is expected to move.
const (
	DirectionUp   = "up"
	DirectionDown = "down"
)

// FigureFileConflicts is the figure of a pattern of files: the sessions whose
// conflicts had one of the files, per merged item.
const FigureFileConflicts = "conflicts_with_files_per_merged_item"

type effectFigure struct {
	key, name string
	// aliases are other names a session may give the figure.
	aliases []string
	value   func(Figures) *float64
}

var effectFigures = []effectFigure{
	{"handovers_per_merged_item", "Handovers per merged item", []string{"handovers"},
		func(f Figures) *float64 { return f.HandoversPerItem }},
	{"conflicts_per_merged_item", "Conflicts per merged item", []string{"conflicts"},
		func(f Figures) *float64 { return f.ConflictsPerItem }},
	{"lease_losses_per_merged_item", "Lost leases per merged item", []string{"lease_losses", "lost_leases", "lost_leases_per_merged_item"},
		func(f Figures) *float64 { return f.LeaseLossesPerItem }},
	{"faults_per_merged_item", "Faults per merged item", []string{"faults", "faults_that_got_through"},
		func(f Figures) *float64 { return f.FaultsPerItem }},
	{"sessions_per_merged_item", "Sessions per merged item", []string{"sessions"},
		func(f Figures) *float64 { return f.SessionsPerItem }},
	{"review_rounds_per_merged_item", "Review rounds per merged item", []string{"review_rounds"},
		func(f Figures) *float64 { return f.ReviewRoundsPerItem }},
	{"session_minutes_per_merged_item", "Session minutes per merged item", []string{"session_minutes"},
		func(f Figures) *float64 { return f.SessionMinutes }},
	{"cost_usd_per_merged_item", "Cost per merged item", []string{"cost_usd", "cost", "cost_per_merged_item"},
		func(f Figures) *float64 { return f.CostPerItemUSD }},
	{"median_lead_seconds", "Median time from accepted to merged", []string{"median_time_from_accepted_to_merged"},
		func(f Figures) *float64 { return secondsValue(f.MedianLead) }},
	{"median_waited_for_start_seconds", "Median time waited for start", []string{"median_time_waited_for_start"},
		func(f Figures) *float64 { return secondsValue(f.MedianWait) }},
	{"median_start_to_merged_seconds", "Median time from start to merged", []string{"median_time_from_start_to_merged"},
		func(f Figures) *float64 { return secondsValue(f.MedianDelivery) }},
}

func secondsValue(s *Seconds) *float64 {
	if s == nil {
		return nil
	}
	v := time.Duration(*s).Seconds()
	return &v
}

// FigureOf returns the figure a session named, by its name in the JSON of a
// comparison or in its table, or one of a few short forms; case and punctuation
// do not count. A count is compared per merged item.
func FigureOf(named string) (string, bool) {
	words := strings.FieldsFunc(strings.ToLower(named), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := strings.Join(words, "_")
	for _, f := range effectFigures {
		if name == f.key || slices.Contains(f.aliases, name) {
			return f.key, true
		}
	}
	return "", false
}

// EffectQuery is what the effect of a change on a figure is read for.
type EffectQuery struct {
	Repo string
	// Figure is one of FigureOf, or FigureFileConflicts with Files.
	Figure    string
	Files     []string
	Direction string
	// Before ends the period before the change, After begins the one after it;
	// both last Span.
	Before, After time.Time
	Span          time.Duration
}

// EffectSide is the figure in one period; Value is nil when it is not known.
type EffectSide struct {
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	Merged int       `json:"merged_items"`
	Value  *float64  `json:"value"`
}

// Effect is the figure before and after a change.
type Effect struct {
	Figure    string     `json:"figure"`
	Files     []string   `json:"files,omitempty"`
	Direction string     `json:"direction"`
	Before    EffectSide `json:"before"`
	After     EffectSide `json:"after"`
	Result    string     `json:"result"`
}

// ReadEffect compares the figure of the two periods. The result is EffectTooFew
// with fewer than 10 merged items in one of them, or without the figure in one;
// else better when the figure moved in the direction, and worse when it did not,
// also when it did not move.
func ReadEffect(ctx context.Context, s *store.Store, q EffectQuery) (Effect, error) {
	compared := func(since, until, otherSince, otherUntil time.Time) (Comparison, error) {
		return Compare(ctx, s, since, until, otherSince, otherUntil, q.Repo)
	}
	results := func(since time.Time) ([]store.ConflictResult, error) { return s.ConflictResults(ctx, q.Repo, since) }
	return effect(q, compared, results)
}

// effect is ReadEffect with the comparison of the periods from compared, and
// the results with conflicts since a time from results.
func effect(q EffectQuery, compared func(since, until, otherSince, otherUntil time.Time) (Comparison, error),
	results func(since time.Time) ([]store.ConflictResult, error)) (Effect, error) {
	out := Effect{Figure: q.Figure, Files: q.Files, Direction: q.Direction}
	c, err := compared(q.Before.Add(-q.Span), q.Before, q.After, q.After.Add(q.Span))
	if err != nil {
		return out, err
	}
	side := func(of Side) (EffectSide, error) {
		side := EffectSide{Since: of.Since, Until: of.Until}
		if of.Merged != nil {
			side.Merged = *of.Merged
		}
		if q.Figure == FigureFileConflicts {
			if side.Merged == 0 {
				return side, nil
			}
			n, err := conflictsWith(results, q.Files, side.Since, side.Until)
			if err != nil {
				return side, err
			}
			per := float64(n) / float64(side.Merged)
			side.Value = &per
			return side, nil
		}
		i := slices.IndexFunc(effectFigures, func(f effectFigure) bool { return f.key == q.Figure })
		if i < 0 {
			return side, fmt.Errorf("report: no figure %q", q.Figure)
		}
		side.Value = effectFigures[i].value(of.Figures)
		return side, nil
	}
	if out.Before, err = side(c.Before); err != nil {
		return out, err
	}
	if out.After, err = side(c.After); err != nil {
		return out, err
	}
	out.judge()
	return out, nil
}

func (e *Effect) judge() {
	b, a := e.Before, e.After
	switch {
	case b.Merged < fewMerged || a.Merged < fewMerged || b.Value == nil || a.Value == nil:
		e.Result = EffectTooFew
	case e.Direction == DirectionDown && *a.Value < *b.Value, e.Direction == DirectionUp && *a.Value > *b.Value:
		e.Result = EffectBetter
	default:
		e.Result = EffectWorse
	}
}

// conflictsWith counts the sessions in [since, until) whose conflicts had one of
// the files.
func conflictsWith(results func(since time.Time) ([]store.ConflictResult, error), files []string, since, until time.Time) (int, error) {
	found, err := results(since)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range found {
		if !r.Time.Before(since) && r.Time.Before(until) && slices.ContainsFunc(protocol.ConflictFilesOf(r.Result), func(f string) bool {
			return slices.Contains(files, f)
		}) {
			n++
		}
	}
	return n, nil
}

// Markdown is the effect as the comment on a proposal.
func (e Effect) Markdown() string {
	name, format := "Conflicts with the files per merged item", func(v float64) string { return fmt.Sprintf("%.2f", v) }
	if i := slices.IndexFunc(effectFigures, func(f effectFigure) bool { return f.key == e.Figure }); i >= 0 {
		name = effectFigures[i].name
		if strings.HasSuffix(e.Figure, "_seconds") {
			format = func(v float64) string { return length(Seconds(v * float64(time.Second))) }
		}
		if strings.HasPrefix(e.Figure, "cost_") {
			format = func(v float64) string { return fmt.Sprintf("$%.2f", v) }
		}
	}
	value := func(v *float64) string {
		if v == nil {
			return unknown
		}
		return format(*v)
	}
	period := func(s EffectSide) string { return stamp(s.Since) + " to " + stamp(s.Until) }
	var b strings.Builder
	fmt.Fprintf(&b, "The figure of this proposal before its change and after it:\n\n| | Before | After |\n| :-- | --: | --: |\n"+
		"| Period (UTC) | %s | %s |\n| Merged items | %d | %d |\n| %s | %s | %s |\n",
		period(e.Before), period(e.After), e.Before.Merged, e.After.Merged, name, value(e.Before.Value), value(e.After.Value))
	if len(e.Files) > 0 {
		var files []string
		for _, f := range e.Files {
			files = append(files, events.Code(f))
		}
		fmt.Fprintf(&b, "\nFiles: %s\n", strings.Join(files, ", "))
	}
	fmt.Fprintf(&b, "\nExpected direction: %s. Result: **%s**.\n", e.Direction, e.Result)
	if e.Result == EffectTooFew {
		fmt.Fprintf(&b, "\nA result needs the figure and at least %d merged items in each period.\n", fewMerged)
	}
	b.WriteString("\nOther changes of the same time also count into the figure. Nothing is undone or opened again.\n")
	if strings.HasPrefix(e.Figure, "faults_") {
		b.WriteString("\n" + youngPeriod + "\n")
	}
	return b.String()
}
