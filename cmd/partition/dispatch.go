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
	"github.com/GravionLabs/partition/internal/webauth"
)

// checkListen refuses an address of a flag that listens on every interface:
// the dispatcher listens only on the LAN address of server.
func checkListen(flagName, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s %q: %w", flagName, addr, err)
	}
	if host == "" {
		return fmt.Errorf("%s %q names no host; give the LAN address of server", flagName, addr)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return fmt.Errorf("%s %q listens on every interface; give the LAN address of server", flagName, addr)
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
	webListen := flags.String("web-listen", "", "the LAN address of the web app, host:port")
	webCert := flags.String("web-cert", "", "the TLS certificate of the web app in PEM")
	webKey := flags.String("web-key", "", "the key of --web-cert in PEM")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *listen == "" || *configPath == "" || *certPath == "" || *keyPath == "" {
		fmt.Fprintln(stderr, "partition: usage: partition dispatch --listen <addr> --config <file> --cert <file> --key <file> [--web-listen <addr> --web-cert <file> --web-key <file>] "+logUsage)
		return 2
	}
	reconcileSet := false
	flags.Visit(func(f *flag.Flag) { reconcileSet = reconcileSet || f.Name == "reconcile" })
	if reconcileSet && *reconcile <= 0 {
		fmt.Fprintf(stderr, "partition: --reconcile %s is not positive\n", *reconcile)
		return 2
	}
	if err := checkListen("--listen", *listen); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	webFlags := 0
	flags.Visit(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "web-") {
			webFlags++
		}
	})
	if webFlags != 0 && (*webListen == "" || *webCert == "" || *webKey == "") {
		fmt.Fprintln(stderr, "partition: --web-listen, --web-cert and --web-key go together: all three or none")
		return 2
	}
	if webFlags != 0 {
		if err := checkListen("--web-listen", *webListen); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 2
		}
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
	var webOptions *dispatcher.WebOptions
	var webPair tls.Certificate
	if webFlags != 0 {
		if settings.Web == nil {
			fmt.Fprintf(stderr, "partition: config %s: web: --web-listen needs this section\n", *configPath)
			return 1
		}
		if webPair, err = tls.LoadX509KeyPair(*webCert, *webKey); err != nil {
			fmt.Fprintf(stderr, "partition: web certificate: %v\n", err)
			return 1
		}
		if webOptions, err = loadWeb(*settings.Web); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	sender, address, err := loadNotify(settings)
	if err != nil {
		fmt.Fprintf(stderr, "partition: config %s: %v\n", *configPath, err)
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
		if address != "" {
			shipper.Redact(address)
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
	options := store.Options{}
	if l := settings.DailyCostLimit; l != nil {
		options.CostLimit = &store.CostLimit{USD: l.USD, Location: l.Location}
	}
	options.Schedules = schedules(settings)
	s, err := store.New(pool, options)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if err := settings.CheckUsers(ctx, s.UserExists); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if err := settings.CheckWorkers(ctx, s.WorkerExists); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	repoUsers := map[string]string{}
	for _, r := range settings.Repos {
		repoUsers[r.Repo] = r.User
	}
	var source *github.Source
	if gh != nil {
		if source, err = github.NewSource(gh.client, s, settings.Repositories(), logger); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		source.UseLabels(settings.Labels)
		source.UseBases(settings.Base)
		source.UsePlanLabels(settings.PlanLabel)
		if gh.pinaxDir != "" {
			if err := source.UsePinax(github.Pinax{Dir: gh.pinaxDir}); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
				return 1
			}
		}
	}
	var blocked func() ([]store.BlockedIssue, []string)
	if source != nil {
		blocked = source.Blocked
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, Version: version, RequestTimeout: time.Duration(settings.RequestTimeout), Logger: logger, RepoUsers: repoUsers,
		Blocked: blocked, Web: webOptions,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if gh != nil && gh.secret != nil {
		server.Mount("POST "+github.WebhookPath, source.Webhook(gh.secret))
	}
	var tracker dispatcher.Tracker
	var host dispatcher.CodeHost
	var closed func(repo string)
	var issues dispatcher.IssueTracker
	var plans dispatcher.PlanTracker
	if gh != nil {
		tracker, host, closed, issues, plans = gh.client, gh.client, source.Wake, gh.client, gh.client
	}
	reactor, err := dispatcher.NewReactor(dispatcher.ReactorOptions{
		Store: s, Route: settings.Route, TaskPolicy: settings.TaskPolicy, Tracker: tracker, CodeHost: host, Logger: logger,
		CloseIssues: settings.CloseIssues, Closed: closed,
		Issues: issues, FlakyIssues: settings.FlakyIssues, RedBaseRepos: settings.RedBaseRepositories(), Plans: plans,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var notifier *dispatcher.Notifier
	if sender != nil {
		if notifier, err = dispatcher.NewNotifier(dispatcher.NotifierOptions{Store: s, Sender: sender, Logger: logger}); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var webLn net.Listener
	if webOptions != nil {
		if webLn, err = net.Listen("tcp", *webListen); err != nil {
			ln.Close()
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "Dispatching on https://%s; stop with Ctrl-C.\n", ln.Addr())
	if webLn != nil {
		fmt.Fprintf(stdout, "Serving the web app on https://%s.\n", webLn.Addr())
	}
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
	printStarts(stdout, settings)
	viewerCtx, stopViewer := context.WithCancel(ctx)
	viewed := make(chan struct{})
	go func() {
		defer close(viewed)
		if shipper != nil {
			server.RunViewer(viewerCtx, shipper)
		}
	}()
	notifyCtx, stopNotifying := context.WithCancel(ctx)
	notified := make(chan struct{})
	go func() {
		defer close(notified)
		if notifier != nil {
			notifier.Run(notifyCtx)
		}
	}()
	// A listener that fails stops the other one.
	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	webServed := make(chan error, 1)
	if webLn != nil {
		go func() {
			defer stopServing()
			webServed <- server.ServeWeb(serveCtx, webLn, &tls.Config{Certificates: []tls.Certificate{webPair}, MinVersion: tls.VersionTLS13})
		}()
	} else {
		webServed <- nil
	}
	err = server.Serve(serveCtx, ln, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})
	stopServing()
	err = errors.Join(err, <-webServed)
	stopReacting()
	<-reacted
	stopReader()
	stopViewer()
	<-viewed
	stopNotifying()
	<-notified
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Stopped. Open leases expire unless their workers report again.")
	return 0
}

// schedules are those of workers of partition.yaml.
func schedules(settings *config.File) map[store.WorkerName]store.Schedule {
	out := map[store.WorkerName]store.Schedule{}
	for _, w := range settings.Workers {
		out[store.WorkerName{User: w.User, Worker: w.Worker}] = w.Schedule
	}
	return out
}

// loadWeb makes the sign-in of the web section.
func loadWeb(c config.Web) (*dispatcher.WebOptions, error) {
	verifier, err := webauth.New(webauth.Options{
		Issuer: c.Issuer, Audience: c.Audience, KeysURL: c.KeysURL, Roots: c.Roots,
		RolesClaim: c.RolesClaim, AdminRole: c.AdminRole, OperatorRole: c.OperatorRole,
	})
	if err != nil {
		return nil, err
	}
	return &dispatcher.WebOptions{
		Verifier: verifier, Issuer: c.Issuer, IssuerOrigin: c.Origin(), ClientID: c.ClientID,
	}, nil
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
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", app.KeySource, err)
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
	if err == nil {
		if _, _, notifyErr := loadNotify(settings); notifyErr != nil {
			err = fmt.Errorf("config %s: %w", path, notifyErr)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		printStarts(stdout, settings)
		fmt.Fprintf(stdout, "Skipped the checks of users and workers: %s is not set.\n", envDatabaseURL)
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
	if err == nil {
		err = settings.CheckWorkers(ctx, s.WorkerExists)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	printStarts(stdout, settings)
	fmt.Fprintf(stdout, "%s passes all checks.\n", path)
	return 0
}

// printStarts names, per repository and route, the flow and version new items
// start on. A version the file sets is pointed out, so that it is not
// forgotten.
func printStarts(w io.Writer, settings *config.File) {
	for _, s := range settings.Starts() {
		of := s.Repo
		if s.Label != "" {
			of += ", label " + s.Label
		}
		pinned := ""
		if s.Pinned {
			pinned = fmt.Sprintf(", version set there; the latest is v%d", s.Latest)
		}
		fmt.Fprintf(w, "New items of %s: flow %s v%d (flows.%s%s).\n", of, s.Flow, s.Version, s.Policy, pinned)
	}
}
