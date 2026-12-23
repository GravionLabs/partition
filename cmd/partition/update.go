package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/GravionLabs/partition/internal/update"
)

const updateUsage = "partition update [--version <v>] [--check] [--force] | partition update --back"

// The tests point these at a server and a binary of their own.
var (
	releasesURL = update.DefaultReleases
	executable  = os.Executable
)

const restartHint = `Running partition processes still have the old version; nothing is restarted.
Stop each partition worker and partition dispatch of this machine with Ctrl-C and
start it again with the same command. Where the dispatcher runs, run
partition db migrate before you start it.
`

// updateCommand installs a release in the place of this binary, or puts the one
// before back.
func updateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	wanted := flags.String("version", "", "install this release, also a pre-release, not the latest one")
	check := flags.Bool("check", false, "only say what is installed and what is there")
	back := flags.Bool("back", false, "exchange this binary and the one before")
	force := flags.Bool("force", false, "replace a build of its own without a version")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || (*back && (*wanted != "" || *check || *force)) {
		fmt.Fprintln(stderr, "partition: usage: "+updateUsage)
		return 2
	}
	if *wanted != "" {
		v, err := update.ParseVersion(*wanted)
		if err != nil {
			fmt.Fprintf(stderr, "partition: --version: %v\n", err)
			return 2
		}
		*wanted = v
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	path, err := executable()
	if err != nil {
		return fail(fmt.Errorf("cannot find this binary: %w", err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	updater := &update.Updater{Path: path, Installed: version, Releases: releasesURL, OS: runtime.GOOS, Arch: runtime.GOARCH}

	if *back {
		path, now, err := updater.Back(ctx)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "partition %s is back in %s; the one it replaced is kept as %s.previous.\n%s", now, path, path, restartHint)
		return 0
	}
	release, err := updater.Find(ctx, *wanted)
	if err != nil {
		return fail(err)
	}
	if *check {
		there := "latest release"
		if *wanted != "" {
			there = "release asked for"
		}
		fmt.Fprintf(stdout, "installed: %s\n%s: %s\n", version, there, release.Version)
		return 0
	}
	if release.Version == version {
		fmt.Fprintf(stdout, "partition %s is installed already; nothing is changed.\n", version)
		return 0
	}
	path, err = updater.Install(ctx, release, *force)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "partition %s is installed in %s; %s is kept as %s.previous (partition update --back puts it back).\n%s",
		release.Version, path, version, path, restartHint)
	return 0
}
