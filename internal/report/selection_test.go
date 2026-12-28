package report

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The tests here run in a database: the store decides which records belong to
// a period and a repository, and what it counts into one record.

func TestAPeriodWithoutActivityOfAnItemDoesNotHaveIt(t *testing.T) {
	w := newStoreWorld(t)
	delivered(w)
	if later := w.report(30, 60, ""); len(later.Items) != 0 || later.Totals.Merged != 0 || later.Totals.MedianLead != nil {
		t.Errorf("a period without the item: %+v", later)
	}
}

func TestAnItemMergedBeforeThePeriodIsInNoGroup(t *testing.T) {
	w := newStoreWorld(t)
	groupedItems(w)
	// An item of which no flow is stored.
	w.accept(31, ref(9))
	later := w.report(25, 60, "")
	later.GroupBy(ByFlow)
	if len(later.Groups.Flows) != 1 || later.Groups.Flows[0].Flow != unknown {
		t.Errorf("flows of a later period %+v", later.Groups.Flows)
	}
}

func TestTheConflictsAreOfThePeriodAndTheRepository(t *testing.T) {
	w := newStoreWorld(t)
	one := store.ItemRef{Repo: repo, Number: 1}
	other := store.ItemRef{Repo: "GravionLabs/other", Number: 3}
	w.accept(0, one)
	w.accept(0, other)
	w.solve(1, one, `{"conflict_files":["b.md"]}`)
	w.solve(5, other, `{"conflict_files":["c.md"]}`)
	w.solve(50, one, `{"conflict_files":["late.md"]}`)

	want := []ConflictFile{{Repo: repo, Path: "b.md", Sessions: 1, Items: 1}}
	if got := w.report(0, 40, repo).ConflictFiles; !reflect.DeepEqual(got, want) {
		t.Errorf("files %+v, want %+v", got, want)
	}
	if none := w.report(60, 70, "").ConflictFiles; none == nil || len(none) != 0 {
		t.Errorf("without a conflict: %#v", none)
	}
}

func TestTheFaultsAreOfTheRepository(t *testing.T) {
	w := newStoreWorld(t)
	w.accept(1, ref(1))
	w.step(10, ref(1), "merged")
	w.bug(30, events.DefectReported, 24, 99, 30)
	w.bug(31, events.DefectReported, 25, 0, 31)
	w.bug(301, events.DefectReported, 20, 1, 40)
	if other := w.report(0, 100, "GravionLabs/other").Defects; other.Faults != 0 || other.Share != nil ||
		len(other.Unknown)+len(other.WithoutCause) != 0 {
		t.Errorf("of another repository: %+v", other)
	}
}

func TestTheRedBasesAreOfTheRepositoryAndThePeriod(t *testing.T) {
	w := newStoreWorld(t)
	base := func(m int, name, typ string) {
		w.log(minute(m), store.NewEvent{Source: events.SourceGitHub, Type: typ, Payload: []byte(`{"repo":"` + name + `"}`)})
	}
	const other = "GravionLabs/other"
	base(0, repo, events.BaseRed)
	base(10, repo, events.BaseGreen)
	base(20, other, events.BaseRed)
	base(30, repo, events.BaseRed)
	base(35, repo, events.BaseGreen)
	base(70, repo, events.BaseRed)

	want := []Base{{Repo: repo, Times: 2, Red: minutes(10)}}
	if got := w.report(5, 60, repo).Bases; !reflect.DeepEqual(got, want) {
		t.Errorf("bases of one repository %+v", got)
	}
	if got := w.report(40, 60, repo).Bases; len(got) != 0 {
		t.Errorf("a green period: %+v", got)
	}
}

func TestTheTrendsAreOfTheRepository(t *testing.T) {
	w := newStoreWorld(t)
	severalDays(w)
	until := minute(second + 24*60)
	got := w.trends(store.Reader{All: true}, minute(-60), until, until, "UTC", repo)
	if len(got.Repos) != 1 || got.Repos[0].Repo != repo {
		t.Errorf("one repository: %+v", got.Repos)
	}
}

func TestTheCallsAreThoseOfThePeriod(t *testing.T) {
	w := newStoreWorld(t)
	record := func(from, to int, calls string) {
		w.log(minute(to), store.NewEvent{Source: store.SourceDispatcher, Type: store.EventGitHubCalls,
			Payload: []byte(fmt.Sprintf(`{"since":%q,"calls":[%s]}`, minute(from).Format(time.RFC3339), calls))})
	}
	const issues = `{"route":"GET /issues","token":"installation:o/r","calls":5,"not_modified":4}`
	record(-120, -60, issues) // before the period
	record(-30, 30, issues)
	record(30, 90, issues+`,{"route":"GET /a","token":"app","calls":1,"not_modified":0}`)
	record(90, 100, issues) // after it

	got := w.report(0, 60, "").Calls
	want := &Calls{From: minute(-30), To: minute(90), Counted: minutes(120), Routes: []events.Call{
		{Route: "GET /a", Token: "app", Calls: 1},
		{Route: "GET /issues", Token: "installation:o/r", Calls: 10, NotModified: 8},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("calls %+v, want %+v", got, want)
	}
}

// The store keeps the greatest use read of a window, and no window of a quota
// nothing was used of.
func TestTheReadingsOfAQuotaAreOnePerWindow(t *testing.T) {
	w := newStoreWorld(t)
	w.quota(minute(1), 100, 5000, minute(60))
	w.quota(minute(57), 2500, 5000, minute(60))
	w.quota(minute(58), 2400, 5000, minute(60))
	w.quota(minute(70), 2499, 5000, minute(120))
	w.quota(minute(125), 7, 5000, minute(180))
	// Nothing used: no window has begun.
	w.quota(minute(126), 0, 5000, minute(186))

	r := w.report(0, 150, repo)
	want := []Window{
		{Reset: minute(60), Used: 2500, Limit: 5000, High: true},
		{Reset: minute(120), Used: 2499, Limit: 5000, Partial: true},
		{Reset: minute(180), Used: 7, Limit: 5000, Partial: true},
	}
	if !reflect.DeepEqual(r.Quota.Core, want) || r.Quota.GraphQL != nil {
		t.Errorf("quota %+v", r.Quota)
	}
}

func TestATaskIsReadWithItsRequestsAndStepChanges(t *testing.T) {
	w := newStoreWorld(t)
	task := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
	w.at(1, task, store.SourceDispatcher, flow.EventTaskRequested, `{"kind":"acceptance","cause":"c"}`)
	w.end(3, w.start(2, task, "acceptance"), protocol.OutcomeSucceeded, 1)
	w.step(4, task, flow.StepDone)

	got := w.report(0, 60, "").Tasks
	if len(got) != 1 || got[0].Kind != "acceptance" || got[0].Sessions != 1 || got[0].Done != 1 || got[0].Open != 0 {
		t.Errorf("tasks %+v", got)
	}
}

func TestTheItemsAreReadWithTheirStoredFlowVersions(t *testing.T) {
	w := newStoreWorld(t)
	groupedItems(w)

	r := w.report(0, 60, "")
	r.GroupBy(ByFlow)
	got := map[string]int{}
	for _, f := range r.Groups.Flows {
		got[fmt.Sprintf("%s v%d", f.Flow, f.Version)] = *f.Items
	}
	if want := map[string]int{"default v1": 1, "default v2": 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("items by flow version %v, want %v", got, want)
	}
}

// Each window has its first minute and not its end: that of the figures of a
// period, and that of the 30 days before its end.
func TestTheComplexityIsOfTheItemsActiveInItsWindows(t *testing.T) {
	w := newStoreWorld(t)
	const thirtyDays = 30 * 24 * 60
	active := func(m int, item store.ItemRef, name string, version int) {
		w.stored(item, name, version)
		w.at(m, item, events.SourceGitHub, events.ItemAccepted, `{}`)
	}
	active(-thirtyDays-1, ref(1), "release", 1)
	active(59-thirtyDays, ref(2), "report", 1)
	active(60-thirtyDays, ref(3), "draft", 1)
	active(-60, store.ItemRef{Repo: OwnRepo, Number: 4}, "default", 18)
	active(0, ref(5), "default", 17)
	active(60, ref(6), "default", 19)

	r := w.report(0, 60, "")
	w.must(w.complexity(&r))
	for _, tt := range []struct {
		name     string
		got      ComplexityFigures
		own, all int
		versions []string
	}{
		{"before", r.Complexity.Before, 1, 1, []string{"report v1", "draft v1", "default v18"}},
		{"period", r.Complexity.Period, 0, 1, []string{"draft v1", "default v18", "default v17"}},
	} {
		if tt.got.OwnItems != tt.own || tt.got.AllItems != tt.all {
			t.Errorf("%s: own items %d of %d, want %d of %d", tt.name, tt.got.OwnItems, tt.got.AllItems, tt.own, tt.all)
		}
		if tt.got.Versions.Used != len(tt.versions) {
			t.Errorf("%s: %d versions used, want %v", tt.name, tt.got.Versions.Used, tt.versions)
		}
		for _, version := range tt.versions {
			if slices.Contains(tt.got.Versions.NotVisible, version) {
				t.Errorf("%s: %s is not visible", tt.name, version)
			}
		}
	}
}
