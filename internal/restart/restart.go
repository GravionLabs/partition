// Package restart exchanges a running partition process for the installed
// binary: the pid file that names the process, the request with a signal, the
// trial of the installed binary and the exec. Linux and macOS. The worker uses
// it and so does the dispatcher; it holds nothing that is only of one of them.
package restart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Signal asks a process for the exchange. A Go program that does not wait for
// it takes no action.
const Signal = syscall.SIGUSR1

const trialTimeout = 30 * time.Second

// Owner is what a pid file names.
type Owner struct {
	PID     int
	Version string
}

// Read returns the owner a pid file names.
func Read(path string) (Owner, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Owner{}, err
	}
	// Nothing else is read as a whole, nor taken for a pid file and replaced.
	invalid := fmt.Errorf("%s is not a pid file", path)
	if !info.Mode().IsRegular() || info.Size() > 256 {
		return Owner{}, invalid
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Owner{}, err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 2 {
		return Owner{}, invalid
	}
	// 1 and below name no process of a user, or more than one.
	pid, err := strconv.Atoi(lines[0])
	if err != nil || pid <= 1 {
		return Owner{}, invalid
	}
	return Owner{PID: pid, Version: lines[1]}, nil
}

// Running reports whether a process exists, also one of another user.
func Running(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// CheckPIDFile refuses a file that names another process that still runs, or
// that is no pid file. One that names this process is its own, from before an
// exchange.
func CheckPIDFile(path string) error {
	owner, err := Read(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case owner.PID != os.Getpid() && Running(owner.PID):
		return fmt.Errorf("%s names process %d, which still runs; stop it, or remove the file when it is no partition", path, owner.PID)
	}
	return nil
}

// WritePIDFile writes the id of this process and version into path, mode 0600.
// It replaces the file of a process that no longer runs.
func WritePIDFile(path, version string) error {
	if err := CheckPIDFile(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("pid file: %w", err)
	}
	// Exclusive, so of two that start at once one is refused.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("pid file: %w", err)
	}
	_, err = fmt.Fprintf(f, "%d\n%s\n", os.Getpid(), version)
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("pid file: %w", err)
	}
	return nil
}

// RemovePIDFile removes the file when it names this process.
func RemovePIDFile(path string) error {
	if owner, err := Read(path); err != nil || owner.PID != os.Getpid() {
		return nil
	}
	return errors.Join(removeState(path), os.Remove(path))
}

// Request asks the process of a pid file to exchange itself. It signals only a
// partition of this user that was started with a pid file.
func Request(ctx context.Context, path string) (Owner, error) {
	owner, err := Find(ctx, path)
	if err != nil {
		return Owner{}, err
	}
	if err := syscall.Kill(owner.PID, Signal); err != nil {
		return Owner{}, fmt.Errorf("process %d of %s is not signalled: %w", owner.PID, path, err)
	}
	return owner, nil
}

// Find returns the process of a pid file when Request would signal it: a
// running partition of this user that was started with a pid file.
func Find(ctx context.Context, path string) (Owner, error) {
	owner, err := Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Owner{}, fmt.Errorf("there is no %s: no process started with --pid-file %s runs", path, path)
	}
	if err != nil {
		return Owner{}, err
	}
	if !Running(owner.PID) {
		return Owner{}, fmt.Errorf("process %d of %s does not run", owner.PID, path)
	}
	refuse := func(why string) (Owner, error) {
		return Owner{}, fmt.Errorf("process %d of %s is not signalled: %s", owner.PID, path, why)
	}
	uid, err := ps(ctx, owner.PID, "uid=")
	if err != nil {
		return refuse(err.Error())
	}
	if uid != strconv.Itoa(os.Getuid()) {
		return refuse("it is of another user")
	}
	// The name on Linux, the path on macOS.
	name, err := ps(ctx, owner.PID, "comm=")
	if err != nil {
		return refuse(err.Error())
	}
	args, err := ps(ctx, owner.PID, "args=")
	if err != nil {
		return refuse(err.Error())
	}
	if owner.PID == os.Getpid() || !isPartition(filepath.Base(name)) || !startedWithPIDFile(args) {
		return refuse("it is no partition started with --pid-file")
	}
	return owner, nil
}

// isPartition reports whether name is that of a partition binary: the usual
// one, a kept or versioned one beside it, or that of this binary.
func isPartition(name string) bool {
	if name == "partition" || strings.HasPrefix(name, "partition.") || strings.HasPrefix(name, "partition-") {
		return true
	}
	own, err := os.Executable()
	return err == nil && name == filepath.Base(own)
}

func startedWithPIDFile(args string) bool {
	return slices.ContainsFunc(strings.Fields(args), func(a string) bool {
		flag, _, _ := strings.Cut(a, "=")
		return flag == "--pid-file" || flag == "-pid-file"
	})
}

// ps reads one column of a process.
func ps(ctx context.Context, pid int, column string) (string, error) {
	out, err := exec.CommandContext(ctx, "ps", "-ww", "-o", column, "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", fmt.Errorf("ps cannot read it: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Try runs the installed binary of path with "version" and then with check,
// which checks its configuration and ends. It returns the version.
func Try(ctx context.Context, path string, check []string) (string, error) {
	out, err := Call(ctx, trialTimeout, path, "version")
	if err != nil {
		return "", fmt.Errorf("%s version: %w", path, err)
	}
	version, ok := strings.CutPrefix(out, "partition ")
	if !ok || strings.Contains(version, "\n") {
		return "", fmt.Errorf("%s version: the answer is not the one of partition", path)
	}
	if _, err := Call(ctx, trialTimeout, path, check...); err != nil {
		return "", fmt.Errorf("partition %s in %s refuses the configuration: %w", version, path, err)
	}
	return version, nil
}

// Call runs a command of the installed binary and returns its output. It runs
// in a process group of its own, so a Ctrl-C at the terminal does not reach
// it; ctx and timeout end it. An error holds what it wrote to stderr.
func Call(ctx context.Context, timeout time.Duration, path string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// What it says, without the usage a command adds for a flag it does
		// not know.
		why, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\nUsage of ")
		why = why[:min(len(why), 1000)]
		return "", fmt.Errorf("%w: %s", err, why)
	}
	return strings.TrimSpace(stdout.String()), nil
}
