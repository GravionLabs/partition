package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// Fault is a bug issue that counts, with the issue it names as its cause.
type Fault struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Item is absent for a bug issue without a cause.
	Item int `json:"item,omitempty"`
	// AfterMerge is the time from the merge of the cause to the creation of
	// the bug issue, nil when the cause is no merged item.
	AfterMerge *Seconds `json:"merge_to_report_seconds,omitempty"`
}

// Defects are the faults that got through the review and CI, as far as bug
// issues name them.
type Defects struct {
	// MergedItems are the items merged in the period, by partition or by
	// hand. Faults are the pairs of a bug issue and one of them, whenever the
	// bug issue was created.
	MergedItems    int `json:"merged_items"`
	Faults         int `json:"faults"`
	ItemsWithFault int `json:"items_with_fault"`
	// PerMergedItem and Share are nil when no item was merged.
	PerMergedItem    *float64 `json:"faults_per_merged_item"`
	Share            *float64 `json:"share_of_items_with_fault"`
	MedianAfterMerge *Seconds `json:"median_merge_to_report_seconds"`
	List             []Fault  `json:"list"`
	// Unknown and WithoutCause are of the bug issues created in the period:
	// those that name a number that is no merged item, and those that name
	// none.
	Unknown      []Fault `json:"unknown_causes"`
	WithoutCause []Fault `json:"without_cause"`
}

// standingFaults are the pairs whose last event is a report.
func standingFaults(evs []store.Event) ([]events.Defect, error) {
	type pair struct {
		repo        string
		issue, item int
	}
	standing := map[pair]events.Defect{}
	for _, ev := range evs {
		var p events.Defect
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		key := pair{p.Repo, p.Issue, p.Item}
		if ev.Type == events.DefectReported {
			standing[key] = p
		} else {
			delete(standing, key)
		}
	}
	return slices.SortedFunc(maps.Values(standing), func(a, b events.Defect) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Issue, b.Issue), cmp.Compare(a.Item, b.Item))
	}), nil
}

// mergeTimes are when the causes that are merged items were merged.
func mergeTimes(evs []store.Event, until time.Time) (map[store.ItemRef]time.Time, error) {
	byItem := map[store.ItemRef][]store.Event{}
	for _, ev := range evs {
		byItem[*ev.Item] = append(byItem[*ev.Item], ev)
	}
	// The whole history: a cause can be merged before or after the period.
	all := span{to: until.AddDate(100, 0, 0)}
	out := map[store.ItemRef]time.Time{}
	for ref, evs := range byItem {
		item, err := buildItem(ref, evs, nil, nil, waitLog{}, all)
		if err != nil {
			return nil, err
		}
		if item.AcceptedAt != nil && item.MergedAt != nil {
			out[ref] = *item.MergedAt
		}
	}
	return out, nil
}

// buildDefects counts the faults of the items merged in the period.
func buildDefects(records store.Records, period span, items []Item) (Defects, error) {
	out := Defects{List: []Fault{}, Unknown: []Fault{}, WithoutCause: []Fault{}}
	for _, i := range items {
		// A merge that was taken back was still a merge: its faults count, so
		// it counts among those they are of.
		reverted := i.Outcome == Reverted && i.MergedAt != nil && !i.MergedAt.Before(period.from)
		if (i.Outcome == Merged || i.Outcome == MergedByHand) && i.inPeriod || reverted {
			out.MergedItems++
		}
	}
	faults, err := standingFaults(records.Defects)
	if err != nil {
		return out, err
	}
	merged, err := mergeTimes(records.CauseEvents, period.to)
	if err != nil {
		return out, err
	}
	in := func(t time.Time) bool { return !t.Before(period.from) && t.Before(period.to) }
	with := map[store.ItemRef]bool{}
	var after []time.Duration
	for _, d := range faults {
		f := Fault{Repo: d.Repo, Issue: d.Issue, Item: d.Item}
		ref := store.ItemRef{Repo: d.Repo, Number: d.Item}
		at, known := merged[ref]
		switch {
		case d.Item == 0:
			if in(d.CreatedAt) {
				out.WithoutCause = append(out.WithoutCause, f)
			}
		case !known:
			if in(d.CreatedAt) {
				out.Unknown = append(out.Unknown, f)
			}
		case in(at):
			took := d.CreatedAt.Sub(at)
			seconds := Seconds(took)
			f.AfterMerge = &seconds
			after = append(after, took)
			with[ref] = true
			out.List = append(out.List, f)
		}
	}
	out.Faults, out.ItemsWithFault = len(out.List), len(with)
	if out.MergedItems > 0 {
		per := float64(out.Faults) / float64(out.MergedItems)
		share := float64(out.ItemsWithFault) / float64(out.MergedItems)
		out.PerMergedItem, out.Share = &per, &share
	}
	out.MedianAfterMerge = median(after)
	return out, nil
}

// youngPeriod is what a reader of the figures has to know.
const youngPeriod = "Faults are counted for the period their item was merged in. " +
	"Later periods can still add to them, so a young period looks better than it is."

// markdown writes the tables of the faults.
func (d Defects) markdown(b *strings.Builder) {
	b.WriteString("\n### Faults that got through\n\n" + youngPeriod + "\n\n| Figure | Value |\n| :-- | :-- |\n")
	share := "-"
	if d.Share != nil {
		share = fmt.Sprintf("%.0f%% (%d of %d)", *d.Share*100, d.ItemsWithFault, d.MergedItems)
	}
	for _, row := range [][2]string{
		{"Faults of the items merged in the period", fmt.Sprint(d.Faults)},
		{"Faults per merged item", ratio(d.PerMergedItem)},
		{"Merged items with a fault", share},
		{"Median time from merge to report", optional(d.MedianAfterMerge)},
		{"Bug issues of the period without a cause", fmt.Sprint(len(d.WithoutCause))},
		{"Bug issues of the period with an unknown cause", fmt.Sprint(len(d.Unknown))},
	} {
		fmt.Fprintf(b, "| %s | %s |\n", row[0], row[1])
	}
	if len(d.List)+len(d.Unknown)+len(d.WithoutCause) == 0 {
		return
	}
	b.WriteString("\n| Bug issue | Caused by | Merge to report |\n| :-- | :-- | --: |\n")
	for _, f := range d.List {
		fmt.Fprintf(b, "| %s#%d | #%d | %s |\n", f.Repo, f.Issue, f.Item, optional(f.AfterMerge))
	}
	for _, f := range d.Unknown {
		fmt.Fprintf(b, "| %s#%d | unknown (#%d) | - |\n", f.Repo, f.Issue, f.Item)
	}
	for _, f := range d.WithoutCause {
		fmt.Fprintf(b, "| %s#%d | none | - |\n", f.Repo, f.Issue)
	}
}
