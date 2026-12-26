package report

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// The three answers from one read are those of separate reads, also when they
// are built at the same time, and building them leaves the read as it is.
func TestTheFiguresOfOneReadAreThoseOfSeparateReads(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	w.keep(ref(1), ref(2))
	users := map[string]string{repo: "owner"}
	since, until := minute(0), minute(60)
	zone := location(t, "Europe/Berlin")
	for name, reader := range map[string]store.Reader{
		"all": {All: true}, "owner": {User: "owner"}, "guest": {User: "guest"},
	} {
		read := func() *Period {
			t.Helper()
			p, err := ReadPeriod(w.ctx, w.store, reader, users, since, until, minute(90), "")
			w.must(err)
			return p
		}
		shared, untouched := read(), read()
		var totals Totals
		var trends Trends
		var report Report
		var errs [3]error
		var wg sync.WaitGroup
		wg.Go(func() { totals, errs[0] = shared.Totals() })
		wg.Go(func() { trends, errs[1] = shared.Trends(zone) })
		wg.Go(func() { report, errs[2] = shared.Report() })
		wg.Wait()
		for _, err := range errs {
			w.must(err)
		}
		if !reflect.DeepEqual(shared.records, untouched.records) {
			t.Errorf("%s: building changed the records", name)
		}

		wantTotals, err := ReadTotals(w.ctx, w.store, reader, users, since, until, "")
		w.must(err)
		wantTrends, err := ReadTrends(w.ctx, w.store, reader, users, since, until, minute(90), zone, "")
		w.must(err)
		wantReport, err := ReadFor(w.ctx, w.store, reader, users, since, until, "")
		w.must(err)
		if !reflect.DeepEqual(totals, wantTotals) {
			t.Errorf("%s: totals %+v, want %+v", name, totals, wantTotals)
		}
		if !reflect.DeepEqual(trends, wantTrends) {
			t.Errorf("%s: trends %+v, want %+v", name, trends, wantTrends)
		}
		if !reflect.DeepEqual(report, wantReport) {
			t.Errorf("%s: report %+v, want %+v", name, report, wantReport)
		}
		// Who sees all gets the report of partition report.
		if reader.All {
			if whole := w.report(0, 60, ""); !reflect.DeepEqual(report, whole) {
				t.Errorf("report %+v, want %+v", report, whole)
			}
		}
	}
}

// Nothing after the time of the read is counted, and a period that has not
// begun is empty.
func TestAReadEndsAtItsTime(t *testing.T) {
	w := newWorld(t)
	delivered(w)
	w.keep(ref(1), ref(2))
	for now, want := range map[int]time.Time{
		90: minute(60), 30: minute(30).Add(time.Microsecond), -10: minute(0),
	} {
		p, err := ReadPeriod(w.ctx, w.store, store.Reader{All: true}, nil, minute(0), minute(60), minute(now), "")
		w.must(err)
		r, err := p.Report()
		w.must(err)
		if !r.Until.Equal(want) || !p.ReadAt.Equal(minute(now)) {
			t.Errorf("read at minute %d: ends %s, want %s", now, r.Until, want)
		}
	}
}
