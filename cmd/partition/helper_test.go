package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// twoSlots runs version 1.0.0 with two slots and one session, job-1. Each
// session runs until release names it, and succeeds only when its worktree is
// still there.
func twoSlots(t *testing.T) *startedWorker {
	t.Helper()
	w := startWorker(t, workerSetup{session: true, slots: 2})
	w.waitFor("session", func() bool { return w.started("job-1") })
	return w
}

func (w *startedWorker) started(job string) bool {
	found, _ := filepath.Glob(filepath.Join(w.dir, "started-*"+job+"-*"))
	return len(found) == 1
}

func (w *startedWorker) release(job string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.dir, "go-"+job), nil, 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *startedWorker) give(n string) {
	next := w.first
	next.JobID, next.LeaseID, next.Session.Ref, next.Session.Item = "job-"+n, "lease-"+n, "feat/"+n, n
	w.mu.Lock()
	defer w.mu.Unlock()
	w.jobs = append(w.jobs, next)
}

func (w *startedWorker) results(n int) []protocol.Outcome {
	w.t.Helper()
	w.waitFor(strconv.Itoa(n)+" results", func() bool { _, _, o := w.seen(); return len(o) >= n })
	_, _, o := w.seen()
	return o
}

// children are the processes whose parent is the worker.
func (w *startedWorker) children() []string {
	w.t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "ppid=,pid=,args=").Output()
	if err != nil {
		w.t.Fatal(err)
	}
	var found []string
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) > 2 && f[0] == strconv.Itoa(w.cmd.Process.Pid) && slices.Contains(f, "worker") {
			found = append(found, f[1])
		}
	}
	return found
}

func TestTheNewVersionTakesJobsWhileTheOldOneEndsItsSessions(t *testing.T) {
	t.Parallel()
	w := twoSlots(t)
	w.install("1.1.0")
	w.ask()
	w.waitFor("register of the helper", func() bool { versions, _, _ := w.seen(); return slices.Equal(versions, []string{"1.0.0", "1.1.0"}) })
	w.give("2")
	w.waitFor("a session of the new version", func() bool { return w.started("job-2") })
	w.wantPIDFile("1.0.0")
	if _, _, o := w.seen(); len(o) != 0 {
		t.Fatalf("results while both run: %v\n%s", o, w.out)
	}
	// A second request starts no second helper.
	w.ask()
	time.Sleep(300 * time.Millisecond)
	if helpers := w.children(); len(helpers) < 1 || strings.Count(w.out.String(), "the new version takes new jobs") != 1 {
		t.Errorf("children %v:\n%s", helpers, w.out)
	}

	w.release("job-1")
	w.wantPIDFile("1.1.0")
	if o := w.results(1); o[0] != protocol.OutcomeSucceeded {
		t.Fatalf("outcomes %v:\n%s", o, w.out)
	}
	w.release("job-2")
	w.results(2)
	w.waitFor("the helper to end", func() bool { return strings.Contains(w.out.String(), "the helper ended") })
	w.give("3")
	w.waitFor("a session of the new main process", func() bool { return w.started("job-3") })
	w.release("job-3")
	want := []protocol.Outcome{protocol.OutcomeSucceeded, protocol.OutcomeSucceeded, protocol.OutcomeSucceeded}
	if o := w.results(3); !slices.Equal(o, want) {
		t.Errorf("outcomes %v:\n%s", o, w.out)
	}
	if helpers := w.children(); len(helpers) != 0 {
		t.Errorf("children left %v", helpers)
	}
	w.stop(syscall.SIGTERM)
}

func TestSignalsStopTheHelperToo(t *testing.T) {
	t.Parallel()
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		for _, exchanged := range []bool{false, true} {
			name := signal.String() + " while it waits"
			if exchanged {
				name = signal.String() + " after the exec"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				w := twoSlots(t)
				w.install("1.1.0")
				w.ask()
				w.waitFor("the helper", func() bool { return strings.Contains(w.out.String(), "the new version takes new jobs") })
				w.give("2")
				w.waitFor("its session", func() bool { return w.started("job-2") })
				want := []protocol.Outcome{protocol.OutcomeCancelled, protocol.OutcomeCancelled}
				if exchanged {
					w.release("job-1")
					w.wantPIDFile("1.1.0")
					want[0] = protocol.OutcomeSucceeded
				}
				w.stop(signal)
				_, _, o := w.seen()
				slices.Sort(o)
				slices.Sort(want)
				if !slices.Equal(o, want) {
					t.Errorf("outcomes %v:\n%s", o, w.out)
				}
			})
		}
	}
}

func TestTheHelperEndsWhenTheMainProcessDies(t *testing.T) {
	t.Parallel()
	for _, exchanged := range []bool{false, true} {
		name := "while it waits"
		if exchanged {
			name = "after the exec"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := twoSlots(t)
			w.install("1.1.0")
			w.ask()
			w.waitFor("the helper", func() bool { return strings.Contains(w.out.String(), "the new version takes new jobs") })
			w.give("2")
			w.waitFor("its session", func() bool { return w.started("job-2") })
			results := 1
			if exchanged {
				w.release("job-1")
				w.wantPIDFile("1.1.0")
				w.results(1)
				results = 2
			}
			helpers := w.children()
			if len(helpers) != 1 {
				t.Fatalf("children %v:\n%s", helpers, w.out)
			}
			pid, err := strconv.Atoi(helpers[0])
			if err != nil {
				t.Fatal(err)
			}
			if err := w.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if o := w.results(results); o[results-1] != protocol.OutcomeCancelled {
				t.Errorf("outcomes %v:\n%s", o, w.out)
			}
			w.waitFor("the helper to end", func() bool { return syscall.Kill(pid, 0) != nil })
			// The session of the dead process is left to the next start. Its
			// script has to see the file before the folder is removed.
			w.release("job-1")
			w.waitFor("the scripts to end", func() bool {
				out, err := exec.Command("ps", "-A", "-ww", "-o", "args=").Output()
				return err == nil && !strings.Contains(string(out), filepath.Join(w.dir, "claude"))
			})
		})
	}
}
