// GET /v1/totals (docs/read.md): the figures of a period. A report reads the
// whole log of the period, so an answer is kept: a young one is given again, an
// older one is given at once while a new one is worked out. GET /v1/trends,
// /v1/report and /v1/activity are kept in the same way, and the four share the
// read of the log.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// totalsKept is how long an answer of GET /v1/totals, /v1/trends,
	// /v1/report or /v1/activity is given again without a new read.
	totalsKept = 30 * time.Second
	// totalsStale is how old a kept answer may be that is given while a new one
	// is worked out. An older one is removed.
	totalsStale = 10 * time.Minute
)

// The answers that are kept.
const (
	keptTotals   = "totals"
	keptTrends   = "trends"
	keptReport   = "report"
	keptActivity = "activity"
	keptFigures  = "item-figures"
)

// totalsKey names a kept answer or, without kind and zone, a read of the log.
// It holds the whole reader, so nobody gets what was worked out for another.
type totalsKey struct {
	kind         string
	reader       store.Reader
	since, until int64
	repo         string
	// variant is what else the answer was worked out with: the time zone of the
	// days of the trends, the targets of the report.
	variant string
	// repositories is the state the answer was worked out with: a kept one is
	// not given once they changed.
	repositories ReadRepositories
}

// totalsRun is an answer that is being worked out.
type totalsRun struct {
	// done is closed when data and err are set.
	done chan struct{}
	data []byte
	err  error
}

type totalsAnswer struct {
	// data is the last answer that was worked out, nil for none, and at the
	// time of its figures.
	data []byte
	at   time.Time
	// running is the one being worked out, nil for none.
	running *totalsRun
}

// totalsCache keeps the answers; its zero value is empty.
type totalsCache struct {
	// log gets the failures of the reads nobody waits for.
	log     *slog.Logger
	mu      sync.Mutex
	answers map[totalsKey]*totalsAnswer
}

// prune removes the answers that are too old to be given.
func (c *totalsCache) prune(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
}

func (c *totalsCache) pruneLocked(now time.Time) {
	for k, a := range c.answers {
		if a.data != nil && now.Sub(a.at) > totalsStale {
			a.data = nil
		}
		if a.data == nil && a.running == nil {
			delete(c.answers, k)
		}
	}
}

// get returns the kept answer of the key when it is young enough, and starts
// work beside it when it is older than totalsKept; without a kept one it waits
// for work. work also says of when its figures are. Only one work of a key runs
// at a time. A failure is not kept and leaves the kept answer.
func (c *totalsCache) get(ctx context.Context, key totalsKey, now func() time.Time,
	work func() ([]byte, time.Time, error)) ([]byte, error) {
	at := now()
	c.mu.Lock()
	c.pruneLocked(at)
	a := c.answers[key]
	if a == nil {
		if c.answers == nil {
			c.answers = map[totalsKey]*totalsAnswer{}
		}
		a = &totalsAnswer{}
		c.answers[key] = a
	}
	data := a.data
	if data != nil && at.Sub(a.at) < totalsKept {
		c.mu.Unlock()
		return data, nil
	}
	run := a.running
	if run == nil {
		run = &totalsRun{done: make(chan struct{})}
		a.running = run
		go c.work(key, a, run, data != nil, work)
	}
	c.mu.Unlock()
	if data != nil {
		return data, nil
	}
	select {
	case <-run.done:
		return run.data, run.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// work runs work for an answer and keeps what it gives.
func (c *totalsCache) work(key totalsKey, a *totalsAnswer, run *totalsRun, background bool,
	work func() ([]byte, time.Time, error)) {
	var at time.Time
	defer func() {
		// No request is below this goroutine to recover a panic.
		if p := recover(); p != nil {
			run.err = fmt.Errorf("the figures were not worked out: %v", p)
		}
		if run.err != nil && background && c.log != nil {
			c.log.Error("figures of a period not read", "answer", key.kind, "repo", key.repo, "error", run.err)
		}
		c.mu.Lock()
		a.running = nil
		if run.err == nil {
			a.data, a.at = run.data, at
		} else if a.data == nil {
			delete(c.answers, key)
		}
		close(run.done)
		c.mu.Unlock()
	}()
	run.data, at, run.err = work()
}

// periodRead is a read of the log that is running.
type periodRead struct {
	// done is closed when period and err are set.
	done   chan struct{}
	period *report.Period
	err    error
}

// periodReads lets those that ask for the same read at the same time share it;
// its zero value is empty. Nothing is kept once a read ended.
type periodReads struct {
	mu      sync.Mutex
	running map[totalsKey]*periodRead
}

func (p *periodReads) do(key totalsKey, read func() (*report.Period, error)) (*report.Period, error) {
	p.mu.Lock()
	r, shared := p.running[key]
	if !shared {
		if p.running == nil {
			p.running = map[totalsKey]*periodRead{}
		}
		r = &periodRead{done: make(chan struct{}), err: errors.New("the log was not read")}
		p.running[key] = r
	}
	p.mu.Unlock()
	if shared {
		<-r.done
		return r.period, r.err
	}
	// Also after a panic of read nobody waits forever.
	defer func() {
		p.mu.Lock()
		delete(p.running, key)
		p.mu.Unlock()
		close(r.done)
	}()
	r.period, r.err = read()
	return r.period, r.err
}

// figureStore is what the figures read beside the log of the period;
// *store.Store is one.
type figureStore interface {
	Targets(ctx context.Context) (store.Targets, error)
	ReadActivity(ctx context.Context, q store.ActivityQuery) ([]store.Event, error)
}

// periodFigures answers for the figures of a period: the totals, trends,
// report, activity and figures of the items.
type periodFigures struct {
	callers      *callers
	store        figureStore
	repositories func() ReadRepositories
	now          func() time.Time
	kept         totalsCache
	reads        periodReads
	// readPeriod reads the log for the answers kept above.
	readPeriod readOfPeriod
}

// periodRoutes adds the reads of a period to the listener of the workers.
func (f *periodFigures) periodRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+protocol.PathTotals, f.totals)
	mux.HandleFunc("GET "+protocol.PathTrends, f.trends)
	mux.HandleFunc("GET "+protocol.PathReport, f.periodReport)
	mux.HandleFunc("GET "+protocol.PathActivity, f.activity)
	mux.HandleFunc("GET "+protocol.PathItemFigures, f.itemFigures)
}

func (f *periodFigures) totals(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := f.callers.reader(w, r); ok {
		f.writeTotals(w, r, reader)
	}
}

// writeTotals answers GET /v1/totals for a reader, on either listener.
func (f *periodFigures) writeTotals(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	f.writePeriod(w, r, reader, keptTotals, "", func(period *report.Period, p keptPeriod) ([]byte, error) {
		totals, err := period.Totals()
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
}

// readOfPeriod is a read of the log with the time it was made at; readLog is
// that of the store.
type readOfPeriod = func(context.Context, store.Reader, map[string]string,
	time.Time, time.Time, time.Time, string) (*report.Period, error)

func readLog(s *store.Store) readOfPeriod {
	return func(ctx context.Context, reader store.Reader, users map[string]string,
		since, until, now time.Time, repo string) (*report.Period, error) {
		return report.ReadPeriod(ctx, s, reader, users, since, until, now, repo)
	}
}

// writePeriod answers for the figures of since, until and repo, kept as kind
// and built by work from a read of the log.
func (f *periodFigures) writePeriod(w http.ResponseWriter, r *http.Request, reader store.Reader, kind, variant string,
	work func(*report.Period, keptPeriod) ([]byte, error)) {
	rec := recordOf(r.Context())
	query := r.URL.Query()
	since, errSince := time.Parse(time.RFC3339, query.Get("since"))
	until, errUntil := time.Parse(time.RFC3339, query.Get("until"))
	if errSince != nil || errUntil != nil || !until.After(since) || until.Sub(since) > protocol.MaxTotalsPeriod {
		rec.set(func(r *record) { r.outcome = "invalid" })
		httpError(w, http.StatusBadRequest, "since=<time> and a later until=<time> in RFC 3339, at most 90 days apart, are required")
		return
	}
	f.writeKept(w, r, reader, kind, variant, keptPeriod{since: since.UTC(), until: until.UTC(), repo: query.Get("repo")}, work)
}

// writeKept answers with what work builds from a read of the log of the period
// and repository of p, kept as kind.
func (f *periodFigures) writeKept(w http.ResponseWriter, r *http.Request, reader store.Reader, kind, variant string,
	p keptPeriod, work func(*report.Period, keptPeriod) ([]byte, error)) {
	rec := recordOf(r.Context())
	since, until, repo := p.since, p.until, p.repo
	set := f.repositories()
	read := totalsKey{reader: reader, since: since.UnixNano(), until: until.UnixNano(), repo: repo, repositories: set}
	key := read
	key.kind, key.variant = kind, variant
	// Others wait for the read, and it may go on after the answer, so it
	// outlasts the request that began it; the store bounds it.
	ctx := context.WithoutCancel(r.Context())
	data, err := f.kept.get(r.Context(), key, f.now, func() ([]byte, time.Time, error) {
		period, err := f.reads.do(read, func() (*report.Period, error) {
			return f.readPeriod(ctx, reader, set.Users(), since, until, f.now().UTC(), repo)
		})
		if err != nil {
			return nil, time.Time{}, err
		}
		data, err := work(period, keptPeriod{since: since, until: until, readAt: period.ReadAt, repo: repo})
		return data, period.ReadAt, err
	})
	if err != nil {
		f.callers.internal(w, r, err)
		return
	}
	rec.set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
