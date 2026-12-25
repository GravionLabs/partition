// The trends are the figures of a period per day, per repository and per
// worker (docs/read.md, "Trends of a period").

package report

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// TrendFigures are the figures of a day or of a repository.
type TrendFigures struct {
	Merged       int
	MergedByHand int
	Handovers    int
	// MedianLead is of the items partition merged; nil when there is none.
	MedianLead *Seconds
	// MedianWait and MedianDelivery are of those of these items that had a
	// session: the time to the first one and from there to the merge.
	MedianWait, MedianDelivery *Seconds
	// P85Lead, P85Wait and P85Delivery are the 85th percentiles of the same.
	P85Lead, P85Wait, P85Delivery *Seconds
	// Cost is that of the sessions of items that started here and ended in the
	// period.
	Cost Cost
	// Working and Waiting are nil when no item was open: neither merged nor
	// with a person.
	Working, Waiting *Seconds
}

// DayTrend are the figures of a day, as YYYY-MM-DD.
type DayTrend struct {
	Day string
	TrendFigures
}

// RepoTrend are the figures of a repository over the whole period.
type RepoTrend struct {
	Repo string
	TrendFigures
}

// WorkerTrend is the use of the slots of a worker per day.
type WorkerTrend struct {
	User, Name string
	// Slots are those of its last registration, not those of the day.
	Slots int
	Days  []WorkerDay
}

// WorkerDay is the time of all sessions of a worker on a day together; nil
// when it had none.
type WorkerDay struct {
	Day  string
	Busy *Seconds
}

// Trends are the figures of a period per day, repository and worker.
type Trends struct {
	Days    []DayTrend
	Repos   []RepoTrend
	Workers []WorkerTrend
}

// ReadTrends reads the trends of a period, of the items and workers the reader
// may see only; an empty repo means every repository. The days are those of
// location, cut to the period. No day that begins after now is in them.
func ReadTrends(ctx context.Context, s *store.Store, reader store.Reader, repoUsers map[string]string,
	since, until, now time.Time, location *time.Location, repo string) (Trends, error) {
	// What happens at now is in the period; the store keeps microseconds.
	end := now.Add(time.Microsecond)
	if until.Before(end) {
		end = until
	}
	visible, err := s.VisibleItems(ctx, reader, repoUsers)
	if err != nil {
		return Trends{}, err
	}
	// A period that has not begun has no day and no figure; the workers are
	// still named.
	if end.Before(since) {
		end = since
	}
	records, err := s.Records(ctx, since, end, repo, eventTypes,
		events.SourceGitHub, []string{events.BaseRed, events.BaseGreen, events.CheckFlaky}, taskTypes, reviewQuery)
	if err != nil {
		return Trends{}, err
	}
	return buildTrends(records, reader, visible, since, end, location, repo)
}

// trendDay is a day of the period: its date and the part of it in the period.
type trendDay struct {
	date string
	span
}

// trendDays cuts a period into the days of a location. A day lasts from one
// midnight to the next, which is not always 24 hours.
func trendDays(period span, location *time.Location) []trendDay {
	var out []trendDay
	y, m, d := period.from.In(location).Date()
	for date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC); ; date = date.AddDate(0, 0, 1) {
		day := span{startOfDay(date, location), startOfDay(date.AddDate(0, 0, 1), location)}
		if !day.from.Before(period.to) {
			return out
		}
		// A date a location skipped as a whole has no length.
		if c := day.clip(period); c.length() > 0 {
			out = append(out, trendDay{date.Format(time.DateOnly), c})
		}
	}
}

// startOfDay is the first moment of a date in a location, also where the clocks
// skip or repeat midnight. date is midnight UTC of the wanted date.
func startOfDay(date time.Time, location *time.Location) time.Time {
	want := date.Format(time.DateOnly)
	// No location is 36 hours from UTC.
	before, from := date.Unix()-36*3600, date.Unix()+36*3600
	for from-before > 1 {
		mid := before + (from-before)/2
		if time.Unix(mid, 0).In(location).Format(time.DateOnly) < want {
			before = mid
		} else {
			from = mid
		}
	}
	return time.Unix(from, 0).UTC()
}

// tally collects the figures of one day or repository.
type tally struct {
	TrendFigures
	leads            []time.Duration
	waits, delivery  []time.Duration
	open             bool
	working, waiting time.Duration
}

func (t *tally) figures() TrendFigures {
	out := t.TrendFigures
	out.MedianLead = median(t.leads)
	out.MedianWait, out.MedianDelivery = median(t.waits), median(t.delivery)
	out.P85Lead, out.P85Wait, out.P85Delivery = p85(t.leads), p85(t.waits), p85(t.delivery)
	if t.open {
		working, waiting := Seconds(t.working), Seconds(t.waiting)
		out.Working, out.Waiting = &working, &waiting
	}
	return out
}

// add counts what an item did within a span.
func (t *tally) add(item Item, in span) {
	within := func(at time.Time) bool { return !at.Before(in.from) && at.Before(in.to) }
	for _, at := range item.handedOverAt {
		if within(at) {
			t.Handovers++
		}
	}
	if item.inPeriod && within(*item.MergedAt) {
		switch item.Outcome {
		case Merged:
			t.Merged++
			t.leads = append(t.leads, time.Duration(*item.Lead))
			if item.WaitedForStart != nil {
				t.waits = append(t.waits, time.Duration(*item.WaitedForStart))
				t.delivery = append(t.delivery, time.Duration(*item.StartToMerged))
			}
		case MergedByHand:
			t.MergedByHand++
		}
	}
	var open time.Duration
	for _, o := range item.open {
		open += o.clip(in).length()
	}
	if open == 0 {
		return
	}
	var working []span
	for _, w := range item.working {
		working = append(working, w.clip(in))
	}
	worked := union(working)
	t.open = true
	t.working += worked
	t.waiting += open - worked
}

// buildTrends cuts the figures of one read of the log into days, so that the
// days add up to the totals of the period.
func buildTrends(records store.Records, reader store.Reader, visible map[store.ItemRef]bool,
	since, until time.Time, location *time.Location, repo string) (Trends, error) {
	period := span{since, until}
	seen := ofItems(records, visible)
	r, err := build(seen, since, until, repo)
	if err != nil {
		return Trends{}, err
	}
	days := trendDays(period, location)
	perDay := make([]tally, len(days))
	perRepo := map[string]*tally{}
	ofRepo := func(name string) *tally {
		if perRepo[name] == nil {
			perRepo[name] = &tally{}
		}
		return perRepo[name]
	}
	for _, item := range r.Items {
		var whole tally
		whole.add(item, period)
		// An item of which nothing falls in the period, such as one merged
		// before it, gives its repository no entry.
		if !whole.open && whole.Handovers+whole.Merged+whole.MergedByHand == 0 {
			continue
		}
		ofRepo(item.Repo).add(item, period)
		for i, d := range days {
			perDay[i].add(item, d.span)
		}
	}
	// The cost is that of the totals: of the sessions that started in the
	// period and ended in it, on the day they started.
	for _, s := range seen.Sessions {
		s = asOf(s, until)
		if s.Item.Kind != store.KindIssue || s.LeasedAt.Before(since) || s.ReleasedAt == nil {
			continue
		}
		ofRepo(s.Item.Repo).Cost.add(s)
		for i, d := range days {
			if !s.LeasedAt.Before(d.from) && s.LeasedAt.Before(d.to) {
				perDay[i].Cost.add(s)
			}
		}
	}

	out := Trends{Days: []DayTrend{}, Repos: []RepoTrend{}, Workers: []WorkerTrend{}}
	for i, d := range days {
		out.Days = append(out.Days, DayTrend{d.date, perDay[i].figures()})
	}
	for _, name := range slices.Sorted(maps.Keys(perRepo)) {
		out.Repos = append(out.Repos, RepoTrend{name, perRepo[name].figures()})
	}
	out.Workers = workerTrends(records, reader, days, until)
	return out, nil
}

// workerTrends gives the use of the workers the reader sees, as in the state:
// their own, or all. A worker takes its slots for every session, so also for
// tasks. A revoked worker is named only when it had a session in the period.
func workerTrends(records store.Records, reader store.Reader, days []trendDay, until time.Time) []WorkerTrend {
	sessions := map[string][]span{}
	for _, s := range records.Sessions {
		sessions[s.Worker] = append(sessions[s.Worker], spanOf(asOf(s, until), until))
	}
	out := []WorkerTrend{}
	for _, w := range records.Workers {
		if !reader.All && w.User != reader.User {
			continue
		}
		if w.Revoked && len(sessions[w.Worker]) == 0 {
			continue
		}
		trend := WorkerTrend{User: w.User, Name: strings.TrimPrefix(w.Worker, w.User+"/"), Slots: w.Slots, Days: []WorkerDay{}}
		for _, d := range days {
			var busy time.Duration
			for _, s := range sessions[w.Worker] {
				busy += s.clip(d.span).length()
			}
			day := WorkerDay{Day: d.date}
			if busy > 0 {
				sum := Seconds(busy)
				day.Busy = &sum
			}
			trend.Days = append(trend.Days, day)
		}
		out = append(out, trend)
	}
	return out
}
