// GET /v1/activity (docs/read.md): the merges of a period and its times of
// trouble. An answer is kept as that of the totals.

package dispatcher

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

func (f *periodFigures) activity(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := f.callers.reader(w, r); ok {
		f.writeActivity(w, r, reader)
	}
}

// writeActivity answers GET /v1/activity for a reader, on either listener.
func (f *periodFigures) writeActivity(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	query := r.URL.Query()
	since, errSince := time.Parse(time.RFC3339, query.Get("since"))
	until, errUntil := time.Parse(time.RFC3339, query.Get("until"))
	if errSince != nil || errUntil != nil || !until.After(since) || until.Sub(since) > protocol.MaxActivityPeriod {
		recordOf(r.Context()).set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, "since=<time> and a later until=<time> in RFC 3339, at most 8 days apart, are required")
		return
	}
	users := f.repositories().Users()
	// The read may go on after the request, as that of the period does.
	ctx := context.WithoutCancel(r.Context())
	f.writePeriod(w, r, reader, keptActivity, "", func(period *report.Period, p keptPeriod) ([]byte, error) {
		evs, err := f.store.ReadActivity(ctx, store.ActivityQuery{
			Reader: reader, RepoUsers: users, Repo: p.repo, Since: p.since, ReleaseWaits: flow.ReleaseWaitSteps(),
		})
		if err != nil {
			return nil, err
		}
		activity, err := period.Activity(evs)
		if err != nil {
			return nil, err
		}
		return json.Marshal(readActivity(activity, protocol.ReadActivity{
			Version: protocol.ReadVersion, Since: p.since, Until: p.until, Repo: p.repo, ReadAt: p.readAt,
		}))
	})
}

// readActivity adds the merges and spans to the answer of the read side.
func readActivity(a report.Activity, out protocol.ReadActivity) protocol.ReadActivity {
	out.Merges, out.Spans = []protocol.ReadMerge{}, []protocol.ReadSpan{}
	for _, m := range a.Merges {
		out.Merges = append(out.Merges, protocol.ReadMerge{Time: m.Time.UTC(), Repo: m.Repo, Number: m.Number, Title: m.Title})
	}
	for _, sp := range a.Spans {
		span := protocol.ReadSpan{Kind: sp.Kind, Repo: sp.Repo, Number: sp.Number, From: sp.From, To: sp.To}
		if sp.Kind == protocol.SpanHandover {
			span.Title = &sp.Title
		}
		out.Spans = append(out.Spans, span)
	}
	return out
}
