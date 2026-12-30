package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/jackc/pgx/v5/pgxpool"
)

// start is the time of the fake clock at the beginning of a test.
var start = time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)

// fakeClock is a clock a test moves by hand.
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

func TestMain(m *testing.M) { os.Exit(storetest.Run(m)) }

// env is a migrated store on a database of its own with a fake clock.
type env struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	store *Store
	clock *fakeClock
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return openEnv(t, storetest.NewMigratedDatabase(t, Migrate))
}

// openEnv is a store on the migrated database at url with a fake clock.
func openEnv(t *testing.T, url string) *env {
	t.Helper()
	ctx := context.Background()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	clock := &fakeClock{now: start}
	s, err := New(pool, Options{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, ctx: ctx, pool: pool, store: s, clock: clock}
}

// worker creates a user (if new) with grants and a registered worker.
func (e *env) worker(user, name string, repos []string, reg Registration) Identity {
	e.t.Helper()
	if err := e.store.CreateUser(e.ctx, user); err != nil && !isExists(err) {
		e.t.Fatal(err)
	}
	for _, r := range repos {
		if err := e.store.GrantRepo(e.ctx, user, r); err != nil {
			e.t.Fatal(err)
		}
	}
	token, err := e.store.CreateToken(e.ctx, user, name)
	if err != nil {
		e.t.Fatal(err)
	}
	id, err := e.store.Authenticate(e.ctx, token)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.store.RegisterWorker(e.ctx, id.WorkerID, reg); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func isExists(err error) bool { return errors.Is(err, ErrExists) }

// claude is a registration with one claude account and the given slots.
func claude(slots int, tags ...string) Registration {
	return Registration{
		Tags:      tags,
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}},
		Slots:     slots,
	}
}

// free is the capabilities of a worker with n free slots and no account at
// its limit.
func free(n int) Capabilities { return Capabilities{FreeSlots: n} }

// enqueue adds a claude session job of the owner for an item.
func (e *env) enqueue(repo string, number int, needs ...string) int64 {
	e.t.Helper()
	return e.enqueueFor("owner", repo, number, needs...)
}

// enqueueFor is enqueue for a job of the user.
func (e *env) enqueueFor(user, repo string, number int, needs ...string) int64 {
	e.t.Helper()
	var id int64
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		var err error
		id, err = e.store.EnqueueJob(ctx, tx, JobSpec{
			User: user, Item: ItemRef{Repo: repo, Number: number}, Needs: needs,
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
	return id
}

func (e *env) jobState(id int64) string {
	e.t.Helper()
	var state string
	if err := e.pool.QueryRow(e.ctx, `SELECT state::text FROM river_job WHERE id = $1`, id).Scan(&state); err != nil {
		e.t.Fatal(err)
	}
	return state
}

func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) claim(id Identity, caps Capabilities) *ClaimedJob {
	e.t.Helper()
	job, err := e.store.ClaimJob(e.ctx, id.WorkerID, caps)
	if err != nil {
		e.t.Fatal(err)
	}
	return job
}
