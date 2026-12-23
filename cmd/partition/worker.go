package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/GravionLabs/partition/internal/worker"
)

// workerCommand runs partition worker until SIGINT, SIGTERM or SIGHUP; a
// second signal ends the grace time.
func workerCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dispatcher := flags.String("dispatcher", "", "the https URL of the dispatcher (required)")
	tokenFile := flags.String("token-file", "", "the file with the worker token, mode 0600 (required)")
	configPath := flags.String("config", "", "the configuration file (required)")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *dispatcher == "" || *tokenFile == "" || *configPath == "" {
		fmt.Fprintln(stderr, "partition: usage: partition worker --dispatcher <url> --token-file <file> --config <file> "+logUsage)
		return 2
	}
	if err := viewer.check(); err != nil {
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
	w, err := worker.New(worker.Options{
		Dispatcher: *dispatcher, Token: token, Config: config, Version: version,
		Logger: logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}

	// SIGHUP too: sessions run in process groups of their own and would
	// outlive a closed terminal.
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

	fmt.Fprintf(stdout, "Working for %s; stop with Ctrl-C, twice to end the sessions at once.\n", *dispatcher)
	if err := w.Run(ctx, now); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Stopped.")
	return 0
}
