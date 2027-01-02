package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/store"
)

// dispatchCommand runs partition dispatch until SIGINT or SIGTERM.
func dispatchCommand(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseDispatchFlags(args, stderr)
	if !ok {
		return 2
	}
	if err := dispatch(flags, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	return 0
}

// dispatch builds the parts of the dispatcher and serves with them.
func dispatch(flags *dispatchFlags, stdout, stderr io.Writer) error {
	// Set by the process before an exchange, for the time without service.
	stoppedAt := exchangeStopped()
	requests := make(chan os.Signal, 1)
	var binary string
	if flags.pidFile != "" {
		signal.Notify(requests, restart.Signal)
		defer signal.Stop(requests)
		if err := restart.CheckPIDFile(flags.pidFile); err != nil {
			return err
		}
		// Resolved now: after an update the running file has no name.
		var err error
		if binary, err = os.Executable(); err != nil {
			return fmt.Errorf("cannot find this binary: %w", err)
		}
		defer func() {
			if err := restart.RemovePIDFile(flags.pidFile); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
			}
		}()
	}
	logger, shipper, err := flags.viewer.logger(stderr, "dispatcher")
	if err != nil {
		return err
	}
	if shipper != nil {
		defer shipper.Close()
	}
	files, err := loadDispatchFiles(flags, logger)
	if err != nil {
		return err
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return fmt.Errorf("%s is not set", envDatabaseURL)
	}
	if shipper != nil {
		shipper.Redact(files.secrets(url)...)
	}

	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// The backup of the day has a process group of its own, so a closed
	// terminal reaches it only through ctx.
	// Its time may be set while the dispatcher runs.
	if files.settings.Backup != nil && !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := checkMigrations(ctx, pool, logger); err != nil {
		return err
	}
	s, err := openDispatchStore(ctx, pool, files.github)
	if err != nil {
		return err
	}
	repos, err := openRepositories(ctx, s.Store, files.settings, flags.config, logger)
	if err != nil {
		return err
	}
	source, err := newSource(files.github, s.Store, repos, logger)
	if err != nil {
		return err
	}
	intake, err := newIntakeReaders(ctx, files.github, source, s)
	if err != nil {
		return err
	}
	proposals := &dispatcher.SeenProposals{}
	if intake.seenProposal == nil {
		intake.seenProposal = proposals.Of
	}
	reactor, err := newDispatchReactor(files.github, source, s, repos, intake.blockedOf, proposals, logger)
	if err != nil {
		return err
	}
	exchange := &dispatcherExchange{
		path: binary, config: flags.config, dir: files.settings.Dir(), pidFile: flags.pidFile, pool: pool, store: s.Store, logger: logger,
	}
	if files.settings.Backup != nil {
		exchange.backup = files.settings.Backup.Command
	}
	service := &dispatchService{
		flags: flags, files: files, store: s, repos: repos, source: source, intake: intake, reactor: reactor, releases: newReleases(files, s),
		selfUpdate: newSelfUpdate(flags, files, s.demoed, exchange),
		exchange:   exchange, requests: requests, stoppedAt: stoppedAt, logger: logger, shipper: shipper, stdout: stdout,
	}
	if err := service.run(ctx); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Stopped. Open leases expire unless their workers report again.")
	return nil
}
