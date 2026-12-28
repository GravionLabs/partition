package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/update"
)

const updateUsage = "partition update [--version <v>] [--check] [--force] [--allow-unsigned] | partition update [--version <v>] [--force] [--allow-unsigned] [--limit <duration>] --restart <pid file>... | partition update --back"

// The tests point these at a server and a binary of their own, the URL also at
// the build of a binary. Empty, it is update.DefaultReleases.
var (
	releasesURL string
	executable  = os.Executable
	// signature is the check of releases; the tests trust keys of their own.
	signature update.Signature
)

const restartHint = `Running partition processes still have the old version; nothing is restarted.
Stop each partition worker and partition dispatch of this machine with Ctrl-C and
start it again with the same command. Where the dispatcher runs, run
partition db migrate before you start it.
`

// backupName names backup.command, with its text when partition.yaml of this
// directory has it.
func backupName() string {
	const name = "backup.command of partition.yaml"
	settings, err := config.LoadMoved("partition.yaml", flow.Builtin())
	if err != nil || settings.Backup == nil {
		return name
	}
	return name + " (" + settings.Backup.Command + ")"
}

// updateCommand installs a release in the place of this binary, or puts the one
// before back.
func updateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	wanted := flags.String("version", "", "install this release, also a pre-release, not the latest one")
	check := flags.Bool("check", false, "only say what is installed and what is there")
	back := flags.Bool("back", false, "exchange this binary and the one before")
	force := flags.Bool("force", false, "replace a build of its own without a version")
	unsigned := flags.Bool("allow-unsigned", false, "install a release from before the first signed one, without a check of who built it")
	exchange := flags.Bool("restart", false, "then exchange the processes of the pid files that follow, in that order")
	limit := flags.Duration("limit", update.DefaultLimit, "with --restart, how long a process may take to come up")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	pidFiles := flags.Args()
	limited := false
	flags.Visit(func(f *flag.Flag) { limited = limited || f.Name == "limit" })
	misplaced := slices.ContainsFunc(pidFiles, func(a string) bool { return strings.HasPrefix(a, "-") })
	if *exchange != (len(pidFiles) != 0) || misplaced || (limited && (!*exchange || *limit <= 0)) ||
		(*exchange && (*check || *back)) || (*back && (*wanted != "" || *check || *force || *unsigned)) {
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
	updater := &update.Updater{Path: path, Installed: version, Releases: releasesURL, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Signature: signature, Unsigned: *unsigned}

	if *back {
		return goBack(ctx, updater, stdout, fail)
	}
	// First, so that it is said also when nothing else can be read.
	sayWithdrawn(ctx, updater, stdout)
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
		if release.Withdrawn && release.Version != version {
			fmt.Fprintf(stdout, "%s is withdrawn: %s\n", release.Version, reasonOf(release))
		}
		return 0
	}
	// Both also with --restart: the processes would go on as that version.
	if release.Withdrawn {
		return fail(fmt.Errorf("release v%s is withdrawn, so nothing is changed: %s", release.Version, reasonOf(release)))
	}
	if installed, err := update.ParseVersion(version); err == nil && *wanted == "" && update.Compare(release.Version, installed) < 0 {
		return fail(fmt.Errorf("the latest release %s is older than the installed %s, so nothing is changed; "+
			"partition update --back puts the version before back, partition update --version %s installs that one",
			release.Version, version, release.Version))
	}
	rollout := &update.Rollout{Updater: updater, Target: release.Version, Limit: *limit, Out: stdout}
	if *exchange {
		// Before anything is changed.
		if err = rollout.Find(ctx, pidFiles); err != nil {
			return fail(err)
		}
	}
	if release.Version == version && !*exchange {
		fmt.Fprintf(stdout, "partition %s is installed already; nothing is changed.\n", version)
		return 0
	}
	if release.Version != version {
		path, err = updater.Install(ctx, release, *force)
		if err != nil {
			return fail(err)
		}
		hint := restartHint
		if *exchange {
			hint = ""
		}
		fmt.Fprintf(stdout, "partition %s is installed in %s; %s is kept as %s.previous (partition update --back puts it back).\n%s",
			release.Version, path, version, path, hint)
		// The file of this process has another name now.
		updater.Path = path
	}
	if !*exchange {
		return 0
	}
	start, err := rollout.Run(ctx)
	if err != nil {
		return fail(err)
	}
	if start == nil {
		return 0
	}
	// This process becomes the one that did not come up, in this terminal.
	stop()
	if err := start.Exec(); err != nil {
		return fail(err)
	}
	return 1
}

// goBack puts the version before back, unless the database of the environment
// is one it cannot run on. It checks no signature and needs no network.
func goBack(ctx context.Context, updater *update.Updater, stdout io.Writer, fail func(error) int) int {
	checked := os.Getenv(envDatabaseURL) != ""
	if checked {
		unknown, err := updater.Unrunnable(ctx)
		if err != nil {
			return fail(fmt.Errorf("%w; nothing is changed. A version without db pending does not check the schema: after a "+
				"migration, restore what %s wrote before it. Without %s it goes back unchecked", err, backupName(), envDatabaseURL))
		}
		if len(unknown) != 0 {
			return fail(fmt.Errorf("the version before cannot run on the database, which has the migrations %s, so nothing is changed. "+
				"The backup is what %s wrote before them.\nTo go back: 1. stop the dispatcher and the workers; 2. restore that "+
				"backup with pg_restore (docs/updating.md, \"The way back\"); 3. partition update --back; 4. start the dispatcher, "+
				"then the workers", strings.Join(unknown, ", "), backupName()))
		}
	}
	path, now, err := updater.Back(ctx)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "partition %s is back in %s; the one it replaced is kept as %s.previous.\n%s", now, path, path, restartHint)
	if !checked {
		fmt.Fprintf(stdout, "No database was checked, as %s is not set; a dispatcher refuses one it cannot run on.\n", envDatabaseURL)
	}
	return 0
}

// reasonOf is the reason of a withdrawn release, safe to print.
func reasonOf(release update.Release) string {
	if strings.TrimSpace(release.Reason) == "" {
		return "no reason is given"
	}
	return visible(release.Reason)
}

// sayWithdrawn says when the installed version is withdrawn, or that this
// cannot be read. A build of its own has no release.
func sayWithdrawn(ctx context.Context, updater *update.Updater, stdout io.Writer) {
	installed, err := update.ParseVersion(updater.Installed)
	if err != nil {
		return
	}
	release, err := updater.Find(ctx, installed)
	if err != nil {
		fmt.Fprintf(stdout, "Whether the installed %s is withdrawn cannot be read: %v\n", installed, err)
		return
	}
	if release.Withdrawn {
		fmt.Fprintf(stdout, "The installed %s is withdrawn: %s\n", installed, reasonOf(release))
	}
}
