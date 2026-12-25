package github

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

// onLabel are repositories whose refine runs start after the label.
type repositories = Repositories

type onLabel struct{ repositories }

func (onLabel) RefineOnLabel(string) (string, bool) { return config.DefaultRefineLabel, true }

func refineSource(t *testing.T, f *fake) (*Source, *memory) {
	t.Helper()
	source, log := newSource(t, f)
	base := source.current()
	source.UseRepositories(func() Repositories { return onLabel{base} })
	return source, log
}

func TestARefineLabelIsRecordedOncePerSettingOfIt(t *testing.T) {
	f := newFake(t)
	source, log := refineSource(t, f)
	observe := func(want int) {
		t.Helper()
		if err := source.ObserveItem(context.Background(), ViaReader, repo, 12); err != nil {
			t.Fatal(err)
		}
		if len(log.events) != want {
			t.Fatalf("%d events, want %d: %+v", len(log.events), want, log.events)
		}
	}
	set := func(id int, at string) {
		f.labelEvents(m{"id": id, "event": "labeled", "created_at": at, "label": m{"name": "Partition:Refine"}})
	}
	set(5, "2030-01-02T10:00:00Z")
	f.issue12("open", "one", "bug")
	observe(0)
	f.issue12("closed", "one", "partition:refine")
	observe(0)
	f.issue12("open", "one", "partition:refine")
	observe(1)
	observe(1)
	// A new text is not a new setting of the label.
	f.issue12("open", "two", "partition:refine")
	observe(1)
	set(7, "2030-01-02T11:00:00Z")
	observe(2)
	// GitHub names no event of a renamed label.
	f.labelEvents()
	observe(2)

	var got events.RefineLabel
	if err := json.Unmarshal(log.events[0].Payload, &got); err != nil {
		t.Fatal(err)
	}
	want := events.RefineLabel{Repo: repo, Issue: 12, Label: config.DefaultRefineLabel, LabelEvent: 5,
		At: time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)}
	if log.events[0].Type != events.RefineLabeled || log.events[0].Item != nil || got != want {
		t.Errorf("%+v %+v", log.events[0], got)
	}
}

// The reader finds an issue to refine that has no accept label.
func TestTheReaderListsTheIssuesWithTheRefineLabel(t *testing.T) {
	f := newFake(t)
	source, log := refineSource(t, f)
	f.issue12("open", "one", "partition:refine")
	f.labelEvents(m{"id": 5, "event": "labeled", "created_at": "2030-01-02T10:00:00Z", "label": m{"name": "partition:refine"}})
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.set("/issues?state=open&labels=partition%3Arefine&per_page=100", []m{{"number": 12}})
	if err := source.reconcileItems(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	if len(log.events) != 1 || log.events[0].Type != events.RefineLabeled {
		t.Errorf("%+v", log.events)
	}
}
