package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/update"
)

const updateUsage = "partition update [--version <v>] [--check] [--force] [--allow-unsigned] | partition update [--version <v>] [--force] [--allow-unsigned] [--limit <duration>] --restart <pid file>... | partition update --version <v> --workers [--limit <duration>] --restart <pid file of the dispatcher> | partition update --back"

// updateFlags are the arguments of partition update.
type updateFlags struct {
	// wanted is the version of --version, without a v before it.
	wanted                                          string
	check, back, force, unsigned, exchange, workers bool
	limit                                           time.Duration
	// limited says that --limit was given.
	limited  bool
	pidFiles []string
}

// parseUpdateFlags reads the arguments; when they are not of the usage it says
// so and ok is false.
func parseUpdateFlags(args []string, stderr io.Writer) (f updateFlags, ok bool) {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	wanted := flags.String("version", "", "install this release, also a pre-release, not the latest one")
	check := flags.Bool("check", false, "only say what is installed and what is there")
	back := flags.Bool("back", false, "exchange this binary and the one before")
	force := flags.Bool("force", false, "replace a build of its own without a version")
	unsigned := flags.Bool("allow-unsigned", false, "install a release from before the first signed one, without a check of who built it")
	exchange := flags.Bool("restart", false, "then exchange the processes of the pid files that follow, in that order")
	workers := flags.Bool("workers", false, "with --version and --restart of the dispatcher: have it then ask the workers that allow it for the version")
	limit := flags.Duration("limit", update.DefaultLimit, "with --restart, how long a process may take to come up")
	if err := flags.Parse(args); err != nil {
		return f, false
	}
	f = updateFlags{wanted: *wanted, check: *check, back: *back, force: *force, unsigned: *unsigned, exchange: *exchange,
		workers: *workers, limit: *limit, pidFiles: flags.Args()}
	flags.Visit(func(g *flag.Flag) { f.limited = f.limited || g.Name == "limit" })
	if !f.fit() {
		fmt.Fprintln(stderr, "partition: usage: "+updateUsage)
		return f, false
	}
	if f.wanted != "" {
		v, err := update.ParseVersion(f.wanted)
		if err != nil {
			fmt.Fprintf(stderr, "partition: --version: %v\n", err)
			return f, false
		}
		f.wanted = v
	}
	return f, true
}

// fit reports whether the flags go together.
func (f updateFlags) fit() bool {
	switch {
	case f.exchange != (len(f.pidFiles) != 0),
		slices.ContainsFunc(f.pidFiles, func(a string) bool { return strings.HasPrefix(a, "-") }),
		f.limited && (!f.exchange || f.limit <= 0),
		f.exchange && (f.check || f.back),
		f.back && (f.wanted != "" || f.check || f.force || f.unsigned),
		// The version is the one all machines get, and one pid file that of the
		// dispatcher: the workers are asked by it.
		f.workers && (f.wanted == "" || len(f.pidFiles) != 1):
		return false
	}
	return true
}
