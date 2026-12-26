// Package store is the state store of the dispatcher (ADR 0004) in Postgres:
// the append-only event log, users and their workers, the generic state of
// each item, and jobs as River jobs with leases and fencing tokens.
//
// Leases are a table of their own: River's job lock is not visible to remote
// workers. No River client works the queue; the store hands out jobs through
// ClaimJob only. The API knows no GitHub types.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// Tx is a database transaction a caller passes to the store, for example to
// advance an item's position together with the flow's decision.
type Tx = pgx.Tx

// Defaults of Options.
const (
	DefaultQueryTimeout  = 10 * time.Second
	DefaultLeaseDuration = 2 * time.Minute
	// SparingTime is how long after a start of the dispatcher a lease that was
	// live when the expiry last ran is not expired (ADR 0004).
	SparingTime = 5 * time.Minute
)

// Options configure a Store. The zero value is valid.
type Options struct {
	// Now is the clock; nil is time.Now. Tests pass a fake clock.
	Now func() time.Time
	// QueryTimeout bounds every call that opens its own transaction and every
	// statement of a call that runs in a caller's transaction.
	QueryTimeout time.Duration
	// LeaseDuration is the time a lease holds after a claim or heartbeat.
	LeaseDuration time.Duration
}

// Errors the caller maps to a state of its own.
var (
	ErrNotFound       = errors.New("store: not found")
	ErrExists         = errors.New("store: already exists")
	ErrLeaseLost      = errors.New("store: lease lost")
	ErrUnknownToken   = errors.New("store: unknown token")
	ErrRevokedToken   = errors.New("store: revoked token")
	ErrPositionBehind = errors.New("store: position is behind the processed position")
)

// Store is the Postgres store.
type Store struct {
	pool          *pgxpool.Pool
	river         *river.Client[pgx.Tx]
	now           func() time.Time
	timeout       time.Duration
	leaseDuration time.Duration

	// claimFault, when set, runs inside a claim after the lease is written
	// and before the commit. Tests use it to cut the connection.
	claimFault func(ctx context.Context, tx pgx.Tx) error
}

// New returns a store on an open pool. The pool stays owned by the caller.
func New(pool *pgxpool.Pool, opts Options) (*Store, error) {
	// An insert-only River client: no queues and no workers, so River never
	// takes a job itself.
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return nil, fmt.Errorf("store: river client: %w", err)
	}
	s := &Store{
		pool:          pool,
		river:         client,
		now:           opts.Now,
		timeout:       opts.QueryTimeout,
		leaseDuration: opts.LeaseDuration,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.timeout <= 0 {
		s.timeout = DefaultQueryTimeout
	}
	if s.leaseDuration <= 0 {
		s.leaseDuration = DefaultLeaseDuration
	}
	return s, nil
}

// Connect opens a pool for a database URL. The error never repeats the URL,
// which may hold a password.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("store: the database URL cannot be parsed")
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultQueryTimeout)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	return pool, nil
}

// Ping asks the database for the cheapest answer, within the query timeout.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := s.bound(ctx)
	defer cancel()
	return s.pool.Ping(ctx)
}

// InTx runs fn in one transaction bounded by the query timeout. fn's error
// rolls the transaction back.
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

// bound gives a call in a caller's transaction the query timeout.
func (s *Store) bound(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.timeout)
}

// utc drops the monotonic reading and the zone, as Postgres stores them.
func utc(t time.Time) time.Time { return t.UTC().Round(time.Microsecond) }
