package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (w *world) compare(from, to, otherFrom, otherTo int) Comparison {
	w.t.Helper()
	c, err := Compare(w.ctx, w.store, minute(from), minute(to), minute(otherFrom), minute(otherTo), "")
	w.must(err)
	return c
}

func (w *world) markdown(c Comparison) string {
	w.t.Helper()
	var b bytes.Buffer
	w.must(c.Markdown(&b))
	return b.String()
}

func TestTwoPeriodsBesideEachOther(t *testing.T) {
	w := newWorld(t)
	// The first hour delivers item 1, the second hands item 2 over and merges
	// item 3 with one session of a known cost.
	delivered(w)
	w.accept(60, ref(2))
	w.end(65, w.start(61, ref(2), flow.RoleImplement), protocol.OutcomeCancelled, -1)
	w.step(65, ref(2), flow.StepHandover)
	w.at(65, ref(2), store.SourceDispatcher, trackerWrite, `{"action":{"kind":"handover","reason":"stuck | here","code":"merge_failed"}}`)
	w.accept(70, ref(3))
	w.end(75, w.start(71, ref(3), flow.RoleImplement), protocol.OutcomeSucceeded, 3)
	w.at(80, ref(3), store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(80, ref(3), flow.StepMerged)

	// The later period given first is still the one after.
	c := w.compare(60, 120, 0, 60)
	if !c.Before.Since.Equal(minute(0)) || !c.After.Since.Equal(minute(60)) || !c.Before.SaysLittle || !c.After.SaysLittle {
		t.Fatalf("sides %+v", c)
	}
	d := c.Difference
	if *d.Merged != 0 || *d.MedianLead != minutes(-10) || *d.MedianWait != minutes(-1) || *d.MedianDelivery != minutes(-9) || *d.SessionsPerItem != -2 || *d.ReviewRoundsPerItem != -1 ||
		*d.Handovers != 1 || *d.ConflictsPerItem != -1 || *d.LeaseLosses != 0 || *d.Faults != 0 || *d.CostUSD != 1.25 ||
		*d.CostPerItemUSD != 1.25 {
		js, _ := json.Marshal(d)
		t.Errorf("difference %s", js)
	}
	md := w.markdown(c)
	for _, want := range []string{
		"| Merged items | 1 | 1 | 0 |",
		"| Median time from accepted to merged | 20m00s | 10m00s | -10m00s |",
		"| Median time waited for start | 2m00s | 1m00s | -1m00s |",
		"| Median time from start to merged | 18m00s | 9m00s | -9m00s |",
		"| Sessions per merged item | 3.00 | 1.00 | -2.00 |",
		"| Handovers | 0 | 1 | +1 |",
		"| Cost | $1.75 (known for 2 of 3 sessions) | $3.00 (known for 1 of 2 sessions) | +$1.25 |",
		`| stuck \| here | 0 | 1 |`,
		"period before and in the period after: the figures say little",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}
}

func TestAFigureNotKnownInAPeriodIsUnknownAndNotZero(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	// Nothing at all is recorded for the period before; the one after has
	// events but merges nothing.
	w.at(100, ref(9), events.SourceGitHub, events.ItemAccepted, `{"number":9}`)
	c := w.compare(0, 60, -60, 0)
	if c.Before.Merged != nil || c.Before.Handovers != nil || c.Before.CostUSD != nil || c.Before.HandoverReasons != nil ||
		c.Difference.Merged != nil || c.Difference.Conflicts != nil {
		t.Errorf("a period without data: %+v", c)
	}
	c = w.compare(0, 60, 60, 120)
	if *c.After.Merged != 0 || c.After.SessionsPerItem != nil || c.After.FaultsPerItem != nil || c.After.CostUSD != nil ||
		c.Difference.CostUSD != nil || c.Difference.MedianLead != nil {
		t.Errorf("a period with nothing merged: %+v", c)
	}
	md := w.markdown(c)
	for _, want := range []string{
		"| Sessions per merged item | 3.00 | unknown | unknown |",
		"| Cost | $1.75 (known for 2 of 3 sessions) | unknown (known for 0 of 0 sessions) | unknown |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in\n%s", want, md)
		}
	}
	js, err := json.Marshal(c)
	w.must(err)
	if !strings.Contains(string(js), `"sessions_per_merged_item":null`) {
		t.Errorf("json %s", js)
	}
}

func TestTenMergedItemsSayMore(t *testing.T) {
	w := newWorld(t)
	for n := 1; n <= fewMerged; n++ {
		w.accept(n, ref(n))
		w.step(n+20, ref(n), flow.StepMerged)
	}
	c := w.compare(0, 60, 60, 120)
	if c.Before.SaysLittle || !c.After.SaysLittle {
		t.Errorf("says little: before %v, after %v", c.Before.SaysLittle, c.After.SaysLittle)
	}
}

func TestOverlappingPeriodsAreRefused(t *testing.T) {
	w := newWorld(t)
	for _, other := range [][2]int{{0, 60}, {-30, 1}, {59, 90}, {10, 20}, {-10, 70}} {
		_, err := Compare(w.ctx, w.store, minute(0), minute(60), minute(other[0]), minute(other[1]), "")
		if err == nil || !strings.Contains(err.Error(), "overlap") {
			t.Errorf("%v: %v", other, err)
		}
	}
	w.compare(0, 60, 60, 61)
	w.compare(0, 60, -1, 0)
	if _, err := Compare(w.ctx, w.store, minute(0), minute(60), minute(90), minute(80), ""); err == nil {
		t.Error("a period that ends before it starts was taken")
	}
}
