package report

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// fewMerged is the number of merged items below which the figures of a period
// say little.
const fewMerged = 10

const unknown = "unknown"

// Figures are those two periods are compared by, and their differences. A
// figure that is not known is nil, never zero; a difference is nil when either
// period lacks the figure. A figure per merged item is of the items merged in
// the period, by partition or by hand, divided by their number.
type Figures struct {
	Merged *int `json:"merged_items"`
	// MedianLead is of the items partition merged in the period.
	MedianLead *Seconds `json:"median_lead_seconds"`
	// MedianWait and MedianDelivery split the lead time at the first session.
	MedianWait     *Seconds `json:"median_waited_for_start_seconds"`
	MedianDelivery *Seconds `json:"median_start_to_merged_seconds"`
	// Parts are the parts of the lead time, nil when no item of the period has
	// them.
	Parts []PartValues `json:"parts"`
	// WaitReasons split the two waits by reason, nil when no item of the period
	// has parts.
	WaitReasons []ReasonValues `json:"wait_reasons"`
	// SessionMinutes are the minutes of the sessions of the items with parts
	// per such item, in all and by role.
	SessionMinutes       *float64            `json:"session_minutes_per_merged_item"`
	SessionMinutesByRole map[string]*float64 `json:"session_minutes_per_merged_item_by_role"`
	// SessionsPerItem and ReviewRoundsPerItem are the sessions and review
	// rounds in the period of the items merged in it.
	SessionsPerItem     *float64 `json:"sessions_per_merged_item"`
	ReviewRoundsPerItem *float64 `json:"review_rounds_per_merged_item"`
	Handovers           *int     `json:"handovers"`
	HandoversPerItem    *float64 `json:"handovers_per_merged_item"`
	Conflicts           *int     `json:"conflicts"`
	ConflictsPerItem    *float64 `json:"conflicts_per_merged_item"`
	LeaseLosses         *int     `json:"lease_losses"`
	LeaseLossesPerItem  *float64 `json:"lease_losses_per_merged_item"`
	Faults              *int     `json:"faults"`
	FaultsPerItem       *float64 `json:"faults_per_merged_item"`
	// CostUSD is that of the sessions of the period, CostPerItemUSD that of
	// the sessions of the merged items, each as far as it is known.
	CostUSD        *float64 `json:"cost_usd"`
	CostPerItemUSD *float64 `json:"cost_usd_per_merged_item"`
	// CommandTime is that of the sessions of the period by role, nil when the
	// period is not known.
	CommandTime []CommandTime `json:"command_time"`
	// The releases that ended in the period, as ReleaseFigures.
	ReleasesReleased   *int     `json:"released_releases"`
	ReleasesFailed     *int     `json:"failed_releases"`
	ReleasesStopped    *int     `json:"stopped_releases"`
	ReleasesEmpty      *int     `json:"empty_releases"`
	ReleaseSuccessRate *float64 `json:"release_success_rate"`
	MedianReleaseLead  *Seconds `json:"median_release_lead_seconds"`
}

// Coverage is the number of ended sessions a cost is known for, of all of them.
type Coverage struct {
	Known    int `json:"known_sessions"`
	Sessions int `json:"sessions"`
}

// ReasonCount is how often a reason handed an item over in a period.
type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// Side is one of the two periods of a comparison.
type Side struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// SaysLittle marks a period with fewer than 10 merged items.
	SaysLittle bool `json:"says_little"`
	Figures
	// HandoverReasons is nil when the period is not known.
	HandoverReasons []ReasonCount `json:"handover_reasons"`
	// Bases are the red bases of the period, nil when the period is not known.
	Bases               []Base    `json:"bases"`
	CostSessions        *Coverage `json:"cost_coverage"`
	CostPerItemSessions *Coverage `json:"cost_per_merged_item_coverage"`
	// Findings are those by kind, nil when the period is not known. A kind that
	// is not in it was not found in the period.
	Findings []KindFindings `json:"findings"`
	// FindingList is every finding, after ListFindings only.
	FindingList []Finding `json:"finding_list,omitzero"`
	// Groups are those of the period, after GroupBy only; absent when the
	// period is not known.
	Groups *Groups `json:"groups,omitzero"`
	// Targets are the figures of the period that have a target, after Judge
	// only.
	Targets []Target `json:"targets,omitempty"`

	found  []Finding
	report Report
}

// Comparison puts two periods beside each other, the earlier one as Before.
type Comparison struct {
	Repo   string `json:"repo,omitempty"`
	Before Side   `json:"before"`
	After  Side   `json:"after"`
	// Difference is After less Before.
	Difference Figures `json:"difference"`
	// FindingDifferences is After less Before for the kinds of either period.
	FindingDifferences []KindDifference `json:"finding_differences"`
	// GroupDifferences is After less Before for the groups of either period,
	// after GroupBy only.
	GroupDifferences *GroupDifferences `json:"group_differences,omitzero"`
	// Complexity is there after ReadComplexity only.
	Complexity *Complexity `json:"complexity,omitzero"`
}

// ListFindings adds every finding of both periods to the comparison.
func (c *Comparison) ListFindings() {
	c.Before.FindingList, c.After.FindingList = c.Before.found, c.After.found
}

// Compare reads the figures of two periods, which must not overlap; an empty
// repo means every repository. The order of the periods does not matter.
func Compare(ctx context.Context, s *store.Store, since, until, otherSince, otherUntil time.Time, repo string) (Comparison, error) {
	read := func(since, until time.Time) (Report, error) { return Read(ctx, s, since, until, repo) }
	return compare(read, since, until, otherSince, otherUntil, repo)
}

// compare is Compare with the reports of the periods from read.
func compare(read func(since, until time.Time) (Report, error), since, until, otherSince, otherUntil time.Time,
	repo string) (Comparison, error) {
	if since.Before(otherUntil) && otherSince.Before(until) && until.After(since) && otherUntil.After(otherSince) {
		return Comparison{}, fmt.Errorf("the periods %s to %s and %s to %s overlap",
			stamp(since), stamp(until), stamp(otherSince), stamp(otherUntil))
	}
	if otherSince.Before(since) {
		since, until, otherSince, otherUntil = otherSince, otherUntil, since, until
	}
	before, err := read(since, until)
	if err != nil {
		return Comparison{}, err
	}
	after, err := read(otherSince, otherUntil)
	if err != nil {
		return Comparison{}, err
	}
	c := Comparison{Repo: repo, Before: side(before), After: side(after)}
	a, b := c.After.Figures, c.Before.Figures
	c.Difference = Figures{
		Merged:              less(a.Merged, b.Merged),
		MedianLead:          less(a.MedianLead, b.MedianLead),
		MedianWait:          less(a.MedianWait, b.MedianWait),
		MedianDelivery:      less(a.MedianDelivery, b.MedianDelivery),
		SessionsPerItem:     less(a.SessionsPerItem, b.SessionsPerItem),
		ReviewRoundsPerItem: less(a.ReviewRoundsPerItem, b.ReviewRoundsPerItem),
		Handovers:           less(a.Handovers, b.Handovers),
		HandoversPerItem:    less(a.HandoversPerItem, b.HandoversPerItem),
		Conflicts:           less(a.Conflicts, b.Conflicts),
		ConflictsPerItem:    less(a.ConflictsPerItem, b.ConflictsPerItem),
		LeaseLosses:         less(a.LeaseLosses, b.LeaseLosses),
		LeaseLossesPerItem:  less(a.LeaseLossesPerItem, b.LeaseLossesPerItem),
		Faults:              less(a.Faults, b.Faults),
		FaultsPerItem:       less(a.FaultsPerItem, b.FaultsPerItem),
		CostUSD:             less(a.CostUSD, b.CostUSD),
		CostPerItemUSD:      less(a.CostPerItemUSD, b.CostPerItemUSD),
	}
	c.Difference.ReleasesReleased = less(a.ReleasesReleased, b.ReleasesReleased)
	c.Difference.ReleasesFailed = less(a.ReleasesFailed, b.ReleasesFailed)
	c.Difference.ReleasesStopped = less(a.ReleasesStopped, b.ReleasesStopped)
	c.Difference.ReleasesEmpty = less(a.ReleasesEmpty, b.ReleasesEmpty)
	c.Difference.ReleaseSuccessRate = less(a.ReleaseSuccessRate, b.ReleaseSuccessRate)
	c.Difference.MedianReleaseLead = less(a.MedianReleaseLead, b.MedianReleaseLead)
	c.Difference.SessionMinutes = less(a.SessionMinutes, b.SessionMinutes)
	c.compareParts()
	c.compareReasons()
	c.compareCommandTimes()
	c.FindingDifferences = findingDifferences(c.Before, c.After)
	return c, nil
}

func less[T int | int64 | float64 | Seconds](a, b *T) *T {
	if a == nil || b == nil {
		return nil
	}
	d := *a - *b
	return &d
}

// side takes the compared figures out of the report of a period. A period
// without an event or a session is not known at all.
func side(r Report) Side {
	out := Side{Since: r.Since, Until: r.Until, SaysLittle: true, report: r}
	if r.Events == nil && len(r.Items) == 0 && len(r.Workers) == 0 {
		// The events counted are those of items; a release may have ended
		// without one.
		if r.ReleaseFigures.ended() > 0 {
			out.releaseFigures(r.ReleaseFigures)
		}
		return out
	}
	t := r.Totals
	merged := t.Merged + t.MergedByHand
	out.SaysLittle = merged < fewMerged
	out.Findings, out.found = r.Findings.Kinds, r.Findings.found
	out.Bases = r.Bases

	sessions, rounds := 0, 0
	var cost Cost
	reasons := map[string]int{}
	for _, i := range r.Items {
		for _, reason := range i.reasons {
			reasons[reason]++
		}
		if (i.Outcome != Merged && i.Outcome != MergedByHand) || !i.inPeriod {
			continue
		}
		for _, n := range i.Sessions {
			sessions += n
		}
		rounds += i.ReviewRounds
		cost.merge(i.Cost)
	}
	per := func(n float64) *float64 {
		if merged == 0 {
			return nil
		}
		n /= float64(merged)
		return &n
	}
	handovers, conflicts, losses, faults := t.Handovers, t.Conflicts, t.LeaseLosses, r.Defects.Faults
	out.Figures = Figures{
		Merged: &merged, MedianLead: t.MedianLead, MedianWait: t.MedianWait, MedianDelivery: t.MedianDelivery,
		SessionsPerItem: per(float64(sessions)), ReviewRoundsPerItem: per(float64(rounds)),
		Handovers: &handovers, HandoversPerItem: per(float64(handovers)),
		Conflicts: &conflicts, ConflictsPerItem: t.ConflictsPerMerged,
		LeaseLosses: &losses, LeaseLossesPerItem: per(float64(losses)),
		Faults: &faults, FaultsPerItem: r.Defects.PerMergedItem,
		CostUSD: t.Cost.USD,
		Parts:   partValues(t.Parts), SessionMinutes: t.SessionMinutes,
		WaitReasons: reasonValues(t.WaitReasons),
		CommandTime: r.CommandTime,
	}
	out.releaseFigures(r.ReleaseFigures)
	for role, minutes := range t.SessionMinutesByRole {
		if out.SessionMinutesByRole == nil {
			out.SessionMinutesByRole = map[string]*float64{}
		}
		out.SessionMinutesByRole[role] = &minutes
	}
	if cost.USD != nil {
		out.CostPerItemUSD = per(*cost.USD)
	}
	out.CostSessions = &Coverage{Known: t.Cost.known, Sessions: t.Cost.known + t.Cost.Unknown}
	out.CostPerItemSessions = &Coverage{Known: cost.known, Sessions: cost.known + cost.Unknown}
	out.HandoverReasons = []ReasonCount{}
	for _, reason := range slices.Sorted(maps.Keys(reasons)) {
		out.HandoverReasons = append(out.HandoverReasons, ReasonCount{Reason: reason, Count: reasons[reason]})
	}
	return out
}

func (f *Figures) releaseFigures(releases ReleaseFigures) {
	f.ReleasesReleased, f.ReleasesFailed = &releases.Released, &releases.Failed
	f.ReleasesStopped, f.ReleasesEmpty = &releases.Stopped, &releases.Empty
	f.ReleaseSuccessRate, f.MedianReleaseLead = releases.SuccessRate, releases.MedianLead
}

// Markdown writes the comparison as tables.
func (c Comparison) Markdown(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Before: %s to %s UTC\nAfter: %s to %s UTC\n",
		stamp(c.Before.Since), stamp(c.Before.Until), stamp(c.After.Since), stamp(c.After.Until))
	if c.Repo != "" {
		fmt.Fprintf(&b, "Repository: %s\n", c.Repo)
	}
	var little []string
	if c.Before.SaysLittle {
		little = append(little, "before")
	}
	if c.After.SaysLittle {
		little = append(little, "after")
	}
	if little != nil {
		fmt.Fprintf(&b, "\n**Fewer than %d items were merged in the period %s: the figures say little.**\n",
			fewMerged, strings.Join(little, " and in the period "))
	}

	c.comparedTargets(&b)

	b.WriteString("\n| Figure | Before | After | Difference |\n| :-- | --: | --: | --: |\n")
	x, y, d := c.Before, c.After, c.Difference
	row := func(name, before, after, difference string) {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", name, before, after, difference)
	}
	count := func(name string, before, after, difference *int) {
		format := func(n *int) string { return fmt.Sprint(*n) }
		row(name, known(before, format), known(after, format), signed(difference, format))
	}
	mean := func(name string, before, after, difference *float64) {
		format := func(f float64) string { return fmt.Sprintf("%.2f", f) }
		of := func(f *float64) string { return format(*f) }
		row(name, known(before, of), known(after, of), signed(difference, of))
	}
	money := func(name string, before, after, difference *float64, beforeOf, afterOf *Coverage) {
		format := func(f *float64) string { return fmt.Sprintf("$%.2f", *f) }
		cell := func(f *float64, of *Coverage) string {
			if of == nil {
				return unknown
			}
			return fmt.Sprintf("%s (known for %d of %d sessions)", known(f, format), of.Known, of.Sessions)
		}
		row(name, cell(before, beforeOf), cell(after, afterOf), signed(difference, format))
	}
	duration := func(s *Seconds) string { return length(*s) }

	count("Merged items", x.Merged, y.Merged, d.Merged)
	row("Median time from accepted to merged", known(x.MedianLead, duration), known(y.MedianLead, duration),
		signed(d.MedianLead, duration))
	row("Median time waited for start", known(x.MedianWait, duration), known(y.MedianWait, duration),
		signed(d.MedianWait, duration))
	row("Median time from start to merged", known(x.MedianDelivery, duration), known(y.MedianDelivery, duration),
		signed(d.MedianDelivery, duration))
	mean("Sessions per merged item", x.SessionsPerItem, y.SessionsPerItem, d.SessionsPerItem)
	mean("Review rounds per merged item", x.ReviewRoundsPerItem, y.ReviewRoundsPerItem, d.ReviewRoundsPerItem)
	count("Handovers", x.Handovers, y.Handovers, d.Handovers)
	mean("Handovers per merged item", x.HandoversPerItem, y.HandoversPerItem, d.HandoversPerItem)
	count("Conflicts", x.Conflicts, y.Conflicts, d.Conflicts)
	mean("Conflicts per merged item", x.ConflictsPerItem, y.ConflictsPerItem, d.ConflictsPerItem)
	count("Lost leases", x.LeaseLosses, y.LeaseLosses, d.LeaseLosses)
	mean("Lost leases per merged item", x.LeaseLossesPerItem, y.LeaseLossesPerItem, d.LeaseLossesPerItem)
	count("Faults that got through", x.Faults, y.Faults, d.Faults)
	mean("Faults per merged item", x.FaultsPerItem, y.FaultsPerItem, d.FaultsPerItem)
	money("Cost", x.CostUSD, y.CostUSD, d.CostUSD, x.CostSessions, y.CostSessions)
	money("Cost per merged item", x.CostPerItemUSD, y.CostPerItemUSD, d.CostPerItemUSD,
		x.CostPerItemSessions, y.CostPerItemSessions)
	count("Releases released", x.ReleasesReleased, y.ReleasesReleased, d.ReleasesReleased)
	count("Releases failed", x.ReleasesFailed, y.ReleasesFailed, d.ReleasesFailed)
	count("Releases stopped", x.ReleasesStopped, y.ReleasesStopped, d.ReleasesStopped)
	count("Releases empty", x.ReleasesEmpty, y.ReleasesEmpty, d.ReleasesEmpty)
	points := func(f *float64) string { return fmt.Sprintf("%.0f points", *f*100) }
	row("Release success rate", known(x.ReleaseSuccessRate, percentText), known(y.ReleaseSuccessRate, percentText),
		signed(d.ReleaseSuccessRate, points))
	row("Median time from request to release", known(x.MedianReleaseLead, duration),
		known(y.MedianReleaseLead, duration), signed(d.MedianReleaseLead, duration))
	b.WriteString("\n" + youngPeriod + "\n")
	c.partsMarkdown(&b)
	c.reasonsMarkdown(&b)
	c.commandMarkdown(&b)

	c.handoverReasonsMarkdown(&b)
	c.basesMarkdown(&b)
	c.groupsMarkdown(&b)
	c.findingsMarkdown(&b)
	c.Complexity.markdown(&b)
	_, err := io.WriteString(w, b.String())
	return err
}

// handoverReasonsMarkdown writes how often each reason handed over in both
// periods.
func (c Comparison) handoverReasonsMarkdown(b *strings.Builder) {
	x, y := c.Before, c.After
	// A reason missing in a known period was seen zero times there.
	counts := func(s Side) map[string]int {
		out := map[string]int{}
		for _, r := range s.HandoverReasons {
			out[r.Reason] = r.Count
		}
		return out
	}
	before, after := counts(x), counts(y)
	all := maps.Clone(before)
	maps.Copy(all, after)
	if len(all) > 0 {
		b.WriteString("\n| Reason of a handover | Before | After |\n| :-- | --: | --: |\n")
		of := func(s Side, n int) string {
			if s.HandoverReasons == nil {
				return unknown
			}
			return fmt.Sprint(n)
		}
		for _, reason := range slices.Sorted(maps.Keys(all)) {
			fmt.Fprintf(b, "| %s | %s | %s |\n", cell(reason), of(x, before[reason]), of(y, after[reason]))
		}
	}
}

// basesMarkdown writes how often and how long the base of each repository was
// red in both periods: of those that were in either one and, in a comparison of
// one repository, always of that one, so that a base that was never red says so.
func (c Comparison) basesMarkdown(b *strings.Builder) {
	repos := map[string]bool{}
	if c.Repo != "" {
		repos[c.Repo] = true
	}
	for _, base := range slices.Concat(c.Before.Bases, c.After.Bases) {
		repos[base.Repo] = true
	}
	if len(repos) == 0 {
		return
	}
	of := func(s Side, repo string) (string, string) {
		if s.Bases == nil {
			return unknown, unknown
		}
		var base Base
		if i := slices.IndexFunc(s.Bases, func(k Base) bool { return k.Repo == repo }); i >= 0 {
			base = s.Bases[i]
		}
		return fmt.Sprint(base.Times), length(base.Red)
	}
	b.WriteString("\n| Red base | Times before | Times after | Red for before | Red for after |\n| :-- | --: | --: | --: | --: |\n")
	for _, repo := range slices.Sorted(maps.Keys(repos)) {
		timesBefore, redBefore := of(c.Before, repo)
		timesAfter, redAfter := of(c.After, repo)
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s |\n", repo, timesBefore, timesAfter, redBefore, redAfter)
	}
}

// known formats a figure, or says that it is not known.
func known[T any](v *T, format func(*T) string) string {
	if v == nil {
		return unknown
	}
	return format(v)
}

// signed formats a difference with its sign.
func signed[T int | int64 | float64 | Seconds](v *T, format func(*T) string) string {
	switch {
	case v == nil:
		return unknown
	case *v < 0:
		abs := -*v
		return "-" + format(&abs)
	case *v > 0:
		return "+" + format(v)
	}
	return format(v)
}
