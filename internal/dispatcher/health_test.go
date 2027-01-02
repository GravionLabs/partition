package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// unreachableStore is a store whose database takes no connection; its error
// holds details that no answer may repeat.
func unreachableStore(t *testing.T) *store.Store {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://somebody@127.0.0.1:1/secretdb?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// healthSetup is a server whose store, loops and clock the test sets.
type healthSetup struct {
	server  *Server
	clock   *fakeClock
	log     *logBuffer
	down    atomic.Bool
	pings   atomic.Int32
	mu      sync.Mutex
	reactor time.Time
	reader  time.Time
}

func (h *healthSetup) passed(at *time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	*at = h.clock.Now()
}

func (h *healthSetup) loop(at *time.Time, every time.Duration) *Loop {
	return &Loop{Every: every, LastGood: func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return *at
	}}
}

func newHealth(t *testing.T, github bool) *healthSetup {
	t.Helper()
	h := &healthSetup{clock: &fakeClock{now: start}, log: &logBuffer{}}
	opts := Options{
		Store: unreachableStore(t), Now: h.clock.Now, Logger: slog.New(slog.NewTextHandler(h.log, nil)),
		Reactor: h.loop(&h.reactor, 30*time.Second),
	}
	if github {
		opts.Reader = h.loop(&h.reader, 5*time.Minute)
	}
	server, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	server.health.ping = func(context.Context) error {
		h.pings.Add(1)
		if h.down.Load() {
			return errors.New("connect to secretdb at 10.1.2.3 refused")
		}
		return nil
	}
	h.server = server
	return h
}

// ask asks a listener for its health without a token.
func ask(t *testing.T, handler http.Handler) (int, string) {
	t.Helper()
	ts := httptest.NewServer(handler)
	defer ts.Close()
	res, err := http.Get(ts.URL + protocol.PathHealth)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, strings.TrimSpace(string(body))
}

// wantHealth asks both listeners and compares the status and the failing
// parts.
func (h *healthSetup) wantHealth(t *testing.T, parts []string, failing ...string) {
	t.Helper()
	for name, handler := range map[string]http.Handler{"workers": h.server.Handler(), "web": h.server.WebHandler()} {
		status, body := ask(t, handler)
		var got []map[string]string
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: %d %q: %v", name, status, body, err)
		}
		var names, bad []string
		for _, p := range got {
			if len(p) != 2 || (p["state"] != "ok" && p["state"] != "failing") {
				t.Errorf("%s: the answer holds more than names and states: %s", name, body)
			}
			names = append(names, p["name"])
			if p["state"] == "failing" {
				bad = append(bad, p["name"])
			}
		}
		if !slices.Equal(names, parts) || !slices.Equal(bad, failing) {
			t.Errorf("%s: parts %v failing %v, want %v failing %v", name, names, bad, parts, failing)
		}
		want := http.StatusOK
		if len(failing) > 0 {
			want = http.StatusServiceUnavailable
		}
		if status != want {
			t.Errorf("%s: status %d, want %d", name, status, want)
		}
	}
}

var allParts = []string{"store", "reactor", "reader"}

func TestHealthNamesEachFailingPart(t *testing.T) {
	t.Parallel()
	for _, part := range allParts {
		t.Run(part, func(t *testing.T) {
			h := newHealth(t, true)
			h.clock.Advance(time.Hour)
			h.down.Store(part == "store")
			if part != "reactor" {
				h.passed(&h.reactor)
			}
			if part != "reader" {
				h.passed(&h.reader)
			}
			h.wantHealth(t, allParts, part)
		})
	}
	h := newHealth(t, true)
	h.wantHealth(t, allParts)
}

func TestHealthWithoutGitHubHasNoReader(t *testing.T) {
	t.Parallel()
	h := newHealth(t, false)
	h.clock.Advance(time.Hour)
	h.passed(&h.reactor)
	h.wantHealth(t, []string{"store", "reactor"})
}

func TestHealthNamesAFailingRoutineInTheLogOnly(t *testing.T) {
	t.Parallel()
	h := newHealth(t, false)
	var failing []string
	h.server.health.reactor.FailingRoutines = func(since, now time.Time) []string {
		if !since.Equal(start) || !now.Equal(h.clock.Now()) {
			t.Errorf("asked for %s to %s", since, now)
		}
		return failing
	}
	parts := []string{"store", "reactor", "routines"}
	named := func(want int) {
		t.Helper()
		if got := len(h.log.lines("a routine had no good run for too long", "routine=milestones")); got != want {
			t.Errorf("the log names the routine %d times, want %d:\n%s", got, want, h.log)
		}
	}
	h.wantHealth(t, parts)
	named(0)
	// Each answer is a new one; the log has one line until the routine is well.
	for range 2 {
		h.clock.Advance(healthHolds)
		failing = []string{"milestones"}
		h.wantHealth(t, parts, "routines")
		named(1)
	}
	h.clock.Advance(healthHolds)
	failing = nil
	h.wantHealth(t, parts)
	h.clock.Advance(healthHolds)
	failing = []string{"milestones"}
	h.wantHealth(t, parts, "routines")
	named(2)
}

func TestHealthAnswerHoldsNamesAndStatesOnly(t *testing.T) {
	t.Parallel()
	h := newHealth(t, true)
	h.down.Store(true)
	_, body := ask(t, h.server.Handler())
	want := `[{"name":"store","state":"failing"},{"name":"reactor","state":"ok"},{"name":"reader","state":"ok"}]`
	if body != want {
		t.Errorf("body %s, want %s", body, want)
	}
	if len(h.log.lines("the store does not answer", "secretdb")) != 1 {
		t.Errorf("the failed read is not logged:\n%s", h.log)
	}
}

// Without a fake read: the database really takes no connection.
func TestHealthOfAStoreThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	server, err := New(Options{Store: unreachableStore(t)})
	if err != nil {
		t.Fatal(err)
	}
	status, body := ask(t, server.Handler())
	if status != http.StatusServiceUnavailable || body != `[{"name":"store","state":"failing"}]` {
		t.Errorf("%d %s", status, body)
	}
}

func TestHealthOfAStoreThatAnswers(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	status, body := ask(t, e.server.Handler())
	if status != http.StatusOK || body != `[{"name":"store","state":"ok"}]` {
		t.Errorf("%d %s", status, body)
	}
}

func TestHealthOfALateStoreIsFailingAndDoesNotHang(t *testing.T) {
	t.Parallel()
	server, err := New(Options{Store: unreachableStore(t), RequestTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	server.health.ping = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	// The store has half of the time of a request, a second here, so that a busy
	// machine does not use up the rest: the answer is the health, not the
	// timeout page.
	status, body := ask(t, server.Handler())
	if status != http.StatusServiceUnavailable || body != `[{"name":"store","state":"failing"}]` {
		t.Errorf("%d %s", status, body)
	}
}

func TestHealthLoopsFailAfterThreeIntervals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		part  string
		every time.Duration
	}{{"reactor", 30 * time.Second}, {"reader", 5 * time.Minute}} {
		t.Run(c.part, func(t *testing.T) {
			h := newHealth(t, true)
			// The other loop keeps passing.
			at, other := &h.reactor, &h.reader
			if c.part == "reader" {
				at, other = other, at
			}
			advance := func(d time.Duration) {
				h.clock.Advance(d)
				h.passed(other)
				// An answer is held for some seconds.
				h.server.health.mu.Lock()
				h.server.health.kept = nil
				h.server.health.mu.Unlock()
			}
			// Before the first pass it is ok until the time is over.
			advance(3 * c.every)
			h.wantHealth(t, allParts)
			advance(time.Second)
			h.wantHealth(t, allParts, c.part)
			// A good pass makes it ok again, for three intervals.
			h.passed(at)
			advance(3 * c.every)
			h.wantHealth(t, allParts)
			advance(time.Second)
			h.wantHealth(t, allParts, c.part)
		})
	}
}

func TestHealthAnswersAreHeldAndCostOneReadOfTheStore(t *testing.T) {
	t.Parallel()
	h := newHealth(t, true)
	handlers := []http.Handler{h.server.Handler(), h.server.WebHandler()}
	get := func(i int) (int, string) {
		rec := httptest.NewRecorder()
		handlers[i%2].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, protocol.PathHealth, nil))
		return rec.Code, rec.Body.String()
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if code, _ := get(i); code != http.StatusOK {
				t.Errorf("status %d", code)
			}
		})
	}
	wg.Wait()
	_, first := get(0)
	h.down.Store(true)
	h.clock.Advance(healthHolds - time.Millisecond)
	if _, body := get(1); body != first {
		t.Errorf("another answer within %s: %s", healthHolds, body)
	}
	if n := h.pings.Load(); n != 1 {
		t.Errorf("%d reads of the store, want 1", n)
	}
	h.clock.Advance(time.Millisecond)
	if code, _ := get(0); code != http.StatusServiceUnavailable || h.pings.Load() != 2 {
		t.Errorf("status %d after %d reads", code, h.pings.Load())
	}
}

// A client that leaves does not make the held answer "failing".
func TestHealthDoesNotReadWithTheContextOfTheRequest(t *testing.T) {
	t.Parallel()
	h := newHealth(t, false)
	h.server.health.ping = func(ctx context.Context) error { return ctx.Err() }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, protocol.PathHealth, nil)
	h.server.health.healthz(httptest.NewRecorder(), req)
	h.wantHealth(t, []string{"store", "reactor"})
}

func TestAFailedPassOfTheReactorIsNotNoted(t *testing.T) {
	t.Parallel()
	r, err := NewReactor(ReactorOptions{
		Store: unreachableStore(t),
		Route: func(string, []string) (string, int, flow.Policy, error) { return "", 0, flow.Policy{}, nil },
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ProcessAll(context.Background()); err == nil {
		t.Fatal("a pass without a database succeeded")
	}
	if at := r.Loop().LastGood(); !at.IsZero() {
		t.Errorf("the failed pass is noted at %s", at)
	}
}

func TestAGoodPassOfTheReactorIsNoted(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	r, err := NewReactor(ReactorOptions{
		Store: e.store, Now: e.clock.Now, Sweep: time.Minute,
		Route: func(string, []string) (string, int, flow.Policy, error) { return "", 0, flow.Policy{}, nil },
	}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	loop := r.Loop()
	if loop.Every != time.Minute || !loop.LastGood().IsZero() {
		t.Fatalf("before the first pass: every %s, last %s", loop.Every, loop.LastGood())
	}
	e.clock.Advance(time.Hour)
	if err := r.ProcessAll(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := loop.LastGood(); !got.Equal(e.clock.Now()) {
		t.Errorf("noted at %s, want %s", got, e.clock.Now())
	}
}
