package main

// How a dispatcher starts the update of its own installation for a person in
// the web app. It checks nothing of the release here and decides nothing about
// the way back: internal/dispatcher checks the version, and the process it
// starts is partition update (updateweb.go), which outlives the dispatcher.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/update"
)

const (
	// beginLimit is how long the process may take until it holds the
	// installation.
	beginLimit = 10 * time.Second
	beginPause = 20 * time.Millisecond
)

// installation is what a dispatcher with a pid file updates.
type installation struct {
	// path is the binary it was started from.
	path, pidFile string
	service       restart.Service
}

// newSelfUpdate returns how the dispatcher updates itself, nil without the web
// app and without update.auto.
func newSelfUpdate(flags *dispatchFlags, files *dispatchFiles, demoed bool, exchange *dispatcherExchange) *dispatcher.SelfUpdate {
	if files.web == nil && !autoUpdateAllowed(files.settings) {
		return nil
	}
	service, err := restart.OwnService()
	in := installation{path: exchange.path, pidFile: flags.pidFile, service: service}
	u := &dispatcher.SelfUpdate{
		Allowed: webUpdateAllowed(files.settings), Auto: autoUpdateAllowed(files.settings),
		Versions: func(ctx context.Context) (string, string, error) { return update.Versions(ctx, in.path) },
		Command:  in.command, Exchanging: exchange.asked.Load,
		Running: func() (bool, error) {
			if in.path == "" {
				return false, nil
			}
			return update.Locked(in.path)
		},
		Start: in.start,
	}
	switch {
	case demoed:
		u.Unsafe = "this dispatcher shows the demo"
	case err != nil:
		u.Unsafe = err.Error()
	default:
		u.Unsafe = in.unsafe(os.Getenv, os.Getpid(), os.Getppid(), runtime.GOOS, exec.LookPath)
	}
	return u
}

func autoUpdateAllowed(settings *config.File) bool {
	return settings.Update != nil && settings.Update.Auto
}

func webUpdateAllowed(settings *config.File) bool {
	return settings.Update != nil && settings.Update.Web
}

// unsafe says why this process cannot be exchanged and put back without a
// person, empty when it can.
func (in installation) unsafe(getenv func(string) string, pid, parent int, goos string, look func(string) (string, error)) string {
	const unnamed = "the dispatcher was started by %s, but " + restart.EnvService + " does not name its service, " +
		"so the way back would start a second dispatcher beside it"
	switch {
	case in.pidFile == "":
		return "the dispatcher was started without --pid-file, so it cannot be exchanged"
	case pid == 1:
		return "the dispatcher runs in a container, whose image is what is updated"
	case in.service.Manager == restart.Systemd:
		if _, err := look("systemd-run"); err != nil {
			return "systemd-run is not on the PATH of the dispatcher, and without it systemd ends the update together with the dispatcher"
		}
	case in.service.Manager == restart.Launchd:
	// systemd names the process it started itself, and launchd is its parent;
	// a shell of a terminal hands both variables on, but to another process.
	case getenv("SYSTEMD_EXEC_PID") == strconv.Itoa(pid):
		return fmt.Sprintf(unnamed, "systemd")
	case goos == "darwin" && parent == 1 && launchdLabel(getenv("XPC_SERVICE_NAME")):
		return fmt.Sprintf(unnamed, "launchd")
	}
	return ""
}

// launchdLabel reports whether the variable of launchd names a job, not an
// application or nothing.
func launchdLabel(name string) bool {
	return name != "" && name != "0" && !strings.HasPrefix(name, "application.")
}

// command is what a person runs on server instead.
func (in installation) command(version string) string {
	if in.pidFile == "" {
		// Without a pid file nothing can be exchanged: the restart is by hand.
		return "partition update --version " + version
	}
	return "partition update --version " + version + " --workers --restart " + shellWord(in.pidFile)
}

// shellWord quotes a word for a shell when it has to be.
func shellWord(word string) string {
	if strings.Trim(word, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-") == "" {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// start starts partition update for the version, as a process that goes on when
// this one ends, and returns once it holds the installation. id is that of the
// update.
func (in installation) start(ctx context.Context, wanted string, id int64) error {
	installed, _, err := update.Versions(ctx, in.path)
	if err != nil {
		return err
	}
	if installed != version {
		return fmt.Errorf("partition %s is installed in the place of this dispatcher, which is partition %s: exchange it first with "+
			"partition restart --pid-file %s", installed, version, shellWord(in.pidFile))
	}
	args := update.Outside(in.service, in.path, "update", "--version", wanted, "--workers", "--restart", in.pidFile)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), envUpdateStarted+"="+strconv.FormatInt(id, 10))
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	// Neither a signal of the terminal nor its end reaches it, and nor does the
	// end of a job of launchd.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	return in.begun(cmd.Process.Pid, ended)
}

// begun waits until the process of the update holds the installation.
func (in installation) begun(pid int, ended <-chan error) error {
	limit := time.After(beginLimit)
	for {
		if running, err := update.Locked(in.path); err != nil || running {
			return err
		}
		select {
		case err := <-ended:
			return fmt.Errorf("the process of the update ended at once (%v); the log says why", err)
		case <-limit:
			err := errors.New("the process of the update did not begin in time and was stopped")
			return errors.Join(err, syscall.Kill(-pid, syscall.SIGKILL))
		case <-time.After(beginPause):
		}
	}
}
