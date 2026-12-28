package update

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// Manager asks the service manager of this user for a service.
type Manager interface {
	// Stop returns once the service is down and is not started again until
	// Start.
	Stop(ctx context.Context, service restart.Service) error
	Start(ctx context.Context, service restart.Service) error
}

// SystemManager asks systemd with systemctl --user and launchd with launchctl.
type SystemManager struct {
	// Run runs a command of the manager; nil runs it on this system.
	Run func(ctx context.Context, name string, args ...string) error
}

func (m SystemManager) run(ctx context.Context, name string, args ...string) error {
	if m.Run != nil {
		return m.Run(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		why := strings.TrimSpace(stderr.String())
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, why[:min(len(why), 1000)])
	}
	return nil
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

// Stop stops a unit of systemd, or takes a job of launchd out of its domain.
func (m SystemManager) Stop(ctx context.Context, s restart.Service) error {
	if s.Manager != restart.Launchd {
		return m.run(ctx, "systemctl", "--user", "stop", s.Name)
	}
	job := domain() + "/" + s.Name
	if err := m.run(ctx, "launchctl", "bootout", job); err != nil {
		return err
	}
	// bootout can return before the job is gone, and bootstrap fails then.
	for m.run(ctx, "launchctl", "print", job) == nil {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s is still loaded: %w", job, ctx.Err())
		case <-time.After(pollPause):
		}
	}
	return ctx.Err()
}

// Start starts a unit of systemd, also one it gave up on, or loads the property
// list of a LaunchAgent.
func (m SystemManager) Start(ctx context.Context, s restart.Service) error {
	if s.Manager != restart.Launchd {
		// Fails for a unit that has no failure to reset.
		_ = m.run(ctx, "systemctl", "--user", "reset-failed", s.Name)
		return m.run(ctx, "systemctl", "--user", "start", s.Name)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return m.run(ctx, "launchctl", "bootstrap", domain(), filepath.Join(home, "Library", "LaunchAgents", s.Name+".plist"))
}

// bySteps names the commands a person stops and starts a service with.
func bySteps(s restart.Service) (stop, start string) {
	if s.Manager == restart.Launchd {
		return "launchctl bootout " + domain() + "/" + s.Name,
			"launchctl bootstrap " + domain() + " ~/Library/LaunchAgents/" + s.Name + ".plist"
	}
	return "systemctl --user stop " + s.Name,
		"systemctl --user reset-failed " + s.Name + " (it may say that there is nothing to reset), then systemctl --user start " + s.Name
}

// Outside returns the command that runs args as a process that goes on when
// the service is stopped. systemd stops a service with every process in it, so
// there it runs in a scope, which lasts as long as the process. launchd leaves
// a process group of its own alone.
func Outside(s restart.Service, args ...string) []string {
	if s.Manager != restart.Systemd {
		return args
	}
	return append([]string{"systemd-run", "--user", "--scope", "--quiet", "--collect", "--"}, args...)
}
