package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// pipes are the two ends of an exchange in one process.
func pipes(t *testing.T) (worker, helper *Peer) {
	t.Helper()
	controlRead, controlWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	statusRead, statusWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	return &Peer{In: statusRead, Out: controlWrite}, &Peer{In: controlRead, Out: statusWrite}
}

// helped has the worker of r start a helper that runs in this process, with the
// version "2.0.0" and the configuration of the worker.
func (r *exchangeRun) helped(starts *atomic.Int32, done chan error) {
	r.t.Helper()
	r.worker.exchange.Start = func() (*Peer, error) {
		starts.Add(1)
		mine, theirs := pipes(r.t)
		helper, err := New(Options{Dispatcher: r.dispatcher.server.URL, Token: testToken, Config: r.worker.config,
			Version: "2.0.0", Logger: slog.New(slog.NewTextHandler(r.fixture, nil)), Helps: theirs})
		if err != nil {
			return nil, err
		}
		helper.repos.gh, helper.repos.docker, helper.timing = r.worker.repos.gh, r.worker.repos.docker, r.worker.timing
		// In one process both have the same number, so the sweep of the helper
		// would take the sessions of the worker for those of an earlier run
		// and end them. A real helper spares them: their worker lives.
		helper.processes = func() ([]process, error) { return nil, nil }
		go func() { done <- helper.Run(context.Background(), nil) }()
		return mine, nil
	}
}

func second(id, repo string) protocol.Job {
	next := job("release")
	next.JobID, next.LeaseID, next.Session.Repo = "job-"+id, "lease-"+id, repo
	next.Session.Ref = "feat/" + id
	return next
}

func TestAHelperPullsWithinWhatTheWorkerHolds(t *testing.T) {
	var starts atomic.Int32
	helperDone := make(chan error, 1)
	var r *exchangeRun
	r = startExchange(t, func(c *Config) {
		c.Shares = []Share{{Repo: "owner/repo", Slots: 1}, {Repo: "owner/other", Slots: 1}}
	})
	r.helped(&starts, helperDone)
	// What the old process knows and the helper must not take back.
	slots := 2
	r.dispatcher.snapshot(func() {
		r.dispatcher.settings = &protocol.SentSettings{Revision: 7, WorkerValues: protocol.WorkerValues{Slots: &slots}}
	})
	waitFor(t, "settings", func() bool { return r.worker.inForce().revision == 7 })
	waitFor(t, "kept worktrees counted", func() bool { return r.worker.kept.figures() != nil })
	var before int
	r.dispatcher.snapshot(func() { before = len(r.dispatcher.registrations) })
	r.ask()
	waitFor(t, "helper", func() bool { return r.logged("the new version takes new jobs") })
	var first protocol.RegisterRequest
	r.dispatcher.snapshot(func() {
		for _, got := range r.dispatcher.registrations[before:] {
			if got.Version == "2.0.0" {
				first = got
				break
			}
		}
	})
	if first.Revision == nil || *first.Revision != 7 || first.KeptWorktrees == nil || first.Slots != 2 {
		t.Errorf("the first registration of the helper: %+v", first)
	}
	// The share of the session of the old process is used up.
	var asked []string
	waitFor(t, "pull of the helper", func() bool {
		r.dispatcher.snapshot(func() {
			if p := r.dispatcher.pulls[len(r.dispatcher.pulls)-1]; p.FreeSlots == 1 && p.Repos != nil {
				asked = p.Repos
			}
		})
		return asked != nil
	})
	if !slices.Equal(asked, []string{"owner/other"}) {
		t.Errorf("asked for %v", asked)
	}
	r.dispatcher.snapshot(func() { r.dispatcher.jobs = []protocol.Job{second("18", "owner/repo")} })
	waitFor(t, "session of the helper", func() bool { return len(r.sessions()) == 2 })
	// Both together hold as many as there are slots: nobody pulls.
	time.Sleep(100 * time.Millisecond)
	pulls, _ := r.count()
	time.Sleep(200 * time.Millisecond)
	if after, _ := r.count(); after != pulls {
		t.Errorf("%d pulls with every slot held", after-pulls)
	}
	// A further request starts no second helper.
	r.requests <- os.Interrupt
	time.Sleep(100 * time.Millisecond)
	if starts.Load() != 1 {
		t.Errorf("%d helpers", starts.Load())
	}
	// Only the helper registers meanwhile, so the dispatcher keeps its version.
	var from int
	r.dispatcher.snapshot(func() {
		from = len(r.dispatcher.registrations)
		r.dispatcher.settings = &protocol.SentSettings{Revision: 8, WorkerValues: protocol.WorkerValues{Slots: &slots}}
	})
	waitFor(t, "registration after the change", func() bool {
		var found bool
		r.dispatcher.snapshot(func() {
			found = slices.ContainsFunc(r.dispatcher.registrations[from:], func(g protocol.RegisterRequest) bool { return *g.Revision == 8 })
		})
		return found
	})
	time.Sleep(100 * time.Millisecond)
	r.dispatcher.snapshot(func() {
		for _, got := range r.dispatcher.registrations[from:] {
			if got.Version != "2.0.0" {
				t.Errorf("registered again: %+v", got)
			}
		}
	})
	r.release()
	r.wait()
	select {
	case err := <-helperDone:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the helper did not end")
	}
	if r.execs.Load() != 1 {
		t.Errorf("%d execs", r.execs.Load())
	}
}

func TestAHelperKnowsTheAccountLimits(t *testing.T) {
	var starts atomic.Int32
	helperDone := make(chan error, 1)
	r := startExchange(t)
	r.helped(&starts, helperDone)
	r.ask()
	waitFor(t, "helper", func() bool { return r.logged("the new version takes new jobs") })
	atLimit := func() (found bool) {
		r.dispatcher.snapshot(func() {
			a := r.dispatcher.pulls[len(r.dispatcher.pulls)-1].Accounts
			found = len(a) == 1 && a[0].AtLimit
		})
		return found
	}
	if atLimit() {
		t.Fatal("at its limit before any session said so")
	}
	// As a session of the old process does when it meets the limit.
	r.worker.limits.set(Harness{Harness: "claude"}, time.Now().Add(time.Hour))
	r.worker.tell()
	waitFor(t, "the helper to know the limit", atLimit)
	r.release()
	r.wait()
	<-helperDone
}

func TestAHelperThatDoesNotComeUp(t *testing.T) {
	for name, tc := range map[string]struct {
		start func(t *testing.T) (*Peer, error)
		want  string
	}{
		"does not start": {func(*testing.T) (*Peer, error) { return nil, errors.New("no such binary") }, "no such binary"},
		"ends at once": {func(t *testing.T) (*Peer, error) {
			mine, theirs := pipes(t)
			go func() {
				_, _ = theirs.In.Read(make([]byte, 1))
				theirs.send(note{Kind: noteFailed, Why: "the register was refused"})
				_ = theirs.Out.Close()
				_, _ = io.Copy(io.Discard, theirs.In)
			}()
			return mine, nil
		}, "the register was refused"},
		"is not registered in time": {func(t *testing.T) (*Peer, error) {
			mine, theirs := pipes(t)
			go func() {
				_, _ = io.Copy(io.Discard, theirs.In)
				_ = theirs.Out.Close()
			}()
			return mine, nil
		}, "not registered within"},
	} {
		t.Run(name, func(t *testing.T) {
			r := startExchange(t)
			r.worker.timing.helperStart = 300 * time.Millisecond
			var starts atomic.Int32
			r.worker.exchange.Start = func() (*Peer, error) {
				starts.Add(1)
				return tc.start(t)
			}
			r.ask()
			waitFor(t, "the reason", func() bool { return r.logged("no helper runs") && r.logged(tc.want) })
			pulls, heartbeats := r.count()
			waitFor(t, "heartbeats", func() bool { _, h := r.count(); return h >= heartbeats+3 })
			if after, _ := r.count(); after != pulls || r.execs.Load() != 0 {
				t.Errorf("%d pulls, %d execs while it waits", after-pulls, r.execs.Load())
			}
			r.release()
			r.wait()
			if r.execs.Load() != 1 || starts.Load() != 1 {
				t.Errorf("%d execs, %d starts", r.execs.Load(), starts.Load())
			}
		})
	}
}

func TestARefusedBinaryStartsNoHelper(t *testing.T) {
	r := startExchange(t)
	var starts atomic.Int32
	r.worker.exchange.Start = func() (*Peer, error) { starts.Add(1); return nil, errors.New("started") }
	r.refuse.Store(true)
	r.ask()
	waitFor(t, "reason", func() bool { return r.logged("the configuration is refused") })
	pulls, _ := r.count()
	waitFor(t, "pulls", func() bool { after, _ := r.count(); return after > pulls+1 })
	if starts.Load() != 0 {
		t.Error("a helper was started")
	}
	r.release()
}

// What the process that follows gets: the settings and kept worktrees of the
// note that the helper pulls no more, and what it says until the exec.
func TestTheHandoverHoldsWhatTheHelperSaidLast(t *testing.T) {
	r := startExchange(t)
	mine, theirs := pipes(t)
	limited := shared{Sessions: map[string]int{"owner/repo": 1}, Resets: map[string]time.Time{"claude": time.Now().Add(time.Hour).UTC()}}
	go func() {
		for n := range theirs.receive() {
			switch n.Kind {
			case noteState:
				theirs.send(note{Kind: noteReady})
			case noteDrain:
				theirs.send(note{Kind: noteDrained, State: &shared{
					Sessions: map[string]int{"owner/repo": 2},
					Kept:     &sharedKept{Worktrees: 5, Bytes: 100},
					Settings: []byte(`{"revision":9}`),
				}})
			case noteStop:
				_ = theirs.Out.Close()
			}
		}
	}()
	waitFor(t, "kept worktrees counted", func() bool { return r.worker.kept.figures() != nil })
	r.worker.exchange.Start = func() (*Peer, error) { return mine, nil }
	check := r.worker.exchange.Check
	r.worker.exchange.Check = func(ctx context.Context) (string, error) {
		// The second check is the one right before the exec.
		if r.checks.Load() == 1 {
			theirs.send(note{Kind: noteState, State: &limited})
			for deadline := time.Now().Add(5 * time.Second); len(mine.notes) == 0 && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
		}
		return check(ctx)
	}
	handed := make(chan []string, 1)
	exec := r.worker.exchange.Exec
	r.worker.exchange.Exec = func(ctx context.Context, env []string) error {
		handed <- env
		return exec(ctx, env)
	}
	r.ask()
	waitFor(t, "helper", func() bool { return r.logged("the new version takes new jobs") })
	r.release()
	r.wait()
	var got handover
	select {
	case env := <-handed:
		_, value, _ := strings.Cut(env[0], "=")
		if err := json.Unmarshal([]byte(value), &got); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("no exec")
	}
	if k := got.State.Kept; k == nil || k.Worktrees != 5 {
		t.Errorf("kept worktrees: %+v", k)
	}
	var sent protocol.SentSettings
	if err := json.Unmarshal(got.State.Settings, &sent); err != nil || sent.Revision != 9 {
		t.Errorf("settings: %s", got.State.Settings)
	}
	if total(got.State.Sessions) != 1 || len(got.State.Resets) != 1 {
		t.Errorf("sessions %v, limits %v", got.State.Sessions, got.State.Resets)
	}
}

// The process that follows asks the helper again and pulls with its answer: what
// the helper said during the exec is lost.
func TestTheProcessThatFollowsAsksTheHelperBeforeItPulls(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Slots = 2
	mine, theirs := pipes(t)
	f.worker.from = &Handover{Helper: mine, state: shared{Sessions: map[string]int{"owner/repo": 1}}}
	asked, answer := make(chan struct{}), make(chan struct{})
	go func() {
		for n := range theirs.receive() {
			switch n.Kind {
			case noteAsk:
				close(asked)
				<-answer
				theirs.send(note{Kind: noteAnswer, State: &shared{Resets: map[string]time.Time{"claude": time.Now().Add(time.Hour)}}})
			case noteStop:
				_ = theirs.Out.Close()
			}
		}
	}()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, nil) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the helper was not asked")
	}
	waitFor(t, "registration", func() bool {
		var n int
		f.dispatcher.snapshot(func() { n = len(f.dispatcher.registrations) })
		return n > 0
	})
	time.Sleep(200 * time.Millisecond)
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.pulls) != 0 {
			t.Errorf("%d pulls before the answer", len(f.dispatcher.pulls))
		}
	})
	close(answer)
	var first protocol.PullRequest
	waitFor(t, "pull", func() (found bool) {
		f.dispatcher.snapshot(func() {
			if found = len(f.dispatcher.pulls) > 0; found {
				first = f.dispatcher.pulls[0]
			}
		})
		return found
	})
	if first.FreeSlots != 2 || len(first.Accounts) != 1 || !first.Accounts[0].AtLimit {
		t.Errorf("the first pull: %+v", first)
	}
}

func TestAHelperSaysAgainWhatItHolds(t *testing.T) {
	f := newFixture(t)
	mine, theirs := pipes(t)
	f.worker.helps = theirs
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(context.Background(), nil) }()
	reset := time.Now().Add(time.Hour).UTC()
	mine.send(note{Kind: noteState, State: &shared{Resets: map[string]time.Time{"claude": reset}}})
	mine.send(note{Kind: noteAsk})
	timeout := time.After(10 * time.Second)
	for answered := false; !answered; {
		select {
		case n, ok := <-mine.receive():
			if !ok {
				t.Fatal("the helper ended")
			}
			if answered = n.Kind == noteAnswer; answered && (n.State == nil || !n.State.Resets["claude"].Equal(reset)) {
				t.Errorf("answer: %+v", n.State)
			}
		case <-timeout:
			t.Fatal("no answer")
		}
	}
	mine.send(note{Kind: noteStop})
	for range mine.receive() {
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestHandoverIsReadOnceAndKeepsWhatItSays(t *testing.T) {
	state := shared{Sessions: map[string]int{"owner/repo": 2}, Resets: map[string]time.Time{"claude": time.Now().Add(time.Hour).UTC()}}
	env, undo, err := Handover{state: state}.environment()
	if err != nil {
		t.Fatal(err)
	}
	undo()
	name, value, _ := strings.Cut(env[0], "=")
	t.Setenv(name, value)
	helps, from, err := Inherited()
	if err != nil || helps != nil || from == nil || from.Helper != nil || total(from.state.Sessions) != 2 || len(from.state.Resets) != 1 {
		t.Errorf("%v %+v %v", helps, from, err)
	}
	if _, from, _ := Inherited(); from != nil || os.Getenv(name) != "" {
		t.Error("the variable stays")
	}
}
