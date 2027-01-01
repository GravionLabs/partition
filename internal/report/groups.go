package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// What the figures can be grouped by.
const (
	ByFlow  = "flow"
	ByModel = "model"
)

// FlowFigures are those of one flow version, or the differences of two of
// them. A figure that is not known is nil, never zero.
type FlowFigures struct {
	// Items are those of the group that were in work in the period, without the
	// ones merged before it.
	Items  *int `json:"items"`
	Merged *int `json:"merged_items"`
	// ReviewRoundsPerItem is the review rounds in the period per item,
	// HandoverRate the share of the items handed over in it.
	ReviewRoundsPerItem *float64 `json:"review_rounds_per_item"`
	HandoverRate        *float64 `json:"handover_rate"`
	// Faults are those of the items merged in the period, also of a merge taken
	// back since, FaultsPerItem per such merge.
	Faults        *int     `json:"faults_after_merge"`
	FaultsPerItem *float64 `json:"faults_per_merged_item"`
	// CostPerItemUSD is that of the sessions of the merged items, as far as it
	// is known, per merged item.
	CostPerItemUSD *float64 `json:"cost_usd_per_merged_item"`
}

// FlowGroup are the figures of the items on one flow version. An item of which
// no flow is stored is of the flow "unknown", version 0.
type FlowGroup struct {
	Flow    string `json:"flow"`
	Version int    `json:"version"`
	FlowFigures
	// CostSessions says for how many sessions of the merged items the cost is
	// known.
	CostSessions Coverage `json:"cost_per_merged_item_coverage"`
}

// ModelFigures are those of the sessions of one role with one model, or the
// differences of two of them. A figure that is not known is nil, never zero; a
// sum is that of the sessions it is known for.
type ModelFigures struct {
	Sessions         *int     `json:"sessions"`
	CostUSD          *float64 `json:"cost_usd"`
	InputTokens      *int64   `json:"input_tokens"`
	OutputTokens     *int64   `json:"output_tokens"`
	CacheReadTokens  *int64   `json:"cache_read_tokens"`
	CacheWriteTokens *int64   `json:"cache_write_tokens"`
	// Duration is that of the whole sessions, also of one with another model.
	Duration *Seconds `json:"duration_seconds"`
	// FirstRoundShare is, for reviews, the share of the first reviews of an item
	// that approved it.
	FirstRoundShare *float64 `json:"first_round_approval_share"`
}

// ModelGroup are the figures of the ended sessions of one role with one model.
// A session that used two models counts for each with its own tokens and cost;
// one that reported no model is of the model "unknown".
type ModelGroup struct {
	Role  string `json:"role"`
	Model string `json:"model"`
	// Tiers are those of the jobs of the sessions.
	Tiers []string `json:"tiers"`
	ModelFigures
	// The sessions that are missing in a sum, for the tokens by their kind: a
	// session can know one count and not another.
	WithoutCost             int `json:"sessions_without_cost"`
	WithoutInputTokens      int `json:"sessions_without_input_tokens"`
	WithoutOutputTokens     int `json:"sessions_without_output_tokens"`
	WithoutCacheReadTokens  int `json:"sessions_without_cache_read_tokens"`
	WithoutCacheWriteTokens int `json:"sessions_without_cache_write_tokens"`
	WithoutDuration         int `json:"sessions_without_duration"`
	// FirstRounds are the reviews that were the first of their item to give a
	// verdict, FirstApproved those of them that approved; only for reviews.
	FirstRounds   *int `json:"first_round_reviews,omitempty"`
	FirstApproved *int `json:"first_round_approvals,omitempty"`
}

// Groups are the figures of a period by flow version, by role and model, or by
// the value of a setting. The lists of the others are absent.
type Groups struct {
	By     string       `json:"by"`
	Flows  []FlowGroup  `json:"flows,omitzero"`
	Models []ModelGroup `json:"models,omitzero"`
	// Items and Sessions are the groups by a setting.
	Items    []SettingItems    `json:"items,omitzero"`
	Sessions []SettingSessions `json:"sessions,omitzero"`
}

// FlowDifference is After less Before of one flow version.
type FlowDifference struct {
	Flow    string `json:"flow"`
	Version int    `json:"version"`
	FlowFigures
}

// ModelDifference is After less Before of one role and model.
type ModelDifference struct {
	Role  string `json:"role"`
	Model string `json:"model"`
	ModelFigures
}

// GroupDifferences are the differences of the groups of either period.
type GroupDifferences struct {
	By     string            `json:"by"`
	Flows  []FlowDifference  `json:"flows,omitzero"`
	Models []ModelDifference `json:"models,omitzero"`
}

// itemSession is an ended session of an issue that started in the period.
type itemSession struct {
	store.SessionRecord
	// firstRound says that the session gave the first verdict of its item,
	// approved that the verdict approved.
	firstRound, approved bool
}

// grouped is what the groups of a report are made of.
type grouped struct {
	sessions []itemSession
	flows    map[store.ItemRef]store.ItemFlow
}

// groupData takes what the groups are made of out of the records.
func groupData(records store.Records, period span) (grouped, error) {
	out := grouped{flows: records.Flows}
	// first holds, by lease, whether the first verdict of an item approved.
	first := map[int64]bool{}
	reviewed := map[store.ItemRef]bool{}
	for _, ev := range records.Reviews {
		if ev.Type != store.EventJobResult || ev.Role != flow.RoleReview || reviewed[*ev.Item] {
			continue
		}
		var p struct {
			Lease  int64           `json:"lease"`
			Result json.RawMessage `json:"result"`
		}
		var result struct {
			Verdict *string `json:"verdict"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return out, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if err := json.Unmarshal(p.Result, &result); err != nil {
			return out, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if result.Verdict != nil {
			reviewed[*ev.Item] = true
			first[p.Lease] = *result.Verdict == "approve"
		}
	}
	for _, s := range records.Sessions {
		s = asOf(s, period.to)
		// A live session has not reported what it used.
		if s.Item.Kind != store.KindIssue || s.LeasedAt.Before(period.from) || s.ReleasedAt == nil {
			continue
		}
		approved, isFirst := first[s.Lease]
		out.sessions = append(out.sessions, itemSession{SessionRecord: s, firstRound: isFirst, approved: approved})
	}
	return out, nil
}

// GroupBy adds the figures by flow version, with ByFlow, by role and model,
// with ByModel, or by the value of a setting of Settings.
func (r *Report) GroupBy(by string) {
	g := Groups{By: by}
	switch by {
	case ByFlow:
		g.Flows = r.flowGroups()
	case ByModel:
		g.Models = modelGroups(r.grouped.sessions)
	default:
		g.Items, g.Sessions = r.settingGroups(by)
	}
	r.Groups = &g
}

// itemSum are the sums of a group of items.
type itemSum struct {
	items, merged, rounds, handedOver, faults, merges int
	cost                                              Cost
}

// coverage says for how many sessions of the merged items the cost is known.
func (s *itemSum) coverage() Coverage {
	return Coverage{Known: s.cost.known, Sessions: s.cost.known + s.cost.Unknown}
}

// figures are those of the sums.
func (s *itemSum) figures() FlowFigures {
	f := FlowFigures{
		Items: &s.items, Merged: &s.merged, Faults: &s.faults,
		ReviewRoundsPerItem: share(float64(s.rounds), s.items), HandoverRate: share(float64(s.handedOver), s.items),
		FaultsPerItem: share(float64(s.faults), s.merges),
	}
	if s.cost.USD != nil {
		f.CostPerItemUSD = share(*s.cost.USD, s.merged)
	}
	return f
}

// itemSums sums the items in work in the period by the group of each.
func itemSums[K comparable](r Report, group func(store.ItemRef) K) map[K]*itemSum {
	faults := map[store.ItemRef]int{}
	for _, f := range r.Defects.List {
		faults[store.ItemRef{Repo: f.Repo, Number: f.Item}]++
	}
	sums := map[K]*itemSum{}
	for _, i := range r.Items {
		if !i.inWork() {
			continue
		}
		merged := i.Outcome == Merged || i.Outcome == MergedByHand
		ref := store.ItemRef{Repo: i.Repo, Number: i.Number}
		k := group(ref)
		s := sums[k]
		if s == nil {
			s = &itemSum{}
			sums[k] = s
		}
		s.items++
		s.rounds += i.ReviewRounds
		if i.handovers > 0 {
			s.handedOver++
		}
		s.faults += faults[ref]
		if merged {
			s.merged++
			s.cost.merge(i.Cost)
		}
		// As the faults of all items: a merge taken back was still a merge.
		if merged || i.Outcome == Reverted && i.MergedAt != nil && !i.MergedAt.Before(r.Since) {
			s.merges++
		}
	}
	return sums
}

func (r Report) flowGroups() []FlowGroup {
	type key struct {
		name    string
		version int
	}
	sums := itemSums(r, func(ref store.ItemRef) key {
		if f, ok := r.grouped.flows[ref]; ok {
			return key{f.Name, f.Version}
		}
		return key{name: unknown}
	})
	out := []FlowGroup{}
	for _, k := range slices.SortedFunc(maps.Keys(sums), func(a, b key) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.version, b.version))
	}) {
		s := sums[k]
		out = append(out, FlowGroup{Flow: k.name, Version: k.version, FlowFigures: s.figures(), CostSessions: s.coverage()})
	}
	return out
}

// share is n of each of the of, nil when there is none.
func share(n float64, of int) *float64 {
	if of == 0 {
		return nil
	}
	n /= float64(of)
	return &n
}

// plus adds a value to a sum; it says whether the value is known.
func plus[T int64 | float64 | Seconds](sum **T, v *T) bool {
	if v == nil {
		return false
	}
	total := *v
	if *sum != nil {
		total += **sum
	}
	*sum = &total
	return true
}

// used is what a session used of each of its models.
func used(s store.SessionRecord) map[string]protocol.ModelUsage {
	out := map[string]protocol.ModelUsage{}
	if s.Usage == nil || len(s.Usage.Models) == 0 {
		u := protocol.ModelUsage{}
		if s.Usage != nil {
			u.CostUSD = s.Usage.CostUSD
		}
		out[unknown] = u
		return out
	}
	for _, m := range s.Usage.Models {
		name := cmp.Or(m.Model, unknown)
		if o, ok := out[name]; ok {
			m = addUsage(o, m)
		}
		out[name] = m
	}
	// The cost of a session with one model is that of the model.
	if len(out) == 1 {
		for name, m := range out {
			if m.CostUSD == nil {
				m.CostUSD = s.Usage.CostUSD
				out[name] = m
			}
		}
	}
	return out
}

// addUsage adds two parts of what a session used; with one of them unknown the
// sum is too. The model is that of the second.
func addUsage(a, b protocol.ModelUsage) protocol.ModelUsage {
	both := func(a, b *int64) *int64 {
		if a == nil || b == nil {
			return nil
		}
		n := *a + *b
		return &n
	}
	b.InputTokens, b.OutputTokens = both(a.InputTokens, b.InputTokens), both(a.OutputTokens, b.OutputTokens)
	b.CacheReadTokens = both(a.CacheReadTokens, b.CacheReadTokens)
	b.CacheWriteTokens = both(a.CacheWriteTokens, b.CacheWriteTokens)
	if a.CostUSD != nil && b.CostUSD != nil {
		sum := *a.CostUSD + *b.CostUSD
		b.CostUSD = &sum
	} else {
		b.CostUSD = nil
	}
	return b
}

// add counts one session with what it used: each figure is summed over the
// sessions it is known for, and the others are counted.
func (g *ModelGroup) add(u protocol.ModelUsage) {
	if !plus(&g.CostUSD, u.CostUSD) {
		g.WithoutCost++
	}
	// Each of the four is summed and counted by itself.
	if !plus(&g.InputTokens, u.InputTokens) {
		g.WithoutInputTokens++
	}
	if !plus(&g.OutputTokens, u.OutputTokens) {
		g.WithoutOutputTokens++
	}
	if !plus(&g.CacheReadTokens, u.CacheReadTokens) {
		g.WithoutCacheReadTokens++
	}
	if !plus(&g.CacheWriteTokens, u.CacheWriteTokens) {
		g.WithoutCacheWriteTokens++
	}
}

func modelGroups(sessions []itemSession) []ModelGroup {
	type key struct{ role, model string }
	type sum struct {
		ModelGroup
		sessions, first, approved int
		tiers                     map[string]bool
	}
	sums := map[key]*sum{}
	for _, s := range sessions {
		var duration *Seconds
		if s.Usage != nil && s.Usage.DurationMS != nil {
			d := Seconds(time.Duration(*s.Usage.DurationMS) * time.Millisecond)
			duration = &d
		}
		for model, u := range used(s.SessionRecord) {
			k := key{s.Role, model}
			g := sums[k]
			if g == nil {
				g = &sum{ModelGroup: ModelGroup{Role: k.role, Model: k.model, Tiers: []string{}}, tiers: map[string]bool{}}
				sums[k] = g
			}
			g.sessions++
			if s.Tier != "" {
				g.tiers[s.Tier] = true
			}
			g.add(u)
			if !plus(&g.Duration, duration) {
				g.WithoutDuration++
			}
			if s.firstRound {
				g.first++
				if s.approved {
					g.approved++
				}
			}
		}
	}
	out := []ModelGroup{}
	for _, k := range slices.SortedFunc(maps.Keys(sums), func(a, b key) int {
		return cmp.Or(cmp.Compare(a.role, b.role), cmp.Compare(a.model, b.model))
	}) {
		g := sums[k]
		g.Sessions = &g.sessions
		g.Tiers = append(g.Tiers, slices.Sorted(maps.Keys(g.tiers))...)
		if k.role == flow.RoleReview {
			g.FirstRounds, g.FirstApproved = &g.first, &g.approved
			g.FirstRoundShare = share(float64(g.approved), g.first)
		}
		out = append(out, g.ModelGroup)
	}
	return out
}

// GroupBy adds the groups of both periods and their differences. A group that
// is not in a known period has no items or sessions there.
func (c *Comparison) GroupBy(by string) {
	for _, s := range []*Side{&c.Before, &c.After} {
		// A period without data has no groups: they are not known.
		if s.Merged == nil {
			continue
		}
		s.report.GroupBy(by)
		s.Groups = s.report.Groups
	}
	d := &GroupDifferences{By: by}
	if by == ByFlow {
		d.Flows = []FlowDifference{}
		for _, p := range c.flowPairs() {
			a, b := p.after.FlowFigures, p.before.FlowFigures
			d.Flows = append(d.Flows, FlowDifference{Flow: p.flow, Version: p.version, FlowFigures: FlowFigures{
				Items: less(a.Items, b.Items), Merged: less(a.Merged, b.Merged),
				ReviewRoundsPerItem: less(a.ReviewRoundsPerItem, b.ReviewRoundsPerItem),
				HandoverRate:        less(a.HandoverRate, b.HandoverRate),
				Faults:              less(a.Faults, b.Faults), FaultsPerItem: less(a.FaultsPerItem, b.FaultsPerItem),
				CostPerItemUSD: less(a.CostPerItemUSD, b.CostPerItemUSD),
			}})
		}
	} else {
		d.Models = []ModelDifference{}
		for _, p := range c.modelPairs() {
			a, b := p.after.ModelFigures, p.before.ModelFigures
			d.Models = append(d.Models, ModelDifference{Role: p.role, Model: p.model, ModelFigures: ModelFigures{
				Sessions: less(a.Sessions, b.Sessions), CostUSD: less(a.CostUSD, b.CostUSD),
				InputTokens: less(a.InputTokens, b.InputTokens), OutputTokens: less(a.OutputTokens, b.OutputTokens),
				CacheReadTokens:  less(a.CacheReadTokens, b.CacheReadTokens),
				CacheWriteTokens: less(a.CacheWriteTokens, b.CacheWriteTokens),
				Duration:         less(a.Duration, b.Duration), FirstRoundShare: less(a.FirstRoundShare, b.FirstRoundShare),
			}})
		}
	}
	c.GroupDifferences = d
}

type flowPair struct {
	flow          string
	version       int
	before, after FlowGroup
}

// flowPairs puts the flow versions of both periods beside each other.
func (c Comparison) flowPairs() []flowPair {
	// absent are the figures of a group that is not in a period.
	absent := func(s Side) FlowGroup {
		if s.Groups == nil {
			return FlowGroup{}
		}
		return FlowGroup{FlowFigures: FlowFigures{Items: new(int), Merged: new(int), Faults: new(int)}}
	}
	var out []flowPair
	at := func(name string, version int) *flowPair {
		for i := range out {
			if out[i].flow == name && out[i].version == version {
				return &out[i]
			}
		}
		out = append(out, flowPair{flow: name, version: version, before: absent(c.Before), after: absent(c.After)})
		return &out[len(out)-1]
	}
	if g := c.Before.Groups; g != nil {
		for _, f := range g.Flows {
			at(f.Flow, f.Version).before = f
		}
	}
	if g := c.After.Groups; g != nil {
		for _, f := range g.Flows {
			at(f.Flow, f.Version).after = f
		}
	}
	slices.SortFunc(out, func(a, b flowPair) int {
		return cmp.Or(cmp.Compare(a.flow, b.flow), cmp.Compare(a.version, b.version))
	})
	return out
}

type modelPair struct {
	role, model   string
	before, after ModelGroup
}

// modelPairs puts the roles and models of both periods beside each other.
func (c Comparison) modelPairs() []modelPair {
	absent := func(s Side) ModelGroup {
		if s.Groups == nil {
			return ModelGroup{}
		}
		return ModelGroup{ModelFigures: ModelFigures{Sessions: new(int)}}
	}
	var out []modelPair
	at := func(role, model string) *modelPair {
		for i := range out {
			if out[i].role == role && out[i].model == model {
				return &out[i]
			}
		}
		out = append(out, modelPair{role: role, model: model, before: absent(c.Before), after: absent(c.After)})
		return &out[len(out)-1]
	}
	if g := c.Before.Groups; g != nil {
		for _, m := range g.Models {
			at(m.Role, m.Model).before = m
		}
	}
	if g := c.After.Groups; g != nil {
		for _, m := range g.Models {
			at(m.Role, m.Model).after = m
		}
	}
	slices.SortFunc(out, func(a, b modelPair) int {
		return cmp.Or(cmp.Compare(a.role, b.role), cmp.Compare(a.model, b.model))
	})
	return out
}

func percent(f *float64) string { return fmt.Sprintf("%.0f%%", *f*100) }

// covered is a sum of money or tokens with the sessions missing in it named.
func covered(value string, without int) string {
	if without == 0 {
		return value
	}
	return fmt.Sprintf("%s (%d unknown)", value, without)
}

// markdown writes the table of the groups.
func (g *Groups) markdown(b *strings.Builder) {
	if g == nil {
		return
	}
	money := func(f *float64) string { return fmt.Sprintf("$%.2f", *f) }
	of := func(format func(*float64) string, f *float64) string { return known(f, format) }
	if g.By != ByFlow && g.By != ByModel {
		g.settingMarkdown(b)
		return
	}
	if g.By == ByFlow {
		b.WriteString("\n### By flow version\n\n| Flow | Items | Merged items | Review rounds per item | Handover rate | " +
			"Faults after the merge | Faults per merged item | Cost per merged item |\n" +
			"| :-- | --: | --: | --: | --: | --: | --: | --: |\n")
		for _, f := range g.Flows {
			fmt.Fprintf(b, "| %s | %d | %d | %s | %s | %d | %s | %s (known for %d of %d sessions) |\n",
				flowName(f.Flow, f.Version), *f.Items, *f.Merged, ratio(f.ReviewRoundsPerItem), of(percent, f.HandoverRate),
				*f.Faults, ratio(f.FaultsPerItem), of(money, f.CostPerItemUSD), f.CostSessions.Known, f.CostSessions.Sessions)
		}
		return
	}
	b.WriteString("\n### By role and model\n\nEnded sessions of issues that started in the period.\n\n" +
		"| Role | Model | Tier | Sessions | Cost | Input tokens | Output tokens | Cache read | Cache write | Duration | " +
		"Approved at the first round |\n| :-- | :-- | :-- | --: | --: | --: | --: | --: | --: | --: | --: |\n")
	count := func(n *int64) string { return fmt.Sprint(*n) }
	for _, m := range g.Models {
		first := "-"
		if m.FirstRounds != nil && *m.FirstRounds > 0 {
			first = fmt.Sprintf("%s (%d of %d)", percent(m.FirstRoundShare), *m.FirstApproved, *m.FirstRounds)
		}
		fmt.Fprintf(b, "| %s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s |\n",
			cell(m.Role), cell(m.Model), cell(strings.Join(m.Tiers, ", ")), *m.Sessions,
			covered(of(money, m.CostUSD), m.WithoutCost),
			covered(known(m.InputTokens, count), m.WithoutInputTokens),
			covered(known(m.OutputTokens, count), m.WithoutOutputTokens),
			covered(known(m.CacheReadTokens, count), m.WithoutCacheReadTokens),
			covered(known(m.CacheWriteTokens, count), m.WithoutCacheWriteTokens),
			covered(known(m.Duration, func(s *Seconds) string { return length(*s) }), m.WithoutDuration), first)
	}
}

func flowName(name string, version int) string {
	if version == 0 {
		return cell(name)
	}
	return fmt.Sprintf("%s v%d", cell(name), version)
}

// groupsMarkdown writes the groups of both periods beside each other.
func (c Comparison) groupsMarkdown(b *strings.Builder) {
	c.groupsBeside(b, "Before", "After", "Ended sessions of issues that started in the period.")
}

// groupsBeside writes the groups of both sides, under the names of the sides;
// sessions says which sessions the figures by model are of.
func (c Comparison) groupsBeside(b *strings.Builder, first, second, sessions string) {
	d := c.GroupDifferences
	if d == nil {
		return
	}
	row := func(group, name, before, after, difference string) {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s |\n", group, name, before, after, difference)
	}
	count := func(group, name string, before, after, difference *int) {
		format := func(n *int) string { return fmt.Sprint(*n) }
		row(group, name, known(before, format), known(after, format), signed(difference, format))
	}
	tokens := func(group, name string, before, after, difference *int64, x, y int) {
		format := func(n *int64) string { return fmt.Sprint(*n) }
		row(group, name, covered(known(before, format), x), covered(known(after, format), y), signed(difference, format))
	}
	mean := func(group, name string, before, after, difference *float64, format func(*float64) string) {
		row(group, name, known(before, format), known(after, format), signed(difference, format))
	}
	number := func(f *float64) string { return fmt.Sprintf("%.2f", *f) }
	money := func(f *float64) string { return fmt.Sprintf("$%.2f", *f) }
	points := func(f *float64) string { return percent(f) }

	if d.By == ByFlow {
		fmt.Fprintf(b, "\n### By flow version\n\n| Flow | Figure | %s | %s | Difference |\n| :-- | :-- | --: | --: | --: |\n", first, second)
		for i, p := range c.flowPairs() {
			g, x, y, z := flowName(p.flow, p.version), p.before, p.after, d.Flows[i]
			count(g, "Items", x.Items, y.Items, z.Items)
			count(g, "Merged items", x.Merged, y.Merged, z.Merged)
			mean(g, "Review rounds per item", x.ReviewRoundsPerItem, y.ReviewRoundsPerItem, z.ReviewRoundsPerItem, number)
			mean(g, "Handover rate", x.HandoverRate, y.HandoverRate, z.HandoverRate, points)
			count(g, "Faults after the merge", x.Faults, y.Faults, z.Faults)
			mean(g, "Faults per merged item", x.FaultsPerItem, y.FaultsPerItem, z.FaultsPerItem, number)
			of := func(s Side, g FlowGroup) string {
				if s.Groups == nil {
					return unknown
				}
				return fmt.Sprintf("%s (known for %d of %d sessions)",
					known(g.CostPerItemUSD, money), g.CostSessions.Known, g.CostSessions.Sessions)
			}
			row(g, "Cost per merged item", of(c.Before, x), of(c.After, y), signed(z.CostPerItemUSD, money))
		}
		return
	}
	fmt.Fprintf(b, "\n### By role and model\n\n%s\n\n| Role and model | Figure | %s | %s | Difference |\n| :-- | :-- | --: | --: | --: |\n",
		sessions, first, second)
	for i, p := range c.modelPairs() {
		x, y, z := p.before, p.after, d.Models[i]
		g := cell(p.role) + ", " + cell(p.model)
		row(g, "Tier", cell(strings.Join(x.Tiers, ", ")), cell(strings.Join(y.Tiers, ", ")), "")
		count(g, "Sessions", x.Sessions, y.Sessions, z.Sessions)
		row(g, "Cost", covered(known(x.CostUSD, money), x.WithoutCost), covered(known(y.CostUSD, money), y.WithoutCost),
			signed(z.CostUSD, money))
		tokens(g, "Input tokens", x.InputTokens, y.InputTokens, z.InputTokens, x.WithoutInputTokens, y.WithoutInputTokens)
		tokens(g, "Output tokens", x.OutputTokens, y.OutputTokens, z.OutputTokens, x.WithoutOutputTokens, y.WithoutOutputTokens)
		tokens(g, "Cache read tokens", x.CacheReadTokens, y.CacheReadTokens, z.CacheReadTokens, x.WithoutCacheReadTokens, y.WithoutCacheReadTokens)
		tokens(g, "Cache write tokens", x.CacheWriteTokens, y.CacheWriteTokens, z.CacheWriteTokens, x.WithoutCacheWriteTokens, y.WithoutCacheWriteTokens)
		duration := func(s *Seconds) string { return length(*s) }
		row(g, "Duration", covered(known(x.Duration, duration), x.WithoutDuration),
			covered(known(y.Duration, duration), y.WithoutDuration), signed(z.Duration, duration))
		if p.role == flow.RoleReview {
			mean(g, "Approved at the first round", x.FirstRoundShare, y.FirstRoundShare, z.FirstRoundShare, points)
		}
	}
}
