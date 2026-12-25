package report

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// on stores the flow version an item is on.
func (w *world) on(item store.ItemRef, version int) {
	w.t.Helper()
	w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
		return w.store.PutItem(ctx, tx, store.Item{Ref: item, FlowName: "default", FlowVersion: version, Step: flow.StepNew})
	}))
}

// used completes a session with what it reported.
func (w *world) used(m int, job *store.ClaimedJob, result string, usage *protocol.Usage) {
	w.t.Helper()
	for w.now.Before(minute(m).Add(-time.Minute)) {
		w.now = w.now.Add(time.Minute)
		_, err := w.store.Heartbeat(w.ctx, w.worker, job.LeaseRef)
		w.must(err)
	}
	w.now = minute(m)
	w.must(w.store.Complete(w.ctx, w.worker, job.LeaseRef, store.Completion{
		Outcome: protocol.OutcomeSucceeded, Summary: "s", Result: []byte(result), Usage: usage,
	}))
}

func ptr[T any](v T) *T { return &v }

func model(name string, tokens int64, cost float64) protocol.ModelUsage {
	m := protocol.ModelUsage{Model: name, InputTokens: ptr(tokens), OutputTokens: ptr(tokens / 10),
		CacheReadTokens: ptr(int64(0)), CacheWriteTokens: ptr(int64(0))}
	if cost >= 0 {
		m.CostUSD = &cost
	}
	return m
}

// groupedItems is a period with three items on two flow versions: 1 is merged
// on v1 after two reviews, 2 is merged on v2 after one, 3 is handed over on v2.
func groupedItems(w *world) {
	w.on(ref(1), 1)
	w.on(ref(2), 2)
	w.on(ref(3), 2)
	review := func(from, n int, verdict string, cost float64) {
		w.used(from+1, w.start(from, ref(n), flow.RoleReview), `{"verdict":"`+verdict+`"}`,
			&protocol.Usage{DurationMS: ptr(int64(60000)), CostUSD: &cost, Models: []protocol.ModelUsage{model("opus", 100, cost)}})
	}
	w.accept(0, ref(1))
	// Two models in one session.
	w.used(3, w.start(1, ref(1), flow.RoleImplement), `{}`, &protocol.Usage{DurationMS: ptr(int64(120000)), CostUSD: ptr(3.0),
		Models: []protocol.ModelUsage{model("opus", 200, 2), model("haiku", 50, 1)}})
	review(4, 1, "changes", 1)
	review(6, 1, "approve", 1)
	w.at(8, ref(1), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(8, ref(1), flow.StepMerged)
	w.accept(10, ref(2))
	// Nothing reported: no cost, no tokens, no duration, no model.
	w.used(12, w.start(11, ref(2), flow.RoleImplement), `{}`, nil)
	review(13, 2, "approve", 0.5)
	w.at(15, ref(2), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(15, ref(2), flow.StepMerged)
	w.accept(20, ref(3))
	w.used(22, w.start(21, ref(3), flow.RoleImplement), `{}`, &protocol.Usage{Models: []protocol.ModelUsage{model("opus", 10, -1)}})
	w.step(23, ref(3), flow.StepHandover)
	now := minute(30)
	w.now = now
	data, err := json.Marshal(events.Defect{Repo: repo, Issue: 40, Item: 2, CreatedAt: now})
	w.must(err)
	_, _, err = w.store.AppendEvent(w.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: "defect", Type: events.DefectReported, Payload: data,
	})
	w.must(err)
}

func TestTheFiguresByFlowVersion(t *testing.T) {
	w := newWorld(t)
	groupedItems(w)
	// An item of which no flow is stored.
	w.accept(31, ref(9))

	r := w.report(0, 60, "")
	if data, err := json.Marshal(r); err != nil || strings.Contains(string(data), `"groups"`) {
		t.Errorf("groups without GroupBy: %v", err)
	}
	r.GroupBy(ByFlow)
	want := []FlowGroup{
		{Flow: "default", Version: 1, FlowFigures: FlowFigures{
			Items: ptr(1), Merged: ptr(1), ReviewRoundsPerItem: ptr(2.0), HandoverRate: ptr(0.0),
			Faults: ptr(0), FaultsPerItem: ptr(0.0), CostPerItemUSD: ptr(5.0),
		}, CostSessions: Coverage{Known: 3, Sessions: 3}},
		{Flow: "default", Version: 2, FlowFigures: FlowFigures{
			Items: ptr(2), Merged: ptr(1), ReviewRoundsPerItem: ptr(0.5), HandoverRate: ptr(0.5),
			Faults: ptr(1), FaultsPerItem: ptr(1.0), CostPerItemUSD: ptr(0.5),
		}, CostSessions: Coverage{Known: 1, Sessions: 2}},
		{Flow: unknown, FlowFigures: FlowFigures{
			Items: ptr(1), Merged: ptr(0), ReviewRoundsPerItem: ptr(0.0), HandoverRate: ptr(0.0), Faults: ptr(0),
		}},
	}
	if !reflect.DeepEqual(r.Groups.Flows, want) {
		js, _ := json.Marshal(r.Groups)
		t.Errorf("flows %s", js)
	}
	md := markdownOf(t, r)
	for _, row := range []string{
		"### By flow version",
		"| default v2 | 2 | 1 | 0.50 | 50% | 1 | 1.00 | $0.50 (known for 1 of 2 sessions) |",
		"| unknown | 1 | 0 | 0.00 | 0% | 0 | - | unknown (known for 0 of 0 sessions) |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
	data, err := json.Marshal(r.Groups)
	w.must(err)
	if strings.Contains(string(data), `"models"`) || !strings.Contains(string(data), `"cost_usd_per_merged_item":null`) {
		t.Errorf("json %s", data)
	}

	// An item merged before the period is in no group.
	later := w.report(25, 60, "")
	later.GroupBy(ByFlow)
	if len(later.Groups.Flows) != 1 || later.Groups.Flows[0].Flow != unknown {
		t.Errorf("flows of a later period %+v", later.Groups.Flows)
	}
}

func TestTheFiguresByRoleAndModel(t *testing.T) {
	w := newWorld(t)
	groupedItems(w)
	// A running session has reported nothing and is in no group.
	w.accept(31, ref(4))
	w.start(32, ref(4), flow.RoleFix)

	r := w.report(0, 33, "")
	r.GroupBy(ByModel)
	var got []string
	for _, m := range r.Groups.Models {
		data, err := json.Marshal(m)
		w.must(err)
		got = append(got, string(data))
	}
	want := []string{
		`{"role":"implement","model":"haiku","tiers":["standard"],"sessions":1,"cost_usd":1,"input_tokens":50,"output_tokens":5,"cache_read_tokens":0,"cache_write_tokens":0,"duration_seconds":120,"first_round_approval_share":null,"sessions_without_cost":0,"sessions_without_input_tokens":0,"sessions_without_output_tokens":0,"sessions_without_cache_read_tokens":0,"sessions_without_cache_write_tokens":0,"sessions_without_duration":0}`,
		`{"role":"implement","model":"opus","tiers":["standard"],"sessions":2,"cost_usd":2,"input_tokens":210,"output_tokens":21,"cache_read_tokens":0,"cache_write_tokens":0,"duration_seconds":120,"first_round_approval_share":null,"sessions_without_cost":1,"sessions_without_input_tokens":0,"sessions_without_output_tokens":0,"sessions_without_cache_read_tokens":0,"sessions_without_cache_write_tokens":0,"sessions_without_duration":1}`,
		`{"role":"implement","model":"unknown","tiers":["standard"],"sessions":1,"cost_usd":null,"input_tokens":null,"output_tokens":null,"cache_read_tokens":null,"cache_write_tokens":null,"duration_seconds":null,"first_round_approval_share":null,"sessions_without_cost":1,"sessions_without_input_tokens":1,"sessions_without_output_tokens":1,"sessions_without_cache_read_tokens":1,"sessions_without_cache_write_tokens":1,"sessions_without_duration":1}`,
		// Of the two first reviews one approved; the second review of item 1
		// is no first round.
		`{"role":"review","model":"opus","tiers":["standard"],"sessions":3,"cost_usd":2.5,"input_tokens":300,"output_tokens":30,"cache_read_tokens":0,"cache_write_tokens":0,"duration_seconds":180,"first_round_approval_share":0.5,"sessions_without_cost":0,"sessions_without_input_tokens":0,"sessions_without_output_tokens":0,"sessions_without_cache_read_tokens":0,"sessions_without_cache_write_tokens":0,"sessions_without_duration":0,"first_round_reviews":2,"first_round_approvals":1}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("models:\n%s", strings.Join(got, "\n"))
	}
	md := markdownOf(t, r)
	for _, row := range []string{
		"| implement | unknown | standard | 1 | unknown (1 unknown) |",
		"| implement | opus | standard | 2 | $2.00 (1 unknown) | 210 | 21 | 0 | 0 | 2m00s (1 unknown) | - |",
		"| review | opus | standard | 3 | $2.50 | 300 | 30 | 0 | 0 | 3m00s | 50% (1 of 2) |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
	// The first review of item 1 was before this period, so its second one is
	// not a first round.
	later := w.report(6, 9, "")
	later.GroupBy(ByModel)
	if m := later.Groups.Models; len(m) != 1 || *m[0].FirstRounds != 0 || m[0].FirstRoundShare != nil {
		t.Errorf("models of a later period %+v", m)
	}
}

// The cost of a session with one model is that of the model; that of two is
// not split, and the parts of a model listed twice are one.
func TestWhatASessionUsedOfEachModel(t *testing.T) {
	usage := func(models ...protocol.ModelUsage) store.SessionRecord {
		return store.SessionRecord{Usage: &protocol.Usage{CostUSD: ptr(4.0), Models: models}}
	}
	if got := used(usage(model("opus", 10, -1)))["opus"]; got.CostUSD == nil || *got.CostUSD != 4 {
		t.Errorf("one model %+v", got)
	}
	two := used(usage(model("opus", 10, -1), model("haiku", 10, 1)))
	if two["opus"].CostUSD != nil || *two["haiku"].CostUSD != 1 {
		t.Errorf("two models %+v", two)
	}
	twice := used(usage(model("opus", 10, 1), model("opus", 20, 2)))
	if got := twice["opus"]; len(twice) != 1 || *got.InputTokens != 30 || *got.CostUSD != 3 {
		t.Errorf("a model listed twice %+v", twice)
	}
}

func TestTwoPeriodsByGroup(t *testing.T) {
	w := newWorld(t)
	groupedItems(w)
	// The second period has one item on v2 and one on v3.
	w.on(ref(5), 2)
	w.on(ref(6), 3)
	w.accept(70, ref(5))
	w.used(72, w.start(71, ref(5), flow.RoleReview), `{"verdict":"approve"}`,
		&protocol.Usage{DurationMS: ptr(int64(30000)), CostUSD: ptr(1.5), Models: []protocol.ModelUsage{model("opus", 100, 1.5)}})
	w.at(73, ref(5), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(73, ref(5), flow.StepMerged)
	w.accept(74, ref(6))

	c := w.compare(0, 60, 60, 120)
	c.GroupBy(ByFlow)
	d := c.GroupDifferences.Flows
	if len(d) != 3 || d[0].Version != 1 || d[1].Version != 2 || d[2].Version != 3 {
		t.Fatalf("differences %+v", d)
	}
	// v1 has no item in the known period after, v3 none before.
	if *d[0].Items != -1 || *d[0].Merged != -1 || d[0].HandoverRate != nil || *d[2].Items != 1 ||
		*d[1].Items != -1 || *d[1].HandoverRate != -0.5 || *d[1].CostPerItemUSD != 1 {
		js, _ := json.Marshal(d)
		t.Errorf("differences %s", js)
	}
	md := w.markdown(c)
	for _, row := range []string{
		"| default v1 | Items | 1 | 0 | -1 |",
		"| default v2 | Handover rate | 50% | 0% | -50% |",
		"| default v2 | Cost per merged item | $0.50 (known for 1 of 2 sessions) | $1.50 (known for 1 of 1 sessions) | +$1.00 |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}

	c.GroupBy(ByModel)
	md = w.markdown(c)
	for _, row := range []string{
		"| implement, haiku | Sessions | 1 | 0 | -1 |",
		"| review, opus | Sessions | 3 | 1 | -2 |",
		"| review, opus | Input tokens | 300 | 100 | -200 |",
		"| review, opus | Duration | 3m00s | 0m30s | -2m30s |",
		"| review, opus | Approved at the first round | 50% | 100% | +50% |",
		"| implement, opus | Cost | $2.00 (1 unknown) | unknown | unknown |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
	data, err := json.Marshal(c)
	w.must(err)
	for _, want := range []string{`"group_differences":{"by":"model","models":[`, `"before":{`, `"groups":{"by":"model"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}

	// A period without data has no groups, and no difference to it is known.
	empty := w.compare(-60, 0, 0, 60)
	empty.GroupBy(ByFlow)
	if empty.Before.Groups != nil || empty.After.Groups == nil {
		t.Fatalf("groups of an unknown period: %+v", empty.Before.Groups)
	}
	for _, d := range empty.GroupDifferences.Flows {
		if d.Items != nil || d.Merged != nil {
			t.Errorf("a difference to an unknown period: %+v", d)
		}
	}
	if md := w.markdown(empty); !strings.Contains(md, "| default v1 | Items | unknown | 1 | unknown |") {
		t.Errorf("markdown:\n%s", md)
	}
}

// A stopped session knows its input and cache tokens and no output tokens: it
// is missing in the sum of the output tokens only.
func TestASessionWithoutOutputTokensOnly(t *testing.T) {
	w := newWorld(t)
	stopped := model("opus", 500, -1)
	stopped.OutputTokens = nil
	session := func(from, n int, m protocol.ModelUsage) {
		w.accept(from, ref(n))
		w.used(from+2, w.start(from+1, ref(n), flow.RoleImplement), `{}`, &protocol.Usage{Models: []protocol.ModelUsage{m}})
	}
	session(0, 1, stopped)
	session(10, 2, model("opus", 100, -1))
	session(60, 3, stopped)
	session(70, 4, model("opus", 100, -1))

	r := w.report(0, 60, "")
	r.GroupBy(ByModel)
	if len(r.Groups.Models) != 1 {
		t.Fatalf("models %+v", r.Groups.Models)
	}
	data, err := json.Marshal(r.Groups.Models[0])
	w.must(err)
	for _, want := range []string{
		`"input_tokens":600,"output_tokens":10,`,
		`"sessions_without_input_tokens":0,"sessions_without_output_tokens":1,` +
			`"sessions_without_cache_read_tokens":0,"sessions_without_cache_write_tokens":0,`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("no %s in %s", want, data)
		}
	}
	if md, want := markdownOf(t, r), "| 600 | 10 (1 unknown) | 0 | 0 |"; !strings.Contains(md, want) {
		t.Errorf("no %q in\n%s", want, md)
	}

	c := w.compare(0, 60, 60, 120)
	c.GroupBy(ByModel)
	md := w.markdown(c)
	for _, row := range []string{
		"| implement, opus | Input tokens | 600 | 600 | 0 |",
		"| implement, opus | Output tokens | 10 (1 unknown) | 10 (1 unknown) | 0 |",
		"| implement, opus | Cache read tokens | 0 | 0 | 0 |",
		"| implement, opus | Cache write tokens | 0 | 0 | 0 |",
	} {
		if !strings.Contains(md, row) {
			t.Errorf("no %q in\n%s", row, md)
		}
	}
}

func markdownOf(t *testing.T, r Report) string {
	t.Helper()
	var b strings.Builder
	if err := r.Markdown(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
