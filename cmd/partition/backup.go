package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const backupUsage = "partition db backup [--config <file>]"

// backupByHandTimeout bounds backup.command of db backup and of the backup of
// the day. The dispatcher goes on serving meanwhile, so it is far above
// backupTimeout.
var backupByHandTimeout = time.Hour

// backupCommand runs backup.command and records the run. Its exit status is
// that of the command.
func backupCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("db backup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", "partition.yaml", "the partition.yaml with backup.command")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "partition: usage: "+backupUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	settings, err := config.Load(*path, flow.Builtin())
	if err != nil {
		return fail(err)
	}
	if settings.Backup == nil {
		return fail(fmt.Errorf("%s has no backup.command, so there is nothing to run", *path))
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return fail(fmt.Errorf("%s is not set", envDatabaseURL))
	}

	// The command has a process group of its own, so a signal of the terminal
	// reaches it only through ctx.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	release, err := s.HoldBackup(ctx, false)
	if err != nil {
		return fail(err)
	}
	defer release()
	begin := time.Now()
	err = recordedBackup(ctx, s, "backup/", backupByHandTimeout, settings.Dir(), settings.Backup.Command, stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "partition: backup.command: %v\n", err)
		return exitStatus(err)
	}
	fmt.Fprintf(stdout, "Backed up in %s.\n", time.Since(begin).Round(time.Millisecond))
	return 0
}

// exitStatus is the status of a command that ended with one, as a shell says
// it also for a signal, and 1 for any other error.
func exitStatus(err error) int {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 1
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return max(exit.ExitCode(), 1)
}
