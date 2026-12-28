package report

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// replayed is an issue of a run in a test, with its source and start commit.
type replayed struct {
	source int
	commit string
	issue  int
}

var twoIssues = []replayed{{source: 1, commit: "aaa"}, {source: 2, commit: "bbb"}}

// with gives the issues of a set the numbers they are replayed as.
func with(set []replayed, first int) []replayed {
	out := make([]replayed, len(set))
	for n, r := range set {
		r.issue = first + n
		out[n] = r
	}
	return out
}

// replay starts a run at a minute.
func (w *world) replay(m int, name, set string, issues []replayed) {
	w.t.Helper()
	w.now = minute(m)
	var items []store.ReplayItem
	for n, i := range issues {
		items = append(items, store.ReplayItem{Run: name, N: n + 1, Source: i.source, Commit: i.commit, Issue: i.issue, Policy: json.RawMessage(`{}`)})
	}
	w.must(w.startReplay(store.ReplayRun{Name: name, Set: set, Repo: repo, LimitUSD: 9, StartedBy: "owner", CreatedAt: w.now}, items))
}

// endsOn stores the step an item is on.
func (w *world) endsOn(item store.ItemRef, step string) {
	w.t.Helper()
	w.put(store.Item{Ref: item, FlowName: "default", FlowVersion: 2, Step: step})
}

// implemented accepts an item and ends its implement session with what it used.
func (w *world) implemented(m int, item store.ItemRef, usage *protocol.Usage) {
	w.t.Helper()
	w.accept(m, item)
	w.used(m+2, w.start(m+1, item, flow.RoleImplement), `{}`, usage)
}

func (w *world) mergedAt(m int, item store.ItemRef) {
	w.t.Helper()
	w.at(m, item, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(m, item, flow.StepMerged)
	w.endsOn(item, flow.StepMerged)
}

func (w *world) handedOverAt(m int, item store.ItemRef) {
	w.t.Helper()
	w.step(m, item, flow.StepHandover)
	w.endsOn(item, flow.StepHandover)
}

func spent(cost float64) *protocol.Usage {
	return &protocol.Usage{CostUSD: &cost, Models: []protocol.ModelUsage{model("opus", 100, cost)}}
}

// twoRuns are run a, which merged one issue and handed one over for 3 USD, and
// run b of the same set, which a limit stopped after it merged one issue at a
// cost that is not known.
func twoRuns(w *world) {
	w.replay(100, "a", "first", with(twoIssues, 101))
	w.implemented(101, ref(101), spent(1))
	w.mergedAt(104, ref(101))
	w.implemented(105, ref(102), spent(2))
	w.handedOverAt(108, ref(102))
	w.must(w.finishReplay("a"))

	w.replay(200, "b", "first", with(twoIssues, 201))
	w.implemented(201, ref(201), nil)
	w.mergedAt(204, ref(201))
	w.now = minute(205)
	w.must(w.stopReplay("b", "the known cost of 9.00 USD reached the limit of 9.00 USD"))
}

func (w *world) replays(a, b, by string) (ReplayComparison, error) {
	return w.replaysAt(minute(300), a, b, by)
}

func TestTwoRunsOfOneSetBesideEachOther(t *testing.T) {
	w := newWorld(t)
	twoRuns(w)
	c, err := w.replays("a", "b", "")
	w.must(err)

	want := []FlowGroup{{Flow: "default", Version: 2, FlowFigures: FlowFigures{
		Items: ptr(2), Merged: ptr(1), ReviewRoundsPerItem: ptr(0.0), HandoverRate: ptr(0.5),
		Faults: ptr(0), FaultsPerItem: ptr(0.0), CostPerItemUSD: ptr(1.0),
	}, CostSessions: Coverage{Known: 1, Sessions: 1}}}
	if !reflect.DeepEqual(c.Run.Flows, want) {
		data, _ := json.Marshal(c.Run.Flows)
		t.Errorf("flows of a %s", data)
	}
	if d := c.Difference.Flows[0]; *d.Items != -1 || *d.Merged != 0 || d.CostPerItemUSD != nil {
		t.Errorf("difference %+v", d)
	}
	if c.Run.Merged != 1 || c.Run.HandedOver != 1 || c.Run.NotFinished != 0 || c.Run.State != store.ReplayDone || c.Run.Incomplete {
		t.Errorf("run a %+v", c.Run)
	}
	if c.Compared.Merged != 1 || c.Compared.HandedOver != 0 || c.Compared.NotFinished != 1 || !c.Compared.Incomplete {
		t.Errorf("run b %+v", c.Compared)
	}
	if len(c.Run.Models) != 1 || *c.Run.Models[0].CostUSD != 3 || len(c.Compared.Models) != 1 {
		t.Errorf("models %+v and %+v", c.Run.Models, c.Compared.Models)
	}

	data, err := json.Marshal(c)
	w.must(err)
	for _, part := range []string{
		`"cost_usd_per_merged_item":null`, `"cost_usd":null`, `"incomplete":true`, `"not_finished_issues":1`,
		`"reason":"the known cost of 9.00 USD reached the limit of 9.00 USD"`,
	} {
		if !strings.Contains(string(data), part) {
			t.Errorf("no %s in %s", part, data)
		}
	}

	var b strings.Builder
	w.must(c.Markdown(&b))
	for _, part := range []string{
		"**The run b is incomplete",
		"| Issues of the set | a | b |",
		"| Merged | 1 | 1 |",
		"| Handed over | 1 | 0 |",
		"| Not finished | 0 | 1 |",
		"| Why the run ended | every issue ended | the known cost of 9.00 USD reached the limit of 9.00 USD |",
		"| Flow | Figure | a | b | Difference |",
		"| default v2 | Cost per merged item | $1.00 (known for 1 of 1 sessions) | unknown (known for 0 of 1 sessions) | unknown |",
		"| Role and model | Figure | a | b | Difference |",
		"| implement, unknown | Cost | unknown | unknown (1 unknown) | unknown |",
	} {
		if !strings.Contains(b.String(), part) {
			t.Errorf("no %q in\n%s", part, b.String())
		}
	}
}

// The figures of a run come from the records of its items, which the store
// leaves out of every other report.
func TestTheRecordsOfBothRunsAreReadFromTheStore(t *testing.T) {
	w := newStoreWorld(t)
	twoRuns(w)
	c, err := w.replays("a", "b", "")
	w.must(err)

	if len(c.Run.Flows) != 1 || len(c.Compared.Flows) != 1 || len(c.Run.Models) != 1 || len(c.Compared.Models) != 1 {
		t.Fatalf("groups of a %+v, of b %+v", c.Run, c.Compared)
	}
	a, b := c.Run.Flows[0], c.Compared.Flows[0]
	if *a.Items != 2 || *a.Merged != 1 || a.CostPerItemUSD == nil || *a.CostPerItemUSD != 1 {
		t.Errorf("flow of a %+v", a)
	}
	if *b.Items != 1 || *b.Merged != 1 || b.CostPerItemUSD != nil {
		t.Errorf("flow of b %+v", b)
	}
	if m := c.Run.Models[0]; *m.Sessions != 2 || m.CostUSD == nil || *m.CostUSD != 3 {
		t.Errorf("model of a %+v", m)
	}
	if m := c.Compared.Models[0]; *m.Sessions != 1 || m.CostUSD != nil {
		t.Errorf("model of b %+v", m)
	}
}

func TestTwoRunsByOneGroupOnly(t *testing.T) {
	w := newWorld(t)
	twoRuns(w)
	c, err := w.replays("a", "b", ByModel)
	w.must(err)
	data, err := json.Marshal(c)
	w.must(err)
	if c.Run.Flows != nil || c.Run.Models == nil || strings.Contains(string(data), `"flows"`) {
		t.Errorf("by model %s", data)
	}
}

func TestRunsThatAreNotComparedAreRefused(t *testing.T) {
	w := newWorld(t)
	stopped := func(m int, name, set string, issues []replayed) {
		w.replay(m, name, set, issues)
		w.must(w.stopReplay(name, "stopped by owner"))
	}
	stopped(10, "a", "first", with(twoIssues, 101))
	stopped(20, "other-set", "second", with(twoIssues, 201))
	stopped(30, "other-commit", "first", with([]replayed{{source: 1, commit: "aaa"}, {source: 2, commit: "ccc"}}, 301))
	stopped(40, "other-issue", "first", with([]replayed{{source: 1, commit: "aaa"}, {source: 3, commit: "bbb"}}, 401))
	w.replay(50, "running", "first", with(twoIssues, 501))

	for other, want := range map[string]string{
		"other-set":    "the set of a is first, that of other-set is second",
		"other-commit": "issue #2 starts from commit bbb in a and from ccc in other-commit",
		"other-issue":  "issue #2 is only in a; issue #3 is only in other-issue",
		"running":      "running is still running",
		"a":            "not with itself",
	} {
		if _, err := w.replays("a", other, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", other, err, want)
		}
	}
	if _, err := w.replays("a", "none", ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a run that is not there: %v", err)
	}
}

// withOthers is one delivered item beside the two runs of replays, and a bug
// issue that names an item of a run.
func withOthers(w *world) {
	delivered(w)
	w.endsOn(ref(1), flow.StepMerged)
	twoRuns(w)
	w.bug(210, events.DefectReported, 40, 101, 210)
}

func TestTheReportOfAPeriodLeavesReplaysOut(t *testing.T) {
	w := newStoreWorld(t)
	withOthers(w)
	r := w.report(0, 300, "")

	if len(r.Items) != 1 || r.Items[0].Number != 1 || r.Totals.Merged != 1 || r.Totals.HandedOver != 0 || r.Totals.Handovers != 0 {
		t.Errorf("items %+v, totals %+v", r.Items, r.Totals)
	}
	if *r.Totals.Cost.USD != 1.75 || r.Totals.Sessions[flow.RoleImplement] != 1 {
		t.Errorf("cost %v, sessions %v", *r.Totals.Cost.USD, r.Totals.Sessions)
	}
	if len(r.Workers) != 1 || r.Workers[0].Sessions != 3 {
		t.Errorf("workers %+v", r.Workers)
	}
	if len(r.Defects.List)+len(r.Defects.Unknown)+len(r.Defects.WithoutCause) != 0 {
		t.Errorf("faults %+v", r.Defects)
	}
	for _, c := range r.Events {
		if c.Type == flow.EventStepChanged && c.Count != 6 {
			t.Errorf("step changes counted: %d", c.Count)
		}
	}
	w.must(w.complexity(&r))
	if r.Complexity.Period.AllItems != 1 {
		t.Errorf("items of the complexity %d", r.Complexity.Period.AllItems)
	}
}

func TestTheTotalsOfTheReadSideLeaveReplaysOut(t *testing.T) {
	w := newStoreWorld(t)
	withOthers(w)
	totals, err := w.totals(store.Reader{All: true}, minute(0), minute(300), "")
	w.must(err)
	if totals.Merged != 1 || totals.HandedOver != 0 || *totals.Cost.USD != 1.75 {
		t.Errorf("totals %+v", totals)
	}
}

func TestTheTargetsLeaveReplaysOut(t *testing.T) {
	w := newStoreWorld(t)
	withOthers(w)
	rate := 0.1
	got := Judge(w.report(0, 300, ""), store.Targets{HandoverRate: &rate})
	// With the item run a handed over the rate would be 0.25.
	if len(got) != 1 || got[0].Value == nil || *got[0].Value != 0 {
		t.Errorf("targets %+v", got)
	}
}
