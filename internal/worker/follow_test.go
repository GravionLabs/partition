package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// tries are the versions a worker was told to follow.
type tries struct {
	mu   sync.Mutex
	seen []string
}

func (s *tries) add(version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, version)
}

func (s *tries) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

// runFollowing runs a worker with these hooks until the test ends, or stop.
func runFollowing(t *testing.T, f *fixture, follow Follow) (stop func()) {
	t.Helper()
	f.worker.versions = follow
	if f.worker.timing.follow == 0 {
		f.worker.timing.follow = time.Hour
	}
	f.worker.config.Grace = Duration(time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, nil) }()
	stop = sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(20 * time.Second):
			t.Error("the worker did not end")
		}
	})
	t.Cleanup(stop)
	return stop
}

func (d *fakeDispatcher) lastRegistration() (last protocol.RegisterRequest) {
	d.snapshot(func() {
		if n := len(d.registrations); n > 0 {
			last = d.registrations[n-1]
		}
	})
	return last
}

func TestEveryAnswerCanAskForAVersion(t *testing.T) {
	for _, path := range []string{protocol.PathRegister, protocol.PathPull, protocol.PathHeartbeat} {
		t.Run(path, func(t *testing.T) {
			f := newFixture(t)
			f.dispatcher.wanted, f.dispatcher.wantedIn = "1.2.0", path
			if path == protocol.PathHeartbeat {
				f.dispatcher.jobs = []protocol.Job{job("hang")}
			}
			var seen tries
			runFollowing(t, f, Follow{Allowed: true, Try: func(_ context.Context, v string) error {
				seen.add(v)
				// The dispatcher goes on asking, now in every answer: an answer
				// without the version, such as the one to the registration with
				// the refusal, would have it asked for anew and tried again.
				f.dispatcher.snapshot(func() { f.dispatcher.wantedIn = "" })
				return errors.New("the network\nis down")
			}})
			waitFor(t, "refusal", func() bool { return f.dispatcher.lastRegistration().RefusedVersion != nil })
			req := f.dispatcher.lastRegistration()
			if want := (protocol.RefusedVersion{Version: "1.2.0", Reason: "the network is down"}); *req.RefusedVersion != want {
				t.Errorf("refused %+v", *req.RefusedVersion)
			}
			if req.FollowsVersion == nil || !*req.FollowsVersion {
				t.Errorf("follows %v", req.FollowsVersion)
			}
			if got := seen.all(); !slices.Equal(got, []string{"1.2.0"}) {
				t.Errorf("tried %v", got)
			}
		})
	}
}

func TestARefusedVersionIsLookedAtAgainAfterAWhileAndAnotherOneAtOnce(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.follow = time.Hour
	f.dispatcher.wanted = "1.2.0"
	var seen tries
	runFollowing(t, f, Follow{Allowed: true, Try: func(_ context.Context, v string) error {
		seen.add(v)
		if v == "1.4.0" {
			return nil // it is that version already
		}
		return errors.New("refused")
	}})
	pulls := func() (n int) { f.dispatcher.snapshot(func() { n = len(f.dispatcher.pulls) }); return n }
	waitFor(t, "first try", func() bool { return len(seen.all()) == 1 })
	before := pulls()
	waitFor(t, "more answers", func() bool { return pulls() > before+5 })
	if got := seen.all(); len(got) != 1 {
		t.Errorf("tried again at once: %v", got)
	}
	f.dispatcher.snapshot(func() { f.dispatcher.wanted = "1.4.0" })
	waitFor(t, "second version", func() bool { return slices.Contains(seen.all(), "1.4.0") })
	waitFor(t, "no refusal", func() bool { return f.dispatcher.lastRegistration().RefusedVersion == nil })
}

// A person starts the update again: the dispatcher asked for nothing meanwhile
// and forgot the refusal, so the worker tries at once and says the same again.
func TestAVersionThatIsAskedForAnewIsTriedAtOnce(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.wanted = "1.2.0"
	refusals := func() (n int) {
		f.dispatcher.snapshot(func() {
			for _, r := range f.dispatcher.registrations {
				if r.RefusedVersion != nil {
					n++
				}
			}
		})
		return n
	}
	var seen tries
	second := make(chan int, 1) // the refusals told before the second attempt
	runFollowing(t, f, Follow{Allowed: true, Try: func(_ context.Context, v string) error {
		seen.add(v)
		if len(seen.all()) == 2 {
			second <- refusals()
		}
		return errors.New("refused")
	}})
	pulls := func() (n int) { f.dispatcher.snapshot(func() { n = len(f.dispatcher.pulls) }); return n }
	waitFor(t, "first refusal", func() bool { return refusals() >= 1 })
	signalOn(f.worker.settings.changed) // as when the kept worktrees are counted
	waitFor(t, "the same refusal again", func() bool { return refusals() >= 2 })
	f.dispatcher.snapshot(func() { f.dispatcher.wanted = "" })
	before := pulls()
	waitFor(t, "answers that ask for nothing", func() bool { return pulls() > before+2 })
	f.dispatcher.snapshot(func() { f.dispatcher.wanted = "1.2.0" })
	waitFor(t, "second attempt", func() bool { return len(seen.all()) == 2 })
	told := <-second
	waitFor(t, "second refusal", func() bool { return refusals() > told })
	if got := seen.all(); len(got) != 2 {
		t.Errorf("tried %v", got)
	}
}

// The dispatcher takes a refusal as the answer to the turn that runs, so one of
// the attempt before would stop the update that was started again.
func TestARegistrationDuringANewAttemptDoesNotCarryTheOldRefusal(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.wanted = "1.2.0"
	began := make(chan struct{})
	var seen tries
	runFollowing(t, f, Follow{Allowed: true, Try: func(ctx context.Context, v string) error {
		seen.add(v)
		if len(seen.all()) == 1 {
			return errors.New("no network")
		}
		close(began)
		<-ctx.Done()
		return ctx.Err()
	}})
	count := func() (pulls, registrations int) {
		f.dispatcher.snapshot(func() { pulls, registrations = len(f.dispatcher.pulls), len(f.dispatcher.registrations) })
		return pulls, registrations
	}
	waitFor(t, "first refusal", func() bool { return f.dispatcher.lastRegistration().RefusedVersion != nil })
	f.dispatcher.snapshot(func() { f.dispatcher.wanted = "" })
	before, _ := count()
	waitFor(t, "answers that ask for nothing", func() bool { pulls, _ := count(); return pulls > before+2 })
	f.dispatcher.snapshot(func() { f.dispatcher.wanted = "1.2.0" })
	<-began
	_, registered := count()
	signalOn(f.worker.settings.changed) // as when a session leaves a worktree
	waitFor(t, "registration during the attempt", func() bool { _, n := count(); return n > registered })
	if r := f.dispatcher.lastRegistration().RefusedVersion; r != nil {
		t.Errorf("the registration during the new attempt carries %+v", *r)
	}
}

func TestTheRefusalPassesAfterTheInterval(t *testing.T) {
	f := newFixture(t)
	f.worker.timing.follow = time.Millisecond
	f.dispatcher.wanted = "1.2.0"
	var seen tries
	runFollowing(t, f, Follow{Allowed: true, Try: func(_ context.Context, v string) error { seen.add(v); return errors.New("refused") }})
	waitFor(t, "second try", func() bool { return len(seen.all()) >= 2 })
}

// The last attempt of the process before is reported without a new answer that
// asks for it.
func TestTheWorkerReportsWhatTheProcessBeforeTried(t *testing.T) {
	f := newFixture(t)
	runFollowing(t, f, Follow{Allowed: true,
		Last: func(context.Context) (string, string) { return "1.2.0", "it did not come up" },
		Try:  func(context.Context, string) error { return nil }})
	waitFor(t, "report", func() bool {
		r := f.dispatcher.lastRegistration().RefusedVersion
		return r != nil && *r == protocol.RefusedVersion{Version: "1.2.0", Reason: "it did not come up"}
	})
}

func TestAStopEndsAnAttempt(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.wanted = "1.2.0"
	began, undone := make(chan struct{}), false
	stop := runFollowing(t, f, Follow{Allowed: true, Try: func(ctx context.Context, _ string) error {
		close(began)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		undone = true
		return ctx.Err()
	}})
	<-began
	stop()
	if !undone {
		t.Error("the worker ended before its attempt was undone")
	}
}

// A worker without the hooks is one whose file says nothing: it works as before
// and says that it does not follow.
func TestAWorkerThatDoesNotFollowWorksAsBefore(t *testing.T) {
	f := newFixture(t)
	f.dispatcher.wanted = "1.2.0"
	f.dispatcher.jobs = []protocol.Job{job("ok")}
	runFollowing(t, f, Follow{})
	waitFor(t, "result", func() (ok bool) { f.dispatcher.snapshot(func() { ok = len(f.dispatcher.results) == 1 }); return ok })
	if got := f.result(); got.Outcome != protocol.OutcomeSucceeded {
		t.Errorf("result %+v", got)
	}
	req := f.dispatcher.lastRegistration()
	if req.FollowsVersion == nil || *req.FollowsVersion || req.RefusedVersion != nil {
		t.Errorf("follows %v, refused %v", req.FollowsVersion, req.RefusedVersion)
	}
}

func TestFollowVersionIsOffByDefault(t *testing.T) {
	base := "repositories: /r/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) +
		"\nharnesses: [{harness: claude, accounts: [a]}]\n"
	for text, want := range map[string]bool{"": false, "follow_version: false\n": false, "follow_version: true\n": true} {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		if err := os.WriteFile(path, []byte(base+text), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := LoadConfig(path)
		if err != nil || c.FollowVersion != want {
			t.Errorf("%q: %v, %v", text, c.FollowVersion, err)
		}
	}
}
