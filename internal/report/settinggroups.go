package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The values of a group by a setting that are not those the setting was given.
const (
	// byDefault is that of a key the policy of an item does not set.
	byDefault = "default"
	leanOn    = "on"
	leanOff   = "off"
	leanMixed = "mixed"
)

// Settings are the names of the settings the figures can be grouped by, as
// partition settings names them: those an item or a session records.
func Settings() []string {
	seen := map[string]bool{}
	for _, f := range flow.Builtin().All() {
		if flow.IsTask(f) {
			continue
		}
		for _, role := range f.Roles() {
			seen[role] = true
		}
	}
	out := config.FlowLimitKeys()
	for _, role := range slices.Sorted(maps.Keys(seen)) {
		out = append(out, config.TierKey(role))
	}
	return append(out, protocol.SettingLeanSessions)
}

// IsSetting says whether the figures can be grouped by the setting.
func IsSetting(name string) bool { return slices.Contains(Settings(), name) }

// SettingItems are the figures of the items for which a setting had one value,
// worked out as those of a flow version.
type SettingItems struct {
	Value               string   `json:"value"`
	Items               int      `json:"items"`
	Merged              int      `json:"merged_items"`
	ReviewRoundsPerItem *float64 `json:"review_rounds_per_item"`
	HandoverRate        *float64 `json:"handover_rate"`
	CostPerItemUSD      *float64 `json:"cost_usd_per_merged_item"`
	CostSessions        Coverage `json:"cost_per_merged_item_coverage"`
	// SaysLittle marks a group with fewer than 10 merged items.
	SaysLittle bool `json:"says_little"`
}

// SettingSessions are the ended sessions of one role for which a setting had
// one value. Each mean is of the sessions the figure is known for, nil when it
// is known for none.
type SettingSessions struct {
	Value            string   `json:"value"`
	Role             string   `json:"role"`
	Sessions         int      `json:"sessions"`
	CostUSD          *float64 `json:"mean_cost_usd"`
	InputTokens      *float64 `json:"mean_input_tokens"`
	OutputTokens     *float64 `json:"mean_output_tokens"`
	CacheReadTokens  *float64 `json:"mean_cache_read_tokens"`
	CacheWriteTokens *float64 `json:"mean_cache_write_tokens"`
	StartTokens      *float64 `json:"mean_start_tokens"`

	WithoutCost             int `json:"sessions_without_cost"`
	WithoutInputTokens      int `json:"sessions_without_input_tokens"`
	WithoutOutputTokens     int `json:"sessions_without_output_tokens"`
	WithoutCacheReadTokens  int `json:"sessions_without_cache_read_tokens"`
	WithoutCacheWriteTokens int `json:"sessions_without_cache_write_tokens"`
	WithoutStartTokens      int `json:"sessions_without_start_tokens"`
}

// policyValue is the value a stored policy has for a key of a flow. The policy
// names its limits as the setting of a flow does.
func policyValue(policy json.RawMessage, key string) string {
	var limits protocol.FlowLimits
	if len(policy) == 0 || json.Unmarshal(policy, &limits) != nil {
		return unknown
	}
	return cmp.Or(config.LimitValues(limits)[key], byDefault)
}

// leanValue is the value of lean_sessions of a session.
func leanValue(s store.SessionRecord) string {
	switch {
	case s.Usage == nil:
		return unknown
	case s.Usage.LeanSessions:
		return leanOn
	}
	return leanOff
}

// settingValues are the values of a setting, for an item and for a session.
func (r Report) settingValues(name string) (item func(store.ItemRef) string, session func(itemSession) string) {
	ref := func(s itemSession) store.ItemRef { return store.ItemRef{Repo: s.Item.Repo, Number: s.Item.Number} }
	if name != protocol.SettingLeanSessions {
		item = func(i store.ItemRef) string { return policyValue(r.grouped.flows[i].Policy, name) }
		return item, func(s itemSession) string { return item(ref(s)) }
	}
	// A session that reported no usage says nothing about its item.
	had := map[store.ItemRef]string{}
	for _, s := range r.grouped.sessions {
		v, before := leanValue(s.SessionRecord), had[ref(s)]
		switch {
		case v == unknown:
		case before == "":
			had[ref(s)] = v
		case before != v:
			had[ref(s)] = leanMixed
		}
	}
	item = func(i store.ItemRef) string { return cmp.Or(had[i], unknown) }
	return item, func(s itemSession) string { return leanValue(s.SessionRecord) }
}

// sessionUsage is what a session used of all its models together.
func sessionUsage(s store.SessionRecord) protocol.ModelUsage {
	models := used(s)
	names := slices.Sorted(maps.Keys(models))
	total := models[names[0]]
	for _, name := range names[1:] {
		total = addUsage(total, models[name])
	}
	// The cost of the session is known also when that of a model is not.
	if s.Usage != nil && s.Usage.CostUSD != nil {
		total.CostUSD = s.Usage.CostUSD
	}
	return total
}

// byValue orders the values of a setting: numbers by their size.
func byValue(a, b string) int {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	if errA == nil && errB == nil {
		return cmp.Compare(x, y)
	}
	return cmp.Compare(a, b)
}

// settingGroups are the figures of the items and sessions by the value of a
// setting.
func (r Report) settingGroups(name string) ([]SettingItems, []SettingSessions) {
	itemValue, sessionValue := r.settingValues(name)

	sums := itemSums(r, itemValue)
	items := []SettingItems{}
	for _, value := range slices.SortedFunc(maps.Keys(sums), byValue) {
		s := sums[value]
		f := s.figures()
		items = append(items, SettingItems{Value: value, Items: s.items, Merged: s.merged,
			ReviewRoundsPerItem: f.ReviewRoundsPerItem, HandoverRate: f.HandoverRate,
			CostPerItemUSD: f.CostPerItemUSD, CostSessions: s.coverage(), SaysLittle: s.merged < fewMerged})
	}

	type key struct{ value, role string }
	roles := map[key]*ModelGroup{}
	count := map[key]int{}
	starts := map[key][]int64{}
	for _, s := range r.grouped.sessions {
		k := key{sessionValue(s), s.Role}
		if roles[k] == nil {
			roles[k] = &ModelGroup{}
		}
		roles[k].add(sessionUsage(s.SessionRecord))
		count[k]++
		if s.Usage != nil && s.Usage.StartTokens != nil {
			starts[k] = append(starts[k], *s.Usage.StartTokens)
		}
	}
	sessions := []SettingSessions{}
	for _, k := range slices.SortedFunc(maps.Keys(roles), func(a, b key) int {
		return cmp.Or(byValue(a.value, b.value), cmp.Compare(a.role, b.role))
	}) {
		g, n := roles[k], count[k]
		sessions = append(sessions, SettingSessions{Value: k.value, Role: k.role, Sessions: n,
			CostUSD:          mean(g.CostUSD, n-g.WithoutCost),
			InputTokens:      mean(g.InputTokens, n-g.WithoutInputTokens),
			OutputTokens:     mean(g.OutputTokens, n-g.WithoutOutputTokens),
			CacheReadTokens:  mean(g.CacheReadTokens, n-g.WithoutCacheReadTokens),
			CacheWriteTokens: mean(g.CacheWriteTokens, n-g.WithoutCacheWriteTokens),
			WithoutCost:      g.WithoutCost, WithoutInputTokens: g.WithoutInputTokens,
			WithoutOutputTokens: g.WithoutOutputTokens, WithoutCacheReadTokens: g.WithoutCacheReadTokens,
			WithoutCacheWriteTokens: g.WithoutCacheWriteTokens,
			StartTokens:             meanOf(starts[k]), WithoutStartTokens: n - len(starts[k]),
		})
	}
	return items, sessions
}

// mean is a sum by the number of sessions it is of, nil without a sum.
func mean[T int64 | float64](sum *T, of int) *float64 {
	if sum == nil {
		return nil
	}
	return share(float64(*sum), of)
}

// meanOf is the mean of the values, nil without one.
func meanOf(values []int64) *float64 {
	var sum int64
	for _, v := range values {
		sum += v
	}
	return mean(&sum, len(values))
}

// settingMarkdown writes the tables of the groups by a setting.
func (g *Groups) settingMarkdown(b *strings.Builder) {
	money := func(f *float64) string { return fmt.Sprintf("$%.2f", *f) }
	number := func(f *float64) string { return fmt.Sprintf("%.0f", *f) }
	fmt.Fprintf(b, "\n### By setting `%s`\n\nThe groups can differ in their work too, and not only in the setting, "+
		"so a difference can be chance.\n\n| Value | Items | Merged items | Review rounds per item | Handover rate | "+
		"Cost per merged item |\n| :-- | --: | --: | --: | --: | --: |\n", g.By)
	var little []string
	for _, i := range g.Items {
		fmt.Fprintf(b, "| %s | %d | %d | %s | %s | %s (known for %d of %d sessions) |\n",
			cell(i.Value), i.Items, i.Merged, known(i.ReviewRoundsPerItem, func(f *float64) string { return ratio(f) }),
			known(i.HandoverRate, func(f *float64) string { return percent(f) }), known(i.CostPerItemUSD, money),
			i.CostSessions.Known, i.CostSessions.Sessions)
		if i.SaysLittle {
			little = append(little, cell(i.Value))
		}
	}
	if len(little) > 0 {
		fmt.Fprintf(b, "\nWith fewer than %d merged items, the figures of these groups say little: %s.\n",
			fewMerged, strings.Join(little, ", "))
	}
	b.WriteString("\nMeans of the ended sessions of issues that started in the period.\n\n" +
		"| Value | Role | Sessions | Cost | Input tokens | Output tokens | Cache read | Cache write | Start tokens |\n" +
		"| :-- | :-- | --: | --: | --: | --: | --: | --: | --: |\n")
	for _, s := range g.Sessions {
		fmt.Fprintf(b, "| %s | %s | %d | %s | %s | %s | %s | %s | %s |\n", cell(s.Value), cell(s.Role), s.Sessions,
			covered(known(s.CostUSD, money), s.WithoutCost),
			covered(known(s.InputTokens, number), s.WithoutInputTokens),
			covered(known(s.OutputTokens, number), s.WithoutOutputTokens),
			covered(known(s.CacheReadTokens, number), s.WithoutCacheReadTokens),
			covered(known(s.CacheWriteTokens, number), s.WithoutCacheWriteTokens),
			covered(known(s.StartTokens, number), s.WithoutStartTokens))
	}
}
