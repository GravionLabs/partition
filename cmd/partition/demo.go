package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/store"
)

const demoUsage = "partition demo load --config <file> [--account-file <file>] [--since-midnight <duration>] [--once]"

// demoCommand runs partition demo load, which fills an empty database with
// invented data.
func demoCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "load" {
		fmt.Fprintf(stderr, "partition: usage: %s\n", demoUsage)
		return 2
	}
	flags := flag.NewFlagSet("demo load", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "the partition.yaml of the demo (required)")
	accountFile := flags.String("account-file", "", "a file with the sub of the account to link to the user of the demo")
	sinceMidnight := flags.Duration("since-midnight", 24*time.Hour, "how long ago the day began; what is finished lies within it")
	once := flags.Bool("once", false, "leave a database that holds the demo already as it is")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *configPath == "" {
		fmt.Fprintf(stderr, "partition: usage: %s\n", demoUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	settings, _, err := loadSettings(*configPath, slog.New(slog.DiscardHandler))
	if err != nil {
		return fail(err)
	}
	options := demo.Options{SinceMidnight: *sinceMidnight}
	if *accountFile != "" {
		data, err := os.ReadFile(*accountFile)
		if err != nil {
			return fail(fmt.Errorf("--account-file: %w", err))
		}
		if options.Account = strings.TrimSpace(string(data)); options.Account == "" {
			return fail(errors.New("--account-file: the file is empty"))
		}
	}
	clock, err := demo.Clock(os.Getenv(demo.EnvClock))
	if err != nil {
		return fail(err)
	}
	options = options.At(clock)
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return fail(fmt.Errorf("%s is not set", envDatabaseURL))
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	err = demo.Load(ctx, pool, settings, options)
	if errors.Is(err, demo.ErrNotEmpty) && *once {
		s, storeErr := store.New(pool, store.Options{})
		if storeErr != nil {
			return fail(storeErr)
		}
		loaded, loadedErr := demo.Loaded(ctx, s)
		if loadedErr != nil {
			return fail(loadedErr)
		}
		if loaded {
			if err := demo.Repositories(ctx, s); err != nil {
				return fail(err)
			}
			if err := demo.Targets(ctx, s); err != nil {
				return fail(err)
			}
			fmt.Fprintln(stdout, "The database holds the demo already.")
			return 0
		}
	}
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(stdout, "Loaded the demo.")
	return 0
}
