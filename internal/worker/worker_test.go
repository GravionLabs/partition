package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestJobRunsTheSessionAndSendsResultAndEvents(t *testing.T) {
	f := newFixture(t)
	t.Setenv("PARTITION_DATABASE_URL", "postgres://secret")
	t.Setenv("PARTITION_SERVICE", "systemd:w.service")
	f.run(job("ok"))

	r := f.result()
	if r.Outcome != protocol.OutcomeSucceeded || r.LeaseID != "lease-31" || r.FencingToken != 31 || r.Summary != "Done." {
		t.Errorf("result: %+v", r)
	}
	if strings.Contains(string(r.Result), "summary") {
		t.Errorf("the summary stayed in the result: %s", r.Result)
	}
	args := strings.Split(f.traced("args"), "\n")
	for _, want := range []string{"-p", "tier-model", "--permission-mode"} {
		if !slices.Contains(args, want) {
			t.Errorf("args lack %q: %v", want, args)
		}
	}
	env := f.traced("env")
	if !strings.Contains(env, "PARTITION_TIER=standard") || strings.Contains(env, "postgres://secret") || strings.Contains(env, "PARTITION_SERVICE") {
		t.Errorf("environment of the session:\n%s", env)
	}
	if got := f.traced("pwd"); got != filepath.Join(f.clone, ".worktrees", "partition-job-17-lease-31") {
		t.Errorf("session ran in %s", got)
	}
	if got := f.traced("branch"); got != "feat/new" {
		t.Errorf("branch %s", got)
	}
	if left := f.worktrees(); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}

	var types []string
	runs := map[string]int{}
	for _, e := range f.dispatcher.events() {
		types = append(types, e["type"].(string))
		run := e["run"].(string)
		runs[run]++
		if run != "inner" && int(e["seq"].(float64)) != runs[run] {
			t.Errorf("seq %v of %s is not gapless", e["seq"], e["type"])
		}
		if run == "inner" && !slices.Contains(e["profiles"].([]any), "partition@1") {
			t.Errorf("forwarded run.started lacks the profile: %v", e)
		}
	}
	for _, want := range []string{"run.started", "partition.job", "progress", "step.started", "run.finished"} {
		if !slices.Contains(types, want) {
			t.Errorf("no %s in %v", want, types)
		}
	}
	if len(runs) != 2 || runs["inner"] != 1 {
		t.Errorf("runs: %v", runs)
	}
}

func TestModelOfTheJobWins(t *testing.T) {
	f := newFixture(t)
	j := job("ok")
	j.Session.Model = "job-model"
	f.run(j)
	args := f.traced("args")
	if !strings.Contains(args, "job-model") || strings.Contains(args, "tier-model") {
		t.Errorf("args: %s", args)
	}
}

func TestWorktreeFollowsTheRef(t *testing.T) {
	t.Run("pull request branch", func(t *testing.T) {
		f := newFixture(t)
		j := job("ok")
		j.Session.Ref = "feat/pr"
		f.run(j)
		if got, want := f.traced("head"), git(t, f.origin, "rev-parse", "feat/pr"); got != want {
			t.Errorf("head %s, want %s", got, want)
		}
		if got := f.traced("branch"); got != "feat/pr" {
			t.Errorf("branch %s", got)
		}
	})
	t.Run("commit", func(t *testing.T) {
		f := newFixture(t)
		j := job("ok")
		j.Session.Ref = git(t, f.origin, "rev-parse", "feat/pr")
		f.run(j)
		if got := f.traced("head"); got != j.Session.Ref {
			t.Errorf("head %s", got)
		}
		if got := f.traced("branch"); got != "HEAD" {
			t.Errorf("not detached: %s", got)
		}
	})
	t.Run("new branch from base", func(t *testing.T) {
		f := newFixture(t)
		f.run(job("ok"))
		if got, want := f.traced("head"), git(t, f.origin, "rev-parse", "main"); got != want {
			t.Errorf("head %s, want %s", got, want)
		}
	})
}

// A repair session is detached at the head of the pull request and pushes from
// there, also while a kept worktree of the branch is on this machine.
func TestADetachedSessionPushesToTheBranchOfThePullRequest(t *testing.T) {
	f := newFixture(t)
	earlier := job("commit")
	earlier.Session.Ref = "feat/pr"
	f.run(earlier)
	kept := f.worktrees()

	j := job("pushdetached")
	j.LeaseID, j.JobID = "lease-32", "job-18"
	j.Session.Role, j.Session.ResultSchema = "repair", protocol.ResultVerdict
	j.Session.Ref = git(t, f.origin, "rev-parse", "feat/pr")
	f.run(j)
	f.dispatcher.snapshot(func() {
		got := f.dispatcher.results[1]
		if head := git(t, f.origin, "rev-parse", "feat/pr"); got.Outcome != protocol.OutcomeSucceeded ||
			head == j.Session.Ref || !strings.Contains(string(got.Result), head) {
			t.Errorf("result %+v, head %s, want the pushed commit", got, head)
		}
	})
	if got := f.worktrees(); len(kept) == 0 || !slices.Equal(got, kept) {
		t.Errorf("worktrees %v, want only %v", got, kept)
	}
}

// The evidence of a review reaches the dispatcher as the session wrote it, also
// in another shape: the flow judges it, not the worker.
func TestTheEvidenceOfAReviewIsSent(t *testing.T) {
	for prompt, want := range map[string]string{
		"evidence":    `[{"criterion":"1","met":true,"test":"TestA"}]`,
		"badevidence": `"all met"`,
	} {
		t.Run(prompt, func(t *testing.T) {
			f := newFixture(t)
			j := job(prompt)
			j.Session.Role, j.Session.ResultSchema = "review", protocol.ResultVerdict
			j.Session.Ref = git(t, f.origin, "rev-parse", "feat/pr")
			f.run(j)
			r := f.result()
			var got struct{ Evidence json.RawMessage }
			if err := json.Unmarshal(r.Result, &got); err != nil || r.Outcome != protocol.OutcomeSucceeded || string(got.Evidence) != want {
				t.Errorf("result %+v with %s, %v", r, r.Result, err)
			}
			if args := f.traced("args"); !strings.Contains(args, `"evidence"`) || !strings.Contains(args, "only when the task asks for evidence") {
				t.Errorf("the session is not told the field: %s", args)
			}
		})
	}
}

// The report of an observation is sent without its summary; one with a field
// the shape does not have fails the session.
func TestAReportIsSentAndAnUnknownFieldRefused(t *testing.T) {
	for prompt, outcome := range map[string]protocol.Outcome{"report": protocol.OutcomeSucceeded, "badreport": protocol.OutcomeFailed} {
		t.Run(prompt, func(t *testing.T) {
			f := newFixture(t)
			j := job(prompt)
			j.Session.Role, j.Session.ResultSchema = "observe", protocol.ResultReport
			j.Session.Ref = "agent/task-7"
			f.run(j)
			r := f.result()
			if r.Outcome != outcome {
				t.Fatalf("result %+v with %s", r, r.Result)
			}
			if outcome == protocol.OutcomeSucceeded {
				if err := protocol.ValidateResult(protocol.ResultReport, r.Result); err != nil || r.Summary != "One." ||
					strings.Contains(string(r.Result), "summary") {
					t.Errorf("result %s, %q, %v", r.Result, r.Summary, err)
				}
			}
			if args := f.traced("args"); !strings.Contains(args, `at most 3 entries`) {
				t.Errorf("the session is not told the shape: %s", args)
			}
		})
	}
}

func TestSessionFailures(t *testing.T) {
	for prompt, summary := range map[string]string{
		"noresult": "The session wrote no valid result file.",
		"invalid":  "The session wrote no valid result file.",
		"exit":     "The session ended with an error.",
	} {
		t.Run(prompt, func(t *testing.T) {
			f := newFixture(t)
			f.run(job(prompt))
			r := f.result()
			if r.Outcome != protocol.OutcomeFailed || r.Summary != summary || r.Result != nil {
				t.Errorf("result: %+v", r)
			}
			if len(f.worktrees()) != 0 {
				t.Errorf("left over: %v", f.worktrees())
			}
		})
	}
}

func TestJobsTheWorkerCannotRunFail(t *testing.T) {
	for name, change := range map[string]func(*protocol.Session){
		"harness":       func(s *protocol.Session) { s.Harness = "other" },
		"result schema": func(s *protocol.Session) { s.ResultSchema = "other" },
		"repository":    func(s *protocol.Session) { s.Repo = "owner/.." },
		"ref":           func(s *protocol.Session) { s.Ref = "--upload-pack=x" },
		"base":          func(s *protocol.Session) { s.Base = "a..b" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			j := job("ok")
			change(&j.Session)
			f.run(j)
			if r := f.result(); r.Outcome != protocol.OutcomeFailed {
				t.Errorf("result: %+v", r)
			}
			// A person reads why, for one of a shape the worker does not know.
			if name == "result schema" && !strings.Contains(f.result().Summary, "does not know the result schema") {
				t.Errorf("summary: %q", f.result().Summary)
			}
			if exists(filepath.Join(f.trace, "args")) {
				t.Error("the harness ran")
			}
		})
	}
}

// Every session is told when it is stopped, from its start and the time limit
// of the worker; one that may push is also told what that costs.
func TestASessionIsToldWhenItIsStopped(t *testing.T) {
	const lost = "what is not pushed by then is lost to the next session"
	stopped := regexp.MustCompile(`You are stopped at (\S+Z) \(UTC\)`)
	for role, writes := range map[string]bool{"implement": true, "fix": true, "repair": true, "review": false, "observe": false} {
		t.Run(role, func(t *testing.T) {
			f := newFixture(t)
			const limit = 3 * time.Hour
			f.worker.config.TimeLimit = Duration(limit)
			j := job("ok")
			j.Session.Role = role
			before := time.Now().Add(limit).Truncate(time.Second)
			f.run(j)
			after := time.Now().Add(limit)
			args := f.traced("args")
			m := stopped.FindStringSubmatch(args)
			if m == nil {
				t.Fatalf("no time to stop at: %s", args)
			}
			if at, err := time.Parse(time.RFC3339, m[1]); err != nil || at.Before(before) || at.After(after) {
				t.Errorf("stopped at %s, want from %s to %s, %v", m[1], before.UTC(), after.UTC(), err)
			}
			if strings.Contains(args, lost) != writes {
				t.Errorf("told of the loss: %v, want %v: %s", !writes, writes, args)
			}
		})
	}
}

func TestAHungSessionIsStoppedAtTheTimeLimit(t *testing.T) {
	f := newFixture(t)
	f.worker.config.TimeLimit = Duration(500 * time.Millisecond)
	f.run(job("hang"))
	r := f.result()
	if r.Outcome != protocol.OutcomeFailed || !strings.Contains(r.Summary, "time limit") {
		t.Errorf("result: %+v", r)
	}
	// SIGTERM came first; the session ignored it and was killed.
	if f.traced("term") != "term" {
		t.Error("no SIGTERM")
	}
}

func TestLeaseLostStopsTheSessionAndSendsNothingMore(t *testing.T) {
	f := newFixture(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(job("hang"))
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	f.dispatcher.snapshot(func() { f.dispatcher.lose = true })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the session was not stopped")
	}
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.results) != 0 || f.dispatcher.afterLoss != 0 {
			t.Errorf("sent after lease_lost: %d requests, results %v", f.dispatcher.afterLoss, f.dispatcher.results)
		}
	})
	// Killed at once: it could push during a grace.
	if exists(filepath.Join(f.trace, "term")) {
		t.Error("the session got SIGTERM and time to go on")
	}
}

// A lease lost while a session gets its grace for another reason ends it too.
func TestALeaseLostDuringTheGraceKillsTheSession(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.killAfter = time.Minute
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.worker.runJob(ctx, job("hang"), f.worker.inForce())
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	cancel(errShutdown)
	waitFor(t, "SIGTERM", func() bool { return exists(filepath.Join(f.trace, "term")) })
	f.dispatcher.snapshot(func() { f.dispatcher.lose = true })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the session was not killed")
	}
}

// TestCommandInAGroupOfItsOwn is no test: the fake harness runs the test
// binary to start a command in a process group of its own.
func TestCommandInAGroupOfItsOwn(t *testing.T) {
	command := os.Getenv("OWN_GROUP_COMMAND")
	if command == "" {
		t.Skip("run by the fake harness")
	}
	if err := syscall.Setpgid(0, 0); err != nil {
		t.Fatal(err)
	}
	t.Fatal(syscall.Exec("/bin/sh", []string{"sh", "-c", command}, os.Environ()))
}

// A command the harness runs in a process group of its own, as Claude Code
// does, ends with the lost lease too: it pushes nothing later.
func TestALostLeaseKillsTheCommandsOfTheHarness(t *testing.T) {
	f := newFixture(t)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.trace, "binary"), []byte(binary), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(job("pushaway"))
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	command, err := strconv.Atoi(f.traced("away"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = signalGroup(command, syscall.SIGKILL) })
	f.dispatcher.snapshot(func() { f.dispatcher.lose = true })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the session was not stopped")
	}
	waitFor(t, "end of the command", func() bool { return !alive(command) })
	if got := git(t, f.origin, "for-each-ref", "refs/heads/feat/new"); got != "" {
		t.Errorf("pushed after the lease was lost: %s", got)
	}
}

// The worker that lost its lease pushes nothing after it learns of it. What it
// pushed before does not break the session that takes over: that one fetches
// first and goes on from the branch.
func TestTheSessionThatTakesOverGoesOnFromWhatWasPushed(t *testing.T) {
	other := newFixture(t)
	f := newFixture(t)
	// The other worker has its clone from before the push.
	git(t, f.trace, "clone", "-q", f.origin, other.clone)
	f.worker.timing.killAfter = time.Minute

	lost := job("pushlost")
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(lost)
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	pushed := f.traced("commit")
	f.dispatcher.snapshot(func() { f.dispatcher.lose = true })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the session was not stopped")
	}
	if got := git(t, f.origin, "rev-parse", "feat/new"); got != pushed {
		t.Fatalf("feat/new is at %s, want %s: pushed after the lease was lost", got, pushed)
	}

	t.Setenv("TRACE", other.trace)
	next := job("ok")
	next.JobID, next.LeaseID, next.FencingToken = "job-18", "lease-32", 32
	other.run(next)
	if got := other.traced("head"); got != pushed {
		t.Errorf("the session that took over started at %s, want %s", got, pushed)
	}
	if r := other.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Errorf("result: %+v", r)
	}
}

func TestHeartbeatsCarryTheFencingToken(t *testing.T) {
	f := newFixture(t)
	f.run(job("slow"))
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.heartbeats) < 3 {
			t.Errorf("%d heartbeats", len(f.dispatcher.heartbeats))
		}
		for _, h := range f.dispatcher.heartbeats {
			if h.LeaseID != "lease-31" || h.FencingToken != 31 {
				t.Errorf("heartbeat: %+v", h)
			}
		}
		for _, b := range f.dispatcher.batches {
			if b.LeaseID != "lease-31" || b.FencingToken != 31 {
				t.Errorf("batch: %+v", b.Lease)
			}
		}
	})
}

func TestAnUnansweredLeaseIsGivenUp(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.leaseTimeout = 500 * time.Millisecond
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(job("hang"))
	}()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	f.dispatcher.server.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the session outlived its lease")
	}
}

func TestARefusedBatchIsSentAgainWithTheSameIDs(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.failBatches = 1
	f.run(job("ok"))
	f.dispatcher.snapshot(func() {
		first, second := f.dispatcher.batches[0], f.dispatcher.batches[1]
		if len(second.Events) < len(first.Events) {
			t.Fatalf("batches: %v then %v", ids(first.Events), ids(second.Events))
		}
		for i, e := range first.Events {
			if second.Events[i].ID != e.ID || string(second.Events[i].Event) != string(e.Event) {
				t.Errorf("entry %d changed: %s then %s", i, e.Event, second.Events[i].Event)
			}
		}
	})
}

func TestTheLimitOfAnAccountIsReportedWithPull(t *testing.T) {
	f := newFixture(t)
	before := f.worker.limits.accounts(f.worker.config.Harnesses, time.Now())
	if len(before) != 1 || before[0].AtLimit {
		t.Fatalf("unknown is not available: %+v", before)
	}
	f.run(job("limit"))
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled || !strings.Contains(r.Summary, "at its limit") {
		t.Errorf("result: %+v", r)
	}
	if _, err := f.worker.pull(1); err != nil {
		t.Fatal(err)
	}
	f.dispatcher.snapshot(func() {
		a := f.dispatcher.pulls[0].Accounts
		if len(a) != 1 || !a[0].AtLimit || a[0].ResetsAt.Unix() != 4102444800 {
			t.Errorf("accounts: %+v", a)
		}
	})
}

func TestTheLimitCancelsEverySessionOfTheAccountOnce(t *testing.T) {
	f := newFixture(t)
	const slots = 4
	f.worker.config.Slots = slots
	limitJob := func(n int) protocol.Job {
		j := job("limittogether")
		j.JobID, j.LeaseID = fmt.Sprintf("job-%d", n), fmt.Sprintf("lease-%d", n)
		j.FencingToken, j.Session.Ref = int64(n), fmt.Sprintf("feat/%d", n)
		return j
	}
	// One more than there are slots: nobody may take it.
	for n := 1; n <= slots+1; n++ {
		f.dispatcher.jobs = append(f.dispatcher.jobs, limitJob(n))
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, nil) }()
	waitFor(t, "session in every slot", func() bool {
		started, _ := filepath.Glob(filepath.Join(f.trace, "started-*"))
		return len(started) == slots
	})
	if err := os.WriteFile(filepath.Join(f.trace, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "pull with every slot free", func() bool {
		free := false
		f.dispatcher.snapshot(func() {
			free = len(f.dispatcher.results) >= slots && f.dispatcher.pulls[len(f.dispatcher.pulls)-1].FreeSlots == slots
		})
		return free
	})
	stop()
	finish(t, done)
	f.dispatcher.snapshot(func() {
		leases := map[string]bool{}
		for _, r := range f.dispatcher.results {
			leases[r.LeaseID] = true
			if r.Outcome != protocol.OutcomeCancelled || !strings.Contains(r.Summary, "at its limit") {
				t.Errorf("result: %+v", r)
			}
		}
		if len(f.dispatcher.results) != slots || len(leases) != slots {
			t.Errorf("%d results of %d leases, want %d", len(f.dispatcher.results), len(leases), slots)
		}
		if len(f.dispatcher.jobs) != 1 {
			t.Errorf("%d jobs left, want 1", len(f.dispatcher.jobs))
		}
	})
}

// A pull on its way still calls the account available. The result, which
// frees the job for the next pull, waits for it.
func TestTheResultOfALimitWaitsForThePullOnItsWay(t *testing.T) {
	f := newFixture(t)
	arrived, release := make(chan struct{}), make(chan struct{})
	f.dispatcher.onPull = func() {
		close(arrived)
		<-release
	}
	pulled, ended := make(chan error, 1), make(chan struct{})
	go func() {
		_, err := f.worker.pull(1)
		pulled <- err
	}()
	<-arrived
	go func() {
		defer close(ended)
		f.run(job("limit"))
	}()
	select {
	case <-ended:
		t.Error("the result was sent while a pull was on its way")
	case <-time.After(time.Second):
	}
	close(release)
	if err := <-pulled; err != nil {
		t.Fatal(err)
	}
	<-ended
	if r := f.result(); r.Outcome != protocol.OutcomeCancelled {
		t.Errorf("result: %+v", r)
	}
}

func TestASessionThatSucceedsDoesNotLiftTheLimit(t *testing.T) {
	f := newFixture(t)
	f.run(job("limit"))
	// It stands for a session that began before the limit.
	j := job("ok")
	j.JobID, j.LeaseID, j.Session.Ref = "job-18", "lease-32", "feat/other"
	f.run(j)
	// An earlier reset time does not shorten the limit either.
	f.worker.limits.set(f.worker.config.Harnesses[0], time.Now().Add(time.Minute))
	a := f.worker.limits.accounts(f.worker.config.Harnesses, time.Now())
	if !a[0].AtLimit || a[0].ResetsAt.Unix() != 4102444800 {
		t.Errorf("accounts: %+v", a)
	}
	if a := f.worker.limits.accounts(f.worker.config.Harnesses, time.Unix(4102444801, 0)); a[0].AtLimit {
		t.Errorf("still at the limit after the reset time: %+v", a)
	}
}

func TestOnlyTheWorkerTokenLeavesTheMachine(t *testing.T) {
	f := newFixture(t)
	t.Setenv("GH_TOKEN", "github-secret")
	f.run(job("ok"))
	f.dispatcher.snapshot(func() {
		for _, body := range f.dispatcher.bodies {
			if strings.Contains(body, "github-secret") {
				t.Errorf("sent: %s", body)
			}
		}
	})
}

// start runs the worker with one job until the session is running.
func start(t *testing.T, f *fixture, prompt string) (stop context.CancelFunc, now chan struct{}, done chan error) {
	t.Helper()
	f.dispatcher.jobs = []protocol.Job{job(prompt)}
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	now, done = make(chan struct{}), make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, now) }()
	waitFor(t, "session", func() bool { return exists(filepath.Join(f.trace, "started")) })
	return stop, now, done
}

func finish(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the worker did not stop")
	}
}

func TestStopLetsARunningSessionFinish(t *testing.T) {
	f := newFixture(t)
	stop, _, done := start(t, f, "slow")
	stop()
	finish(t, done)
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Errorf("result: %+v", r)
	}
}

func TestStopEndsASessionAfterTheGraceTime(t *testing.T) {
	for name, grace := range map[string]time.Duration{"grace": 100 * time.Millisecond, "second signal": time.Hour} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.worker.config.Grace = Duration(grace)
			stop, now, done := start(t, f, "hang")
			stop()
			if grace == time.Hour {
				close(now)
			}
			finish(t, done)
			if r := f.result(); r.Outcome != protocol.OutcomeCancelled {
				t.Errorf("result: %+v", r)
			}
		})
	}
}

func TestOnlyFreeSlotsArePulled(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Slots = 2
	stop, now, done := start(t, f, "hang")
	waitFor(t, "second pull", func() bool {
		n := 0
		f.dispatcher.snapshot(func() { n = len(f.dispatcher.pulls) })
		return n >= 2
	})
	stop()
	close(now)
	finish(t, done)
	f.dispatcher.snapshot(func() {
		if first, second := f.dispatcher.pulls[0].FreeSlots, f.dispatcher.pulls[1].FreeSlots; first != 2 || second != 1 {
			t.Errorf("free slots %d then %d", first, second)
		}
	})
}

func TestAFailedCleanupIsTriedAgainAtTheNextStart(t *testing.T) {
	f := newFixture(t)
	tree, err := f.worker.repos.prepare(context.Background(), job("ok"), f.worker.inForce().places)
	if err != nil {
		t.Fatal(err)
	}
	// A locked worktree is not removed with one --force.
	git(t, f.clone, "worktree", "lock", tree.Path)
	f.worker.repos.remove(context.Background(), tree)
	if !exists(tree.Path) || !exists(tree.Path+markerSuffix) {
		t.Fatal("the worktree or its marker is gone")
	}
	// It does not block another job.
	j := job("ok")
	j.JobID, j.LeaseID, j.Session.Ref = "job-18", "lease-32", "feat/other"
	f.run(j)
	if r := f.result(); r.Outcome != protocol.OutcomeSucceeded {
		t.Errorf("result: %+v", r)
	}
	git(t, f.clone, "worktree", "unlock", tree.Path)
	f.worker.repos.sweep(context.Background(), f.worker.inForce().places)
	if exists(tree.Path) || exists(tree.Path+markerSuffix) {
		t.Error("not cleaned up")
	}
}

func TestAnotherCertificateIsRefused(t *testing.T) {
	f := newFixture(t)
	c, err := newClient(f.dispatcher.server.URL, testToken, "sha256:"+strings.Repeat("0", 64))
	if err != nil {
		t.Fatal(err)
	}
	var resp protocol.PullResponse
	err = c.call(context.Background(), protocol.PathPull, &protocol.PullRequest{Header: header, Accounts: []protocol.Account{}}, &resp)
	if err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Errorf("err: %v", err)
	}
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.bodies) != 0 {
			t.Error("the request reached the server")
		}
	})
}

func TestTheTokenNeedsMode0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if token, err := ReadToken(path); err != nil || token != "abc" {
		t.Errorf("%q, %v", token, err)
	}
	for _, mode := range []os.FileMode{0o644, 0o640, 0o400} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadToken(path); err == nil {
			t.Errorf("mode %o accepted", mode)
		}
	}
}

func TestConfig(t *testing.T) {
	example, err := LoadConfig("../../deploy/worker.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if example.Slots != 2 || example.Harnesses[0].Command != "claude" || time.Duration(example.TimeLimit) != time.Hour {
		t.Errorf("%+v", example)
	}
	if fast := example.Harnesses[0].Tiers["fast"]; fast.Model != "haiku" || fast.Effort != "low" {
		t.Errorf("tier fast: %+v", fast)
	}
	if strings.HasPrefix(example.Repositories, "~") {
		t.Errorf("repositories: %s", example.Repositories)
	}
	valid, err := os.ReadFile("../../deploy/worker.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"unknown field": {"slots:", "slot:"},
		"no slots":      {"slots: 2", "slots: 0"},
		"placeholders":  {"{owner}/{repo}", "x"},
		"fingerprint":   {"sha256:0", "sha1:0"},
		"other harness": {"harness: claude", "harness: other"},
		"two accounts":  {"[personal]", "[personal, work]"},
		"duration":      {"time_limit: 1h", "time_limit: -1h"},
	} {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		if err := os.WriteFile(path, []byte(strings.Replace(string(valid), change[0], change[1], 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLimitMessages(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for text, want := range map[string]string{
		"Claude AI usage limit reached|1797681600":                      "2026-12-19T12:00:00Z",
		"You've hit your session limit · resets 3pm (Europe/Zurich)":    "2026-12-19T14:00:00Z",
		"You've hit your session limit · resets 9:30am (UTC)":           "2026-12-20T09:30:00Z",
		"You've hit your weekly limit · resets Jan 2, 5pm (UTC)":        "2027-01-02T17:00:00Z",
		"5-hour limit reached ∙ resets 12pm (UTC)":                      "2026-12-19T12:00:00Z",
		"You've hit your session limit":                                 "2026-12-19T11:00:00Z",
		"the test expects the rate limit to be reached and then resets": "",
	} {
		reset, ok := parseLimit(text, now)
		got := ""
		if ok {
			got = reset.Format(time.RFC3339)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestConfigRefusesTwoEfforts(t *testing.T) {
	valid, err := os.ReadFile("../../deploy/worker.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const harnessArgs = "args: [--permission-mode, auto]"
	load := func(changes ...string) (Config, error) {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		text := strings.NewReplacer(changes...).Replace(string(valid))
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadConfig(path)
	}
	c, err := load()
	if err != nil || c.Harnesses[0].Tiers["standard"].Effort != "medium" {
		t.Fatalf("%v: %+v", err, c.Harnesses)
	}
	for name, test := range map[string]struct {
		tier    string
		changes []string
	}{
		"args of the tier":    {"strong", []string{"effort: high", "effort: high\n        args: [--effort, low]"}},
		"args of the harness": {"fast", []string{harnessArgs, "args: [--effort, low]"}},
		"value in one":        {"strong", []string{"effort: high", "effort: high\n        args: [--effort=low]"}},
	} {
		_, err := load(test.changes...)
		if err == nil || !strings.Contains(err.Error(), `tier "`+test.tier+`"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Without the key the argument stays allowed.
	if _, err := load("effort: low", "args: [--effort, low]", "effort: medium", "args: [--effort, medium]", "effort: high", "args: [--effort=max]"); err != nil {
		t.Error(err)
	}
}
