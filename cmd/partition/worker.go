package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/worker"
)

const workerUsage = "partition worker --dispatcher <url> --token-file <file> --config <file> [--pid-file <file>] [--dispatcher-dir <dir>] [--check [--strict]] " + logUsage

// workerCommand runs partition worker until SIGINT, SIGTERM or SIGHUP; a
// second signal ends the grace time. With --pid-file, partition restart can
// have it go on as the installed binary.
func workerCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dispatcher := flags.String("dispatcher", "", "the https URL of the dispatcher (required)")
	tokenFile := flags.String("token-file", "", "the file with the worker token, mode 0600 (required)")
	configPath := flags.String("config", "", "the configuration file (required)")
	pidFile := flags.String("pid-file", "", "write the process id here, for partition restart")
	check := flags.Bool("check", false, "only check the flags and the files they name, and report the preconditions for fenced sessions")
	dispatcherDir := flags.String("dispatcher-dir", "", "the directory of the dispatcher on this machine, for the preconditions")
	strict := flags.Bool("strict", false, "with --check, end with a status other than 0 when a precondition does not hold or is unknown")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *dispatcher == "" || *tokenFile == "" || *configPath == "" || *strict && !*check {
		fmt.Fprintln(stderr, "partition: usage: "+workerUsage)
		return 2
	}
	if err := viewer.check(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	if _, err := restart.OwnService(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}
	token, err := worker.ReadToken(*tokenFile)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	config, err := worker.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	logger, shipper, err := viewer.logger(stderr, "worker")
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if shipper != nil {
		shipper.Redact(token)
		defer shipper.Close()
	}
	options := worker.Options{
		Dispatcher: *dispatcher, Token: token, Config: config, Version: version,
		Logger: logger, Fence: &worker.Fence{DispatcherDir: *dispatcherDir},
	}
	if !*check {
		if options.Helps, options.From, err = worker.Inherited(); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	// A helper has no pid file of its own and takes no request.
	helper := options.Helps != nil
	requests := make(chan os.Signal, 1)
	if *pidFile != "" && !*check && !helper {
		if err := restart.CheckPIDFile(*pidFile); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		// Resolved now: after an update the running file has no name.
		path, err := os.Executable()
		if err != nil {
			fmt.Fprintf(stderr, "partition: cannot find this binary: %v\n", err)
			return 1
		}
		signal.Notify(requests, restart.Signal)
		defer signal.Stop(requests)
		defer func() {
			if err := restart.RemovePIDFile(*pidFile); err != nil {
				fmt.Fprintf(stderr, "partition: %v\n", err)
			}
		}()
		report := func(s restart.State) {
			s.Path = path
			if err := restart.Report(*pidFile, s); err != nil {
				logger.Warn("partition update cannot see the state", "error", err)
			}
		}
		options.Registered = func() error {
			// Before the pid file: who reads the new version there finds this.
			report(restart.State{Phase: restart.PhaseRunning})
			return restart.WritePIDFile(*pidFile, version)
		}
		options.Exchange = worker.Exchange{
			Requests: requests,
			Waiting: func(sessions int, newWork string) {
				report(restart.State{Phase: restart.PhaseWaiting, Sessions: sessions, NewWork: newWork})
			},
			Failed: func(err error) {
				report(restart.State{Phase: restart.PhaseRefused, Why: err.Error()})
			},
			Check: func(ctx context.Context) (string, error) {
				return restart.Try(ctx, path, append([]string{"worker", "--check"}, args...))
			},
			Start: func() (*worker.Peer, error) {
				return worker.StartHelper(path, os.Args[1:])
			},
			Exec: func(ctx context.Context, env []string) error {
				// What is buffered for the viewer would go with the process.
				if shipper != nil {
					shipper.Close()
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// Ignored stays so across the exec, until the new process
				// waits for it.
				signal.Ignore(restart.Signal)
				report(restart.State{Phase: restart.PhaseExchanging})
				err := syscall.Exec(path, os.Args, append(os.Environ(), env...))
				signal.Notify(requests, restart.Signal)
				return fmt.Errorf("exec %s: %w", path, err)
			},
		}
	}
	w, err := worker.New(options)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if *check {
		printHeldBack(stdout, config.HeldBack())
		results := config.Preconditions(context.Background(), *options.Fence)
		if held := printPreconditions(stdout, results); *strict && !held {
			return 1
		}
		return 0
	}

	// SIGHUP too: sessions run in process groups of their own and would
	// outlive a closed terminal.
	// A helper is stopped by its worker, which the signals of a terminal reach.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	now := make(chan struct{})
	go func() {
		<-signals
		stop()
		<-signals
		close(now)
	}()

	if !helper {
		fmt.Fprintf(stdout, "Working for %s; stop with Ctrl-C, twice to end the sessions at once.\n", *dispatcher)
	}
	if err := w.Run(ctx, now); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if !helper {
		fmt.Fprintln(stdout, "Stopped.")
	}
	return 0
}

// printHeldBack writes the names of the variables no session gets, never a
// value.
func printHeldBack(out io.Writer, held worker.HeldBack) {
	if len(held.Names) == 0 {
		fmt.Fprintln(out, "Held back from sessions: none")
		return
	}
	fmt.Fprintln(out, "Held back from sessions:")
	for _, name := range held.Names {
		fmt.Fprintln(out, "  "+name)
	}
	if len(held.Logins) > 0 {
		fmt.Fprintf(out, "Among them %s: %s.\n", strings.Join(held.Logins, ", "), worker.LoginHint)
	}
}

// printPreconditions writes the result and reason of each check and reports
// whether every one holds.
func printPreconditions(out io.Writer, results []protocol.Precondition) bool {
	labels := map[string]string{
		protocol.PreconditionLogin:      "the login of gh is no owner or admin of the repositories",
		protocol.PreconditionReadyMark:  "a ready mark of that login does not count",
		protocol.PreconditionDispatcher: "the dispatcher is out of reach of a session",
	}
	held := true
	fmt.Fprintln(out, "Preconditions of fenced sessions:")
	for _, r := range results {
		fmt.Fprintf(out, "  %s: %s (%s)\n", labels[r.Check], r.Result, r.Reason)
		held = held && r.Result == protocol.HoldsYes
	}
	return held
}
