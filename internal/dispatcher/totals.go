// GET /v1/totals (docs/read.md): the figures of a period. A report reads the
// whole log of the period, so an answer is kept for a short time, and requests
// for the same one wait for one read. GET /v1/trends and /v1/report are kept in
// the same way.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// totalsKept is how long an answer of GET /v1/totals, /v1/trends or /v1/report
// is given again.
const totalsKept = 30 * time.Second

// totalsKey names a kept answer. It holds the whole reader, so nobody gets
// what was worked out for another.
type totalsKey struct {
	reader       store.Reader
	since, until int64
	repo         string
	// zone is the time zone of the days; the totals have none.
	zone string
	// repositories is the state the answer was worked out with: a kept one is
	// not given once they changed.
	repositories ReadRepositories
}

type totalsAnswer struct {
	// done is closed when data, err and at are set.
	done chan struct{}
	data []byte
	err  error
	at   time.Time
}

// totalsCache keeps the answers; its zero value is empty.
type totalsCache struct {
	mu      sync.Mutex
	answers map[totalsKey]*totalsAnswer
}

// get returns the kept answer of the key, or that of work. While one request
// works, the others of its key wait for it. A failure is not kept.
func (c *totalsCache) get(ctx context.Context, key totalsKey, now func() time.Time,
	work func() ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	for k, a := range c.answers {
		if !a.at.IsZero() && now().Sub(a.at) >= totalsKept {
			delete(c.answers, k)
		}
	}
	a, kept := c.answers[key]
	if !kept {
		if c.answers == nil {
			c.answers = map[totalsKey]*totalsAnswer{}
		}
		a = &totalsAnswer{done: make(chan struct{}), err: errors.New("the figures were not worked out")}
		c.answers[key] = a
	}
	c.mu.Unlock()

	if !kept {
		func() {
			// Also after a panic of work nobody waits forever.
			defer func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				a.at = now()
				if a.err != nil {
					delete(c.answers, key)
				}
				close(a.done)
			}()
			a.data, a.err = work()
		}()
	}
	select {
	case <-a.done:
		return a.data, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Server) totals(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeTotals(w, r, reader)
	}
}

// writeTotals answers GET /v1/totals for a reader, on either listener.
func (s *Server) writeTotals(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	s.writePeriod(w, r, reader, &s.keptTotals,
		func(ctx context.Context, p keptPeriod) ([]byte, error) {
			totals, err := report.ReadTotals(ctx, s.store, reader, p.users, p.since, p.until, p.repo)
			if err != nil {
				return nil, err
			}
			return json.Marshal(protocol.ReadTotals{
				Version: protocol.ReadVersion, Since: p.since, Until: p.until, Repo: p.repo, ReadAt: p.readAt,
				Merged: totals.Merged, MergedByHand: totals.MergedByHand, Handovers: totals.Handovers,
				MedianLeadSeconds: wholeSeconds(totals.MedianLead),

				MedianWaitedForStartSeconds: wholeSeconds(totals.MedianWait),
				MedianStartToMergedSeconds:  wholeSeconds(totals.MedianDelivery),
				P85LeadSeconds:              wholeSeconds(totals.P85Lead),
				P85WaitedForStartSeconds:    wholeSeconds(totals.P85Wait),
				P85StartToMergedSeconds:     wholeSeconds(totals.P85Delivery),
				Cost:                        readCost(totals.Cost),
			})
		})
}

// keptPeriod is what the figures of a period are worked out from.
type keptPeriod struct {
	since, until, readAt time.Time
	repo                 string
	users                map[string]string
}

// writePeriod answers for the figures of since, until and repo, kept in cache.
func (s *Server) writePeriod(w http.ResponseWriter, r *http.Request, reader store.Reader, cache *totalsCache,
	work func(context.Context, keptPeriod) ([]byte, error)) {
	rec := recordOf(r.Context())
	query := r.URL.Query()
	since, errSince := time.Parse(time.RFC3339, query.Get("since"))
	until, errUntil := time.Parse(time.RFC3339, query.Get("until"))
	if errSince != nil || errUntil != nil || !until.After(since) || until.Sub(since) > protocol.MaxTotalsPeriod {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, "since=<time> and a later until=<time> in RFC 3339, at most 90 days apart, are required")
		return
	}
	since, until = since.UTC(), until.UTC()
	repo := query.Get("repo")
	set := s.repositories()
	key := totalsKey{reader: reader, since: since.UnixNano(), until: until.UnixNano(), repo: repo, repositories: set}
	data, err := cache.get(r.Context(), key, s.now, func() ([]byte, error) {
		// Others wait for this read, so it outlasts the request that began it;
		// the store bounds it.
		return work(context.WithoutCancel(r.Context()), keptPeriod{
			since: since, until: until, readAt: s.now().UTC(), repo: repo, users: set.Users(),
		})
	})
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
