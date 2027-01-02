package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/webauth"
)

// dispatchFiles is what partition dispatch reads from its files before it
// opens the database.
type dispatchFiles struct {
	settings *config.File
	// github is nil without a github section.
	github *githubSettings
	pair   tls.Certificate
	// web is nil without the flags of the web app.
	web     *dispatcher.WebOptions
	webPair tls.Certificate
	// sender is nil without a notify section; address is a secret.
	sender  *notify.Client
	address string
}

// loadDispatchFiles reads partition.yaml, the files it names and the
// certificates.
func loadDispatchFiles(f *dispatchFlags, logger *slog.Logger) (*dispatchFiles, error) {
	var d dispatchFiles
	var err error
	if d.settings, d.github, err = loadSettings(f.config, logger); err != nil {
		return nil, err
	}
	if d.github != nil && f.reconcile != 0 {
		d.github.interval = f.reconcile
	}
	if d.pair, err = tls.LoadX509KeyPair(f.cert, f.key); err != nil {
		return nil, fmt.Errorf("certificate: %w", err)
	}
	if f.web() {
		if d.settings.Web == nil {
			return nil, fmt.Errorf("config %s: web: --web-listen needs this section", f.config)
		}
		if d.webPair, err = tls.LoadX509KeyPair(f.webCert, f.webKey); err != nil {
			return nil, fmt.Errorf("web certificate: %w", err)
		}
		if d.web, err = loadWeb(*d.settings.Web); err != nil {
			return nil, err
		}
	}
	if d.sender, d.address, err = loadNotify(d.settings); err != nil {
		return nil, fmt.Errorf("config %s: %w", f.config, err)
	}
	return &d, nil
}

// secrets are the texts no line to the log viewer may hold; database is the
// URL of the database.
func (d *dispatchFiles) secrets(database string) []string {
	out := databaseSecrets(database)
	if d.github != nil {
		out = append(out, string(d.github.secret))
	}
	if d.address != "" {
		out = append(out, d.address)
	}
	return out
}

// dispatchStore is the store of the dispatcher and the clock it goes by.
type dispatchStore struct {
	*store.Store
	// now is the clock of the machine, but for a demo with a fixed one.
	now func() time.Time
	// demoed says that the database holds a demo.
	demoed bool
	// version is that of this binary, but for a demo, which has an invented one.
	version string
}

// openDispatchStore opens the store. Without GitHub the database may hold a
// demo; its clock is set before anything is written.
func openDispatchStore(ctx context.Context, pool *pgxpool.Pool, gh *githubSettings) (*dispatchStore, error) {
	d := &dispatchStore{now: time.Now, version: version}
	var err error
	if d.Store, err = store.New(pool, store.Options{Now: func() time.Time { return d.now() }}); err != nil {
		return nil, err
	}
	if gh != nil {
		return d, nil
	}
	if d.demoed, err = demo.Loaded(ctx, d.Store); err != nil || !d.demoed {
		return d, err
	}
	d.version = demo.Version
	at, err := demo.Clock(os.Getenv(demo.EnvClock))
	if err != nil {
		return nil, err
	}
	if !at.IsZero() {
		d.now = func() time.Time { return at }
	}
	return d, nil
}

// openRepositories returns the repositories and their settings: whoever needs
// them while the dispatcher runs asks there (ADR 0010). It records whether
// there is a backup.command.
func openRepositories(ctx context.Context, s *store.Store, settings *config.File, path string, logger *slog.Logger) (*dispatcher.StoredRepositories, error) {
	repos, err := dispatcher.NewStoredRepositories(ctx, s, settings, logger)
	if err != nil {
		return nil, err
	}
	if err := repos.Current().CheckUsers(ctx, s.UserExists); err != nil {
		return nil, err
	}
	for _, warning := range append(repos.Current().UnknownNames(), settings.PromptKeys()...) {
		logger.Warn("config " + path + ": " + warning)
	}
	if err := dispatcher.RecordBackupCommand(ctx, s, settings.Backup != nil); err != nil {
		return nil, err
	}
	return repos, nil
}

// newSource builds the parts of GitHub, now that the store can name the commits
// of its trains, and returns the reader on top of them, nil without a GitHub App.
func newSource(gh *githubSettings, s *store.Store, repos *dispatcher.StoredRepositories, logger *slog.Logger) (*github.Source, error) {
	if gh == nil {
		return nil, nil
	}
	gh.parts = newGithubParts(gh.client, gh.repository, dispatcher.TrainSteps(s))
	source, err := github.NewSource(gh.parts.checks, gh.parts.issues, s, repos.Current().Repositories(), logger)
	if err != nil {
		return nil, err
	}
	source.UseRepositories(func() github.Repositories { return repos.Current() })
	source.UseItems(s)
	source.UseReleasers(s)
	repos.OnChange(func(f *config.File) { source.KeepUnreadable(f) })
	source.UseCollecting(func(ctx context.Context, repo string) ([]int, error) {
		return dispatcher.CollectingIssues(ctx, s, repo)
	})
	source.UsePauses(s)
	if gh.pinaxDir != "" {
		if err := source.UsePinax(github.Pinax{Dir: gh.pinaxDir}); err != nil {
			return nil, err
		}
	}
	if gh.deliveries != 0 {
		source.UseDeliveries(gh.deliveries)
	}
	return source, nil
}

// newReleases returns the reader of the releases of partition, nil without the
// web app and without update.auto. It uses no token. A demo has invented ones.
func newReleases(files *dispatchFiles, s *dispatchStore) *dispatcher.Releases {
	switch {
	case files.web == nil && !autoUpdateAllowed(files.settings):
		return nil
	case s.demoed:
		return dispatcher.NewReleases(demo.FindRelease)
	}
	return dispatcher.NewReleases((&update.Updater{Releases: releasesURL}).Find)
}

// intakeReaders is where the dispatcher reads what is not in the event log:
// the issues that wait or are held back. What is nil is not shown.
type intakeReaders struct {
	blocked      func() ([]store.BlockedIssue, []string)
	blockedOf    func([]string) ([]store.BlockedIssue, []string)
	notFeatures  func() []github.NotFeature
	held         func([]string) ([]store.HeldIssue, []string)
	unreadableOf func([]string) []store.UnreadableRepo
	// seenProposal is nil when the routine of the proposals reads them.
	seenProposal func(string, int) (dispatcher.SeenProposal, bool)
	openIssues   dispatcher.OpenIssueReader
}

// newIntakeReaders reads from GitHub. Without it the blocked issues, the intake
// and the open issues of a demo are those it brought in.
func newIntakeReaders(ctx context.Context, gh *githubSettings, source *github.Source, s *dispatchStore) (intakeReaders, error) {
	r := intakeReaders{openIssues: openIssues(gh)}
	if source != nil {
		r.blockedOf, r.held, r.unreadableOf = source.BlockedOf, source.HeldOf, source.UnreadableOf
		r.notFeatures = source.NotFeatures
	}
	if !s.demoed {
		return r, nil
	}
	issues, err := demo.Blocked(ctx, s.Store)
	if err != nil {
		return r, err
	}
	r.blocked = func() ([]store.BlockedIssue, []string) { return issues, nil }
	intake, err := demo.LoadIntake(ctx, s.Store)
	if err != nil {
		return r, err
	}
	r.held, r.seenProposal, r.openIssues = intake.HeldOf, intake.SeenProposal, intake
	return r, nil
}

// newDispatchReactor returns the reaction loop. Without a GitHub App what it
// needs of GitHub stays nil. proposals gets what its routine reads of them.
func newDispatchReactor(gh *githubSettings, source *github.Source, s *dispatchStore, repos *dispatcher.StoredRepositories, blockedOf func([]string) ([]store.BlockedIssue, []string), proposals *dispatcher.SeenProposals, logger *slog.Logger) (*dispatcher.Reactor, error) {
	opts := dispatcher.ReactorOptions{
		Store: s.Store, Repositories: func() dispatcher.ReactorRepositories { return repos.Current() },
		Logger: logger, Now: s.now,
	}
	of := dispatcher.RoutineOptions{BlockedOf: blockedOf, Version: s.version, Seen: proposals}
	if gh != nil {
		opts.Closed = source.Wake
		opts.Tracker, opts.CodeHost, opts.Trains = gh.parts.issues, gh.parts.codeHost, gh.parts.trains
		opts.Gate = gh.parts.checks
		of.Issues, of.Dependencies, of.Proposals = gh.client, gh.client, gh.client
		of.Onboard, of.Rhythms = gh.parts.issues, gh.parts.rhythms
		opts.Plans, opts.Releases, opts.Sync = gh.client, gh.parts.releases, gh.parts.codeHost
		opts.Marks, opts.Refine, opts.Refinements = gh.parts.issues, gh.client, gh.client
		opts.Breakdowns, opts.AcceptedLabels = gh.parts.issueHost, gh.client
		opts.RedRepairs, opts.Replays = gh.client, gh.parts.replays
		opts.Writes = gh.parts.issueHost
	}
	return dispatcher.NewReactor(opts, of)
}

// loadWeb makes the sign-in of the web section.
func loadWeb(c config.Web) (*dispatcher.WebOptions, error) {
	verifier, err := webauth.New(webauth.Options{
		Issuer: c.Issuer, Audience: c.Audience, KeysURL: c.KeysURL, Roots: c.Roots,
		RolesClaim: c.RolesClaim, AdminRole: c.AdminRole, OperatorRole: c.OperatorRole, PromptEditorRole: c.PromptEditorRole,
	})
	if err != nil {
		return nil, err
	}
	return &dispatcher.WebOptions{
		Verifier: verifier, Issuer: c.Issuer, IssuerOrigin: c.Origin(), ClientID: c.ClientID,
		DocsURL: c.DocsURL, LogViewerURL: c.LogViewerURL, PromptEditorRole: c.PromptEditorRole,
	}, nil
}
