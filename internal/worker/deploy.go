// The deployment after a release (docs/worker.md#deployment): the worker runs
// the command its configuration names for the repository. No harness runs, and
// nothing of the dispatcher or the repository is part of the command line.

package worker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/GravionLabs/partition/internal/protocol"
)

// DefaultDeployTimeLimit is the time a deploy command gets without time_limit.
const DefaultDeployTimeLimit = 30 * time.Minute

// deployVariable is the only thing a deploy command is told.
const deployVariable = "PARTITION_VERSION"

// Deploy is the command that deploys one repository.
type Deploy struct {
	// Command is the program and its arguments.
	Command []string `yaml:"command"`
	// TimeLimit stops a command that runs longer.
	TimeLimit Duration `yaml:"time_limit"`
}

// checkDeploy checks deploy and sets the time limits.
func (c *Config) checkDeploy() error {
	seen := map[string]bool{}
	for _, repo := range slices.Sorted(maps.Keys(c.Deploy)) {
		d := c.Deploy[repo]
		if !repoPattern.MatchString(repo) {
			return fmt.Errorf("deploy: %q is not owner/repo", repo)
		}
		if seen[strings.ToLower(repo)] {
			return fmt.Errorf("deploy: %q is listed twice", repo)
		}
		seen[strings.ToLower(repo)] = true
		if len(d.Command) == 0 || d.Command[0] == "" {
			return fmt.Errorf("deploy: %s needs a command, a list of the program and its arguments", repo)
		}
		if d.TimeLimit == 0 {
			d.TimeLimit = Duration(DefaultDeployTimeLimit)
		}
		if t := time.Duration(d.TimeLimit); t < time.Second || t > 24*time.Hour {
			return fmt.Errorf("deploy: the time_limit of %s must be between 1s and 24h", repo)
		}
		c.Deploy[repo] = d
	}
	return nil
}

// deployedRepos are the repositories the worker can deploy.
func (c *Config) deployedRepos() []protocol.DeployRepo {
	var out []protocol.DeployRepo
	for _, repo := range slices.Sorted(maps.Keys(c.Deploy)) {
		out = append(out, protocol.DeployRepo{Repo: repo, TimeLimitSeconds: int64(time.Duration(c.Deploy[repo].TimeLimit) / time.Second)})
	}
	return out
}

// deployGate keeps an exchange of the binary and a deployment apart.
type deployGate struct {
	mu         sync.Mutex
	held, busy bool
}

// hold keeps further deployments from starting, or lets them again, and
// reports whether none runs.
func (g *deployGate) hold(held bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held = held
	return !g.busy
}

func (g *deployGate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held {
		return false
	}
	g.busy = true
	return true
}

func (g *deployGate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.busy = false
}

// runDeployments asks for deployments and runs them, one at a time, until ctx
// ends. run outlasts ctx by the grace time of the worker.
func (w *Worker) runDeployments(ctx, run context.Context) {
	for ctx.Err() == nil {
		if w.gate.enter() {
			w.deployOnce(ctx, run)
			w.gate.leave()
			// An exchange may wait for it.
			signalOn(w.settings.wake)
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.timing.pull):
		}
	}
}

func (w *Worker) deployOnce(ctx, run context.Context) {
	var resp protocol.DeployResponse
	// Not cut off by a stop: a deployment the dispatcher gave out would wait
	// for its deadline.
	err := w.client.call(context.WithoutCancel(ctx), protocol.PathDeploy,
		&protocol.DeployRequest{Header: header, Repos: w.config.deployedRepos()}, &resp)
	if err != nil {
		w.log.Warn("asking for a deployment failed", "error", err)
		return
	}
	d := resp.Deployment
	if d == nil {
		return
	}
	log := w.log.With("repo", d.Repo, "version", d.Version, "deployment", d.ID)
	log.Info("deployment started")
	result := w.runDeploy(run, *d)
	// The output is not logged: it is the command's.
	log.Info("deployment ended", "outcome", result.Outcome, "reason", result.Reason)
	for {
		var answer protocol.DeployResultResponse
		err := w.client.call(context.WithoutCancel(ctx), protocol.PathDeployResult, &result, &answer)
		if err == nil {
			if answer.Status != protocol.StatusOK {
				log.Warn("the dispatcher did not take the result of the deployment")
			}
			return
		}
		var status *statusError
		if ctx.Err() != nil || errors.As(err, &status) && status.status < 500 {
			log.Error("the result of the deployment was not sent", "error", err)
			return
		}
		log.Warn("sending the result of the deployment failed, tried again", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(w.timing.retry):
		}
	}
}

// runDeploy runs the command of the repository of d.
func (w *Worker) runDeploy(ctx context.Context, d protocol.Deployment) protocol.DeployResultRequest {
	result := protocol.DeployResultRequest{Header: header, ID: d.ID, Outcome: protocol.DeployFailed}
	var command Deploy
	found := false
	for repo, c := range w.config.Deploy {
		if strings.EqualFold(repo, d.Repo) {
			command, found = c, true
		}
	}
	if !found || !protocol.ValidDeployVersion(d.Version) {
		result.Reason = "the worker has no command for the repository, or no version was named"
		return result
	}
	limited, cancel := context.WithTimeout(ctx, time.Duration(command.TimeLimit))
	defer cancel()
	cmd := exec.CommandContext(limited, command.Command[0], command.Command[1:]...)
	cmd.Env = deployEnvironment(os.Environ(), d.Version)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return signalGroup(cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = pipeDelay
	output := &tailBuffer{max: protocol.MaxDeployOutput}
	cmd.Stdout, cmd.Stderr = output, output
	err := cmd.Run()
	switch {
	case ctx.Err() != nil && err != nil:
		result.Reason = "the worker stopped"
	case errors.Is(limited.Err(), context.DeadlineExceeded) && err != nil:
		result.Outcome = protocol.DeployTimedOut
		result.Reason = "the command ran longer than " + time.Duration(command.TimeLimit).String()
	case errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success(), err == nil:
		result.Outcome = protocol.DeploySucceeded
		return result
	default:
		// The error names the program, not its arguments.
		result.Reason = "the command failed: " + err.Error()
	}
	result.Reason = clip(result.Reason, 500)
	result.Output = output.String()
	return result
}

// deployEnvironment is that of the worker, without what is not for a command,
// and with the version.
func deployEnvironment(environ []string, version string) []string {
	out := slices.DeleteFunc(slices.Clone(environ), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return name == deployVariable || slices.Contains(neverInherited, name)
	})
	return append(out, deployVariable+"="+version)
}

// tailBuffer keeps the end of what is written.
type tailBuffer struct {
	max  int
	data []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if over := len(t.data) - t.max; over > 0 {
		t.data = append(t.data[:0], t.data[over:]...)
	}
	return len(p), nil
}

// String is the end as text of at most max bytes.
func (t *tailBuffer) String() string {
	s := strings.ToValidUTF8(strings.ReplaceAll(string(t.data), "\x00", ""), "?")
	for len(s) > t.max {
		_, n := utf8.DecodeRuneInString(s)
		s = s[n:]
	}
	return s
}

// clip cuts s to at most n bytes, at a rune.
func clip(s string, n int) string {
	for len(s) > n {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}
