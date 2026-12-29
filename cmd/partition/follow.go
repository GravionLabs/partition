package main

// How a worker follows the version the dispatcher asks for (docs/worker.md).
// internal/update decides, installs and checks; here the worker starts the
// process that watches its exchange. That one outlives the worker, and is of
// the version before: it puts that version back when the new one does not come
// up.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
	"github.com/GravionLabs/partition/internal/update"
	"github.com/GravionLabs/partition/internal/worker"
)

const (
	// triedSuffix names the file of the versions tried before, beside
	// worker.yaml: a service loses the directory of its pid file at a stop.
	triedSuffix = ".tried"
	// watchGrace is how long the watching process has to end when the worker
	// stops.
	watchGrace = 10 * time.Second
)

// followLimit is how long a version may take to come up when no person waits at
// a shell, of a worker or for the web app, a Go duration. The
// tests link a shorter one into a binary; empty, it is update.DefaultLimit.
var followLimit string

// signatureGuard checks the installed binary against the signature of its
// release each time before it runs, from the install by a worker to the end of
// its exchange. An exchange a person asks for is not checked.
type signatureGuard struct {
	mu          sync.Mutex
	attestation []byte
	// asked says that the worker began the exchange.
	asked bool
}

func (g *signatureGuard) begin(attestation []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.attestation, g.asked = attestation, false
}

func (g *signatureGuard) end() { g.begin(nil) }

// endUnasked ends it when no exchange began that still needs it.
func (g *signatureGuard) endUnasked() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.asked {
		g.attestation = nil
	}
}

func (g *signatureGuard) check(path string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.attestation == nil {
		return nil
	}
	g.asked = true
	if err := signature.CheckFile(path, g.attestation); err != nil {
		return fmt.Errorf("the signature of %s does not hold: %w", path, err)
	}
	return nil
}

// follower brings a worker to the version the dispatcher asks for.
type follower struct {
	*workerExchange
	allowed bool
	tried   update.Tried
	service restart.Service
}

func (x *workerExchange) follow(allowed bool) (worker.Follow, error) {
	config, err := filepath.Abs(x.config)
	if err != nil {
		return worker.Follow{}, err
	}
	service, err := restart.OwnService()
	if err != nil {
		return worker.Follow{}, err
	}
	f := &follower{workerExchange: x, allowed: allowed, tried: update.Tried(config + triedSuffix), service: service}
	return worker.Follow{Last: f.last, Try: f.try}, nil
}

// last returns the version tried last when it is newer than this one. While
// the process that put this version back still runs, it waits for its reason.
func (f *follower) last(ctx context.Context) (string, string) {
	for deadline := time.Now().Add(update.DefaultLimit + time.Minute); ; {
		attempts, err := f.tried.Read()
		if err != nil {
			f.logger.Warn("not known which versions were tried before", "error", err)
		}
		if len(attempts) == 0 {
			return "", ""
		}
		a := attempts[len(attempts)-1]
		if a.Version == version && a.PID > 1 {
			// It was started by this process before the exec, so its end is
			// taken here.
			if p, err := os.FindProcess(a.PID); err == nil {
				go func() { _, _ = p.Wait() }()
			}
		}
		own, err := update.ParseVersion(version)
		if err != nil || update.Compare(a.Version, own) <= 0 {
			return "", ""
		}
		if !a.Open() || time.Now().After(deadline) {
			return a.Version, a.Why()
		}
		select {
		case <-ctx.Done():
			return "", ""
		case <-time.After(time.Second):
		}
	}
}

// try is worker.Follow.Try.
func (f *follower) try(ctx context.Context, wanted string) error {
	updater := &update.Updater{Path: f.path, Installed: version, Releases: releasesURL, OS: runtime.GOOS, Arch: runtime.GOARCH, Signature: signature}
	next := update.Wanted{Version: wanted, Own: version, Allowed: f.allowed}
	before := ""
	if f.allowed {
		path, err := filepath.EvalSymlinks(f.path)
		if err != nil {
			return err
		}
		updater.Path = path
		if next.Installed, before, err = update.Versions(ctx, path); err != nil {
			return err
		}
		attempts, err := f.tried.Read()
		if err != nil {
			return err
		}
		next.Tried = map[string]string{}
		for _, a := range attempts {
			next.Tried[a.Version] = a.Why()
		}
	}
	step, why := next.Next()
	if step == update.StepLook {
		release, err := updater.Find(ctx, wanted)
		if err != nil {
			return err
		}
		next.Release = &release
		step, why = next.Next()
	}
	switch {
	case step == update.StepNone && why == "":
		return nil
	case step == update.StepNone:
		return errors.New(why)
	case step == update.StepExchange && before != version:
		return fmt.Errorf("partition %s is installed already, but partition %s is not kept beside it, so there is no way back", wanted, version)
	}
	return f.bring(ctx, updater, *next.Release, step == update.StepInstall)
}

// bring installs the release when it has to, and has the worker exchanged for
// it. It returns when the worker goes on as it is, with the binary before back
// in its place.
func (f *follower) bring(ctx context.Context, updater *update.Updater, release update.Release, install bool) error {
	attestation, err := updater.Attestation(ctx, release)
	if err != nil {
		return err
	}
	// Also when this worker is told to stop.
	after := context.WithoutCancel(ctx)
	undo := func(err error) error {
		if !install {
			return err
		}
		if _, _, backErr := updater.Back(after); backErr != nil {
			return fmt.Errorf("%w; partition %s is not put back: %w", err, version, backErr)
		}
		return err
	}
	if install {
		f.logger.Info("installing the version the dispatcher asks for", "version", release.Version)
		if _, err := updater.Install(ctx, release, false); err != nil {
			return err
		}
	}
	if err := signature.CheckFile(updater.Path, attestation); err != nil {
		return undo(fmt.Errorf("the signature of the installed partition %s does not hold: %w", release.Version, err))
	}
	if err := f.tried.Put(update.Attempt{Version: release.Version}); err != nil {
		return undo(err)
	}
	f.guard.begin(attestation)
	// It ends with this worker only when the worker is stopped, not when it is
	// exchanged.
	watch := f.watcher(ctx, updater.Path, release.Version)
	if err := watch.Start(); err != nil {
		f.guard.end()
		return undo(errors.Join(fmt.Errorf("the process that watches the exchange does not start: %w", err), f.tried.Forget(release.Version)))
	}
	ended := watch.Wait()
	// This process was not replaced. The watching one puts the version before
	// back, unless it was stopped or could not.
	f.guard.endUnasked()
	if installed, kept, err := update.Versions(after, updater.Path); install && installed != version && (kept == version || err != nil) {
		if _, _, err := updater.Back(after); err != nil {
			f.logger.Error("the version before is not put back", "error", err)
		}
	}
	return f.result(ctx, release.Version, ended)
}

// result is why the worker is not the version, as the watching process wrote
// it down.
func (f *follower) result(ctx context.Context, wanted string, ended error) error {
	attempts, err := f.tried.Read()
	if err != nil {
		return err
	}
	reason := ""
	for _, a := range attempts {
		if a.Version == wanted {
			reason = a.Reason
		}
	}
	switch {
	case reason != "":
		return errors.New(reason)
	case ctx.Err() != nil:
		// Stopped before it left this version: the next start may try again.
		return errors.Join(ctx.Err(), f.tried.Forget(wanted))
	}
	err = fmt.Errorf("the process that watches the exchange for partition %s ended without a result (%v)", wanted, ended)
	return errors.Join(err, f.tried.Put(update.Attempt{Version: wanted, Reason: err.Error()}))
}

// watcher is the command of the process that has this worker exchanged for the
// binary at path and watches it. It is the version before, kept beside it.
func (f *follower) watcher(ctx context.Context, path, wanted string) *exec.Cmd {
	args := update.Outside(f.service, path+".previous", "worker", "exchange", path, wanted, f.pidFile, string(f.tried))
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	// A signal of the terminal, and the end of a job of launchd, do not reach it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = watchGrace
	return cmd
}

// watchCommand is partition worker exchange, which only a worker starts: it has
// the worker of a pid file go on as the installed binary, and puts the version
// before back when that does not come up. Its arguments are the binary, its
// version, the pid file and the file of the versions tried before.
func watchCommand(args []string, stderr io.Writer) int {
	if len(args) != 4 {
		fmt.Fprintln(stderr, "partition: worker exchange is started by a worker only; a person uses partition update --restart")
		return 2
	}
	binary, wanted, pidFile, triedFile := args[0], args[1], args[2], args[3]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tried := update.Tried(triedFile)
	if err := tried.Put(update.Attempt{Version: wanted, PID: os.Getpid()}); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	limit, _ := time.ParseDuration(followLimit) // zero is the default
	rollout := &update.Rollout{Updater: &update.Updater{Path: binary}, Target: wanted, Limit: limit, Out: stderr, Unattended: true}
	var start *update.Start
	err := rollout.Find(ctx, []string{pidFile})
	if err == nil {
		start, err = rollout.Run(ctx)
		if s, stateErr := restart.ReadState(pidFile); err != nil && stateErr == nil && s.Phase == restart.PhaseRefused {
			err = fmt.Errorf("partition %s was refused by the worker: %s; %w", wanted, s.Why, err)
		}
	}
	switch {
	case start != nil:
		err = fmt.Errorf("partition %s did not come up; partition %s was put back and started again", wanted, version)
	case err == nil:
		return 0
	case ctx.Err() != nil:
		// The worker was stopped and clears up.
		return 1
	}
	fmt.Fprintf(stderr, "partition: %v\n", err)
	if err := tried.Put(update.Attempt{Version: wanted, Reason: err.Error()}); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	if start == nil {
		return 1
	}
	// This process becomes the worker that did not come up.
	stop()
	if err := start.Exec(); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
	}
	return 1
}
