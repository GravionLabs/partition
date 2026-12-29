package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// DefaultLimit is how long a process may take to come up once it left the old
// version. A dispatcher backs up for up to 60 s and migrates for up to 75 s in
// that time.
const DefaultLimit = 3 * time.Minute

const (
	pollPause = 100 * time.Millisecond
	// termGrace is how long a process that did not come up has to end.
	termGrace = 10 * time.Second
	// stopLimit is how long a manager may take to stop a service: it waits
	// longer than the grace of a worker before it kills.
	stopLimit = 15 * time.Minute
	// startLimit is that of the command that starts one.
	startLimit = time.Minute
)

// Rollout exchanges running processes for the installed version, one after the
// other. Call Find before the install and Run after it.
type Rollout struct {
	// Updater names the binary; it puts the version before back.
	Updater *Updater
	// Target is the version the processes are to have.
	Target string
	// Limit is DefaultLimit when zero. Waiting for the sessions of a worker
	// does not count.
	Limit time.Duration
	Out   io.Writer
	// Manager is SystemManager when nil.
	Manager Manager
	// Unattended says that no person started this and that it has no terminal
	// of its own: what it says is read in the log of the worker.
	Unattended bool

	processes []*process
	// migrated is the state of a process whose exchange changed the database.
	migrated *restart.State
}

type process struct {
	pidFile string
	pid     int
	// before is the version it had.
	before string
	// state is what it said last, the zero value for a version that says
	// nothing.
	state restart.State
	env   []string
	// service is the zero value for a process started by hand. Its manager
	// may start it again at any time, with another pid.
	service restart.Service
}

func (p *process) byHand() bool { return p.service == restart.Service{} }

// owner returns what the pid file of p names, and whether that is a process of
// p: the one found, or, for a service, whichever runs.
func (p *process) owner() (restart.Owner, bool) {
	o, err := restart.Read(p.pidFile)
	if err != nil {
		return o, false
	}
	if p.byHand() {
		return o, o.PID == p.pid
	}
	return o, restart.Running(o.PID)
}

// Start is a process to start again on the version that was put back.
type Start struct {
	path, dir string
	args, env []string
}

// Exec replaces this process with the one to start, so that it runs in this
// terminal. It returns only when it did not.
func (s *Start) Exec() error {
	if err := os.Chdir(s.dir); err != nil {
		return fmt.Errorf("starting %s: %w", s.path, err)
	}
	if err := syscall.Exec(s.path, s.args, s.env); err != nil {
		return fmt.Errorf("starting %s: %w", s.path, err)
	}
	return nil
}

// Find looks up the processes of the pid files. Each has to run, from the
// binary of the Updater: nothing is started that did not run before.
func (r *Rollout) Find(ctx context.Context, pidFiles []string) error {
	path, err := resolve(r.Updater.Path)
	if err != nil {
		return err
	}
	for _, file := range pidFiles {
		owner, err := restart.Find(ctx, file)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(r.processes, func(p *process) bool { return p.pid == owner.PID }) {
			return fmt.Errorf("process %d is named twice", owner.PID)
		}
		p := &process{pidFile: file, pid: owner.PID, before: owner.Version}
		if s, err := restart.ReadState(file); err == nil && s.PID == owner.PID {
			p.state = s
			if started, err := resolve(s.Path); err != nil || started != path {
				return fmt.Errorf("process %d of %s runs %s, not %s, which this command replaces", owner.PID, file, s.Path, path)
			}
			if p.service, err = restart.ParseService(s.Service); err != nil {
				return fmt.Errorf("process %d of %s: %w", owner.PID, file, err)
			}
		}
		r.processes = append(r.processes, p)
	}
	return nil
}

func (r *Rollout) say(format string, args ...any) { fmt.Fprintf(r.Out, format+"\n", args...) }

// outcome is how the exchange of one process ended.
type outcome int

const (
	up outcome = iota
	refused
	// failed is a process that left the old version and did not come up.
	failed
	interrupted
	// unknown is a process that ended and did not say how far it was.
	unknown
)

// Run exchanges the processes in their order. A Start is returned when the
// version before was put back and a process is to be started on it.
func (r *Rollout) Run(ctx context.Context) (*Start, error) {
	// A service may have been started again since Find.
	for _, p := range r.processes {
		if owner, ok := p.owner(); ok {
			p.pid = owner.PID
		}
	}
	// Before any is asked: one that migrated can come after the one that fails.
	r.recall()
	for _, p := range r.processes {
		if owner, ok := p.owner(); ok && owner.Version == r.Target {
			p.pid = owner.PID
			r.say("%s: process %d has partition %s already.", p.pidFile, p.pid, r.Target)
			continue
		}
		p.env = environment(p.pid)
		// What it said before is no answer to this request.
		asked := p.state.At
		owner, err := restart.Request(ctx, p.pidFile)
		_, running := p.owner()
		switch {
		case err == nil:
			if !p.byHand() {
				p.pid = owner.PID
			}
			r.say("%s: asked process %d to go on as partition %s.", p.pidFile, p.pid, r.Target)
		case !p.byHand() && !running:
			// Its manager starts the installed binary.
			r.say("%s: process %d ended; %s starts %s again.", p.pidFile, p.pid, p.service.Manager, p.service.Name)
		default:
			r.summary()
			return nil, err
		}
		switch r.wait(ctx, p, asked) {
		case up:
			r.say("%s: process %d has partition %s.", p.pidFile, p.pid, r.Target)
		case interrupted:
			r.summary()
			return nil, fmt.Errorf("interrupted; the sessions go on, partition %s stays installed, and process %d still goes on as it "+
				"when it is ready. The same command again waits for it and goes on with the rest", r.Target, p.pid)
		case unknown:
			r.summary()
			return nil, fmt.Errorf("process %d of %s ended. It did not say that it left partition %s, so nothing is put back or "+
				"started; partition %s stays installed. partition update --back puts the one before back", p.pid, p.pidFile, p.before, r.Target)
		case refused:
			r.say("%s: process %d does not take partition %s: %s", p.pidFile, p.pid, r.Target, p.state.Why)
			err := r.putBack(ctx, p)
			r.summary()
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("the update is not complete: partition %s was refused; nothing after %s is exchanged", r.Target, p.pidFile)
		case failed:
			return r.fail(ctx, p)
		}
	}
	r.say("All processes have partition %s.", r.Target)
	return nil, nil
}

// recall sets migrated from what the processes said before this call, which
// may follow one that was interrupted. It counts for a process that has the
// target version or is on its way to it: one that runs keeps the migrations of
// an earlier update too.
func (r *Rollout) recall() {
	for _, p := range r.processes {
		s, err := restart.ReadState(p.pidFile)
		if err != nil || s.PID != p.pid || len(s.Migrations) == 0 || s.Phase == restart.PhaseMigrating {
			continue
		}
		owner, err := restart.Read(p.pidFile)
		if s.Phase == restart.PhaseExchanging || (err == nil && owner.PID == p.pid && owner.Version == r.Target) {
			r.migrated = &s
		}
	}
}

// wait follows the exchange of one process until it ends one way or another.
func (r *Rollout) wait(ctx context.Context, p *process, asked int64) outcome {
	limit := r.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	var left time.Time // when it left the old version
	said := ""
	for {
		// Before the files: what it wrote before it ended is then read.
		alive := restart.Running(p.pid)
		owner, ownerErr := restart.Read(p.pidFile)
		if s, err := restart.ReadState(p.pidFile); err == nil && s.At != asked {
			same := s.PID == p.pid
			if same {
				p.state = s
			}
			// While it migrates, a failed backup or migration can still
			// leave the database as it was. A service that was started again
			// says what the process before it migrated.
			if (same || (!p.byHand() && s.Service == p.service.String())) &&
				len(s.Migrations) != 0 && s.Phase != restart.PhaseMigrating {
				r.migrated = &s
			}
		}
		if ownerErr == nil && owner.Version == r.Target {
			switch {
			case p.byHand() && alive && owner.PID == p.pid:
				return up
			case !p.byHand() && restart.Running(owner.PID):
				p.pid = owner.PID
				return up
			}
		}
		fresh := p.state.At != asked
		now := ""
		switch p.state.Phase {
		case restart.PhaseRefused:
			if fresh {
				return refused
			}
		case restart.PhaseWaiting:
			now = "waiting for " + count(p.state.Sessions, "session") + " to end"
			if p.state.Sessions == 0 {
				now = "waiting for the check of the installed binary"
			}
			if p.state.NewWork != "" {
				now += "; partition " + p.state.NewWork + " takes new jobs meanwhile"
			}
		case restart.PhaseMigrating:
			now = "waiting for the backup and the migration"
		case restart.PhaseExchanging:
			now = "waiting for partition " + r.Target + " to come up"
		}
		if p.state.At == 0 {
			now = "waiting; this process says nothing about itself, its terminal does"
		}
		if !alive {
			if p.byHand() {
				switch p.state.Phase {
				case restart.PhaseExchanging, restart.PhaseMigrating:
					return failed
				}
				return unknown
			}
			now = "waiting for " + p.service.Manager + " to start " + p.service.Name + " again as partition " + r.Target
		}
		// A manager starts the installed binary, whatever the one that ended
		// said last.
		if !alive || p.state.Phase == restart.PhaseExchanging || p.state.Phase == restart.PhaseMigrating {
			if left.IsZero() {
				left = time.Now()
			}
			if time.Since(left) > limit {
				return failed
			}
		}
		if now != "" && now != said {
			said = now
			hint := " (Ctrl-C stops waiting, not the process)"
			if r.Unattended {
				hint = ""
			}
			r.say("%s: %s%s.", p.pidFile, now, hint)
		}
		select {
		case <-ctx.Done():
			return interrupted
		case <-time.After(pollPause):
		}
	}
}

// fail handles a process that did not come up: it puts the version before back
// and returns how to start the process on it.
func (r *Rollout) fail(ctx context.Context, p *process) (*Start, error) {
	r.say("%s: process %d did not come up as partition %s.", p.pidFile, p.pid, r.Target)
	// A dispatcher that stopped in a migration may have committed it.
	if p.state.Phase == restart.PhaseMigrating && r.migrated == nil {
		r.migrated = &p.state
	}
	if !p.byHand() {
		return nil, r.failService(ctx, p)
	}
	if r.migrated != nil && !r.runsOnSchema(p) {
		err := r.putBack(ctx, p)
		r.summary()
		return nil, err
	}
	if err := end(ctx, p.pid); err != nil {
		r.summary()
		return nil, err
	}
	if err := r.putBack(ctx, p); err != nil {
		r.summary()
		return nil, err
	}
	r.summary()
	path, err := resolve(r.Updater.Path)
	if err != nil {
		return nil, err
	}
	where := "in this terminal; stop it with Ctrl-C"
	if r.Unattended {
		where = "in the background of the terminal it had; stop it with kill " + strconv.Itoa(os.Getpid())
	}
	r.say("Starting %s again on partition %s, %s: %s", p.pidFile, p.before, where, strings.Join(p.state.Args, " "))
	return &Start{path: path, dir: p.state.Dir, args: p.state.Args, env: p.env}, nil
}

// failService handles a service that did not come up. Only its manager stops
// and starts it: a process that is only killed it would start again, and one
// started here would be a second one.
func (r *Rollout) failService(ctx context.Context, p *process) error {
	manager := r.Manager
	if manager == nil {
		manager = SystemManager{}
	}
	service := p.service
	stopStep, startStep := bySteps(service)
	blocked := r.migrated != nil && !r.runsOnSchema(p)
	r.say("%s: stopping %s through %s.", p.pidFile, service.Name, service.Manager)
	stopCtx, cancel := context.WithTimeout(ctx, stopLimit)
	defer cancel()
	err := manager.Stop(stopCtx, service)
	if err == nil {
		err = p.gone(stopCtx)
	}
	switch {
	case blocked:
		// Says the steps of the way back and changes nothing.
		back := r.putBack(ctx, p)
		r.summary()
		if err != nil {
			return fmt.Errorf("%w\n%s was not stopped: %v. Stop it by hand: %s. Start it in step 4 with: %s",
				back, service.Name, err, stopStep, startStep)
		}
		return fmt.Errorf("%w\n%s is stopped. Start it in step 4 with: %s", back, service.Name, startStep)
	case err != nil:
		r.summary()
		return fmt.Errorf("%s did not stop %s: %w\nNothing is put back or started; partition %s stays installed. "+
			"By hand: 1. %s; 2. partition update --back; 3. %s", service.Manager, service.Name, err, r.Target, stopStep, startStep)
	}
	// The service is down: a Ctrl-C must not leave it so.
	ctx2 := context.WithoutCancel(ctx)
	if err := r.putBack(ctx2, p); err != nil {
		r.summary()
		return fmt.Errorf("%w\n%s is stopped. Start it with: %s", err, service.Name, startStep)
	}
	startCtx, cancelStart := context.WithTimeout(ctx2, startLimit)
	defer cancelStart()
	if err := manager.Start(startCtx, service); err != nil {
		r.summary()
		return fmt.Errorf("partition %s is put back, but %s did not start %s: %w\nStart it by hand: %s",
			p.before, service.Manager, service.Name, err, startStep)
	}
	r.say("%s: %s started %s on partition %s.", p.pidFile, service.Manager, service.Name, p.before)
	r.await(ctx, p)
	r.summary()
	return fmt.Errorf("the update is not complete: partition %s did not come up; %s was started on partition %s",
		r.Target, service.Name, p.before)
}

// gone waits for the processes of a stopped service to end. One that goes on is
// not of the service that was stopped.
func (p *process) gone(ctx context.Context) error {
	for deadline := time.Now().Add(termGrace); ; {
		pid := p.pid
		if !restart.Running(pid) {
			owner, ok := p.owner()
			if !ok {
				return nil
			}
			pid = owner.PID
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("process %d still runs, so it is not of this service", pid)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollPause):
		}
	}
}

// await waits until the service that was started again is up, at most for the
// limit; summary says whether it is.
func (r *Rollout) await(ctx context.Context, p *process) {
	limit := r.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		if owner, ok := p.owner(); ok && owner.Version == p.before {
			p.pid = owner.PID
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pollPause):
		}
	}
}

// runsOnSchema reports whether the version p had runs on the database as the
// exchange migrated it.
func (r *Rollout) runsOnSchema(p *process) bool {
	return r.migrated.RunsOn != "" && r.migrated.RunsOn == p.before
}

// putBack puts the version p had back in the place of the installed one, unless
// a migration ran that it cannot run on: then it names the backup and the steps.
func (r *Rollout) putBack(ctx context.Context, p *process) error {
	if m := r.migrated; m != nil && !r.runsOnSchema(p) {
		wrote := "wrote: " + m.Backup
		if r.Unattended {
			// It is read in a log, and the command may hold a password.
			wrote = "wrote"
		}
		return fmt.Errorf("the database was migrated (%s), so partition %s is not put back. The backup is what backup.command of %s "+
			"%s\nTo go back: 1. stop the dispatcher and the workers; 2. restore that backup with pg_restore "+
			"(docs/updating.md, \"The way back\"); 3. partition update --back; 4. start the dispatcher, then the workers",
			strings.Join(m.Migrations, ", "), r.Target, m.Config, wrote)
	}
	path, err := resolve(r.Updater.Path)
	if err != nil {
		return err
	}
	kept, err := versionOf(ctx, path+previousSuffix)
	if err != nil || kept != p.before {
		return fmt.Errorf("partition %s of process %d is not kept beside %s, so nothing is put back", p.before, p.pid, path)
	}
	if _, _, err := r.Updater.Back(ctx); err != nil {
		return err
	}
	r.say("partition %s is back in %s.", p.before, path)
	if m := r.migrated; m != nil {
		r.say("The database stays migrated (%s): partition %s runs on it, so no backup is restored.",
			strings.Join(m.Migrations, ", "), p.before)
	}
	for _, q := range r.processes {
		if owner, ok := q.owner(); ok && q != p && owner.Version == r.Target {
			r.say("Process %d still runs partition %s; partition restart --pid-file %s has it go on as %s.", owner.PID, r.Target, q.pidFile, p.before)
		}
	}
	return nil
}

// summary says which process has which version.
func (r *Rollout) summary() {
	for _, p := range r.processes {
		owner, ok := p.owner()
		if !ok || !restart.Running(owner.PID) {
			r.say("  %s: process %d does not run; it had partition %s.", p.pidFile, p.pid, p.before)
			continue
		}
		r.say("  %s: process %d has partition %s.", p.pidFile, owner.PID, owner.Version)
	}
}

// end stops a process that did not come up, so that it can be started again.
func end(ctx context.Context, pid int) error {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if !restart.Running(pid) {
			return nil
		}
		if err := syscall.Kill(pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("stopping process %d: %w", pid, err)
		}
		for deadline := time.Now().Add(termGrace); restart.Running(pid) && time.Now().Before(deadline); {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pollPause):
			}
		}
	}
	if restart.Running(pid) {
		return fmt.Errorf("process %d does not end; nothing is put back", pid)
	}
	return nil
}

// environment returns that of a process where the system shows it (Linux), else
// this one. It is kept in memory only: it can hold secrets.
func environment(pid int) []string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	env := os.Environ()
	if err == nil && len(data) != 0 {
		env = nil
		for _, v := range bytes.Split(bytes.TrimSuffix(data, []byte{0}), []byte{0}) {
			env = append(env, string(v))
		}
	}
	// Of an exchange before, of the dispatcher or a worker, and no part of a
	// start: a worker would take over a helper that is gone.
	return slices.DeleteFunc(env, func(v string) bool {
		return strings.HasPrefix(v, "PARTITION_EXCHANGE_") || strings.HasPrefix(v, "PARTITION_WORKER_EXCHANGE=") ||
			strings.HasPrefix(v, "PARTITION_WORKER_HELPER=")
	})
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}
