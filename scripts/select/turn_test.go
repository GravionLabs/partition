package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/turn"
)

// gateRun is a run of verify.sh with stubs that takes the real turn of the gate.
type gateRun struct {
	cmd   *exec.Cmd
	dir   string
	lines chan string // standard output and error
	// release lets the run, which stays in go vet, end.
	release func()
}

// startGate starts verify.sh of a repository of its own, with its selection
// stubbed by plan and the file lock as turn.
func startGate(t *testing.T, program, lock, plan string, args ...string) *gateRun {
	t.Helper()
	dir, env := fake(t)
	write(t, dir, map[string]string{"scripts/verify.sh": file(t, "scripts/verify.sh"), "web/x": "", "site/x": ""})
	// go vet starts a process of its own and says so, and both wait for the
	// standard input of the run, as a test that the gate started would.
	stub, err := os.ReadFile(filepath.Join(dir, "bin/go"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"bin/go": strings.Replace(string(stub), "#!/bin/sh\n",
		"#!/bin/sh\nif [ \"$1\" = vet ]; then echo has the turn; exec cat; fi\n", 1)})
	git(t, dir, "init", "--quiet")
	g := &gateRun{dir: dir, lines: make(chan string, 100),
		cmd: exec.Command("bash", append([]string{filepath.Join(dir, "scripts/verify.sh")}, args...)...)}
	g.cmd.Env = append(env, "PLAN="+plan, "TURN="+program, "PARTITION_GATE_TURN_FILE="+lock)
	// A group of its own, so that the test can end all a failed run left.
	g.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := g.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	g.release = func() { _ = stdin.Close() }
	read, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	g.cmd.Stdout, g.cmd.Stderr = out, out
	if err := g.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = out.Close()
	go func() {
		defer close(g.lines)
		defer func() { _ = read.Close() }()
		for scanner := bufio.NewScanner(read); scanner.Scan(); {
			g.lines <- scanner.Text()
		}
	}()
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() {
			_ = syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL)
			_, _ = g.cmd.Process.Wait()
		})
	})
	return g
}

// await returns the first line that holds want.
func (g *gateRun) await(t *testing.T, want string) string {
	t.Helper()
	timeout := time.After(time.Minute)
	var said []string
	for {
		select {
		case line, ok := <-g.lines:
			if !ok {
				t.Fatalf("the run ended without %q: %q", want, said)
			}
			if strings.Contains(line, want) {
				return line
			}
			said = append(said, line)
		case <-timeout:
			t.Fatalf("no %q", want)
		}
	}
}

// silent fails when a line with want comes within a moment.
func (g *gateRun) silent(t *testing.T, want string) {
	t.Helper()
	timeout := time.After(time.Second)
	for {
		select {
		case line, ok := <-g.lines:
			if !ok || strings.Contains(line, want) {
				t.Fatalf("got %q, open %v", line, ok)
			}
		case <-timeout:
			return
		}
	}
}

func (g *gateRun) log(t *testing.T) string {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(g.dir, "log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(log)
}

// turnProgram builds scripts/turn, which the stub of go runs.
func turnProgram(t *testing.T) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), "turn")
	if out, err := exec.Command("go", "build", "-o", program, "../turn").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return program
}

const turnPlan = "all=0\nweb=build\nsite=1\npackage=./a\n"

func TestASecondGateWaitsForTheFirst(t *testing.T) {
	t.Parallel()
	program := turnProgram(t)
	for name, end := range map[string]func(*testing.T, *gateRun){
		"ends": func(_ *testing.T, g *gateRun) { g.release() },
		// The script and all it started.
		"is killed": func(t *testing.T, g *gateRun) {
			if err := syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
		},
		// The turn lasts while what the killed script started runs.
		"is killed before what it started ends": func(t *testing.T, g *gateRun) {
			if err := g.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if _, err := g.cmd.Process.Wait(); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lock := filepath.Join(t.TempDir(), "lock")
			first := startGate(t, program, lock, turnPlan, "--changed")
			first.await(t, "has the turn")
			second := startGate(t, program, lock, turnPlan, "--part", "rest", "--changed", "--local")
			line := second.await(t, "waiting for")
			want := fmt.Sprintf("waiting for the turn of the gate (%s), held by verify.sh --changed, process %d in ", lock, first.cmd.Process.Pid)
			// The directory as the shell of the run names it.
			if !strings.HasPrefix(line, want) || !strings.Contains(line, filepath.Base(first.dir)) || !strings.Contains(line, ", since ") {
				t.Errorf("%q, want %q, the directory %s and since when", line, want, first.dir)
			}
			second.silent(t, "has the turn")
			// It has selected, and has installed, built and linted nothing.
			if log := second.log(t); !strings.Contains(log, "scripts/select/main.go") || strings.Contains(log, "npm ") || strings.Contains(log, "go run ./scripts/lint") {
				t.Errorf("before the turn: %q", log)
			}
			end(t, first)
			if name == "is killed before what it started ends" {
				second.silent(t, "has the turn")
				first.release()
			}
			second.await(t, "has the turn")
			second.release()
			if err := second.cmd.Wait(); err != nil {
				t.Error(err)
			}
		})
	}
}

// A part with nothing to run ends while another run has the turn.
func TestARunWithNothingToRunDoesNotWait(t *testing.T) {
	t.Parallel()
	program := turnProgram(t)
	lock := filepath.Join(t.TempDir(), "lock")
	first := startGate(t, program, lock, turnPlan)
	first.await(t, "has the turn")
	second := startGate(t, program, lock, "all=0\nweb=none\nsite=0\n", "--part", "flow", "--changed")
	second.release()
	out, ended := "", time.After(time.Minute)
	for open := true; open; {
		select {
		case line, ok := <-second.lines:
			out, open = out+line+"\n", ok
		case <-ended:
			t.Fatalf("it waits: %s", out)
		}
	}
	if err := second.cmd.Wait(); err != nil || !strings.Contains(out, "has nothing to run") || strings.Contains(out, "waiting for") {
		t.Errorf("%v: %s", err, out)
	}
}

// The turn of the gate is not that of the heavy tests, which the gate runs.
func TestTheGateHasAFileOfItsOwn(t *testing.T) {
	t.Parallel()
	const gate = "/tmp/partition-gate.lock"
	if !strings.Contains(file(t, "scripts/verify.sh"), "${PARTITION_GATE_TURN_FILE:-"+gate+"}") {
		t.Errorf("verify.sh has another default than %s", gate)
	}
	if os.Getenv("PARTITION_TURN_FILE") == "" && turn.Path() == gate {
		t.Error("the gate and the heavy tests of deploy share a file")
	}
}

// Without -gate the program names the turn of the heavy tests, and it takes no
// other arguments.
func TestTheTurnOfTheProgram(t *testing.T) {
	t.Parallel()
	program := turnProgram(t)
	lock := filepath.Join(t.TempDir(), "lock")
	held, err := turn.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	waiting, err := turn.Open(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = waiting.Close() }()
	cmd := exec.Command(program, lock, "a test")
	cmd.Stdin = waiting
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stderr).ReadString('\n')
	_ = cmd.Process.Kill()
	_, _ = io.Copy(io.Discard, stderr)
	_ = cmd.Wait()
	if err != nil || !strings.HasPrefix(line, "waiting for the turn of a heavy test of deploy (") {
		t.Errorf("%q, %v", line, err)
	}
	if out, err := exec.Command(program, "-gate", lock).CombinedOutput(); err == nil || !strings.Contains(string(out), "usage:") {
		t.Errorf("%v: %s", err, out)
	}
}
