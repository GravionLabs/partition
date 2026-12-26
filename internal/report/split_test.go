package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// mergeByPartition lets partition merge an item at a minute.
func (w *world) mergeByPartition(m int, item store.ItemRef) {
	w.t.Helper()
	w.at(m, item, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(m, item, flow.StepMerged)
}

// session is one session of an item from a minute to a minute.
func (w *world) session(from, to int, item store.ItemRef) {
	w.t.Helper()
	w.end(to, w.start(from, item, flow.RoleImplement), protocol.OutcomeSucceeded, -1)
}

func wantSplit(t *testing.T, i Item, wait, delivery Seconds) {
	t.Helper()
	if i.WaitedForStart == nil || i.StartToMerged == nil || i.Lead == nil {
		t.Fatalf("item %d has no figures: %+v", i.Number, i)
	}
	if *i.WaitedForStart != wait || *i.StartToMerged != delivery || *i.WaitedForStart+*i.StartToMerged != *i.Lead {
		t.Errorf("item %d: waited %s, delivered %s, lead %s; want %s and %s", i.Number,
			length(*i.WaitedForStart), length(*i.StartToMerged), length(*i.Lead), length(wait), length(delivery))
	}
}

func TestTheLeadTimeIsSplitAtTheFirstSession(t *testing.T) {
	w := newWorld(t)
	// Item 1 waits 2 minutes, item 2 waits 30 and has a later session too.
	w.accept(0, ref(1))
	w.session(2, 7, ref(1))
	w.mergeByPartition(20, ref(1))
	w.accept(20, ref(2))
	w.session(50, 55, ref(2))
	w.session(56, 58, ref(2))
	w.mergeByPartition(60, ref(2))
	// Item 3 is merged by partition without a session, item 4 by a person.
	w.accept(60, ref(3))
	w.mergeByPartition(70, ref(3))
	w.accept(70, ref(4))
	w.step(75, ref(4), flow.StepMerged)
	// Item 5 is handed over and given back: it counts from its one acceptance.
	w.accept(80, ref(5))
	w.session(81, 82, ref(5))
	w.step(82, ref(5), flow.StepHandover)
	w.step(90, ref(5), flow.StepReview)
	w.session(91, 92, ref(5))
	w.mergeByPartition(100, ref(5))
	w.keep(ref(1), ref(2), ref(3), ref(4), ref(5))

	r := w.report(0, 120, "")
	wantSplit(t, r.item(t, 1), minutes(2), minutes(18))
	wantSplit(t, r.item(t, 2), minutes(30), minutes(10))
	wantSplit(t, r.item(t, 5), minutes(1), minutes(19))
	for _, n := range []int{3, 4} {
		if i := r.item(t, n); i.WaitedForStart != nil || i.StartToMerged != nil {
			t.Errorf("item %d without a session of partition has figures: %+v", n, i)
		}
	}
	// Of items 1, 2 and 5: item 3 would change both medians.
	if r.Totals.Merged != 4 || seconds(r.Totals.MedianWait) != 2*time.Minute ||
		seconds(r.Totals.MedianDelivery) != 18*time.Minute || seconds(r.Totals.MedianLead) != 20*time.Minute {
		t.Errorf("totals %+v", r.Totals)
	}

	got := w.trends(store.Reader{All: true}, minute(0), minute(120), minute(120), "UTC", "")
	for name, f := range map[string]TrendFigures{"day": got.Days[0].TrendFigures, "repository": got.Repos[0].TrendFigures} {
		if seconds(f.MedianWait) != 2*time.Minute || seconds(f.MedianDelivery) != 18*time.Minute {
			t.Errorf("%s: waited %s, delivered %s", name, seconds(f.MedianWait), seconds(f.MedianDelivery))
		}
	}

	var b strings.Builder
	w.must(r.Markdown(&b))
	want := "| Median time from accepted to merged | 20m00s |\n| Median time waited for start | 2m00s |\n" +
		"| Median time from start to merged | 18m00s |\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("markdown:\n%s", b.String())
	}
	data, err := json.Marshal(r)
	w.must(err)
	for _, field := range []string{
		`"median_waited_for_start_seconds":120`, `"median_start_to_merged_seconds":1080`,
		`"waited_for_start_seconds":120`, `"start_to_merged_seconds":1080`, `"waited_for_start_seconds":null`,
	} {
		if !strings.Contains(string(data), field) {
			t.Errorf("no %s in %s", field, data)
		}
	}
}

func TestTheFirstSessionCountsAlsoBeforeThePeriod(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(5, 10, ref(1))
	w.session(65, 70, ref(1))
	w.mergeByPartition(75, ref(1))
	wantSplit(t, w.report(60, 120, "").item(t, 1), minutes(5), minutes(70))
}

func TestAnItemAcceptedAnewIsSplitFromItsNewAcceptance(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.session(1, 2, ref(1))
	w.mergeByPartition(10, ref(1))
	w.at(20, ref(1), store.SourceDispatcher, events.ItemReverted, `{"pull":1,"revert_pull":2}`)
	w.accept(30, ref(1))
	w.session(37, 40, ref(1))
	w.mergeByPartition(50, ref(1))
	wantSplit(t, w.report(0, 60, "").item(t, 1), minutes(7), minutes(13))
}

func TestTheTwoPartsAddUpAsWholeSeconds(t *testing.T) {
	accepted := day
	wait, delivery := split(accepted, accepted.Add(3*time.Second+200*time.Millisecond),
		[]time.Time{accepted.Add(1*time.Second + 600*time.Millisecond)})
	lead := Seconds(3*time.Second + 200*time.Millisecond)
	data, err := json.Marshal([]*Seconds{wait, delivery, &lead})
	if err != nil || string(data) != "[1,2,3]" {
		t.Errorf("%s %v", data, err)
	}
}

func TestTheMergesByAPermissionAreCounted(t *testing.T) {
	w := newWorld(t)
	for n := 1; n <= 2; n++ {
		w.accept(0, ref(n))
		w.session(1, 2, ref(n))
	}
	w.mergeByPartition(3, ref(1))
	w.at(4, ref(2), store.SourceDispatcher, flow.EventMergeDone, `{"allowed_paths":["go.mod"],"allowed_by":"owner"}`)
	w.step(4, ref(2), flow.StepMerged)
	got := w.report(0, 10, repo)
	if got.Totals.Merged != 2 || got.Totals.MergedByPermission != 1 || len(got.Items[1].AllowedPaths) != 1 {
		t.Errorf("totals %+v, items %+v", got.Totals, got.Items)
	}
	var markdown strings.Builder
	w.must(got.Markdown(&markdown))
	if want := "| Merged with a permission for protected paths | 1 |"; !strings.Contains(markdown.String(), want) {
		t.Errorf("the report lacks %q", want)
	}
}
