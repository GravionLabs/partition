package report

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// stored keeps the item with its flow, as the dispatcher does.
func (w *world) stored(item store.ItemRef, name string, version int) {
	w.t.Helper()
	w.put(store.Item{Ref: item, FlowName: name, FlowVersion: version, Step: flow.StepNew})
}

// complexityWorld has, before minute 0, a draft item of another repository that
// was handed over, and in the hour from there a merged item of partition and a
// task of it. earlier adds what else happened before minute 0.
func complexityWorld(t *testing.T, earlier ...func(*world)) *world {
	w := newWorld(t)
	const forty = 40 * 24 * 60
	old := store.ItemRef{Repo: repo, Number: 1}
	w.stored(old, "report", 1)
	w.accept(-forty, old)

	draft := store.ItemRef{Repo: repo, Number: 2}
	w.stored(draft, "draft", 1)
	w.accept(-50, draft)
	w.step(-40, draft, flow.StepHandover)

	for _, add := range earlier {
		add(w)
	}
	w.periodEndsHere(0)

	mine := store.ItemRef{Repo: OwnRepo, Number: 3}
	w.stored(mine, "default", 20)
	w.accept(5, mine)
	w.step(10, mine, flow.StepHandover)
	w.at(10, mine, store.SourceDispatcher, trackerWrite, `{"action":{"kind":"`+string(flow.ActionHandover)+`","reason":"r","code":"budget"}}`)
	w.step(20, mine, flow.StepImplement)
	w.at(30, mine, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(30, mine, flow.StepMerged)

	task := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
	w.stored(task, flow.KindPlan, 1)
	w.at(15, task, store.SourceDispatcher, flow.EventTaskRequested, `{"kind":"plan"}`)

	other := store.ItemRef{Repo: repo, Number: 4}
	w.stored(other, "default", flow.Default{}.Version())
	w.at(25, other, events.SourceGitHub, events.ItemAccepted, `{}`)

	// The items active in the windows of the hour before minute 0 and of the
	// hour from there: those of 30 days, and those of the hour.
	handed := store.ActiveItem{Repo: repo, Flow: "draft", FlowVersion: 1}
	inHour := []store.ActiveItem{
		{Repo: OwnRepo, Flow: "default", FlowVersion: 20},
		{Repo: repo, Flow: flow.KindPlan, FlowVersion: 1},
		{Repo: repo, Flow: "default", FlowVersion: flow.Default{}.Version()},
	}
	w.wereActive(minute(0).Add(-usedWithin), minute(0), handed)
	w.wereActive(minute(-60), minute(0), handed)
	w.wereActive(minute(60).Add(-usedWithin), minute(60), append(slices.Clone(inHour), handed)...)
	w.wereActive(minute(0), minute(60), inHour...)
	return w
}

func TestComplexityOfAPeriodAndTheOneBefore(t *testing.T) {
	t.Parallel()
	w := complexityWorld(t)
	r := w.report(0, 60, "")
	w.must(w.complexity(&r))
	before, period := r.Complexity.Before, r.Complexity.Period

	if !before.Since.Equal(minute(-60)) || !before.Until.Equal(minute(0)) {
		t.Errorf("before %s to %s, want the hour before", before.Since, before.Until)
	}
	// The item of 40 days ago counts in neither window of 30 days.
	for _, tt := range []struct {
		name      string
		got       Use
		used      int
		seen, not string
	}{
		{"flows before", before.Flows, 1, "draft", "default"},
		{"flows", period.Flows, 2, "default", "report"},
		{"task kinds before", before.TaskKinds, 0, "", flow.KindPlan},
		{"task kinds", period.TaskKinds, 1, flow.KindPlan, flow.KindLearn},
		{"versions before", before.Versions, 1, "draft v1", "default v21"},
		{"versions", period.Versions, 4, "default v21", "draft v2"},
	} {
		if tt.got.Used != tt.used || tt.got.Used+len(tt.got.NotVisible) != tt.got.Of ||
			slices.Contains(tt.got.NotVisible, tt.seen) || !slices.Contains(tt.got.NotVisible, tt.not) {
			t.Errorf("%s = %+v, want %d used, %q among them and %q not", tt.name, tt.got, tt.used, tt.seen, tt.not)
		}
	}
	if before.OwnItems != 0 || before.AllItems != 1 || period.OwnItems != 1 || period.AllItems != 3 {
		t.Errorf("own items %d of %d, then %d of %d, want 0 of 1 and 1 of 3",
			before.OwnItems, before.AllItems, period.OwnItems, period.AllItems)
	}
	if len(period.Handovers) != 1 || period.Handovers[0].Code != "budget" || period.Handovers[0].Count != 1 ||
		period.Handovers[0].PerItem == nil || *period.Handovers[0].PerItem != 1 {
		t.Errorf("handovers %+v, want one of budget per merged item", period.Handovers)
	}
	if period.MedianLead == nil || *period.MedianLead != *r.Totals.MedianLead ||
		period.ConflictsPerMerged == nil || *period.ConflictsPerMerged != 0 {
		t.Errorf("lead %v, conflicts %v, want those of the report", period.MedianLead, period.ConflictsPerMerged)
	}
	if before.MedianLead != nil || before.ConflictsPerMerged != nil || before.ReleaseSuccessRate != nil {
		t.Errorf("before %+v, want nothing where nothing was merged or released", before)
	}

	var text bytes.Buffer
	w.must(r.Markdown(&text))
	for _, want := range []string{
		"### Complexity", "| Items of the repository of partition among all | 0% (0 of 1) | 33% (1 of 3) |",
		"| Handovers budget per merged item | 0 | 1.00 (1) |", "- Use not visible in the period: flow release, flow report, task kind ",
		"partition status", "pages of the web app",
	} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the report has no %q:\n%s", want, text.String())
		}
	}
	if strings.Contains(strings.ToLower(text.String()), "unused") {
		t.Errorf("the report calls a part unused:\n%s", text.String())
	}
	data, err := json.Marshal(r)
	w.must(err)
	for _, want := range []string{`"complexity":{"before":`, `"use_not_visible":[`, `"handovers_by_code":[`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the JSON has no %s", want)
		}
	}
}

func TestComplexityHasTheReleaseLeadAndConflictFiguresOfBothPeriods(t *testing.T) {
	t.Parallel()
	w := complexityWorld(t, func(w *world) { w.ended(repo, 5, -30, -20, flow.StepReleased) })
	w.ended(repo, 6, 5, 40, flow.StepReleased)
	w.ended(repo, 7, 5, 50, flow.StepFailed)
	r := w.report(0, 60, "")
	w.must(w.complexity(&r))
	before, period := r.Complexity.Before.ReleaseSuccessRate, r.Complexity.Period.ReleaseSuccessRate
	if before == nil || *before != 1 || period == nil || *period != 0.5 {
		t.Errorf("release success rate %v, then %v, want 1 and 0.5", before, period)
	}
	var text bytes.Buffer
	w.must(r.Markdown(&text))
	for _, want := range []string{
		"| Release success rate | 100% | 50% |",
		"| Median time from accepted to merged | unknown | 25m00s |",
		"| Conflicts per merged item | - | 0.00 |",
	} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("the report has no %q:\n%s", want, text.String())
		}
	}
}

func TestComplexityOfOneRepositoryStillCountsTheItemsOfAll(t *testing.T) {
	t.Parallel()
	w := complexityWorld(t)
	r := w.report(0, 60, OwnRepo)
	w.must(w.complexity(&r))
	got := r.Complexity.Period
	if got.OwnItems != 1 || got.AllItems != 3 {
		t.Errorf("own items %d of %d, want 1 of 3", got.OwnItems, got.AllItems)
	}
	if got.Flows.Used != 1 || got.TaskKinds.Used != 0 {
		t.Errorf("flows %+v, task kinds %+v, want only the default flow of the repository", got.Flows, got.TaskKinds)
	}
}

func TestComplexityOfAComparisonIsOfItsTwoPeriods(t *testing.T) {
	t.Parallel()
	w := complexityWorld(t)
	c, err := w.compared(minute(0), minute(60), minute(-60), minute(0))
	w.must(err)
	w.must(w.comparedComplexity(&c))
	if c.Complexity.Before.AllItems != 1 || c.Complexity.Period.AllItems != 3 {
		t.Errorf("items %d and %d, want 1 and 3", c.Complexity.Before.AllItems, c.Complexity.Period.AllItems)
	}
	var text bytes.Buffer
	w.must(c.Markdown(&text))
	if !strings.Contains(text.String(), "| Flows with an item in 30 days | 25% (1 of 4) | 50% (2 of 4) |") {
		t.Errorf("the comparison has no complexity:\n%s", text.String())
	}
}

func TestAPartWithoutAnEventIsNotVisible(t *testing.T) {
	t.Parallel()
	got := complexityOf(Report{}, flow.Builtin().All(), nil, nil)
	for name, u := range map[string]Use{"flows": got.Flows, "task kinds": got.TaskKinds, "versions": got.Versions} {
		if u.Used != 0 || u.Of == 0 || len(u.NotVisible) != u.Of {
			t.Errorf("%s = %+v, want all of them not visible", name, u)
		}
	}
}

func TestAReportWithoutComplexityHasNoSection(t *testing.T) {
	t.Parallel()
	var text bytes.Buffer
	if err := (Report{}).Markdown(&text); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text.String(), "Complexity") {
		t.Errorf("a report nobody asked for has the section:\n%s", text.String())
	}
}
