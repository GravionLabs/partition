package worker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// pipeDelay bounds the wait for the output of a process that left children
// holding its pipes.
const pipeDelay = 5 * time.Second

// tool runs git or gh with a timeout, in its own process group, so a Ctrl-C
// at the worker's terminal does not reach it and a timeout ends its children.
func tool(ctx context.Context, timeout time.Duration, dir, name string, args ...string) (string, error) {
	return toolEnv(ctx, timeout, dir, nil, name, args...)
}

// toolEnv is tool with variables that go over those of the worker. They are
// not part of an error: they may hold settings of the person.
func toolEnv(ctx context.Context, timeout time.Duration, dir string, env []string, name string, args ...string) (string, error) {
	all := append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1"), env...)
	// In a job with a token, that is the login.
	all = credentialOf(ctx).apply(all)
	return toolWith(ctx, timeout, dir, all, name, args...)
}

// toolWith is tool with env as the whole environment.
func toolWith(ctx context.Context, timeout time.Duration, dir string, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return signalGroup(cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = pipeDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		// The output goes with the error: git says there what conflicted.
		return strings.TrimSpace(stdout.String()), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func signalGroup(pid int, signal syscall.Signal) error {
	return syscall.Kill(-pid, signal)
}

// alive reports whether a process exists.
func alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}
