// The figures that show whether partition gets more complicated
// (docs/report.md). `partition report` reads them; no other reader of a report
// does.

package report

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// OwnRepo is the repository of partition itself.
const OwnRepo = "GravionLabs/partition"

// usedWithin is how long before the end of a period an item counts for the use
// of its flow.
const usedWithin = 30 * 24 * time.Hour

// ReadOnlyCommands only read, so nothing records that they ran. A test of
// cmd/partition holds them to the commands of the binary and to docs/report.md.
var ReadOnlyCommands = []string{
	"config check", "db pending", "health", "help", "item show", "mcp", "refine show", "release status", "repo check",
	"replay check", "replay show", "report", "settings repo show", "settings show", "status", "task show", "version", "worker kept list",
}

// Complexity puts the figures of a period beside those of the one before.
type Complexity struct {
	Before ComplexityFigures `json:"before"`
	Period ComplexityFigures `json:"period"`
	// NotRecorded are the parts whose use no event shows in any period.
	NotRecorded []string `json:"use_not_visible"`
}

// ComplexityFigures are those of one period.
type ComplexityFigures struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Flows, TaskKinds and Versions are those with an item with an event in the
	// 30 days before Until, of all of the binary.
	Flows     Use `json:"flows"`
	TaskKinds Use `json:"task_kinds"`
	Versions  Use `json:"flow_versions"`
	// Handovers are the handovers of the period by code.
	Handovers []CodePerItem `json:"handovers_by_code"`
	// OwnItems are the items, tasks and releases of OwnRepo with an event in the
	// period, AllItems those of every repository.
	OwnItems int `json:"own_items"`
	AllItems int `json:"all_items"`
	// The three below are those of the report.
	ReleaseSuccessRate *float64 `json:"release_success_rate"`
	MedianLead         *Seconds `json:"median_lead_seconds"`
	ConflictsPerMerged *float64 `json:"conflicts_per_merged_item"`
}

// Use is how many parts of a sort had an item.
type Use struct {
	Used int `json:"used"`
	Of   int `json:"of"`
	// NotVisible are the others. No event of theirs says that nobody uses them.
	NotVisible []string `json:"use_not_visible"`
}

// CodePerItem is how often handovers had a code, also per merged item, which is
// nil when none was merged.
type CodePerItem struct {
	Code    string   `json:"code"`
	Count   int      `json:"count"`
	PerItem *float64 `json:"per_merged_item"`
}

// ReadComplexity adds the figures of complexity to the report, with those of
// the period of the same length before it.
func (r *Report) ReadComplexity(ctx context.Context, s *store.Store) error {
	read := func(since, until time.Time) (Report, error) { return Read(ctx, s, since, until, r.Repo) }
	return r.addComplexity(read, activeItems(ctx, s))
}

// ReadComplexity adds the figures of complexity of both periods.
func (c *Comparison) ReadComplexity(ctx context.Context, s *store.Store) error {
	return c.addComplexity(activeItems(ctx, s))
}

// activeSince lists the items that were active in a period.
type activeSince func(since, until time.Time) ([]store.ActiveItem, error)

func activeItems(ctx context.Context, s *store.Store) activeSince {
	return func(since, until time.Time) ([]store.ActiveItem, error) { return s.ActiveItems(ctx, since, until) }
}

// addComplexity is ReadComplexity with the report of the period before from
// read.
func (r *Report) addComplexity(read func(since, until time.Time) (Report, error), active activeSince) error {
	before, err := read(r.Since.Add(-r.Until.Sub(r.Since)), r.Since)
	if err != nil {
		return err
	}
	r.Complexity, err = complexityBeside(active, before, *r)
	return err
}

func (c *Comparison) addComplexity(active activeSince) error {
	var err error
	c.Complexity, err = complexityBeside(active, c.Before.report, c.After.report)
	return err
}

func complexityBeside(active activeSince, before, period Report) (*Complexity, error) {
	out := &Complexity{NotRecorded: notRecorded()}
	for _, side := range []struct {
		of   Report
		into *ComplexityFigures
	}{{before, &out.Before}, {period, &out.Period}} {
		recent, err := active(side.of.Until.Add(-usedWithin), side.of.Until)
		if err != nil {
			return nil, err
		}
		within, err := active(side.of.Since, side.of.Until)
		if err != nil {
			return nil, err
		}
		*side.into = complexityOf(side.of, flow.Builtin().All(), recent, within)
	}
	return out, nil
}

func notRecorded() []string {
	out := make([]string, 0, len(ReadOnlyCommands)+1)
	for _, command := range ReadOnlyCommands {
		out = append(out, "partition "+command)
	}
	return append(out, "pages of the web app")
}

// complexityOf counts the figures of a period from its report, the flows of the
// binary, the items of the 30 days before its end and those of the period. With
// a repository in the report, only its items show the use of a flow.
func complexityOf(r Report, flows []flow.Flow, recent, within []store.ActiveItem) ComplexityFigures {
	out := ComplexityFigures{
		Since: r.Since, Until: r.Until, Handovers: handoversPerItem(r),
		ReleaseSuccessRate: r.ReleaseFigures.SuccessRate,
		MedianLead:         r.Totals.MedianLead, ConflictsPerMerged: r.Totals.ConflictsPerMerged,
	}
	used := map[string]bool{}
	for _, i := range recent {
		if r.Repo == "" || strings.EqualFold(i.Repo, r.Repo) {
			used[i.Flow], used[versionName(i.Flow, i.FlowVersion)] = true, true
		}
	}
	names, kinds, versions := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var ordered []string
	for _, f := range flows {
		if flow.IsTask(f) {
			kinds[f.Name()] = true
		} else {
			names[f.Name()] = true
		}
		version := versionName(f.Name(), f.Version())
		versions[version] = true
		ordered = append(ordered, version)
	}
	out.Flows = use(slices.Sorted(maps.Keys(names)), used)
	out.TaskKinds = use(slices.Sorted(maps.Keys(kinds)), used)
	out.Versions = use(ordered, used)
	for _, i := range within {
		out.AllItems++
		if strings.EqualFold(i.Repo, OwnRepo) {
			out.OwnItems++
		}
	}
	return out
}

func versionName(name string, version int) string { return fmt.Sprintf("%s v%d", name, version) }

func use(parts []string, used map[string]bool) Use {
	out := Use{Of: len(parts), NotVisible: []string{}}
	for _, part := range parts {
		if used[part] {
			out.Used++
		} else {
			out.NotVisible = append(out.NotVisible, part)
		}
	}
	return out
}

// handoversPerItem counts the handovers of the period by code, the most
// frequent first.
func handoversPerItem(r Report) []CodePerItem {
	merged := r.Totals.Merged + r.Totals.MergedByHand
	out := []CodePerItem{}
	for _, c := range r.Rates.HandoverCodes {
		k := CodePerItem{Code: c.Code, Count: c.Count}
		if merged > 0 {
			per := float64(c.Count) / float64(merged)
			k.PerItem = &per
		}
		out = append(out, k)
	}
	return out
}

// markdown writes the section; it is nothing when the figures were not read.
func (c *Complexity) markdown(b *strings.Builder) {
	if c == nil {
		return
	}
	before, period := c.Before, c.Period
	fmt.Fprintf(b, "\n### Complexity\n\nThe period before: %s to %s UTC\n\n| Figure | Before | Period |\n| :-- | --: | --: |\n",
		stamp(before.Since), stamp(before.Until))
	row := func(name string, of func(ComplexityFigures) string) {
		fmt.Fprintf(b, "| %s | %s | %s |\n", name, of(before), of(period))
	}
	share := func(n, of int) string {
		if of == 0 {
			return unknown
		}
		return fmt.Sprintf("%.0f%% (%d of %d)", 100*float64(n)/float64(of), n, of)
	}
	row("Flows with an item in 30 days", func(f ComplexityFigures) string { return share(f.Flows.Used, f.Flows.Of) })
	row("Task kinds with an item in 30 days", func(f ComplexityFigures) string { return share(f.TaskKinds.Used, f.TaskKinds.Of) })
	row("Flow versions with an item in 30 days", func(f ComplexityFigures) string { return share(f.Versions.Used, f.Versions.Of) })
	row("Items of the repository of partition among all", func(f ComplexityFigures) string { return share(f.OwnItems, f.AllItems) })
	row("Release success rate", func(f ComplexityFigures) string { return known(f.ReleaseSuccessRate, percentText) })
	row("Median time from accepted to merged", func(f ComplexityFigures) string {
		return known(f.MedianLead, func(s *Seconds) string { return length(*s) })
	})
	row("Conflicts per merged item", func(f ComplexityFigures) string { return ratio(f.ConflictsPerMerged) })
	codes := map[string]bool{}
	for _, k := range slices.Concat(before.Handovers, period.Handovers) {
		codes[k.Code] = true
	}
	for _, code := range slices.Sorted(maps.Keys(codes)) {
		row("Handovers "+cell(code)+" per merged item", func(f ComplexityFigures) string {
			i := slices.IndexFunc(f.Handovers, func(k CodePerItem) bool { return k.Code == code })
			if i < 0 {
				return "0"
			}
			return fmt.Sprintf("%s (%d)", ratio(f.Handovers[i].PerItem), f.Handovers[i].Count)
		})
	}
	b.WriteString("\n")
	for _, side := range []struct {
		name string
		of   ComplexityFigures
	}{{"before", before}, {"in the period", period}} {
		parts := slices.Concat(
			prefixed("flow ", side.of.Flows.NotVisible),
			prefixed("task kind ", side.of.TaskKinds.NotVisible),
			prefixed("version ", side.of.Versions.NotVisible))
		if len(parts) > 0 {
			fmt.Fprintf(b, "- Use not visible %s: %s\n", side.name, strings.Join(parts, ", "))
		}
	}
	fmt.Fprintf(b, "- Use not visible in any period, as no event records it: %s\n", strings.Join(c.NotRecorded, ", "))
}

func prefixed(prefix string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, prefix+name)
	}
	return out
}
