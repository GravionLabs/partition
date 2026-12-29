package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/update"
)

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
	f, ok := parseUpdateFlags(args, stderr)
	if !ok {
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	web, err := openWebUpdate(ctx, f, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	if web != nil {
		stdout, stderr = web.out, web.out
	}
	unlock, err := lockInstallation(ctx, f, web)
	// Until the end is recorded: without the lock and the end the dispatcher
	// takes the update for one that ended without a word.
	defer unlock()
	var start *update.Start
	if err == nil {
		start, err = runUpdate(ctx, f, web, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	// Before this process is another one, or none.
	web.end(ctx, start, err)
	if err != nil {
		return 1
	}
	if start == nil {
		return 0
	}
	// This process becomes the one that did not come up, in this terminal.
	stop()
	if err := start.Exec(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	return 1
}

// lockInstallation keeps other updates of this binary away until unlock is
// called; it is never nil.
func lockInstallation(ctx context.Context, f updateFlags, web *webUpdate) (unlock func(), err error) {
	none := func() {}
	if f.check {
		return none, nil
	}
	path, err := executable()
	if err != nil {
		return none, fmt.Errorf("cannot find this binary: %w", err)
	}
	unlock, err = update.Lock(ctx, path)
	switch {
	case err == nil:
		return unlock, nil
	case web == nil && !errors.Is(err, update.ErrRunning):
		// Where there are no such locks, a person knows what else runs.
		return none, nil
	}
	return none, fmt.Errorf("%w; nothing is changed", err)
}

// runUpdate does what the flags say. A Start is a process this one is to
// become. web is nil for a person at a shell.
func runUpdate(ctx context.Context, f updateFlags, web *webUpdate, stdout io.Writer) (*update.Start, error) {
	path, err := executable()
	if err != nil {
		return nil, fmt.Errorf("cannot find this binary: %w", err)
	}
	updater := &update.Updater{Path: path, Installed: version, Releases: releasesURL, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Signature: signature, Unsigned: f.unsigned}
	if f.back {
		return nil, goBack(ctx, updater, stdout)
	}
	// First, so that it is said also when nothing else can be read.
	sayWithdrawn(ctx, updater, stdout)
	release, err := updater.Find(ctx, f.wanted)
	if err != nil {
		return nil, err
	}
	if f.check {
		sayFound(f, release, stdout)
		return nil, nil
	}
	if err := refuseRelease(f, release); err != nil {
		return nil, err
	}
	var workers *workersUpdate
	if f.workers {
		if workers, err = openWorkersUpdate(ctx, release.Version); err != nil {
			return nil, err
		}
		defer workers.pool.Close()
	}
	limit := f.limit
	if short, err := time.ParseDuration(followLimit); web != nil && err == nil {
		limit = short
	}
	rollout := &update.Rollout{Updater: updater, Target: release.Version, Limit: limit, Out: stdout, Unattended: web != nil}
	if f.exchange {
		// Before anything is changed.
		if err = rollout.Find(ctx, f.pidFiles); err != nil {
			return nil, err
		}
	}
	if release.Version == version && !f.exchange {
		fmt.Fprintf(stdout, "partition %s is installed already; nothing is changed.\n", version)
		return nil, nil
	}
	if release.Version != version {
		if err := install(ctx, f, updater, release, stdout); err != nil {
			return nil, err
		}
	}
	if !f.exchange {
		return nil, nil
	}
	start, err := rollout.Run(ctx)
	if err != nil || start != nil || workers == nil {
		return start, err
	}
	return nil, workers.request(ctx, release.Version, web, stdout)
}

// sayFound answers --check.
func sayFound(f updateFlags, release update.Release, stdout io.Writer) {
	there := "latest release"
	if f.wanted != "" {
		there = "release asked for"
	}
	fmt.Fprintf(stdout, "installed: %s\n%s: %s\n", version, there, release.Version)
	if release.Withdrawn && release.Version != version {
		fmt.Fprintf(stdout, "%s is withdrawn: %s\n", release.Version, reasonOf(release))
	}
}

// refuseRelease refuses a release that is not to be installed, also with
// --restart: the processes would go on as that version.
func refuseRelease(f updateFlags, release update.Release) error {
	if release.Withdrawn {
		return fmt.Errorf("release v%s is withdrawn, so nothing is changed: %s", release.Version, reasonOf(release))
	}
	if installed, err := update.ParseVersion(version); err == nil && f.wanted == "" && update.Compare(release.Version, installed) < 0 {
		return fmt.Errorf("the latest release %s is older than the installed %s, so nothing is changed; "+
			"partition update --back puts the version before back, partition update --version %s installs that one",
			release.Version, version, release.Version)
	}
	return nil
}

// install puts the release in the place of the binary of the updater.
func install(ctx context.Context, f updateFlags, updater *update.Updater, release update.Release, stdout io.Writer) error {
	path, err := updater.Install(ctx, release, f.force)
	if err != nil {
		return err
	}
	hint := restartHint
	if f.exchange {
		hint = ""
	}
	fmt.Fprintf(stdout, "partition %s is installed in %s; %s is kept as %s.previous (partition update --back puts it back).\n%s",
		release.Version, path, version, path, hint)
	// The file of this process has another name now.
	updater.Path = path
	return nil
}

// goBack puts the version before back, unless the database of the environment
// is one it cannot run on. It checks no signature and needs no network.
func goBack(ctx context.Context, updater *update.Updater, stdout io.Writer) error {
	checked := os.Getenv(envDatabaseURL) != ""
	if checked {
		unknown, err := updater.Unrunnable(ctx)
		if err != nil {
			return fmt.Errorf("%w; nothing is changed. A version without db pending does not check the schema: after a "+
				"migration, restore what %s wrote before it. Without %s it goes back unchecked", err, backupName(), envDatabaseURL)
		}
		if len(unknown) != 0 {
			return fmt.Errorf("the version before cannot run on the database, which has the migrations %s, so nothing is changed. "+
				"The backup is what %s wrote before them.\nTo go back: 1. stop the dispatcher and the workers; 2. restore that "+
				"backup with pg_restore (docs/updating.md, \"The way back\"); 3. partition update --back; 4. start the dispatcher, "+
				"then the workers", strings.Join(unknown, ", "), backupName())
		}
	}
	path, now, err := updater.Back(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "partition %s is back in %s; the one it replaced is kept as %s.previous.\n%s", now, path, path, restartHint)
	if !checked {
		fmt.Fprintf(stdout, "No database was checked, as %s is not set; a dispatcher refuses one it cannot run on.\n", envDatabaseURL)
	}
	return nil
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
