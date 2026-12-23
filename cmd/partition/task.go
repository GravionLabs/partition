package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const taskUsage = "partition task start <kind> <owner/repo> [--cause <text>]"

// taskCommand runs partition task start: it writes the task to the database,
// and the running dispatcher goes on with it.
func taskCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+taskUsage)
		return 2
	}
	if len(args) == 0 || args[0] != "start" {
		return usageError()
	}
	flags := flag.NewFlagSet("task start", flag.ContinueOnError)
	flags.SetOutput(stderr)
	cause := flags.String("cause", "", "what the task is for; the same cause starts one task")
	// Flags may stand before and after the arguments.
	var names []string
	for rest := args[1:]; ; rest = flags.Args()[1:] {
		if err := flags.Parse(rest); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		names = append(names, flags.Arg(0))
	}
	if len(names) != 2 || !repoForm.MatchString(names[1]) {
		return usageError()
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	ref, started, err := dispatcher.StartTask(ctx, s, flow.Builtin(), dispatcher.TaskRequest{
		Kind: names[0], Repo: names[1], Cause: *cause,
	})
	if err != nil {
		return fail(err)
	}
	if !started {
		fmt.Fprintf(stdout, "%s is that task already; nothing was started.\n", ref)
		return 0
	}
	fmt.Fprintf(stdout, "Started %s of kind %s. The running dispatcher goes on with it.\n", ref, names[0])
	return 0
}
