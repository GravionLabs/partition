package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

const breakLabel = "partition:breakdown"

// featureJSON is the issue #12 with the title of a level.
func (f *fake) feature12(title, state string, labels ...string) {
	i := issueJSON(12, state, "one", labels...)
	i["title"] = title
	f.set("/issues/12", i)
}

func breakdownSource(t *testing.T, f *fake) (*Source, *memory, *bytes.Buffer) {
	t.Helper()
	source, log := newSource(t, f)
	var logged bytes.Buffer
	source.logger = slog.New(slog.NewTextHandler(&logged, nil))
	source.UseBreakdownLabels(func(string) string { return breakLabel })
	return source, log, &logged
}

func labeledEvent(id int) m {
	return m{"id": id, "event": "labeled", "label": m{"name": breakLabel}}
}

func TestTheBreakdownLabelAsksOncePerLabelEvent(t *testing.T) {
	f := newFake(t)
	source, log, _ := breakdownSource(t, f)
	observe := func(want int) {
		t.Helper()
		for _, via := range []Via{ViaReader, ViaWebhook} {
			if err := source.ObserveItem(context.Background(), via, repo, 12); err != nil {
				t.Fatal(err)
			}
		}
		if len(log.events) != want {
			t.Fatalf("%d events, want %d: %+v", len(log.events), want, log.events)
		}
	}
	f.labelEvents(labeledEvent(5))
	f.feature12("[Feature] big", "open")
	observe(0)
	f.feature12("[Feature] big", "closed", breakLabel)
	observe(0)
	f.feature12("[Feature] big", "open", breakLabel)
	observe(1)
	// Another text is no other request.
	f.feature12("[Feature] bigger", "open", breakLabel)
	observe(1)
	f.labelEvents(labeledEvent(5), m{"id": 6, "event": "unlabeled", "label": m{"name": breakLabel}}, labeledEvent(7))
	observe(2)

	var asked events.Breakdown
	if err := json.Unmarshal(log.events[0].Payload, &asked); err != nil {
		t.Fatal(err)
	}
	want := events.Breakdown{Repo: repo, Issue: 12, Label: breakLabel, LabelEvent: 5}
	if log.events[0].Type != events.BreakdownRequested || log.events[0].Item != nil || asked != want {
		t.Errorf("%+v %+v", log.events[0], asked)
	}
}

func TestTheBreakdownLabelOnNoFeatureStartsNothingAndIsNamed(t *testing.T) {
	f := newFake(t)
	source, log, logged := breakdownSource(t, f)
	f.feature12("[PBI] feat: x", "open", breakLabel)
	f.labelEvents(labeledEvent(5))
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/issues?state=open&labels=partition%3Abreakdown&per_page=100", []m{{"number": 12}})
	read := func() {
		t.Helper()
		if err := source.reconcileItems(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
	}
	read()
	read()
	if len(log.events) != 0 {
		t.Errorf("events %+v", log.events)
	}
	if got := source.NotFeatures(); !slices.Equal(got, []NotFeature{{Repo: repo, Number: 12}}) {
		t.Errorf("named %+v", got)
	}
	if n := strings.Count(logged.String(), "the issue is no Feature"); n != 1 {
		t.Errorf("%d lines in the log: %s", n, logged.String())
	}
	// Without the label the reader forgets it, also when no observation saw it go.
	f.set("/issues?state=open&labels=partition%3Abreakdown&per_page=100", []m{})
	read()
	if got := source.NotFeatures(); len(got) != 0 {
		t.Errorf("still named %+v", got)
	}
}

func TestTheFeatureOfABreakdownIsReadAndItsLabelTakenOff(t *testing.T) {
	f := newFake(t)
	f.set("/issues/12/sub_issues?per_page=100", []m{})
	var deleted []string
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodDelete {
			return false
		}
		deleted = append(deleted, r.URL.EscapedPath())
		_, _ = w.Write([]byte(`[]`))
		return true
	}
	c, item := newAppClient(t, f), store.ItemRef{Repo: repo, Number: 12}
	for name, issue := range map[string][3]string{
		"no label":   {"[Feature] big", "open", "bug"},
		"closed":     {"[Feature] big", "closed", breakLabel},
		"no Feature": {"[PBI] feat: x", "open", breakLabel},
	} {
		f.feature12(issue[0], issue[1], issue[2])
		if _, err := issuesOf(c).BreakdownFeature(context.Background(), item, breakLabel); !errors.Is(err, ErrNotAsked) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := c.RemoveBreakdownLabel(context.Background(), item, "other"); err != nil || len(deleted) != 0 {
		t.Errorf("%v, %v", err, deleted)
	}
	f.feature12("[Feature] big", "open", breakLabel)
	got, err := issuesOf(c).BreakdownFeature(context.Background(), item, breakLabel)
	if err != nil || got.Number != 12 || got.Title != "[Feature] big" {
		t.Errorf("%+v, %v", got, err)
	}
	if err := c.RemoveBreakdownLabel(context.Background(), item, breakLabel); err != nil ||
		!slices.Equal(deleted, []string{issue12 + "/labels/partition:breakdown"}) {
		t.Errorf("%v, %v", err, deleted)
	}
}
