package report

import (
	"reflect"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// A task of the number of an issue changes no figure of the items; only its
// worker counts its session.
func TestTheReportListsAndCountsIssuesOnly(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	before := w.report(0, 60, "")

	task := store.ItemRef{Repo: repo, Number: 1, Kind: store.KindTask}
	w.accept(30, task)
	job := w.start(31, task, "answer")
	w.at(31, task, store.SourceDispatcher, flow.EventPullRead, `{"conflict":true}`)
	w.end(35, job, protocol.OutcomeCancelled, 2)
	w.step(36, task, flow.StepHandover)
	after := w.report(0, 60, "")

	if len(before.Workers) != 1 || len(after.Workers) != 1 || after.Workers[0].Sessions != before.Workers[0].Sessions+1 {
		t.Errorf("workers %+v, then %+v; a task takes a slot like any session", before.Workers, after.Workers)
	}
	before.Workers, after.Workers = nil, nil
	if !reflect.DeepEqual(before, after) {
		t.Errorf("the report changed with a task:\n%+v\n%+v", before, after)
	}
}
