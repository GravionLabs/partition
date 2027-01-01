package report

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// accepted stores the policy an item was accepted with.
func (w *world) accepted(item store.ItemRef, policy string) {
	w.t.Helper()
	w.put(store.Item{Ref: item, FlowName: "default", FlowVersion: 1, Step: flow.StepNew, Policy: json.RawMessage(policy)})
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func valuesOf(items []SettingItems) map[string]int {
	out := map[string]int{}
	for _, i := range items {
		out[i.Value] = i.Items
	}
	return out
}

// The value is that of the stored policy of an item, whatever the setting is
// now: items accepted before and after a change stay apart.
func TestItemsByTheValueOfAFlowKey(t *testing.T) {
	w := newWorld(t)
	w.accepted(ref(1), `{"budget":5}`)
	w.accepted(ref(2), `{"budget":5,"repeat_review":"changes","roles":{"review":{"tier":"strong"}}}`)
	w.accepted(ref(3), `{"budget":5,"roles":{"review":{"harness":"x"}}}`)
	for n := range 4 {
		w.accept(n*3, ref(n+1))
		w.used(n*3+2, w.start(n*3+1, ref(n+1), flow.RoleImplement), `{}`, nil)
	}
	for name, want := range map[string]map[string]int{
		"repeat_review":     {"changes": 1, byDefault: 2, unknown: 1},
		"roles.review.tier": {"strong": 1, byDefault: 2, unknown: 1},
		"budget":            {"5": 3, unknown: 1},
	} {
		r := w.report(0, 60, "")
		r.GroupBy(name)
		if got := valuesOf(r.Groups.Items); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
		// A session has the value of its item.
		sessions := map[string]int{}
		for _, s := range r.Groups.Sessions {
			sessions[s.Value] += s.Sessions
		}
		if !reflect.DeepEqual(sessions, want) {
			t.Errorf("%s: sessions %v, want %v", name, sessions, want)
		}
	}
}

func TestByLeanSessions(t *testing.T) {
	w := newWorld(t)
	usage := func(lean bool) *protocol.Usage { return &protocol.Usage{LeanSessions: lean} }
	minute := 0
	item := func(n int, usages ...*protocol.Usage) {
		w.accept(minute, ref(n))
		for _, u := range usages {
			minute++
			job := w.start(minute, ref(n), flow.RoleImplement)
			minute++
			w.used(minute, job, `{}`, u)
		}
		minute++
	}
	item(1, usage(true), nil)
	item(2, usage(false))
	item(3, usage(true), usage(false))
	item(4, nil)

	r := w.report(0, 60, "")
	r.GroupBy(protocol.SettingLeanSessions)
	want := map[string]int{leanOn: 1, leanOff: 1, leanMixed: 1, unknown: 1}
	if got := valuesOf(r.Groups.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items %v, want %v", got, want)
	}
	var got []string
	for _, s := range r.Groups.Sessions {
		got = append(got, s.Value+" "+s.Role+strings.Repeat("*", s.Sessions))
	}
	if rows := []string{"off implement**", "on implement**", "unknown implement**"}; !slices.Equal(got, rows) {
		t.Errorf("sessions %v, want %v", got, rows)
	}
}

// The figures of the items are those of --by flow, and a group with few merged
// items says so.
func TestTheFiguresOfASettingGroup(t *testing.T) {
	w := newWorld(t)
	groupedItems(w)
	r := w.report(0, 60, "")
	r.GroupBy(ByFlow)
	flows := r.Groups.Flows
	r.GroupBy("repeat_review")
	// The items of groupedItems have no stored policy.
	if len(flows) != 2 || len(r.Groups.Items) != 1 || r.Groups.Flows != nil {
		t.Fatalf("groups %s", jsonOf(t, r.Groups))
	}
	got := r.Groups.Items[0]
	want := SettingItems{Value: unknown, Items: 3, Merged: 2, ReviewRoundsPerItem: ptr(1.0), HandoverRate: ptr(1.0 / 3),
		CostPerItemUSD: ptr(2.75), CostSessions: Coverage{Known: 4, Sessions: 5}, SaysLittle: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("items %s", jsonOf(t, got))
	}
	md := markdownOf(t, r)
	for _, row := range []string{
		"### By setting `repeat_review`",
		"| unknown | 3 | 2 | 1.00 | 33% | $2.75 (known for 4 of 5 sessions) |",
		"the figures of these groups say little: unknown.",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
	data := jsonOf(t, r.Groups)
	for _, part := range []string{`"by":"repeat_review"`, `"says_little":true`} {
		if !strings.Contains(data, part) {
			t.Errorf("no %s in %s", part, data)
		}
	}
}

func TestAGroupWithTenMergedItemsSaysEnough(t *testing.T) {
	w := newWorld(t)
	w.merges(1, 100, fewMerged, 0)
	r := w.report(0, 600, "")
	r.GroupBy("budget")
	if len(r.Groups.Items) != 1 || r.Groups.Items[0].SaysLittle || strings.Contains(markdownOf(t, r), "say little: unknown") {
		t.Errorf("groups %s", jsonOf(t, r.Groups))
	}
}

// Each mean is over the sessions the figure is known for; the models of one
// session are added up.
func TestTheSessionsOfASettingGroup(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.used(2, w.start(1, ref(1), flow.RoleImplement), `{}`, &protocol.Usage{CostUSD: ptr(3.0), StartTokens: ptr(int64(40)),
		Models: []protocol.ModelUsage{model("opus", 200, 2), model("haiku", 50, 1)}})
	w.used(4, w.start(3, ref(1), flow.RoleImplement), `{}`, &protocol.Usage{CostUSD: ptr(1.0), StartTokens: ptr(int64(10)),
		Models: []protocol.ModelUsage{model("opus", 50, 1)}})
	w.used(6, w.start(5, ref(1), flow.RoleImplement), `{}`, nil)
	w.used(8, w.start(7, ref(1), flow.RoleFix), `{}`, nil)

	r := w.report(0, 60, "")
	r.GroupBy("budget")
	want := []SettingSessions{
		{Value: unknown, Role: flow.RoleFix, Sessions: 1, WithoutCost: 1, WithoutInputTokens: 1,
			WithoutOutputTokens: 1, WithoutCacheReadTokens: 1, WithoutCacheWriteTokens: 1,
			WithoutStartTokens: 1},
		{Value: unknown, Role: flow.RoleImplement, Sessions: 3, CostUSD: ptr(2.0), InputTokens: ptr(150.0),
			OutputTokens: ptr(15.0), CacheReadTokens: ptr(0.0), CacheWriteTokens: ptr(0.0), WithoutCost: 1,
			WithoutInputTokens: 1, WithoutOutputTokens: 1, WithoutCacheReadTokens: 1, WithoutCacheWriteTokens: 1,
			StartTokens: ptr(25.0), WithoutStartTokens: 1},
	}
	if !reflect.DeepEqual(r.Groups.Sessions, want) {
		t.Errorf("sessions %s", jsonOf(t, r.Groups.Sessions))
	}
	if data := jsonOf(t, r.Groups.Sessions[0]); !strings.Contains(data, `"mean_input_tokens":null`) ||
		!strings.Contains(data, `"mean_start_tokens":null`) {
		t.Errorf("json %s", data)
	}
	md := markdownOf(t, r)
	for _, row := range []string{
		"| unknown | fix | 1 | unknown (1 unknown) |",
		"| unknown | implement | 3 | $2.00 (1 unknown) | 150 (1 unknown) |",
		"| 25 (1 unknown) |\n",
		"| unknown (1 unknown) | unknown (1 unknown) |\n",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
}

func TestTheNamesOfSettings(t *testing.T) {
	for _, name := range []string{"budget", "conflict_budget", "checks_timeout_minutes", "base_timeout_minutes",
		"repeat_review", "roles.review.tier", "roles.implement.tier", "lean_sessions"} {
		if !IsSetting(name) {
			t.Errorf("%s is no setting: %v", name, Settings())
		}
	}
	for _, name := range []string{ByFlow, ByModel, "slots", "roles.nobody.tier"} {
		if IsSetting(name) {
			t.Errorf("%s is a setting", name)
		}
	}
}
