// Package demo fills an empty database with one invented moment of a delivery,
// so that the web app shows something without GitHub and without any account.
// The data comes about as in operation: the reaction loop and the default flow
// decide on the events of the fake tracker and code host, and the store hands
// out the jobs; only the clock is set back for each step.
package demo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

// User is the user everything of the demo belongs to. The configuration of the
// demo names it as the user of its repositories.
const User = "demo"

// Version is that of the dispatcher of the demo, whatever the binary is: the
// demo has an update of the workers to it.
const Version = "0.19.0"

// The version before, which one worker still has, and the newest release.
const (
	olderVersion  = "0.18.0"
	newestVersion = "0.20.0"
)

// The repositories of the demo; its configuration lists both.
const (
	Shop   = "acme/shop"
	Mobile = "acme/field-service-mobile-app"
)

// The source and types of the events that only the demo writes; eventLoaded
// marks a database as that of a demo.
const (
	source        = "demo"
	eventLoaded   = "demo.loaded"
	eventBlocked  = "demo.blocked"
	eventIntake   = "demo.intake"
	eventOpen     = "demo.open_issue"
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
	// NoRedBase leaves the base of the mobile repository green, so that the
	// status bar warns of nothing but a worker of another version.
	NoRedBase bool
	// SameVersions gives the older worker the version of the dispatcher, so
	// that the status bar warns of nothing but a red base.
	SameVersions bool
}

// blocked is the payload of eventBlocked.
type blocked struct {
	Repo     string   `json:"repo"`
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Blockers []string `json:"blockers"`
}

// intake is the payload of eventIntake: an issue of the intake, with the code
// of the reason it is not accepted.
type intake struct {
	Repo    string    `json:"repo"`
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	Code    string    `json:"code"`
	Created time.Time `json:"created_at"`
}

// openIssue is the payload of eventOpen: an open issue of GitHub, with its
// text.
type openIssue struct {
	Repo    string    `json:"repo"`
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	Labels  []string  `json:"labels"`
	Created time.Time `json:"created_at"`
}

// Intake is what the intake of the demo holds beyond its log: in operation the
// reader of GitHub and the reaction loop keep it in memory, and the open issues
// are read from GitHub.
type Intake struct {
	held      []store.HeldIssue
	proposals map[store.ItemRef]dispatcher.SeenProposal
	open      []openIssue
}

// LoadIntake reads the intake of a loaded demo.
func LoadIntake(ctx context.Context, s *store.Store) (Intake, error) {
	out := Intake{proposals: map[store.ItemRef]dispatcher.SeenProposal{}}
	evs, err := s.RepoEventsSince(ctx, source, eventIntake, time.Time{})
	if err != nil {
		return out, err
	}
	for _, ev := range evs {
		var i intake
		if err := json.Unmarshal(ev.Payload, &i); err != nil {
			return out, fmt.Errorf("demo: event %d: %w", ev.Position, err)
		}
		ref := store.ItemRef{Repo: i.Repo, Number: i.Number}
		if i.Code == store.IntakeProposal {
			out.proposals[ref] = dispatcher.SeenProposal{Title: i.Title, CreatedAt: i.Created, ReadAt: ev.Time}
			continue
		}
		out.held = append(out.held, store.HeldIssue{
			Ref: ref, Title: i.Title, CreatedAt: i.Created, ReadAt: ev.Time, Code: i.Code,
		})
	}
	if evs, err = s.RepoEventsSince(ctx, source, eventOpen, time.Time{}); err != nil {
		return out, err
	}
	for _, ev := range evs {
		var i openIssue
		if err := json.Unmarshal(ev.Payload, &i); err != nil {
			return out, fmt.Errorf("demo: event %d: %w", ev.Position, err)
		}
		out.open = append(out.open, i)
	}
	return out, nil
}

// OpenIssues returns the open issues of a repository of the demo, as GitHub
// would; the dispatcher leaves out what partition has.
func (i Intake) OpenIssues(_ context.Context, repo string) ([]protocol.ReadListedIssue, error) {
	out := []protocol.ReadListedIssue{}
	for _, o := range i.open {
		if o.Repo == repo {
			out = append(out, protocol.ReadListedIssue{
				Number: o.Number, Title: o.Title, Labels: append([]string{}, o.Labels...), CreatedAt: o.Created,
				TextSHA256: protocol.TextSHA256(o.Title, o.Body),
			})
		}
	}
	return out, nil
}

// OpenIssue returns the text and the labels of an open issue of the demo.
func (i Intake) OpenIssue(_ context.Context, repo string, number int) (protocol.ReadOpenIssue, []string, error) {
	for _, o := range i.open {
		if o.Repo == repo && o.Number == number {
			sum := sha256.Sum256([]byte(o.Body))
			return protocol.ReadOpenIssue{
				Number: number, Title: o.Title, Body: o.Body, BodySHA256: hex.EncodeToString(sum[:]),
			}, o.Labels, nil
		}
	}
	return protocol.ReadOpenIssue{}, nil, github.ErrNotFound
}

// HeldOf returns the issues of the repositories that are not accepted; every
// repository of the demo counts as read.
func (i Intake) HeldOf(repos []string) ([]store.HeldIssue, []string) {
	var out []store.HeldIssue
	for _, h := range i.held {
		if slices.Contains(repos, h.Ref.Repo) {
			out = append(out, h)
		}
	}
	return out, nil
}

// SeenProposal returns what was read of a proposal of the demo.
func (i Intake) SeenProposal(repo string, number int) (dispatcher.SeenProposal, bool) {
	seen, ok := i.proposals[store.ItemRef{Repo: repo, Number: number}]
	return seen, ok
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
	refineAt := "07:00 Europe/Berlin"
	untried := false
	release := func() *config.ReleaseSpec {
		return &config.ReleaseSpec{CandidateWorkflow: "candidate.yml", Test: &untried}
	}
	return []config.Repo{
		// The refinement is switched on for one, so that the demo offers it.
		{Repo: Shop, Base: "main", User: User, Release: release(), RefineIssues: true, RefineAt: &refineAt},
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

// targets are those of the demo, so that its dashboard shows some met and
// some missed.
var targets = []store.Setting{
	{Name: store.SettingTargetLead, Value: json.RawMessage("14400")},
	{Name: store.SettingTargetHandoverRate, Value: json.RawMessage("0.2")},
	{Name: store.SettingTargetConflicts, Value: json.RawMessage("0.1")},
	{Name: store.SettingTargetReleaseSuccess, Value: json.RawMessage("0.9")},
}

// Targets puts those of the demo into the store. What a person set or cleared
// stays.
func Targets(ctx context.Context, s *store.Store) error {
	for _, set := range targets {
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
