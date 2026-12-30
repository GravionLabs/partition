package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgxpool"
)

const repo = "GravionLabs/partition"

var start = time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// logBuffer is a log sink that is safe for the concurrent handlers.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// lines returns the log lines that contain every part.
func (b *logBuffer) lines(parts ...string) []string {
	var found []string
	for line := range strings.Lines(b.String()) {
		ok := true
		for _, p := range parts {
			if !strings.Contains(line, p) {
				ok = false
			}
		}
		if ok {
			found = append(found, line)
		}
	}
	return found
}

func TestMain(m *testing.M) { os.Exit(storetest.Run(m)) }

// env is a server on a migrated store of its own with a fake clock.
type env struct {
	t      *testing.T
	ctx    context.Context
	url    string
	pool   *pgxpool.Pool
	store  *store.Store
	clock  *fakeClock
	server *Server
	http   *httptest.Server
	log    *logBuffer
}

func newEnv(t *testing.T, opts Options) *env {
	t.Helper()
	return envOn(t, storetest.NewMigratedDatabase(t, store.Migrate), opts)
}

// envOn is newEnv on the migrated database at url.
func envOn(t *testing.T, url string, opts Options) *env {
	t.Helper()
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	clock := &fakeClock{now: start}
	s, err := store.New(pool, store.Options{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	opts.Store = s
	opts.Now = clock.Now
	opts.Logger = slog.New(slog.NewTextHandler(logs, nil))
	server, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return &env{t: t, ctx: ctx, url: url, pool: pool, store: s, clock: clock, server: server, http: ts, log: logs}
}

// token creates a user (if new) with grants and a token of a worker.
func (e *env) token(user, worker string, repos ...string) string {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, user); err != nil && !strings.Contains(err.Error(), "exists") {
		e.t.Fatal(err)
	}
	for _, r := range repos {
		if err := e.store.GrantRepo(e.ctx, user, r); err != nil {
			e.t.Fatal(err)
		}
	}
	token, err := e.store.CreateToken(e.ctx, user, worker)
	if err != nil {
		e.t.Fatal(err)
	}
	return token
}

// worker creates and registers a worker with one claude account and slots.
func (e *env) worker(user, name string, slots int, repos ...string) string {
	e.t.Helper()
	token := e.token(user, name, repos...)
	var resp protocol.RegisterResponse
	if status := e.call(protocol.PathRegister, token, protocol.RegisterRequest{
		Header: header, Name: name, Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: slots,
	}, &resp); status != http.StatusOK || !resp.Accepted {
		e.t.Fatalf("register %s/%s: %d %+v", user, name, status, resp)
	}
	return token
}

// enqueue adds a claude session job of the owner for an item of repo.
func (e *env) enqueue(number int) {
	e.t.Helper()
	e.enqueueFor("owner", number)
}

// enqueueFor is enqueue for a job of the user.
func (e *env) enqueueFor(user string, number int) {
	e.t.Helper()
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{
			User: user, Item: store.ItemRef{Repo: repo, Number: number},
			Session: protocol.Session{
				Role: "writer", Prompt: "Write it.", Ref: "main", Base: "main",
				Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
			},
		})
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// post sends a body with a token ("" sends none) and returns the status and
// the response body.
func (e *env) post(path, token string, body any) (int, []byte) {
	e.t.Helper()
	var data []byte
	switch b := body.(type) {
	case string:
		data = []byte(b)
	default:
		var err error
		if data, err = json.Marshal(b); err != nil {
			e.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(e.ctx, http.MethodPost, e.http.URL+path, bytes.NewReader(data))
	if err != nil {
		e.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.http.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.StatusCode, out
}

// call posts a request and decodes a protocol answer into m.
func (e *env) call(path, token string, body any, m protocol.Message) int {
	e.t.Helper()
	status, out := e.post(path, token, body)
	if status == http.StatusOK || status == http.StatusConflict {
		if err := protocol.Decode(out, m); err != nil {
			e.t.Fatalf("%s answered %d %s: %v", path, status, out, err)
		}
	}
	return status
}

// pull asks for a job with free slots and no account at its limit.
func (e *env) pull(token string, free int) *protocol.Job {
	e.t.Helper()
	var resp protocol.PullResponse
	if status := e.call(protocol.PathPull, token, protocol.PullRequest{Header: header, FreeSlots: free, Accounts: []protocol.Account{}}, &resp); status != http.StatusOK {
		e.t.Fatalf("pull: %d", status)
	}
	return resp.Job
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) item(number int) []store.Event {
	e.t.Helper()
	events, err := e.store.EventsAfter(e.ctx, store.ItemRef{Repo: repo, Number: number}, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	return events
}

func types(events []store.Event) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = ev.Type
	}
	return out
}
