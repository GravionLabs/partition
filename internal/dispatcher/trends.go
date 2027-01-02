// GET /v1/trends (docs/read.md): the figures of a period per day, repository
// and worker. An answer is kept as that of the totals.

package dispatcher

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func (f *periodFigures) trends(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := f.callers.reader(w, r); ok {
		f.writeTrends(w, r, reader)
	}
}

// writeTrends answers GET /v1/trends for a reader, on either listener.
func (f *periodFigures) writeTrends(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	rec := recordOf(r.Context())
	query := r.URL.Query()
	refuse := func(message string) {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, message)
	}
	zone := query.Get("time_zone")
	location, errZone := time.LoadLocation(zone)
	// "" is UTC and Local the zone of the server to Go; neither names one.
	if errZone != nil || zone == "" || zone == "Local" {
		refuse("time_zone=<name> of the time zone database, such as Europe/Berlin, is required")
		return
	}
	f.writePeriod(w, r, reader, keptTrends, zone, func(period *report.Period, p keptPeriod) ([]byte, error) {
		trends, err := period.Trends(location)
		if err != nil {
			return nil, err
		}
		return json.Marshal(readTrends(trends, protocol.ReadTrends{
			Version: protocol.ReadVersion, Since: p.since, Until: p.until, TimeZone: zone, Repo: p.repo, ReadAt: p.readAt,
		}))
	})
}

// readTrends adds the figures to the answer of the read side.
func readTrends(t report.Trends, out protocol.ReadTrends) protocol.ReadTrends {
	out.Days, out.Repos, out.Workers = []protocol.ReadTrendDay{}, []protocol.ReadTrendRepo{}, []protocol.ReadTrendWorker{}
	for _, d := range t.Days {
		out.Days = append(out.Days, protocol.ReadTrendDay{Day: d.Day, ReadTrendFigures: readFigures(d.TrendFigures)})
	}
	for _, r := range t.Repos {
		out.Repos = append(out.Repos, protocol.ReadTrendRepo{Repo: r.Repo, ReadTrendFigures: readFigures(r.TrendFigures)})
	}
	for _, w := range t.Workers {
		worker := protocol.ReadTrendWorker{User: w.User, Name: w.Name, SlotsLastRegistered: w.Slots, Days: []protocol.ReadTrendWorkerDay{}}
		for _, d := range w.Days {
			worker.Days = append(worker.Days, protocol.ReadTrendWorkerDay{Day: d.Day, BusySeconds: wholeSeconds(d.Busy)})
		}
		out.Workers = append(out.Workers, worker)
	}
	return out
}

func readFigures(f report.TrendFigures) protocol.ReadTrendFigures {
	return protocol.ReadTrendFigures{
		Merged: f.Merged, MergedByHand: f.MergedByHand, Handovers: f.Handovers,
		MedianLeadSeconds: wholeSeconds(f.MedianLead),

		MedianWaitedForStartSeconds: wholeSeconds(f.MedianWait),
		MedianStartToMergedSeconds:  wholeSeconds(f.MedianDelivery),
		P85LeadSeconds:              wholeSeconds(f.P85Lead),
		P85WaitedForStartSeconds:    wholeSeconds(f.P85Wait),
		P85StartToMergedSeconds:     wholeSeconds(f.P85Delivery),
		Cost:                        readCost(f.Cost),
		WorkingSeconds:              wholeSeconds(f.Working),
		WaitingSeconds:              wholeSeconds(f.Waiting),
	}
}

func readCost(c report.Cost) protocol.ReadCost {
	return protocol.ReadCost{USD: c.USD, Sessions: c.Known() + c.Unknown, SessionsWithCost: c.Known()}
}

// wholeSeconds is a duration rounded to seconds, nil for none.
func wholeSeconds(d *report.Seconds) *int64 {
	if d == nil {
		return nil
	}
	seconds := int64(time.Duration(*d).Round(time.Second) / time.Second)
	return &seconds
}
