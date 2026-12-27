package deploy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/leftovers"
	"github.com/GravionLabs/partition/internal/turn"
)

// heavyTurn waits until no other heavy test of deploy runs on this machine and
// holds the turn until the test and its cleanups ended; a test calls it before
// it registers a cleanup. rest is what the test needs after the wait: with less
// left of the time limit of go test it gives up and names the holder.
func heavyTurn(t *testing.T, rest time.Duration) {
	t.Helper()
	ctx := context.Background()
	if deadline, ok := t.Deadline(); ok {
		// A short limit still leaves half of it to wait in.
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-min(rest, time.Until(deadline)/2)))
		defer cancel()
	}
	path := turn.Path()
	file, err := turn.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := os.Getwd()
	// Standard error is not held back until the test ends, as t.Log is.
	if err := turn.Take(ctx, file, turn.HeavyTest, path, fmt.Sprintf("%s, process %d in %s", t.Name(), os.Getpid(), dir), os.Stderr); err != nil {
		file.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
}

// heavyStack is heavyTurn for a test that starts a stack: within its turn it
// first removes what test runs that stopped left behind.
func heavyStack(t *testing.T, rest time.Duration) {
	t.Helper()
	heavyTurn(t, rest)
	leftovers.Remove(context.Background(), os.Stderr)
}

// TestHoldsTheTurn is the other test process of the tests below; go test alone
// skips it. It holds the turn until its standard input ends.
func TestHoldsTheTurn(t *testing.T) {
	if os.Getenv("TURN_HOLDER") != "1" {
		t.Skip("run by the tests of the turn")
	}
	heavyTurn(t, time.Second)
	fmt.Println("has the turn")
	_, _ = io.Copy(io.Discard, os.Stdin)
	fmt.Println("ends")
}

// holder is a test process that wants the turn.
type holder struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string
	stderr chan string
}

func startHolder(t *testing.T, lock string) *holder {
	t.Helper()
	h := &holder{cmd: exec.Command(os.Args[0], "-test.run=^TestHoldsTheTurn$", "-test.timeout=2m"),
		lines: make(chan string, 100), stderr: make(chan string, 100)}
	h.cmd.Env = append(os.Environ(), "TURN_HOLDER=1", "PARTITION_TURN_FILE="+lock)
	stdin, err := h.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	h.stdin = stdin
	stdout, err := h.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := h.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	send := func(from io.Reader, to chan string) {
		defer close(to)
		for scanner := bufio.NewScanner(from); scanner.Scan(); {
			to <- scanner.Text()
		}
	}
	go send(stdout, h.lines)
	go send(stderr, h.stderr)
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
	})
	return h
}

// await reads lines until one holds want.
func await(t *testing.T, lines chan string, want string) string {
	t.Helper()
	timeout := time.After(time.Minute)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("the process ended without %q", want)
			}
			if strings.Contains(line, want) {
				return line
			}
		case <-timeout:
			t.Fatalf("no %q", want)
		}
	}
}

// silent fails when a line with want comes within a moment.
func silent(t *testing.T, lines chan string, want string) {
	t.Helper()
	timeout := time.After(time.Second)
	for {
		select {
		case line := <-lines:
			if strings.Contains(line, want) {
				t.Fatalf("got %q", line)
			}
		case <-timeout:
			return
		}
	}
}

func TestTwoTestProcessesTakeTurns(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "lock")
	first := startHolder(t, lock)
	await(t, first.lines, "has the turn")
	second := startHolder(t, lock)
	// It says for what it waits, and does not run beside the first.
	line := await(t, second.stderr, "waiting for the turn")
	if want := fmt.Sprintf("held by TestHoldsTheTurn, process %d in ", first.cmd.Process.Pid); !strings.Contains(line, want) {
		t.Errorf("%q lacks %q", line, want)
	}
	silent(t, second.lines, "has the turn")
	first.stdin.Close()
	await(t, first.lines, "ends")
	await(t, second.lines, "has the turn")
	second.stdin.Close()
	await(t, second.lines, "ends")
}

func TestAHolderThatDiesFreesTheTurn(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "lock")
	first := startHolder(t, lock)
	await(t, first.lines, "has the turn")
	second := startHolder(t, lock)
	await(t, second.stderr, "waiting for the turn")
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	await(t, second.lines, "has the turn")
}

// A wait that would leave a test no time ends with the name of the holder.
func TestAWaitEndsNamingTheHolder(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "lock")
	first := startHolder(t, lock)
	await(t, first.lines, "has the turn")
	file, err := turn.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = turn.Take(ctx, file, turn.HeavyTest, lock, "a second", io.Discard)
	want := fmt.Sprintf("gave up waiting for the turn of a heavy test of deploy (%s), held by TestHoldsTheTurn, process %d in ",
		lock, first.cmd.Process.Pid)
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("err = %v", err)
	}
}

// The turn is one for every user of the machine, and a link in its place leads
// nowhere.
func TestTheFileOfTheTurn(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "lock")
	file, err := turn.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	info, err := os.Stat(lock)
	if err != nil || info.Mode().Perm() != 0o666 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(lock, link); err != nil {
		t.Fatal(err)
	}
	if file, err := turn.Open(link); err == nil {
		file.Close()
		t.Error("a link was followed")
	}
}
