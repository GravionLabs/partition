package report

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The tasks are counted by kind, with their sessions, cost, lost leases,
// stopped sessions and outcomes, apart from the items.
func TestTheReportCountsTasksByKindAndOutcome(t *testing.T) {
	w := newWorld(t)
	for n, end := range []string{flow.StepDone, flow.StepFailed, flow.StepDropped, ""} {
		task := store.ItemRef{Repo: repo, Number: n + 1, Kind: store.KindTask}
		w.at(1, task, store.SourceDispatcher, flow.EventTaskRequested, `{"kind":"acceptance","cause":"c"}`)
		job := w.start(2, task, "acceptance")
		if n == 1 {
			w.now = minute(20)
			_, err := w.store.ExpireLeases(w.ctx, w.now)
			w.must(err)
		} else {
			w.end(3, job, protocol.OutcomeSucceeded, 1)
		}
		if end != "" {
			w.step(21, task, end)
		}
	}
	r := w.report(0, 60, "")
	if len(r.Items) != 0 || r.Totals.Cost.USD != nil || r.Totals.LeaseLosses != 0 || len(r.Totals.Sessions) != 0 {
		t.Errorf("items %+v, totals %+v; want none of a task", r.Items, r.Totals)
	}
	if len(r.Tasks) != 1 {
		t.Fatalf("tasks %+v", r.Tasks)
	}
	got := r.Tasks[0]
	if got.Kind != "acceptance" || got.Sessions != 4 || got.LeaseLosses != 1 || got.Done != 1 || got.Failed != 1 ||
		got.Dropped != 1 || got.Open != 1 || got.Cost.USD == nil || *got.Cost.USD != 3 || got.Cost.Unknown != 1 {
		t.Errorf("tasks %+v", got)
	}
	var out bytes.Buffer
	w.must(r.Markdown(&out))
	if !strings.Contains(out.String(), "| acceptance | 4 | $3.00 and 1 unknown | 1 | 0 | 1 | 1 | 1 | 1 |") {
		t.Errorf("markdown:\n%s", out.String())
	}
}

// A task of the number of an issue changes no figure of the items; only its
// worker counts its session.
func TestTheReportListsAndCountsIssuesOnly(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	before := w.report(0, 60, "")

	task := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
	w.accept(30, task)
	job := w.start(31, task, "acceptance")
	w.at(31, task, store.SourceDispatcher, flow.EventPullRead, `{"conflict":true}`)
	w.end(35, job, protocol.OutcomeCancelled, 2)
	w.step(36, task, flow.StepHandover)
	after := w.report(0, 60, "")

	if len(before.Workers) != 1 || len(after.Workers) != 1 || after.Workers[0].Sessions != before.Workers[0].Sessions+1 {
		t.Errorf("workers %+v, then %+v; a task takes a slot like any session", before.Workers, after.Workers)
	}
	want := []TaskKind{{Kind: "acceptance", Sessions: 1, Stopped: 1, Open: 1, Cost: after.Tasks[0].Cost}}
	if len(before.Tasks) != 0 || !reflect.DeepEqual(after.Tasks, want) || *after.Tasks[0].Cost.USD != 2 {
		t.Errorf("tasks %+v, then %+v", before.Tasks, after.Tasks)
	}
	before.Workers, after.Workers = nil, nil
	before.Tasks, after.Tasks = nil, nil
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the report changed with a task:\n%+v\n%+v", before, after)
	}
}
