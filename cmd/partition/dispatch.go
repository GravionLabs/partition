package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

// checkListen refuses an address that listens on every interface: the
// dispatcher listens only on the LAN address of server.
func checkListen(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("--listen %q: %w", addr, err)
	}
	if host == "" {
		return fmt.Errorf("--listen %q names no host; give the LAN address of server", addr)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return fmt.Errorf("--listen %q listens on every interface; give the LAN address of server", addr)
	}
	return nil
}

// dispatchCommand runs partition dispatch until SIGINT or SIGTERM.
func dispatchCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dispatch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "the LAN address to listen on, host:port (required)")
	configPath := flags.String("config", "", "partition.yaml (required)")
	certPath := flags.String("cert", "", "the TLS certificate in PEM (required)")
	keyPath := flags.String("key", "", "the key of the certificate in PEM (required)")
	reconcile := flags.Duration("reconcile", 0, "the interval of the GitHub reader (default 5m, or github.reconcile)")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *listen == "" || *configPath == "" || *certPath == "" || *keyPath == "" {
		fmt.Fprintln(stderr, "partition: usage: partition dispatch --listen <addr> --config <file> --cert <file> --key <file> "+logUsage)
		return 2
	}
	reconcileSet := false
	flags.Visit(func(f *flag.Flag) { reconcileSet = reconcileSet || f.Name == "reconcile" })
	if reconcileSet && *reconcile <= 0 {
		fmt.Fprintf(stderr, "partition: --reconcile %s is not positive\n", *reconcile)
		return 2
	}
	if err := checkListen(*listen); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	if err := viewer.check(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	logger, shipper, err := viewer.logger(stderr, "dispatcher")
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if shipper != nil {
		defer shipper.Close()
	}
	settings, gh, err := loadSettings(*configPath, logger)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if gh != nil && reconcileSet {
		gh.interval = *reconcile
	}
	pair, err := tls.LoadX509KeyPair(*certPath, *keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "partition: certificate: %v\n", err)
		return 1
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}

	if shipper != nil {
		shipper.Redact(databaseSecrets(url)...)
		if gh != nil {
			shipper.Redact(string(gh.secret))
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if err := settings.CheckUsers(ctx, s.UserExists); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	repoUsers := map[string]string{}
	for _, r := range settings.Repos {
		repoUsers[r.Repo] = r.User
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, RequestTimeout: time.Duration(settings.RequestTimeout), Logger: logger, RepoUsers: repoUsers,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var source *github.Source
	if gh != nil {
		if source, err = github.NewSource(gh.client, s, settings.Repositories(), logger); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		source.UseLabels(settings.Labels)
		source.UseBases(settings.Base)
		if gh.pinaxDir != "" {
			if err := source.UsePinax(github.Pinax{Dir: gh.pinaxDir}); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
				return 1
			}
		}
		if gh.secret != nil {
			server.Mount("POST "+github.WebhookPath, source.Webhook(gh.secret))
		}
	}
	var tracker dispatcher.Tracker
	var host dispatcher.CodeHost
	var closed func(repo string)
	if gh != nil {
		tracker, host, closed = gh.client, gh.client, source.Wake
	}
	reactor, err := dispatcher.NewReactor(dispatcher.ReactorOptions{
		Store: s, Route: settings.Route, Tracker: tracker, CodeHost: host, Logger: logger,
		CloseIssues: settings.CloseIssues, Closed: closed,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Dispatching on https://%s; stop with Ctrl-C.\n", ln.Addr())
	stopReader := func() {}
	if source != nil {
		readerCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			source.Run(readerCtx, gh.interval)
		}()
		stopReader = func() { cancel(); <-done }
		ingress := "reader only"
		if gh.secret != nil {
			ingress = "webhooks on " + github.WebhookPath + " and the reader"
		}
		fmt.Fprintf(stdout, "Reading GitHub every %s (%s).\n", gh.interval, ingress)
	}
	reactorCtx, stopReacting := context.WithCancel(ctx)
	reacted := make(chan struct{})
	go func() {
		defer close(reacted)
		reactor.Run(reactorCtx)
	}()
	fmt.Fprintf(stdout, "Reacting to events of %s as %s says.\n",
		strings.Join(settings.Repositories(), ", "), *configPath)
	err = server.Serve(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
	stopReacting()
	<-reacted
	stopReader()
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Stopped. Open leases expire unless their workers report again.")
	return 0
}

// githubSettings is what the files of the GitHub section give.
type githubSettings struct {
	client *github.Client
	// secret is nil in reader-only operation.
	secret   []byte
	interval time.Duration
	// pinaxDir is the directory of the pinax of github.reader: pinax; empty
	// with the REST reader.
	pinaxDir string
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

// loadGitHub reads the app of the machine, its key and the webhook secret. An
// error names the key of the github section. No message repeats the content of
// a key or secret.
func loadGitHub(c config.GitHub, logger *slog.Logger) (*githubSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	app, err := config.LoadApp(os.Getenv, home, c.AppConfig)
	if err != nil {
		return nil, fmt.Errorf("github.app_config: %w", err)
	}
	key, err := os.ReadFile(app.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("github.app_config: GitHub App key: %w", err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("github.app_config: %w", err)
	}
	g := &githubSettings{client: client, interval: time.Duration(c.Reconcile)}
	if g.interval == 0 {
		g.interval = config.DefaultReconcile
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

// configCommand runs partition config check: the checks of dispatch without
// starting it.
func configCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 3 || args[1] != "check" {
		fmt.Fprintln(stderr, "partition: usage: partition config check <file>")
		return 2
	}
	path := args[2]
	settings, _, err := loadSettings(path, slog.New(slog.DiscardHandler))
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stdout, "Skipped the user check: %s is not set.\n", envDatabaseURL)
		fmt.Fprintf(stdout, "%s passes the other checks.\n", path)
		return 0
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err == nil {
		err = settings.CheckUsers(ctx, s.UserExists)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s passes all checks.\n", path)
	return 0
}

// certCommand runs partition cert init.
func certCommand(args []string, stdout, stderr io.Writer) int {
	const certUsage = "partition: usage: partition cert init --host <name> [--cert <file>] [--key <file>]"
	if len(args) < 2 || args[1] != "init" {
		fmt.Fprintln(stderr, certUsage)
		return 2
	}
	flags := flag.NewFlagSet("cert init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	host := flags.String("host", "", "the host name or IP address workers reach server at (required)")
	certPath := flags.String("cert", "dispatcher.crt", "where to write the certificate")
	keyPath := flags.String("key", "dispatcher.key", "where to write the key, mode 0600")
	if err := flags.Parse(args[2:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *host == "" {
		fmt.Fprintln(stderr, certUsage)
		return 2
	}
	fingerprint, err := dispatcher.WriteCert(*host, *certPath, *keyPath, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, fingerprint)
	fmt.Fprintf(stderr, "Wrote %s and %s for %s. Workers pin the fingerprint above.\n", *certPath, *keyPath, *host)
	return 0
}
