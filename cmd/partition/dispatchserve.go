package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/restart"
)

// dispatchService serves with the parts of the dispatcher, until it is stopped
// or goes on as the installed binary.
type dispatchService struct {
	flags    *dispatchFlags
	files    *dispatchFiles
	store    *dispatchStore
	repos    *dispatcher.StoredRepositories
	source   *github.Source // nil without a GitHub App
	intake   intakeReaders
	reactor  *dispatcher.Reactor
	releases *dispatcher.Releases // nil without the web app
	// selfUpdate is nil without the web app.
	selfUpdate *dispatcher.SelfUpdate
	exchange   *dispatcherExchange
	requests   chan os.Signal
	// stoppedAt is when serving stopped for an exchange, zero otherwise.
	stoppedAt time.Time
	// backupEvery is how often the backup of the day is looked for; zero is the
	// default.
	backupEvery time.Duration
	logger      *slog.Logger
	shipper     *logs.Shipper // nil without the log viewer
	stdout      io.Writer
}

// run serves until ctx ends. A request for the exchange whose checks pass
// replaces the process; when that fails, it serves again.
func (d *dispatchService) run(ctx context.Context) error {
	for resumed := false; ; resumed = true {
		plan, err := d.serve(ctx, resumed)
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		if plan == nil || ctx.Err() != nil {
			return nil
		}
		migrated, err := d.exchange.prepare(ctx, plan)
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			// What is buffered for the viewer would go with the process.
			if d.shipper != nil {
				d.shipper.Close()
			}
			state := restart.State{Phase: restart.PhaseExchanging}
			if migrated {
				state.Migrations, state.RunsOn = plan.missing, d.exchange.runsOn(ctx)
			}
			d.exchange.report(state)
			err = d.exchange.exec(d.requests, plan.stopped)
		}
		if migrated && d.exchange.runsOn(ctx) == "" {
			// This version does not run on the schema any more.
			return fmt.Errorf("the database is migrated for partition %s, which did not start: %w; start it by hand", plan.version, err)
		}
		d.logger.Error("not exchanged, goes on as before", "version", version, "error", err)
		d.exchange.report(restart.State{Phase: restart.PhaseRefused, Why: err.Error()})
		d.stoppedAt = plan.stopped
	}
}

// serve serves until ctx ends, or until a request for the exchange passed its
// checks: then it returns what is to do.
func (d *dispatchService) serve(ctx context.Context, resumed bool) (*exchangePlan, error) {
	server, err := d.newServer(resumed)
	if err != nil {
		return nil, err
	}
	var notifier *dispatcher.Notifier
	if d.files.sender != nil {
		if notifier, err = dispatcher.NewNotifier(dispatcher.NotifierOptions{Store: d.store.Store, Sender: d.files.sender, Logger: d.logger}); err != nil {
			return nil, err
		}
	}
	ln, webLn, err := d.listen(resumed)
	if err != nil {
		return nil, err
	}
	if !d.stoppedAt.IsZero() {
		d.logger.Info("serving again after the exchange", "version", version,
			"without_service", time.Since(d.stoppedAt).Round(time.Millisecond))
		d.stoppedAt = time.Time{}
	}
	fmt.Fprintf(d.stdout, "Dispatching on https://%s; stop with Ctrl-C.\n", ln.Addr())
	if webLn != nil {
		fmt.Fprintf(d.stdout, "Serving the web app on https://%s.\n", webLn.Addr())
	}
	stopReader := func() {}
	if d.source != nil {
		gh := d.files.github
		stopReader = background(ctx, func(ctx context.Context) { d.source.Run(ctx, gh.interval) })
		fmt.Fprintf(d.stdout, "Reading GitHub every %s (%s).\n", gh.interval, gh.ingress())
	}
	stopReacting := background(ctx, func(ctx context.Context) { d.reactor.Run(ctx) })
	d.announce(ctx)
	if d.store.demoed {
		// It ends with ctx; an exchange of the binary does not apply to a demo.
		go demo.KeepSeen(ctx, d.store.Store, d.logger)
		fmt.Fprintln(d.stdout, "This database holds the demo: its data is invented and it is not for operation.")
	}
	stopViewer, stopNotifying := func() {}, func() {}
	if d.shipper != nil {
		stopViewer = background(ctx, func(ctx context.Context) { server.RunViewer(ctx, d.shipper) })
	}
	if notifier != nil {
		stopNotifying = background(ctx, func(ctx context.Context) { notifier.Run(ctx) })
	}
	stopBackups := d.startDailyBackup(ctx)
	plan, err := d.serveListeners(ctx, server, ln, webLn)
	// Before anything else: no backup runs beside what comes now, also not
	// beside the migration of an exchange.
	stopBackups()
	stopReacting()
	stopReader()
	stopViewer()
	stopNotifying()
	return plan, err
}

// startDailyBackup runs backup.command once a day, at the time the setting
// backup says, which each look reads. The returned function ends a running one
// and waits for it.
func (d *dispatchService) startDailyBackup(ctx context.Context) (stop func()) {
	b := d.files.settings.Backup
	if b == nil {
		return func() {}
	}
	if times, err := dispatcher.StoredBackupTimes(ctx, d.store.Store); err != nil {
		d.logger.Error("the time of the backup of the day is not read", "error", err)
	} else if times.At != "" {
		fmt.Fprintf(d.stdout, "Backing up every day at %s (%s).\n", times.At, times.TimeZone)
	}
	daily := dispatcher.DailyBackup{
		Store: d.store.Store, Now: d.store.now, Logger: d.logger, Every: d.backupEvery,
		LastDue: func(ctx context.Context, now time.Time) (time.Time, error) {
			times, err := dispatcher.StoredBackupTimes(ctx, d.store.Store)
			return config.LastBackupDue(times, now), err
		},
		Backup: func(ctx context.Context, keyPrefix string) error {
			return recordedBackup(ctx, d.store.Store, keyPrefix, backupByHandTimeout, d.files.settings.Dir(), b.Command, nil, nil)
		},
	}
	return background(ctx, daily.Run)
}

// background runs a part until ctx ends or the returned function is called,
// which waits for its end.
func background(ctx context.Context, run func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx)
	}()
	return func() { cancel(); <-done }
}

// newServer returns the server with the webhook of GitHub mounted.
func (d *dispatchService) newServer(resumed bool) (*dispatcher.Server, error) {
	settings, gh := d.files.settings, d.files.github
	opts := dispatcher.Options{
		SessionTokens: sessionTokens(gh),
		Store:         d.store.Store, Version: d.store.version, Resumed: resumed, RequestTimeout: time.Duration(settings.RequestTimeout),
		Logger: d.logger, Blocked: d.intake.blocked, BlockedOf: d.intake.blockedOf, NotFeatures: d.intake.notFeatures, Web: d.files.web,
		UnreadableOf: d.intake.unreadableOf,
		Held:         d.intake.held, SeenProposal: d.intake.seenProposal,
		Repositories:          func() dispatcher.ReadRepositories { return d.repos.Current() },
		ReachableRepositories: reachableRepositories(gh),
		OpenIssues:            d.intake.openIssues,
		RepositoryCheck:       repositoryCheckSource(gh, settings),
		Releases:              d.releases,
		SelfUpdate:            d.selfUpdate,
		WorkerListener:        workerListener(d.files.pair, d.flags.listen),
		Reactor:               d.reactor.Loop(),
		Issues:                d.reactor,
		Now:                   d.store.now,
	}
	if opts.SeenProposal == nil {
		opts.SeenProposal = d.reactor.SeenProposal
	}
	if d.source != nil {
		opts.Reader = &dispatcher.Loop{LastGood: d.source.LastRead, Every: gh.interval}
	}
	server, err := dispatcher.New(opts)
	if err != nil {
		return nil, err
	}
	if gh != nil && gh.secret != nil {
		server.Mount("POST "+github.WebhookPath, d.source.Webhook(gh.secret))
	}
	return server, nil
}

// listen opens the listeners, the second one nil without the web app, and at
// the start writes the pid file.
func (d *dispatchService) listen(resumed bool) (ln, webLn net.Listener, err error) {
	if ln, err = net.Listen("tcp", d.flags.listen); err != nil {
		return nil, nil, err
	}
	if d.files.web != nil {
		if webLn, err = net.Listen("tcp", d.flags.webListen); err != nil {
			ln.Close()
			return nil, nil, err
		}
	}
	if d.flags.pidFile != "" && !resumed {
		// Before the pid file: who reads the new version there finds this.
		d.exchange.report(restart.State{Phase: restart.PhaseRunning})
		if err := restart.WritePIDFile(d.flags.pidFile, version); err != nil {
			ln.Close()
			if webLn != nil {
				webLn.Close()
			}
			return nil, nil, err
		}
	}
	return ln, webLn, nil
}

// announce says which repositories it reacts to, the flows of new items and
// the cost limit.
func (d *dispatchService) announce(ctx context.Context) {
	fmt.Fprintf(d.stdout, "Reacting to events of %s as %s says.\n",
		strings.Join(d.repos.Current().Repositories(), ", "), d.flags.config)
	printStarts(d.stdout, d.repos.Current())
	// Said at each start, so that a missing limit is seen.
	if day, err := d.store.CostDay(ctx); err != nil {
		d.logger.Error("cost limit of the day: no job is given out", "error", err)
	} else if day == nil {
		fmt.Fprintln(d.stdout, "No cost limit of the day is set (partition settings cost-limit).")
	} else {
		fmt.Fprintf(d.stdout, "Cost limit of the day: %s.\n", costLimitText(day.LimitUSD, day.Start.Location()))
	}
}

// serveListeners serves on both listeners until ctx ends, one of them fails,
// which stops the other one, or an exchange is to be done.
func (d *dispatchService) serveListeners(ctx context.Context, server *dispatcher.Server, ln, webLn net.Listener) (*exchangePlan, error) {
	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	var plan *exchangePlan
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		// Without --pid-file nothing is ever sent.
		if plan = d.exchange.wait(serveCtx, d.requests); plan != nil {
			plan.stopped = time.Now()
			stopServing()
		}
	}()
	webServed := make(chan error, 1)
	if webLn != nil {
		go func() {
			defer stopServing()
			webServed <- server.ServeWeb(serveCtx, webLn, &tls.Config{Certificates: []tls.Certificate{d.files.webPair}, MinVersion: tls.VersionTLS13})
		}()
	} else {
		webServed <- nil
	}
	err := server.Serve(serveCtx, ln, &tls.Config{Certificates: []tls.Certificate{d.files.pair}, MinVersion: tls.VersionTLS13})
	stopServing()
	<-waited
	return plan, errors.Join(err, <-webServed)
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
