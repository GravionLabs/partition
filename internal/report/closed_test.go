package report

import (
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAClosedItemHasAnOutcomeAndAMergeByHandCountsInBothOrders(t *testing.T) {
	w := newWorld(t)
	closed, mergeFirst, closeFirst := store.ItemRef{Repo: repo, Number: 1}, store.ItemRef{Repo: repo, Number: 2}, store.ItemRef{Repo: repo, Number: 3}
	for _, item := range []store.ItemRef{closed, mergeFirst, closeFirst} {
		w.accept(1, item)
		w.step(2, item, flow.StepHandover)
	}
	w.step(3, closed, flow.StepClosed)
	w.at(3, mergeFirst, events.SourceGitHub, events.PullMerged, `{"pull":2}`)
	w.step(4, mergeFirst, flow.StepClosed)
	w.step(3, closeFirst, flow.StepClosed)
	w.at(4, closeFirst, events.SourceGitHub, events.PullMerged, `{"pull":3}`)

	r, err := Read(w.ctx, w.store, minute(0), minute(10), "")
	w.must(err)
	got := map[int]string{}
	for _, i := range r.Items {
		got[i.Number] = i.Outcome
	}
	if got[1] != Closed || got[2] != MergedByHand || got[3] != MergedByHand {
		t.Errorf("outcomes %v", got)
	}
	if r.Totals.Closed != 1 || r.Totals.MergedByHand != 2 || r.Totals.HandedOver != 0 || r.Totals.Handovers != 3 || r.Totals.Open != 0 {
		t.Errorf("totals %+v", r.Totals)
	}
}
