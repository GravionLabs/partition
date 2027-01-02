package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// cacheWorld is a cache with a clock the test sets and work that counts.
type cacheWorld struct {
	t     *testing.T
	cache totalsCache
	log   syncBuffer
	mu    sync.Mutex
	now   time.Time
	works int
	err   error
	// hold, when set, keeps work from ending until it is closed.
	hold chan struct{}
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newCacheWorld(t *testing.T) *cacheWorld {
	w := &cacheWorld{t: t, now: start}
	w.cache.log = slog.New(slog.NewTextHandler(&w.log, nil))
	return w
}

func (w *cacheWorld) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *cacheWorld) advance(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

// get asks for one answer; its data is the number of the work that made it.
func (w *cacheWorld) get(ctx context.Context) (string, error) {
	data, err := w.cache.get(ctx, totalsKey{repo: "a"}, w.clock, func() ([]byte, time.Time, error) {
		w.mu.Lock()
		w.works++
		n, at, err, hold := w.works, w.now, w.err, w.hold
		w.mu.Unlock()
		if hold != nil {
			<-hold
		}
		return []byte(string(rune('0' + n))), at, err
	})
	return string(data), err
}

func (w *cacheWorld) want(data string) {
	w.t.Helper()
	got, err := w.get(context.Background())
	if err != nil || got != data {
		w.t.Errorf("got %q %v, want %q", got, err, data)
	}
}

func (w *cacheWorld) worked() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.works
}

func (w *cacheWorld) idle() {
	w.t.Helper()
	idle(w.t, &w.cache)
}

// idle waits until no work of the cache is running.
func idle(t *testing.T, cache *totalsCache) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		cache.mu.Lock()
		running := false
		for _, a := range cache.answers {
			running = running || a.running != nil
		}
		cache.mu.Unlock()
		if !running {
			return
		}
	}
	t.Fatal("the work did not end")
}

func (w *cacheWorld) set(hold chan struct{}, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hold, w.err = hold, err
}

func TestAnOlderAnswerIsGivenAtOnceWhileOneNewIsWorkedOut(t *testing.T) {
	t.Parallel()
	w := newCacheWorld(t)
	w.want("1")
	w.advance(totalsKept - time.Second)
	w.want("1")
	if n := w.worked(); n != 1 {
		t.Fatalf("worked %d times within %s", n, totalsKept)
	}

	// Work that does not end holds nobody up and is started once.
	hold := make(chan struct{})
	w.set(hold, nil)
	w.advance(totalsStale - totalsKept + time.Second)
	for range 5 {
		w.want("1")
	}
	close(hold)
	w.idle()
	if n := w.worked(); n != 2 {
		t.Errorf("worked %d times, want 2", n)
	}
	w.want("2")
}

func TestARequestWaitsWithoutAnAnswerOrWithOneThatIsTooOld(t *testing.T) {
	t.Parallel()
	w := newCacheWorld(t)
	for i, data := range []string{"1", "2"} {
		if i > 0 {
			w.advance(totalsStale + time.Second)
		}
		hold := make(chan struct{})
		w.set(hold, nil)
		done := make(chan string)
		go func() {
			got, _ := w.get(context.Background())
			done <- got
		}()
		select {
		case got := <-done:
			t.Fatalf("got %q before the work ended", got)
		case <-time.After(50 * time.Millisecond):
		}
		close(hold)
		if got := <-done; got != data {
			t.Errorf("got %q, want %q", got, data)
		}
	}

	// A request that is given up waits no longer.
	w.advance(totalsStale + time.Second)
	hold := make(chan struct{})
	w.set(hold, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.get(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	close(hold)
	w.idle()
}

func TestAFailedReadBesideAnAnswerIsLoggedAndTriedAgain(t *testing.T) {
	t.Parallel()
	w := newCacheWorld(t)
	w.want("1")
	w.advance(totalsKept)
	w.set(nil, errors.New("no database"))
	w.want("1")
	w.idle()
	if log := w.log.String(); !strings.Contains(log, "figures of a period not read") || !strings.Contains(log, "no database") {
		t.Errorf("log: %q", log)
	}
	// The kept answer is still there, and the next request tries again.
	w.set(nil, nil)
	w.want("1")
	w.idle()
	if n := w.worked(); n != 3 {
		t.Errorf("worked %d times, want 3", n)
	}
	w.want("3")
}

func TestAnswersThatAreTooOldAreRemoved(t *testing.T) {
	t.Parallel()
	w := newCacheWorld(t)
	w.want("1")
	w.advance(totalsStale)
	w.cache.prune(w.clock())
	if len(w.cache.answers) != 1 {
		t.Fatalf("%d answers after %s, want 1", len(w.cache.answers), totalsStale)
	}
	w.advance(time.Second)
	w.cache.prune(w.clock())
	if len(w.cache.answers) != 0 {
		t.Errorf("%d answers are kept past %s", len(w.cache.answers), totalsStale)
	}
}

// countReads counts the reads of the log, and each lasts until release is
// closed.
func countReads(s *Server, release <-chan struct{}) *atomic.Int32 {
	var reads atomic.Int32
	readPeriod := s.figures.readPeriod
	s.figures.readPeriod = func(ctx context.Context, reader store.Reader, users map[string]string,
		since, until, now time.Time, name string) (*report.Period, error) {
		reads.Add(1)
		<-release
		return readPeriod(ctx, reader, users, since, until, now, name)
	}
	return &reads
}

// together sends the requests at the same time and lets the reads go on once
// all of them are under way.
func (w *reportWorld) together(release chan struct{}, requests [][2]string) []string {
	w.t.Helper()
	bodies := make([]string, len(requests))
	var wg sync.WaitGroup
	for i, r := range requests {
		wg.Go(func() {
			resp := get(w.t, w.ctx, w.http.Client(), w.http.URL+r[1], r[0])
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != http.StatusOK {
				w.t.Errorf("%s: %d %s %v", r[1], resp.StatusCode, body, err)
			}
			bodies[i] = string(body)
		})
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		w.server.figures.kept.mu.Lock()
		waiting := len(w.server.figures.kept.answers)
		w.server.figures.kept.mu.Unlock()
		if waiting == len(requests) {
			break
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("%d of %d requests are under way", waiting, len(requests))
		}
	}
	// Between keeping its place and joining the read a request does nothing
	// that waits.
	time.Sleep(500 * time.Millisecond)
	close(release)
	wg.Wait()
	return bodies
}

// The five requests of a load of the dashboard read the log once per period,
// and give what each of them gives with a read of its own.
func TestALoadOfTheDashboardReadsTheLogOncePerPeriod(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.accept(ownMerged)
	w.session("owner", ownMerged, "implement", 1.5, `{}`)
	w.clock.Advance(10 * time.Minute)
	w.accept(ownHandedOver)
	w.handover(ownHandedOver, "merge_failed")
	token := w.readToken("owner", false)

	since, until := start.Add(-time.Hour), start.Add(23*time.Hour)
	before := since.Add(-24 * time.Hour)
	load := [][2]string{
		{token, trendsPath(since, until, "Europe/Berlin", "")},
		{token, totalsPath(since, until, "")},
		{token, totalsPath(before, since, "")},
		{token, reportPath(since, until, "")},
		{token, reportPath(before, since, "")},
	}
	release := make(chan struct{})
	reads := countReads(w.server, release)
	shared := w.together(release, load)
	if n := reads.Load(); n != 2 {
		t.Errorf("read %d times, want 2", n)
	}

	// Each alone, without a kept answer: the same.
	for i, r := range load {
		w.server.figures.kept.prune(w.clock.Now().Add(totalsStale + time.Second))
		resp := get(t, w.ctx, w.http.Client(), w.http.URL+r[1], r[0])
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		w.must(err)
		if string(body) != shared[i] {
			t.Errorf("%s\nalone:  %s\nshared: %s", r[1], body, shared[i])
		}
	}
	if n := reads.Load(); n != 7 {
		t.Errorf("read %d times, want 7", n)
	}
}

type changedRepositories struct{ ReadRepositories }

func TestNeitherAReadNorAnAnswerIsGivenToAnother(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	for _, ref := range []store.ItemRef{ownMerged, ownHandedOver} {
		w.accept(ref)
	}
	owner, guest := w.readToken("owner", false), w.readToken("guest", false)
	path := reportPath(start, start.Add(time.Hour), "")
	release := make(chan struct{})
	reads := countReads(w.server, release)

	// At the same time: a read per reader.
	var wg sync.WaitGroup
	items := map[string]int{}
	var mu sync.Mutex
	for _, token := range []string{owner, guest} {
		wg.Go(func() {
			resp := get(t, w.ctx, w.http.Client(), w.http.URL+path, token)
			defer resp.Body.Close()
			var got protocol.ReadReport
			if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
				t.Error(err)
			}
			mu.Lock()
			items[token] = len(got.Items)
			mu.Unlock()
		})
	}
	for deadline := time.Now().Add(10 * time.Second); reads.Load() < 2 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wg.Wait()
	if reads.Load() != 2 || items[owner] != 2 || items[guest] != 0 {
		t.Errorf("%d reads, %d items of the owner, %d of the guest", reads.Load(), items[owner], items[guest])
	}

	// Kept: the same reader reads no more, also once the repositories changed
	// it does.
	ask := func(want int32) {
		t.Helper()
		resp := get(t, w.ctx, w.http.Client(), w.http.URL+path, owner)
		resp.Body.Close()
		if n := reads.Load(); n != want {
			t.Errorf("read %d times, want %d", n, want)
		}
	}
	ask(2)
	set := w.server.figures.repositories()
	w.server.figures.repositories = func() ReadRepositories { return changedRepositories{set} }
	ask(3)
}

// A period that ends later counts a base that is still red up to the read.
func TestAStillRedBaseCountsUpToTheRead(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	red := w.clock.Now()
	w.add(nil, events.SourceGitHub, events.BaseRed, `{"repo":"`+repo+`"}`)
	w.clock.Advance(time.Hour)
	got, body := w.report(w.readToken("owner", false), "")
	if len(got.Bases) != 1 || got.Bases[0].RedSeconds != int64(w.clock.Now().Sub(red)/time.Second) || !got.Bases[0].RedAtEnd {
		t.Errorf("report: %s", body)
	}
	if !got.Until.Equal(start.Add(24*time.Hour)) || !got.ReadAt.Equal(w.clock.Now()) {
		t.Errorf("until %s, read at %s", got.Until, got.ReadAt)
	}
}
