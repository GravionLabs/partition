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
	configPath := flags.String("config", "", "the configuration file (required)")
	certPath := flags.String("cert", "", "the TLS certificate in PEM (required)")
	keyPath := flags.String("key", "", "the key of the certificate in PEM (required)")
	reconcile := flags.Duration("reconcile", 0, "the interval of the GitHub reader (default 5m, or github.reconcile)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *listen == "" || *configPath == "" || *certPath == "" || *keyPath == "" {
		fmt.Fprintln(stderr, "partition: usage: partition dispatch --listen <addr> --config <file> --cert <file> --key <file>")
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
	settings, err := dispatcher.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	pair, err := tls.LoadX509KeyPair(*certPath, *keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "partition: certificate: %v\n", err)
		return 1
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	var gh *githubSettings
	if settings.GitHub != nil {
		if gh, err = loadGitHub(*settings.GitHub, logger); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if reconcileSet {
			gh.interval = *reconcile
		}
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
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
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, RequestTimeout: time.Duration(settings.RequestTimeout), Logger: logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var source *github.Source
	if gh != nil {
		if source, err = github.NewSource(gh.client, s, gh.repositories, logger); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if gh.secret != nil {
			server.Mount("POST "+github.WebhookPath, source.Webhook(gh.secret))
		}
	}
	var reactor *dispatcher.Reactor
	if settings.Flow != nil {
		var tracker dispatcher.Tracker
		if gh != nil {
			tracker = gh.client
		}
		reactor, err = dispatcher.NewReactor(dispatcher.ReactorOptions{
			Store: s, Flow: settings.Flow.Name, Policy: flow.DefaultPolicy(settings.Flow.User, settings.Flow.Base),
			Tracker: tracker, Logger: logger,
		})
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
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
	stopReactor := func() {}
	if reactor != nil {
		reactorCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			reactor.Run(reactorCtx)
		}()
		stopReactor = func() { cancel(); <-done }
		fmt.Fprintf(stdout, "Reacting to events with flow %s for %s into %s.\n",
			reactor.FlowName(), settings.Flow.User, settings.Flow.Base)
	}
	err = server.Serve(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
	stopReactor()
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
	client       *github.Client
	repositories []string
	// secret is nil in reader-only operation.
	secret   []byte
	interval time.Duration
}

// loadGitHub reads the app of the machine, its key and the webhook secret. No
// message repeats the content of a key or secret.
func loadGitHub(c config.GitHub, logger *slog.Logger) (*githubSettings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	app, err := config.LoadApp(os.Getenv, home)
	if err != nil {
		return nil, err
	}
	key, err := os.ReadFile(app.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("GitHub App key: %w", err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, Logger: logger})
	if err != nil {
		return nil, err
	}
	g := &githubSettings{client: client, repositories: c.Repositories, interval: time.Duration(c.Reconcile)}
	if g.interval == 0 {
		g.interval = config.DefaultReconcile
	}
	if c.WebhookSecretFile != "" {
		if g.secret, err = config.ReadSecret(c.WebhookSecretFile); err != nil {
			return nil, err
		}
	}
	return g, nil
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
