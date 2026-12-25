// Package demo fills an empty database with one invented moment of a delivery,
// so that the web app shows something without GitHub and without any account.
// The data comes about as in operation: the reaction loop and the default flow
// decide on the events of the fake tracker and code host, and the store hands
// out the jobs; only the clock is set back for each step.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// User is the user everything of the demo belongs to. The configuration of the
// demo names it as the user of its repositories.
const User = "demo"

// The repositories of the demo; its configuration lists both.
const (
	Shop   = "acme/shop"
	Mobile = "acme/mobile"
)

// The source and types of the events that only the demo writes; eventLoaded
// marks a database as that of a demo.
const (
	source        = "demo"
	eventLoaded   = "demo.loaded"
	eventBlocked  = "demo.blocked"
	keyLoaded     = "loaded"
	keepSeenEvery = 30 * time.Second
)

// ErrNotEmpty refuses a database that holds something.
var ErrNotEmpty = errors.New("demo: the database holds events, items or users; the demo only fills an empty one")

// Options of Load.
type Options struct {
	// Now is the start of the demo, which every time is relative to; zero is
	// the time of the call.
	Now time.Time
	// SinceMidnight is how long ago the day of the person began. What is
	// merged or handed over lies within it, so that it counts as of today.
	SinceMidnight time.Duration
	// Account is the sub of the account that signs in; empty links none.
	Account string
}

// blocked is the payload of eventBlocked.
type blocked struct {
	Repo     string   `json:"repo"`
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Blockers []string `json:"blockers"`
}

// Loaded reports whether the database holds the data of a demo.
func Loaded(ctx context.Context, s *store.Store) (bool, error) {
	evs, err := s.RepoEventsSince(ctx, source, eventLoaded, time.Time{})
	return len(evs) > 0, err
}

// Blocked returns the blocked issues of the demo, which in operation the reader
// of GitHub keeps in memory.
func Blocked(ctx context.Context, s *store.Store) ([]store.BlockedIssue, error) {
	evs, err := s.RepoEventsSince(ctx, source, eventBlocked, time.Time{})
	if err != nil {
		return nil, err
	}
	out := make([]store.BlockedIssue, 0, len(evs))
	for _, ev := range evs {
		var b blocked
		if err := json.Unmarshal(ev.Payload, &b); err != nil {
			return nil, fmt.Errorf("demo: event %d: %w", ev.Position, err)
		}
		out = append(out, store.BlockedIssue{
			Ref: store.ItemRef{Repo: b.Repo, Number: b.Number}, Title: b.Title, Blockers: b.Blockers, ReadAt: ev.Time,
		})
	}
	return out, nil
}

// KeepSeen keeps the invented workers from turning silent, so the demo goes on
// to show its one moment. It returns when ctx ends.
func KeepSeen(ctx context.Context, s *store.Store, log *slog.Logger) {
	ticker := time.NewTicker(keepSeenEvery)
	defer ticker.Stop()
	for {
		if err := s.TouchWorkers(ctx); err != nil && ctx.Err() == nil {
			log.Warn("demo: workers not marked as seen", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// repositories are those of the demo, as the store holds them.
func repositories() []config.Repo {
	untried := false
	release := func() *config.ReleaseSpec {
		return &config.ReleaseSpec{CandidateWorkflow: "candidate.yml", Test: &untried, Faults: config.FaultsPropose}
	}
	return []config.Repo{
		{Repo: Shop, Base: "main", User: User, Release: release()},
		{Repo: Mobile, Base: "main", User: User, Release: release()},
	}
}

// Repositories puts those of the demo into the store, also into one of a demo
// that was loaded while the file still named them. What is there stays.
func Repositories(ctx context.Context, s *store.Store) error {
	for _, r := range repositories() {
		set, err := dispatcher.RepositorySetting(r)
		if err != nil {
			return err
		}
		if err := s.ImportSettings(ctx, []store.Setting{set}, User); err != nil && !errors.Is(err, store.ErrExists) {
			return err
		}
	}
	return nil
}

// Load fills an empty, migrated database; anything else is ErrNotEmpty.
// settings is the configuration the dispatcher of the demo runs with.
func Load(ctx context.Context, pool *pgxpool.Pool, settings *config.File, opts Options) error {
	if settings.GitHub != nil {
		return errors.New("demo: the configuration has a github section; the demo runs without GitHub")
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	settings, err := settings.WithStored(config.Stored{Repos: repositories()})
	if err != nil {
		return err
	}
	d, err := newLoader(pool, settings, opts)
	if err != nil {
		return err
	}
	unused, err := d.store.Unused(ctx)
	if err != nil {
		return err
	}
	if !unused {
		return ErrNotEmpty
	}
	return d.load(ctx)
}
