package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/GravionLabs/partition/internal/restart"
)

// restartCommand asks the worker or dispatcher of a pid file to go on as the installed
// binary.
func restartCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("restart", flag.ContinueOnError)
	flags.SetOutput(stderr)
	pidFile := flags.String("pid-file", "", "the pid file of the worker or dispatcher (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *pidFile == "" {
		fmt.Fprintln(stderr, "partition: usage: partition restart --pid-file <file>")
		return 2
	}
	owner, err := restart.Request(context.Background(), *pidFile)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Asked partition %s (process %d) to go on as the installed binary; its terminal says how that goes.\n", owner.Version, owner.PID)
	return 0
}
