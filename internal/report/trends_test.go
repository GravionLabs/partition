package report

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func location(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// keep stores the items, so that a reader sees them.
func (w *world) keep(refs ...store.ItemRef) {
	w.t.Helper()
	for _, r := range refs {
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			return w.store.PutItem(ctx, tx, store.Item{Ref: r, FlowName: "default", FlowVersion: 1, Step: flow.StepMerged})
		}))
	}
}

func (w *world) trends(reader store.Reader, since, until, now time.Time, zone, repo string) Trends {
	w.t.Helper()
	got, err := ReadTrends(w.ctx, w.store, reader, nil, since, until, now, location(w.t, zone), repo)
	w.must(err)
	return got
}

func seconds(s *Seconds) time.Duration {
	if s == nil {
		return -1
	}
	return time.Duration(*s)
}

func TestTheDaysOfAPeriodAreThoseOfTheTimeZone(t *testing.T) {
	utc := func(s string) time.Time {
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for name, test := range map[string]struct {
		zone, since, until string
		want               map[string]time.Duration
	}{
		"spring forward": {"Europe/Berlin", "2030-03-29T23:00:00Z", "2030-04-01T22:00:00Z", map[string]time.Duration{
			"2030-03-30": 24 * time.Hour, "2030-03-31": 23 * time.Hour, "2030-04-01": 24 * time.Hour,
		}},
		"fall back": {"Europe/Berlin", "2030-10-26T22:00:00Z", "2030-10-27T23:00:00Z", map[string]time.Duration{
			"2030-10-27": 25 * time.Hour,
		}},
		// In Havana the clocks go from 00:00 to 01:00, and from 01:00 to 00:00.
		"midnight skipped": {"America/Havana", "2030-03-09T05:00:00Z", "2030-03-11T04:00:00Z", map[string]time.Duration{
			"2030-03-09": 24 * time.Hour, "2030-03-10": 23 * time.Hour,
		}},
		"midnight repeated": {"America/Havana", "2030-11-02T04:00:00Z", "2030-11-04T05:00:00Z", map[string]time.Duration{
			"2030-11-02": 24 * time.Hour, "2030-11-03": 25 * time.Hour,
		}},
		"cut to the period": {"UTC", "2030-01-02T10:00:00Z", "2030-01-03T01:00:00Z", map[string]time.Duration{
			"2030-01-02": 14 * time.Hour, "2030-01-03": time.Hour,
		}},
	} {
		days := trendDays(span{utc(test.since), utc(test.until)}, location(t, test.zone))
		got := map[string]time.Duration{}
		for _, d := range days {
			got[d.date] = d.length()
		}
		if len(got) != len(test.want) || len(days) != len(got) {
			t.Errorf("%s: %v, want %v", name, got, test.want)
			continue
		}
		for date, length := range test.want {
			if got[date] != length {
				t.Errorf("%s: %s lasts %s, want %s", name, date, got[date], length)
			}
		}
	}
}

func TestADayOf23Or25HoursHoldsAllItsTime(t *testing.T) {
	for _, test := range []struct {
		accepted time.Time
		date     string
		want     time.Duration
	}{
		{time.Date(2030, 3, 30, 12, 0, 0, 0, time.UTC), "2030-03-31", 23 * time.Hour},
		{time.Date(2030, 10, 26, 12, 0, 0, 0, time.UTC), "2030-10-27", 25 * time.Hour},
	} {
		w := newWorld(t)
		w.accept(int(test.accepted.Sub(day)/time.Minute), ref(1))
		w.keep(ref(1))
		end := test.accepted.Add(72 * time.Hour)
		got := w.trends(store.Reader{All: true}, test.accepted, end, end, "Europe/Berlin", "")
		found := false
		for _, d := range got.Days {
			if d.Day == test.date {
				found = true
				if seconds(d.Waiting) != test.want || seconds(d.Working) != 0 {
					t.Errorf("%s: waiting %s, working %s, want %s and 0", test.date, seconds(d.Waiting), seconds(d.Working), test.want)
				}
			}
		}
		if !found {
			t.Errorf("no day %s", test.date)
		}
	}
}

// Minutes of the test day: the next midnight in UTC is 840 minutes after ten,
// the one after it a day later.
const (
	midnight = 840
	second   = midnight + 24*60
)

// severalDays is a log of three days with every figure.
func severalDays(w *world) {
	merge := func(m int, item store.ItemRef) {
		w.at(m, item, store.SourceDispatcher, flow.EventMergeDone, `{}`)
		w.step(m, item, flow.StepMerged)
	}
	other := store.ItemRef{Repo: "GravionLabs/other", Number: 9}
	// Merged on the first day.
	w.accept(0, ref(1))
	job := w.start(1, ref(1), flow.RoleImplement)
	w.end(11, job, protocol.OutcomeSucceeded, 0.5)
	merge(20, ref(1))
	// Handed over on the first day, merged by hand on the second, and a
	// session over midnight.
	w.accept(30, ref(2))
	job = w.start(midnight-10, ref(2), flow.RoleImplement)
	w.end(midnight+10, job, protocol.OutcomeSucceeded, 0.25)
	w.step(midnight+20, ref(2), flow.StepHandover)
	w.at(midnight+30, ref(2), events.SourceGitHub, events.PullMerged, `{}`)
	// Merged and taken back within the period: not merged in the totals.
	w.accept(midnight+40, ref(3))
	merge(midnight+50, ref(3))
	w.at(second+200, ref(3), events.SourceGitHub, events.ItemReverted, `{}`)
	// Of another repository, merged on the third day, its cost not known.
	w.accept(second+300, other)
	job = w.start(second+301, other, flow.RoleImplement)
	w.end(second+305, job, protocol.OutcomeSucceeded, -1)
	merge(second+360, other)
	w.keep(ref(1), ref(2), ref(3), other)
}

func TestTheDaysAndRepositoriesAddUpToTheTotals(t *testing.T) {
	w := newWorld(t)
	severalDays(w)
	since, until := minute(-60), minute(second+24*60)
	reader := store.Reader{All: true}
	for _, zone := range []string{"UTC", "Europe/Berlin", "Pacific/Auckland"} {
		totals, err := ReadTotals(w.ctx, w.store, reader, nil, since, until, "")
		w.must(err)
		if totals.Merged != 2 || totals.MergedByHand != 1 || totals.Handovers != 1 || totals.Cost.Known() != 2 || totals.Cost.Unknown != 1 {
			t.Fatalf("totals: %+v", totals)
		}
		got := w.trends(reader, since, until, until, zone, "")
		var days, repos []TrendFigures
		for _, d := range got.Days {
			days = append(days, d.TrendFigures)
		}
		for _, r := range got.Repos {
			repos = append(repos, r.TrendFigures)
		}
		for part, figures := range map[string][]TrendFigures{"days": days, "repositories": repos} {
			var sum Totals
			for _, f := range figures {
				sum.Merged += f.Merged
				sum.MergedByHand += f.MergedByHand
				sum.Handovers += f.Handovers
				sum.Cost.merge(f.Cost)
			}
			if sum.Merged != totals.Merged || sum.MergedByHand != totals.MergedByHand || sum.Handovers != totals.Handovers ||
				sum.Cost.Known() != totals.Cost.Known() || sum.Cost.Unknown != totals.Cost.Unknown ||
				math.Abs(*sum.Cost.USD-*totals.Cost.USD) > 1e-9 {
				t.Errorf("%s, %s add up to %+v, want %+v", zone, part, sum, totals)
			}
		}
		var working, waiting time.Duration
		for _, f := range days {
			working += max(seconds(f.Working), 0)
			waiting += max(seconds(f.Waiting), 0)
		}
		for _, f := range repos {
			working -= max(seconds(f.Working), 0)
			waiting -= max(seconds(f.Waiting), 0)
		}
		if working != 0 || waiting != 0 {
			t.Errorf("%s: the days and repositories differ by %s working, %s waiting", zone, working, waiting)
		}
	}

	got := w.trends(reader, since, until, until, "UTC", "")
	first, next := got.Days[0], got.Days[1]
	if first.Merged != 1 || seconds(first.MedianLead) != 20*time.Minute || first.Cost.Known() != 2 ||
		seconds(first.Working) != 20*time.Minute {
		t.Errorf("first day: %+v", first)
	}
	if next.MergedByHand != 1 || next.Handovers != 1 || next.MedianLead != nil || next.Cost.USD != nil ||
		seconds(next.Working) != 10*time.Minute {
		t.Errorf("second day: %+v", next)
	}
	if len(got.Repos) != 2 || got.Repos[0].Repo != "GravionLabs/other" || got.Repos[0].Merged != 1 ||
		got.Repos[0].Cost.USD != nil || got.Repos[0].Cost.Unknown != 1 || seconds(got.Repos[1].MedianLead) != 20*time.Minute {
		t.Errorf("repositories: %+v", got.Repos)
	}
	if got := w.trends(reader, since, until, until, "UTC", repo); len(got.Repos) != 1 || got.Repos[0].Repo != repo {
		t.Errorf("one repository: %+v", got.Repos)
	}
}

func TestAFigureWithoutDataIsNilAndNoDayIsInTheFuture(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.keep(ref(1))
	since, until := minute(-2*24*60), minute(5*24*60)
	got := w.trends(store.Reader{All: true}, since, until, minute(30), "UTC", "")
	if len(got.Days) != 3 || got.Days[2].Day != "2030-01-02" {
		t.Fatalf("days: %+v", got.Days)
	}
	if d := got.Days[0]; d.Working != nil || d.Waiting != nil || d.MedianLead != nil || d.Cost.USD != nil {
		t.Errorf("a day without data: %+v", d)
	}
	// Today counts up to now.
	if d := got.Days[2]; seconds(d.Waiting) < 30*time.Minute || seconds(d.Waiting) > 30*time.Minute+time.Second {
		t.Errorf("today: waiting %s", seconds(d.Waiting))
	}
	if len(got.Workers) != 1 || len(got.Workers[0].Days) != 3 || got.Workers[0].Days[2].Busy != nil {
		t.Errorf("a worker without a session: %+v", got.Workers)
	}
	// A period that has not begun.
	got = w.trends(store.Reader{All: true}, minute(24*60), until, minute(30), "UTC", "")
	if len(got.Days) != 0 || len(got.Repos) != 0 || len(got.Workers) != 1 || len(got.Workers[0].Days) != 0 {
		t.Errorf("in the future: %+v", got)
	}
}

func TestTheUseOfTheWorkersTheReaderSees(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.accept(0, ref(2))
	w.keep(ref(1), ref(2))
	// Two sessions at a time, one of them over midnight.
	a := w.start(midnight-20, ref(1), flow.RoleImplement)
	b := w.start(midnight-20, ref(2), flow.RoleImplement)
	w.end(midnight-19, b, protocol.OutcomeSucceeded, 0)
	_, err := w.store.Heartbeat(w.ctx, w.worker, a.LeaseRef)
	w.must(err)
	w.end(midnight+10, a, protocol.OutcomeSucceeded, 0)
	since, until := minute(0), minute(second)
	for name, reader := range map[string]store.Reader{"the owner": {User: "owner"}, "all": {All: true}} {
		got := w.trends(reader, since, until, until, "UTC", "")
		if len(got.Workers) != 1 {
			t.Fatalf("%s: %+v", name, got.Workers)
		}
		worker := got.Workers[0]
		if worker.User != "owner" || worker.Name != "mac" || worker.Slots != 2 ||
			seconds(worker.Days[0].Busy) != 21*time.Minute || seconds(worker.Days[1].Busy) != 10*time.Minute {
			t.Errorf("%s: %+v", name, worker)
		}
	}
	if got := w.trends(store.Reader{User: "guest"}, since, until, until, "UTC", ""); len(got.Workers) != 0 || len(got.Repos) != 0 {
		t.Errorf("another user: %+v", got)
	}
}

func TestARevokedWorkerIsNamedOnlyWithASessionInThePeriod(t *testing.T) {
	w := newWorld(t)
	w.accept(0, ref(1))
	w.keep(ref(1))
	job := w.start(1, ref(1), flow.RoleImplement)
	w.end(11, job, protocol.OutcomeSucceeded, 0)
	w.must(w.store.RevokeToken(w.ctx, "owner", "mac"))
	all := store.Reader{All: true}
	if got := w.trends(all, minute(0), minute(60), minute(60), "UTC", ""); len(got.Workers) != 1 {
		t.Errorf("with its session: %+v", got.Workers)
	}
	if got := w.trends(all, minute(20), minute(60), minute(60), "UTC", ""); len(got.Workers) != 0 {
		t.Errorf("without a session: %+v", got.Workers)
	}
}
