package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const issue12 = "/repos/" + repo + "/issues/12"

func (f *fake) issue12(state, body string, labels ...string) {
	f.set("/issues/12", issueJSON(12, state, body, labels...))
}

func (f *fake) labelEvents(events ...m) {
	f.set("/issues/12/events?per_page=100", append([]m{}, events...))
}

func planSource(t *testing.T, f *fake) (*Source, *memory) {
	t.Helper()
	source, log := newSource(t, f)
	source.UsePlanLabels(func(string) string { return "agent:plan" })
	return source, log
}

func TestThePlanLabelAsksOncePerTextAndLabelEvent(t *testing.T) {
	f := newFake(t)
	source, log := planSource(t, f)
	observe := func(want int) {
		t.Helper()
		if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
			t.Fatal(err)
		}
		if len(log.events) != want {
			t.Fatalf("%d events, want %d: %+v", len(log.events), want, log.events)
		}
	}
	labeled := func(id int) {
		f.labelEvents(m{"id": id, "event": "labeled", "label": m{"name": "Agent:Plan"}},
			m{"id": 99, "event": "labeled", "label": m{"name": "bug"}})
	}
	labeled(5)
	f.issue12("open", "one", "bug")
	observe(0)
	f.issue12("closed", "one", "agent:plan")
	observe(0)
	f.issue12("open", "one", "agent:plan")
	observe(1)
	observe(1)
	f.issue12("open", "two", "agent:plan")
	observe(2)
	f.issue12("open", "one", "agent:plan")
	observe(3)
	labeled(7)
	observe(4)

	ev := log.events[0]
	var plan events.Plan
	if err := json.Unmarshal(ev.Payload, &plan); err != nil {
		t.Fatal(err)
	}
	if ev.Type != events.PlanRequested || ev.Item != nil || plan.Issue != 12 || plan.Repo != repo ||
		plan.Label != "agent:plan" || plan.LabelEvent != 5 || len(plan.TextSHA256) != 64 {
		t.Errorf("%+v %+v", ev, plan)
	}
}

func TestWithoutAPlanLabelNothingIsAsked(t *testing.T) {
	f := newFake(t)
	source, log := planSource(t, f)
	source.UsePlanLabels(func(string) string { return "" })
	f.issue12("open", "one", "agent:plan")
	if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
		t.Fatal(err)
	}
	if len(log.events) != 0 || slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, "/events") }) {
		t.Errorf("events %+v, calls %v", log.events, f.calls)
	}
}

// The reader finds an issue to plan that has no accept label.
func TestTheReaderListsTheIssuesWithThePlanLabel(t *testing.T) {
	f := newFake(t)
	source, log := planSource(t, f)
	f.issue12("open", "one", "agent:plan")
	f.labelEvents()
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/issues?state=open&labels=agent%3Aplan&per_page=100", []m{{"number": 12}})
	if err := source.reconcileItems(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if len(log.events) != 1 || log.events[0].Type != events.PlanRequested {
		t.Errorf("%+v", log.events)
	}
}

func TestThePlanLabelIsRemovedOnlyFromTheSameText(t *testing.T) {
	f := newFake(t)
	f.issue12("open", "one", "agent:plan")
	var deleted []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodDelete {
			return false
		}
		deleted = append(deleted, r.URL.EscapedPath())
		w.Write([]byte(`[]`))
		return true
	}
	c, item := newAppClient(t, f), store.ItemRef{Repo: repo, Number: 12}
	same := textHash(issue{Title: "[PBI] feat: x", Body: "one"})
	for _, test := range []struct {
		hash string
		want bool
	}{{textHash(issue{Title: "[PBI] feat: x", Body: "two"}), false}, {same, true}} {
		removed, err := c.RemovePlanLabel(context.Background(), item, "agent:plan", test.hash)
		if err != nil || removed != test.want {
			t.Errorf("removed %t, %v; want %t", removed, err, test.want)
		}
	}
	if !slices.Equal(deleted, []string{issue12 + "/labels/agent:plan"}) {
		t.Errorf("deleted %v", deleted)
	}
}
