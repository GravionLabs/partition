// GET /v1/item-figures (docs/read.md): the figures of every item, kept as the
// totals are.

package dispatcher

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// The figures of an item are of its whole time, so the read of the log reaches
// from before the first event to after the last.
var (
	figuresSince = time.Unix(0, 0).UTC()
	figuresUntil = time.Date(9999, time.January, 1, 0, 0, 0, 0, time.UTC)
)

func (f *periodFigures) itemFigures(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := f.callers.reader(w, r); ok {
		f.writeItemFigures(w, r, reader)
	}
}

// writeItemFigures answers GET /v1/item-figures for a reader, on either
// listener.
func (f *periodFigures) writeItemFigures(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	all := keptPeriod{since: figuresSince, until: figuresUntil}
	f.writeKept(w, r, reader, keptFigures, "", all, func(period *report.Period, p keptPeriod) ([]byte, error) {
		figures, err := period.ItemFigures()
		if err != nil {
			return nil, err
		}
		out := protocol.ReadItemFigures{Version: protocol.ReadVersion, ReadAt: p.readAt, Items: []protocol.ReadItemFigure{}}
		for _, f := range figures {
			out.Items = append(out.Items, protocol.ReadItemFigure{
				Repo: f.Repo, Number: f.Number, StartedAt: f.StartedAt, FinishedAt: f.FinishedAt,
				WaitSeconds: *wholeSeconds((*report.Seconds)(&f.Wait)), WorkedSeconds: *wholeSeconds((*report.Seconds)(&f.Worked)),
				LaterWaitsSeconds: *wholeSeconds((*report.Seconds)(&f.LaterWaits)), ReviewRounds: f.ReviewRounds,
				CostUSD: f.Cost.USD, SessionsWithoutCost: f.Cost.Unknown,
			})
		}
		return json.Marshal(out)
	})
}

// periodPersonRoutes adds the reads of a period to the web listener, each for
// the person of an access token.
func (f *periodFigures) periodPersonRoutes(mux *http.ServeMux, verifier *webauth.Verifier) {
	mux.HandleFunc("GET "+protocol.PathTotals, func(w http.ResponseWriter, r *http.Request) {
		if reader, _, ok := f.callers.person(w, r, verifier); ok {
			f.writeTotals(w, r, reader)
		}
	})
	mux.HandleFunc("GET "+protocol.PathReport, func(w http.ResponseWriter, r *http.Request) {
		if reader, _, ok := f.callers.person(w, r, verifier); ok {
			f.writeReport(w, r, reader)
		}
	})
	mux.HandleFunc("GET "+protocol.PathItemFigures, func(w http.ResponseWriter, r *http.Request) {
		if reader, _, ok := f.callers.person(w, r, verifier); ok {
			f.writeItemFigures(w, r, reader)
		}
	})
	mux.HandleFunc("GET "+protocol.PathTrends, func(w http.ResponseWriter, r *http.Request) {
		if reader, _, ok := f.callers.person(w, r, verifier); ok {
			f.writeTrends(w, r, reader)
		}
	})
	mux.HandleFunc("GET "+protocol.PathActivity, func(w http.ResponseWriter, r *http.Request) {
		if reader, _, ok := f.callers.person(w, r, verifier); ok {
			f.writeActivity(w, r, reader)
		}
	})
}
