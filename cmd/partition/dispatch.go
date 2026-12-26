package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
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
	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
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
	pidFile := flags.String("pid-file", "", "write the process id here, for partition restart")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *listen == "" || *configPath == "" || *certPath == "" || *keyPath == "" {
		fmt.Fprintln(stderr, "partition: usage: partition dispatch --listen <addr> --config <file> --cert <file> --key <file> [--web-listen <addr> --web-cert <file> --web-key <file>] [--pid-file <file>] "+logUsage)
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
	if _, err := restart.OwnService(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	// Set by the process before an exchange, for the time without service.
	stoppedAt := exchangeStopped()
	requests := make(chan os.Signal, 1)
	var binary string
	if *pidFile != "" {
		signal.Notify(requests, restart.Signal)
		defer signal.Stop(requests)
		if err := restart.CheckPIDFile(*pidFile); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		// Resolved now: after an update the running file has no name.
		var err error
		if binary, err = os.Executable(); err != nil {
			fmt.Fprintf(stderr, "partition: cannot find this binary: %v\n", err)
			return 1
		}
		defer func() {
			if err := restart.RemovePIDFile(*pidFile); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
			}
		}()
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
	if err := checkMigrations(ctx, pool, logger); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	// The clock of the machine, but for a demo with a fixed one.
	now := time.Now
	s, err := store.New(pool, store.Options{Now: func() time.Time { return now() }})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	// Without GitHub the database may hold a demo. Its clock is set before
	// anything is written.
	demoed := false
	if gh == nil {
		if demoed, err = demo.Loaded(ctx, s); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	if demoed {
		at, err := demo.Clock(os.Getenv(demo.EnvClock))
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if !at.IsZero() {
			now = func() time.Time { return at }
		}
	}
	// Whoever needs the repositories or their settings while the dispatcher
	// runs asks here (ADR 0010).
	repos, err := dispatcher.NewStoredRepositories(ctx, s, settings, logger)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if err := repos.Current().CheckUsers(ctx, s.UserExists); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	for _, warning := range repos.Current().UnknownNames() {
		logger.Warn("config " + *configPath + ": " + warning)
	}
	for _, kind := range []string{flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindOnboard} {
		run, week := settings.TaskCostLimits(kind)
		if err := dispatcher.RecordCostLimits(ctx, s, kind, dispatcher.CostLimits{RunCostUSD: run, WeekCostUSD: week}); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	var source *github.Source
	if gh != nil {
		if source, err = github.NewSource(gh.client, s, repos.Current().Repositories(), logger); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		source.UseRepositories(func() github.Repositories { return repos.Current() })
		source.UseItems(s)
		repos.OnChange(func(f *config.File) { source.KeepUnreadable(f) })
		source.UseCollecting(func(ctx context.Context, repo string) ([]int, error) {
			return dispatcher.CollectingIssues(ctx, s, repo)
		})
		source.UsePauses(s)
		if gh.pinaxDir != "" {
			if err := source.UsePinax(github.Pinax{Dir: gh.pinaxDir}); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
				return 1
			}
		}
	}
	var blocked func() ([]store.BlockedIssue, []string)
	var blockedOf func([]string) ([]store.BlockedIssue, []string)
	var held func([]string) ([]store.HeldIssue, []string)
	var unreadableOf func([]string) []store.UnreadableRepo
	if source != nil {
		blockedOf, held, unreadableOf = source.BlockedOf, source.HeldOf, source.UnreadableOf
	}
	var seenProposal func(string, int) (dispatcher.SeenProposal, bool)
	openReader := openIssues(gh)
	// Without GitHub the blocked issues, the intake and the open issues of a
	// demo are those it brought in.
	if demoed {
		issues, err := demo.Blocked(ctx, s)
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		blocked = func() ([]store.BlockedIssue, []string) { return issues, nil }
		intake, err := demo.LoadIntake(ctx, s)
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		held, seenProposal, openReader = intake.HeldOf, intake.SeenProposal, intake
	}
	var tracker dispatcher.Tracker
	var host dispatcher.CodeHost
	var closed func(repo string)
	var issues dispatcher.IssueTracker
	var dependencies dispatcher.DependencyTracker
	var scanning dispatcher.CodeScanningTracker
	var secrets dispatcher.SecretScanningTracker
	var plans dispatcher.PlanTracker
	var proposals dispatcher.ProposalTracker
	var releases dispatcher.ReleaseHost
	var sync dispatcher.SyncHost
	var onboard dispatcher.OnboardHost
	var refinements dispatcher.RefinementTracker
	var marks dispatcher.MarkTracker
	var writes dispatcher.IssueWriteHost
	var refine dispatcher.RefineSource
	var rhythms dispatcher.RhythmHost
	if gh != nil {
		rhythms = gh.client
		marks, refine, writes = gh.client, gh.client, gh.client
		tracker, host, closed, issues, plans = gh.client, gh.client, source.Wake, gh.client, gh.client
		dependencies = gh.client
		scanning = gh.client
		secrets = gh.client
		proposals = gh.client
		releases = gh.client
		sync = gh.client
		onboard = gh.client
		refinements = gh.client
	}
	reactor, err := dispatcher.NewReactor(dispatcher.ReactorOptions{
		Store: s, Repositories: func() dispatcher.ReactorRepositories { return repos.Current() },
		Tracker: tracker, CodeHost: host, Logger: logger, Closed: closed, Releases: releases, Sync: sync, Onboard: onboard,
		BlockedOf: blockedOf,
		Issues:    issues, Dependencies: dependencies, CodeScanning: scanning, SecretScanning: secrets, Plans: plans, Proposals: proposals, Marks: marks, Refine: refine,
		Rhythms:     rhythms,
		Refinements: refinements,
		Writes:      writes,
		Now:         now,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if seenProposal == nil {
		seenProposal = reactor.SeenProposal
	}
	exchange := &dispatcherExchange{
		path: binary, config: *configPath, dir: settings.Dir(), pidFile: *pidFile, pool: pool, store: s, logger: logger,
	}
	var backupWarnAfter time.Duration
	if settings.Backup != nil {
		exchange.backup = settings.Backup.Command
		backupWarnAfter = time.Duration(settings.Backup.WarnAfter)
	}
	var readerLoop *dispatcher.Loop
	if source != nil {
		readerLoop = &dispatcher.Loop{LastGood: source.LastRead, Every: gh.interval}
	}
	// serve serves until ctx ends, or until a request for the exchange passed
	// its checks: then it returns what is to do.
	serve := func(resumed bool) (*exchangePlan, error) {
		server, err := dispatcher.New(dispatcher.Options{
			Store: s, Version: version, Resumed: resumed, RequestTimeout: time.Duration(settings.RequestTimeout),
			Logger: logger, Blocked: blocked, BlockedOf: blockedOf, Web: webOptions,
			UnreadableOf: unreadableOf,
			Held:         held, SeenProposal: seenProposal,
			Repositories:          func() dispatcher.ReadRepositories { return repos.Current() },
			ReachableRepositories: reachableRepositories(gh),
			OpenIssues:            openReader,
			Installation:          installations(gh),
			RepositoryCheck:       repositoryCheckSource(gh, settings),
			WorkerListener:        workerListener(pair, *listen),
			BackupWarnAfter:       backupWarnAfter,
			Reactor:               reactor.Loop(),
			Reader:                readerLoop,
			Issues:                reactor,
			Now:                   now,
		})
		if err != nil {
			return nil, err
		}
		if gh != nil && gh.secret != nil {
			server.Mount("POST "+github.WebhookPath, source.Webhook(gh.secret))
		}
		var notifier *dispatcher.Notifier
		if sender != nil {
			if notifier, err = dispatcher.NewNotifier(dispatcher.NotifierOptions{Store: s, Sender: sender, Logger: logger}); err != nil {
				return nil, err
			}
		}
		ln, err := net.Listen("tcp", *listen)
		if err != nil {
			return nil, err
		}
		var webLn net.Listener
		if webOptions != nil {
			if webLn, err = net.Listen("tcp", *webListen); err != nil {
				ln.Close()
				return nil, err
			}
		}
		if *pidFile != "" && !resumed {
			// Before the pid file: who reads the new version there finds this.
			exchange.report(restart.State{Phase: restart.PhaseRunning})
			if err := restart.WritePIDFile(*pidFile, version); err != nil {
				ln.Close()
				if webLn != nil {
					webLn.Close()
				}
				return nil, err
			}
		}
		if !stoppedAt.IsZero() {
			logger.Info("serving again after the exchange", "version", version,
				"without_service", time.Since(stoppedAt).Round(time.Millisecond))
			stoppedAt = time.Time{}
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
			strings.Join(repos.Current().Repositories(), ", "), *configPath)
		printStarts(stdout, repos.Current())
		// Said at each start, so that a missing limit is seen.
		if day, err := s.CostDay(ctx); err != nil {
			logger.Error("cost limit of the day: no job is given out", "error", err)
		} else if day == nil {
			fmt.Fprintln(stdout, "No cost limit of the day is set (partition settings cost-limit).")
		} else {
			fmt.Fprintf(stdout, "Cost limit of the day: %s.\n", costLimitText(day.LimitUSD, day.Start.Location()))
		}
		if demoed {
			// It ends with ctx; an exchange of the binary does not apply to a demo.
			go demo.KeepSeen(ctx, s, logger)
			fmt.Fprintln(stdout, "This database holds the demo: its data is invented and it is not for operation.")
		}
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
		var plan *exchangePlan
		waited := make(chan struct{})
		go func() {
			defer close(waited)
			// Without --pid-file nothing is ever sent.
			if plan = exchange.wait(serveCtx, requests); plan != nil {
				plan.stopped = time.Now()
				stopServing()
			}
		}()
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
		<-waited
		err = errors.Join(err, <-webServed)
		stopReacting()
		<-reacted
		stopReader()
		stopViewer()
		<-viewed
		stopNotifying()
		<-notified
		return plan, err
	}

	for resumed := false; ; resumed = true {
		plan, err := serve(resumed)
		if err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if plan == nil || ctx.Err() != nil {
			break
		}
		migrated, err := exchange.prepare(ctx, plan)
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			// What is buffered for the viewer would go with the process.
			if shipper != nil {
				shipper.Close()
			}
			state := restart.State{Phase: restart.PhaseExchanging}
			if migrated {
				state.Migrations, state.RunsOn = plan.missing, exchange.runsOn(ctx)
			}
			exchange.report(state)
			err = exchange.exec(requests, plan.stopped)
		}
		if migrated && exchange.runsOn(ctx) == "" {
			// This version does not run on the schema any more.
			fmt.Fprintf(stderr, "partition: the database is migrated for partition %s, which did not start: %v; start it by hand\n", plan.version, err)
			return 1
		}
		logger.Error("not exchanged, goes on as before", "version", version, "error", err)
		exchange.report(restart.State{Phase: restart.PhaseRefused, Why: err.Error()})
		stoppedAt = plan.stopped
	}
	fmt.Fprintln(stdout, "Stopped. Open leases expire unless their workers report again.")
	return 0
}

// openIssues is how the dispatcher reads the open issues, the same with either
// reader; nil without a GitHub App.
func openIssues(gh *githubSettings) dispatcher.OpenIssueReader {
	if gh == nil {
		return nil
	}
	return gh.client
}

// repositoryCheckSource is what the dispatcher checks a repository with, as
// partition repo check does; nil without a GitHub App.
func repositoryCheckSource(gh *githubSettings, settings *config.File) *dispatcher.RepositoryCheckSource {
	if gh == nil {
		return nil
	}
	return &dispatcher.RepositoryCheckSource{Settings: settings.WithStored, GitHub: gh.client}
}

// installations reads installations of the app; nil without one.
func installations(gh *githubSettings) func(context.Context, string) (github.Installation, error) {
	if gh == nil {
		return nil
	}
	return gh.client.Installation
}

// reachableRepositories is how the dispatcher lists the repositories of the
// GitHub App; nil without one.
func reachableRepositories(gh *githubSettings) func(context.Context) (protocol.ReachableRepositories, error) {
	if gh == nil {
		return nil
	}
	return gh.client.ReachableRepositories
}

// workerListener is how a worker reaches the dispatcher: under the name of
// its certificate, which a worker pins, at the port of --listen.
func workerListener(pair tls.Certificate, listen string) dispatcher.WorkerListener {
	host, port, err := net.SplitHostPort(listen)
	if err != nil || len(pair.Certificate) == 0 {
		return dispatcher.WorkerListener{}
	}
	if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil {
		switch {
		case len(leaf.DNSNames) > 0:
			host = leaf.DNSNames[0]
		case len(leaf.IPAddresses) > 0:
			host = leaf.IPAddresses[0].String()
		}
	}
	return dispatcher.WorkerListener{
		URL:         "https://" + net.JoinHostPort(host, port),
		Fingerprint: dispatcher.Fingerprint(pair.Certificate[0]),
	}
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
		CLIClientID: c.CLIClientID, DocsURL: c.DocsURL, LogViewerURL: c.LogViewerURL, PromptEditorRole: c.PromptEditorRole,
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
	client, err := github.NewClient(github.ClientOptions{AppID: app.ID, Key: key, APIURL: githubAPIURL, Logger: logger})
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
	if len(args) > 1 && args[1] == "import" {
		return configImport(args[2:], stdout, stderr)
	}
	if len(args) != 3 || args[1] != "check" {
		fmt.Fprintln(stderr, "partition: usage: partition config check <file>\n       "+configImportUsage)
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
		fmt.Fprintf(stdout, "Skipped the checks of repositories and users: %s is not set.\n", envDatabaseURL)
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
	var current *config.File
	if err == nil {
		var held []store.Setting
		var stored config.Stored
		if held, err = s.Settings(ctx); err == nil {
			if stored, err = dispatcher.DecodeRepositories(held); err == nil {
				current, err = settings.WithStored(stored)
			}
		}
	}
	if err == nil {
		err = current.CheckUsers(ctx, s.UserExists)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	for _, warning := range current.UnknownNames() {
		fmt.Fprintf(stderr, "partition: warning: config %s: %s\n", path, warning)
	}
	printStarts(stdout, current)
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
