package report

import (
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// takeBack appends an item.withdrawn or item.closed and the handover or close
// that follows it.
func (w *world) takeBack(m int, item store.ItemRef, typ, step string) {
	w.t.Helper()
	w.at(m, item, events.SourceGitHub, typ, `{"number":1}`)
	w.step(m, item, step)
}

func TestAnItemTakenBackCountsFromItsNewAcceptance(t *testing.T) {
	for name, tc := range map[string]struct{ typ, step string }{
		"withdrawn": {events.ItemWithdrawn, flow.StepHandover},
		"closed":    {events.ItemClosed, flow.StepClosed},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.accept(0, ref(1))
			w.end(12, w.start(10, ref(1), flow.RoleImplement), "succeeded", 2)
			w.takeBack(15, ref(1), tc.typ, tc.step)
			w.accept(100, ref(1))
			w.session(103, 108, ref(1))
			w.mergeByPartition(120, ref(1))
			w.keep(ref(1))

			r := w.report(0, 200, "")
			i := r.item(t, 1)
			wantSplit(t, i, minutes(3), minutes(17))
			if !i.AcceptedAt.Equal(minute(100)) {
				t.Errorf("accepted at %s", i.AcceptedAt)
			}
			if i.Parts == nil {
				t.Fatal("no parts")
			}
			sum := i.Parts.FirstWait + i.Parts.HandedOver + i.Parts.NoJob
			for _, s := range i.Parts.Sessions {
				sum += s
			}
			for _, s := range i.Parts.WorkerWaits {
				sum += s
			}
			if sum != *i.Lead || *i.Lead != minutes(20) {
				t.Errorf("parts %+v add up to %s, lead %s", i.Parts, length(sum), length(*i.Lead))
			}
			// What happened before the new acceptance stays in the period.
			handovers := 0
			if tc.step == flow.StepHandover {
				handovers = 1
			}
			if i.Sessions[flow.RoleImplement] != 2 || i.Cost.USD == nil || *i.Cost.USD != 2 ||
				r.Totals.Handovers != handovers || r.Totals.Cost.USD == nil || *r.Totals.Cost.USD != 2 {
				t.Errorf("item %+v, totals %+v", i, r.Totals)
			}
			trends := w.trends(store.Reader{All: true}, minute(0), minute(200), minute(200), "UTC", "")
			if got := seconds(trends.Days[0].MedianLead); got != seconds(i.Lead) {
				t.Errorf("median lead of the day %s", got)
			}
		})
	}
}

func TestASecondAcceptanceWithoutAWithdrawalChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(2, 4, ref(1))
	w.accept(10, ref(1))
	w.mergeByPartition(20, ref(1))
	wantSplit(t, w.report(0, 60, "").item(t, 1), minutes(2), minutes(18))
}

func TestAWithdrawalAndCloseAfterTheMergeChangeNothing(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(2, 4, ref(1))
	w.mergeByPartition(20, ref(1))
	w.takeBack(70, ref(1), events.ItemWithdrawn, flow.StepMerged)
	w.at(70, ref(1), events.SourceGitHub, events.ItemClosed, `{"number":1}`)
	w.at(80, ref(1), events.SourceGitHub, events.ItemAccepted, `{"number":1}`)
	wantSplit(t, w.report(0, 120, "").item(t, 1), minutes(2), minutes(18))
}

func TestACloseAfterTheMergeAloneIsNoActivity(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.mergeByPartition(20, ref(1))
	w.at(70, ref(1), events.SourceGitHub, events.ItemWithdrawn, `{"number":1}`)
	w.at(70, ref(1), events.SourceGitHub, events.ItemClosed, `{"number":1}`)
	if items := w.report(60, 120, "").Items; len(items) != 0 {
		t.Errorf("listed: %+v", items)
	}
}

func TestAnItemGivenBackCountsFromItsFirstAcceptance(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(2, 4, ref(1))
	w.step(5, ref(1), flow.StepHandover)
	w.at(30, ref(1), store.SourceDispatcher, flow.EventItemResumed, `{"by":"owner"}`)
	w.step(30, ref(1), flow.StepImplement)
	w.session(31, 35, ref(1))
	w.mergeByPartition(40, ref(1))
	wantSplit(t, w.report(0, 60, "").item(t, 1), minutes(2), minutes(38))
}
