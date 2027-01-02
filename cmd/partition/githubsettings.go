package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
)

// openIssues is how the dispatcher reads the open issues, the same with either
// reader; nil without a GitHub App.
func openIssues(gh *githubSettings) dispatcher.OpenIssueReader {
	if gh == nil {
		return nil
	}
	return gh.parts.issues
}

// repositoryCheckSource is what the dispatcher checks a repository with, as
// partition repo check does; nil without a GitHub App.
func repositoryCheckSource(gh *githubSettings, settings *config.File) *dispatcher.RepositoryCheckSource {
	if gh == nil {
		return nil
	}
	return &dispatcher.RepositoryCheckSource{Settings: settings.WithStored, GitHub: gh.repository}
}

// reachableRepositories is how the dispatcher lists the repositories of the
// GitHub App; nil without one.
func reachableRepositories(gh *githubSettings) func(context.Context) (protocol.ReachableRepositories, error) {
	if gh == nil {
		return nil
	}
	return gh.client.ReachableRepositories
}

// githubSettings is what the files of the GitHub section give.
type githubSettings struct {
	client *github.Client
	// repository is the check of a repository, on top of client.
	repository *github.RepoCheck
	// parts are built once, on top of client, by newSource or replayApp: those
	// of the dispatcher need the store.
	parts githubParts
	// sessions is the client of the session app, nil without one.
	sessions *github.Client
	// secret is nil in reader-only operation.
	secret   []byte
	interval time.Duration
	// deliveries is the interval of the read of the delivery log, zero without.
	deliveries time.Duration
	// pinaxDir is the directory of the pinax of github.reader: pinax; empty
	// with the REST reader.
	pinaxDir string
}

// ingress says how changes arrive, for the start line.
func (g *githubSettings) ingress() string {
	switch {
	case g.deliveries != 0:
		return fmt.Sprintf("deliveries, their log every %s, and the reader", g.deliveries)
	case g.secret != nil:
		return "webhooks on " + github.WebhookPath + " and the reader"
	}
	return "reader only"
}

// loadSettings runs the checks of partition.yaml that need no database: the
// file itself and, with a github section, the files it names.
func loadSettings(path string, logger *slog.Logger) (*config.File, *githubSettings, error) {
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		return nil, nil, err
	}
	if settings.GitHub == nil {
		return settings, nil, nil
	}
	gh, err := loadGitHub(*settings.GitHub, logger)
	if err != nil {
		return nil, nil, fmt.Errorf("config %s: %w", path, err)
	}
	return settings, gh, nil
}

// loadGitHub reads the app, its key and the webhook secret. An error names the
// key of the github section or the variable. No message repeats the content of
// a key or secret.
func loadGitHub(c config.GitHub, logger *slog.Logger) (*githubSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	app, err := config.LoadApp(os.Getenv, home, c)
	if err != nil {
		return nil, err
	}
	key, err := app.ReadKey()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", app.KeySource, err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, APIURL: githubAPIURL, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", app.KeySource, err)
	}
	g := &githubSettings{client: client, repository: github.NewRepoCheck(client), interval: time.Duration(c.Reconcile)}
	if g.sessions, err = loadSessionApp(c, home, app.ID, logger); err != nil {
		return nil, err
	}
	if g.sessions != nil {
		client.UseSessionApp(g.sessions)
	}
	if g.interval == 0 {
		g.interval = config.DefaultReconcile
	}
	if c.Ingress == config.IngressDeliveries {
		if g.deliveries = time.Duration(c.DeliveriesEvery); g.deliveries == 0 {
			g.deliveries = config.DefaultDeliveriesEvery
		}
	}
	if c.Reader == config.ReaderPinax {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("github.reader: %w", err)
		}
		g.pinaxDir = filepath.Join(cache, "partition", "pinax")
	}
	if c.WebhookSecretFile != "" {
		if g.secret, err = config.ReadSecret(c.WebhookSecretFile); err != nil {
			return nil, fmt.Errorf("github.webhook_secret_file: %w", err)
		}
	}
	return g, nil
}

// loadSessionApp reads the session app and its key; nil without one. It has to
// be another app than that of partition, whose tokens may merge.
func loadSessionApp(c config.GitHub, home, appID string, logger *slog.Logger) (*github.Client, error) {
	app, err := config.LoadSessionApp(home, c)
	if err != nil || app == nil {
		return nil, err
	}
	if app.ID == appID {
		return nil, fmt.Errorf("github.session_app_id: is the app of partition; sessions need an app of their own")
	}
	key, err := app.ReadKey()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", app.KeySource, err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, APIURL: githubAPIURL, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", app.KeySource, err)
	}
	return client, nil
}

// sessionTokens makes the tokens of the sessions; nil without a session app.
func sessionTokens(gh *githubSettings) dispatcher.SessionTokens {
	if gh == nil || gh.sessions == nil {
		return nil
	}
	return gh.sessions.SessionToken
}
