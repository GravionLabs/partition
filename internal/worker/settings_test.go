package worker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func ptr[T any](v T) *T { return &v }

func sent(revision int64, v protocol.WorkerValues) *protocol.SentSettings {
	return &protocol.SentSettings{Revision: revision, WorkerValues: v}
}

// send makes the fake dispatcher answer with these settings from now on.
func (f *fixture) send(revision int64, v protocol.WorkerValues) {
	f.dispatcher.snapshot(func() { f.dispatcher.settings = sent(revision, v) })
}

// registered waits for a registration that names the revision and returns it.
func (f *fixture) registered(revision int64) protocol.RegisterRequest {
	f.t.Helper()
	var out protocol.RegisterRequest
	waitFor(f.t, "registration with the revision", func() (found bool) {
		f.dispatcher.snapshot(func() {
			for _, r := range f.dispatcher.registrations {
				if r.Revision != nil && *r.Revision == revision {
					out, found = r, true
				}
			}
		})
		return found
	})
	return out
}

// inForceAt waits until the worker applies the revision.
func (f *fixture) inForceAt(revision int64) {
	f.t.Helper()
	waitFor(f.t, "settings applied", func() bool { return f.worker.inForce().revision == revision })
}

func (f *fixture) log() string {
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	return f.logs.String()
}

func (f *fixture) apply(revision int64, v protocol.WorkerValues) inForce {
	f.worker.apply(uint64(revision), sent(revision, v))
	return f.worker.inForce()
}

func refusedKeys(in inForce) []string {
	var out []string
	for _, r := range in.refused {
		out = append(out, r.Key)
	}
	return out
}

func TestAnInvalidSettingIsRefusedAndTheOthersApply(t *testing.T) {
	f := newFixture(t)
	f.apply(1, protocol.WorkerValues{Slots: ptr(3)})
	in := f.apply(2, protocol.WorkerValues{Slots: ptr(0), Grace: ptr("1m"), TimeLimit: ptr("no"),
		Shares: &[]Share{{Repo: "owner/a", Slots: 4}}})
	if in.slots != 3 || in.grace != time.Minute || in.timeLimit != DefaultTimeLimit || in.shares != nil {
		t.Errorf("%+v", in)
	}
	if got := refusedKeys(in); !slices.Equal(got, []string{keySlots, keyShares, keyTimeLimit}) {
		t.Errorf("refused %v", got)
	}
}

// loadFile loads a worker.yaml with the keys every one needs and more.
func loadFile(t *testing.T, more string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker.yaml")
	text := "repositories: /src/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) + "\n" + more
	if !strings.Contains(more, "harnesses:") {
		text += "harnesses: [{harness: claude, accounts: [a]}]\n"
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadConfig(path)
}

// with gives the worker of the fixture the settings of a file.
func (f *fixture) with(more string) {
	f.t.Helper()
	c, err := loadFile(f.t, more)
	if err != nil {
		f.t.Fatal(err)
	}
	was := f.worker.config
	c.Repositories, c.Fingerprint, c.Inherit = was.Repositories, was.Fingerprint, was.Inherit
	// Never the claude of the machine.
	c.Harnesses[0].Command = was.Harnesses[0].Command
	f.worker.config = c
}

func TestAWorkerWithoutAnyValueRunsWithTheBuiltInOnes(t *testing.T) {
	f := newFixture(t)
	f.with("")
	in := f.apply(1, protocol.WorkerValues{})
	if in.slots != 1 || in.shares != nil || !in.lend || in.timeLimit != time.Hour || in.grace != 10*time.Minute || in.refused != nil {
		t.Errorf("%+v", in)
	}
}

func TestSlotsOfZeroInTheFileAreRefusedAndSharesMayHaveTheirSlotsInTheStore(t *testing.T) {
	if _, err := loadFile(t, "slots: 0\n"); err == nil || !strings.Contains(err.Error(), "at least 1") {
		t.Errorf("slots: 0: %v", err)
	}
	if _, err := loadFile(t, "shares: [{repo: a/b, slots: 2}]\n"); err != nil {
		t.Errorf("shares alone: %v", err)
	}
	if _, err := loadFile(t, "slots: 1\nshares: [{repo: a/b, slots: 2}]\n"); err == nil {
		t.Error("shares above the slots of the file pass")
	}
}

func TestAMovedKeyOfTheFileHoldsUntilTheStoreHasAValue(t *testing.T) {
	f := newFixture(t)
	f.with("slots: 2\ntime_limit: 3h\nharnesses: [{harness: claude, accounts: [a], tiers: {strong: {model: x, effort: high}}}]\n")
	const warned = "keys of worker.yaml are ignored"
	in := f.apply(1, protocol.WorkerValues{Grace: ptr("1m")})
	if in.slots != 2 || in.timeLimit != 3*time.Hour || in.grace != time.Minute || f.tier("strong") != (protocol.TierValues{Model: "x", Effort: "high"}) {
		t.Fatalf("%+v", in)
	}
	// The file sets no grace, and the rest has no value in the store.
	if log := f.log(); strings.Contains(log, warned) {
		t.Errorf("log: %s", log)
	}
	in = f.apply(2, protocol.WorkerValues{Slots: ptr(5), Tiers: tierValues{"claude": {"strong": {Model: "y"}}}})
	if in.slots != 5 || in.timeLimit != 3*time.Hour || f.tier("strong") != (protocol.TierValues{Model: "y", Effort: "high"}) {
		t.Errorf("%+v", in)
	}
	if log := f.log(); !strings.Contains(log, warned) || !strings.Contains(log, "partition settings worker") ||
		!strings.Contains(log, `keys="slots, harnesses[claude].tiers.strong.model"`) {
		t.Errorf("log: %s", log)
	}
	if in := f.apply(3, protocol.WorkerValues{}); in.slots != 2 {
		t.Errorf("without a value: %+v", in)
	}
}

func TestTheKeysThatAreGoneAreNamedAndDoNothing(t *testing.T) {
	f := startSlots(t, 1)
	f.with("slots: 5\nmax_slots: 2\nroot: relative\nharnesses: [{harness: claude, accounts: [a], models: [opus]}]\n")
	f.send(1, standard("sonnet", ""))
	f.run()
	if r := f.registered(1); r.Slots != 5 || r.Refused != nil {
		t.Errorf("%+v", r)
	}
	if !strings.Contains(f.log(), `keys="max_slots, root, harnesses[claude].models"`) {
		t.Errorf("log: %s", f.log())
	}
}

func TestAWorkerThatLosesTheDispatcherKeepsTheLastValues(t *testing.T) {
	f := startSlots(t, 1)
	f.send(5, protocol.WorkerValues{Slots: ptr(2)})
	f.queue("owner/repo", 1)
	f.run()
	f.running(1)
	f.inForceAt(5)
	f.dispatcher.server.CloseClientConnections()
	_ = f.dispatcher.server.Listener.Close()
	waitFor(t, "a failed pull", func() bool { return strings.Contains(f.log(), "pull failed") })
	if in := f.worker.inForce(); in.revision != 5 || in.slots != 2 {
		t.Errorf("%+v", in)
	}
	f.release("repo")
}

// What the dispatcher of the release before sends: paths too, and for a worker
// without settings only the revision.
func TestAWorkerWorksWithTheDispatcherOfTheReleaseBefore(t *testing.T) {
	f := newFixture(t)
	file := f.worker.config.places()
	var resp protocol.PullResponse
	body := `{"protocol_version":1,"job":null,"settings":{"revision":3,"slots":2,"shares":[{"repo":"o/r","slots":1}],"lend":false,` +
		`"time_limit":"2h","grace":"1m","repositories":"New/{owner}/{repo}","worktree_dir":"trees",` +
		`"tiers":{"claude":{"standard":{"model":"opus","effort":"high"}}}}}`
	if err := protocol.Decode([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	f.worker.asking()(resp.Settings, "")
	in := f.worker.inForce()
	if in.revision != 3 || in.slots != 2 || in.lend || in.timeLimit != 2*time.Hour || len(in.refused) != 0 ||
		f.tier("standard") != (protocol.TierValues{Model: "opus", Effort: "high"}) {
		t.Errorf("%+v", in)
	}
	if f.worker.config.places() != file {
		t.Errorf("places %+v", f.worker.config.places())
	}
	// Its schema of a registration is the one of today, without a key it lacks.
	raw, err := protocol.Encode(f.worker.registration())
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Harnesses []map[string]any `json:"harnesses"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	for key := range sent.Harnesses[0] {
		if !slices.Contains([]string{"harness", "accounts", "models", "tiers", "efforts"}, key) {
			t.Errorf("the harness has %s", key)
		}
	}
}

// startSlots runs a worker whose sessions of owner/repo hang until released.
func startSlots(t *testing.T, slots int) *shareFixture {
	t.Helper()
	f := newShareFixture(t, nil, nil)
	f.worker.config.Slots = slots
	return f
}

func (f *shareFixture) running(n int) {
	f.t.Helper()
	waitFor(f.t, "sessions", func() bool { return f.started()["repo"] == n })
}

func TestMoreSlotsThanAtTheStartWork(t *testing.T) {
	f := startSlots(t, 1)
	f.queue("owner/repo", 3)
	f.run()
	f.running(1)
	// The answer of a heartbeat brings it, while no slot is free.
	f.send(5, protocol.WorkerValues{Slots: ptr(3)})
	f.running(3)
	if r := f.registered(5); r.Slots != 3 {
		t.Errorf("registration %+v", r)
	}
	// Every session ends and is counted, though the start had one slot.
	for range 3 {
		f.release("repo")
	}
	waitFor(t, "results", func() (done bool) {
		f.dispatcher.snapshot(func() { done = len(f.dispatcher.results) == 3 })
		return done
	})
}

func TestFewerSlotsLetTheRunningSessionsEnd(t *testing.T) {
	f := startSlots(t, 2)
	f.queue("owner/repo", 3)
	f.run()
	f.running(2)
	f.send(5, protocol.WorkerValues{Slots: ptr(1)})
	f.inForceAt(5)
	f.release("repo")
	f.idleResults(1)
	f.running(2)
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.jobs) != 1 {
			t.Errorf("%d jobs left, want 1", len(f.dispatcher.jobs))
		}
		for _, r := range f.dispatcher.results {
			if r.Outcome != protocol.OutcomeSucceeded {
				t.Errorf("result %+v", r)
			}
		}
	})
	f.release("repo")
	f.running(3)
}

// idleResults waits for n results and a while longer.
func (f *shareFixture) idleResults(n int) {
	f.t.Helper()
	waitFor(f.t, "results", func() (done bool) {
		f.dispatcher.snapshot(func() { done = len(f.dispatcher.results) == n })
		return done
	})
	time.Sleep(200 * time.Millisecond)
}

// notHandedOut checks that the dispatcher still has n jobs: a session is seen
// only after its clone is ready.
func (f *shareFixture) notHandedOut(n int) {
	f.t.Helper()
	f.dispatcher.snapshot(func() {
		if got := len(f.dispatcher.jobs); got != n {
			f.t.Fatalf("%d jobs with the dispatcher, want %d", got, n)
		}
	})
}

func TestANewLendHoldsForTheNextPulls(t *testing.T) {
	f := startSlots(t, 2)
	f.send(1, protocol.WorkerValues{Shares: &[]Share{{Repo: "owner/a", Slots: 2}}, Lend: ptr(false)})
	f.queue("owner/b", 1)
	f.run()
	f.idle()
	f.notHandedOut(1)
	f.send(2, protocol.WorkerValues{Shares: &[]Share{{Repo: "owner/a", Slots: 2}}, Lend: ptr(true)})
	f.await(0, 1)
}

// New settings with the answer of the first pull must not meet a second one
// that was decided with those before.
func TestNoSecondPullAfterNewSettingsCameWithTheFirst(t *testing.T) {
	shares := &[]Share{{Repo: "owner/a", Slots: 1}}
	for name, next := range map[string]protocol.WorkerValues{
		"lend":  {Slots: ptr(2), Shares: shares, Lend: ptr(false)},
		"slots": {Slots: ptr(1), Shares: shares, Lend: ptr(true)},
	} {
		t.Run(name, func(t *testing.T) {
			f := startSlots(t, 2)
			before := f.apply(1, protocol.WorkerValues{Slots: ptr(2), Shares: shares, Lend: ptr(true)})
			f.queue("owner/b", 1)
			f.send(2, next)
			// One session of another repository runs, one slot is free.
			job, err := f.worker.pullShared(context.Background(), before, 1, map[string]int{"owner/c": 1})
			if err != nil || job != nil {
				t.Fatalf("job %+v, %v", job, err)
			}
			f.notHandedOut(1)
			f.dispatcher.snapshot(func() {
				if n := len(f.dispatcher.pulls); n != 1 {
					t.Errorf("%d pulls, want 1", n)
				}
			})
			select {
			case <-f.worker.settings.wake:
			default:
				t.Error("the loop is not woken to decide again")
			}
		})
	}
}

func TestNewSharesHoldForTheNextPulls(t *testing.T) {
	f := startSlots(t, 2)
	f.send(1, protocol.WorkerValues{Shares: &[]Share{{Repo: "owner/a", Slots: 2}}, Lend: ptr(false)})
	f.queue("owner/b", 1)
	f.run()
	f.idle()
	f.notHandedOut(1)
	f.send(2, protocol.WorkerValues{Shares: &[]Share{{Repo: "owner/b", Slots: 2}}, Lend: ptr(false)})
	f.await(0, 1)
}

func TestANewTimeLimitDoesNotChangeARunningSession(t *testing.T) {
	f := startSlots(t, 2)
	f.queue("owner/repo", 1)
	f.run()
	f.running(1)
	f.send(5, protocol.WorkerValues{TimeLimit: ptr("100ms")})
	f.inForceAt(5)
	f.queue("owner/repo", 1)
	// The next session is stopped at the new limit, the running one is not.
	f.idleResults(1)
	// The stopped session may have ended before it left its marker, so every
	// marker there is gets released.
	for range f.started()["repo"] {
		f.release("repo")
	}
	f.idleResults(2)
	f.dispatcher.snapshot(func() {
		first, second := f.dispatcher.results[0], f.dispatcher.results[1]
		if first.Outcome != protocol.OutcomeFailed || !strings.Contains(first.Summary, "time limit") {
			t.Errorf("the next session: %+v", first)
		}
		if second.Outcome != protocol.OutcomeSucceeded {
			t.Errorf("the running session: %+v", second)
		}
	})
}

func TestANewGraceHoldsFromTheNextSessionOn(t *testing.T) {
	f := startSlots(t, 2)
	f.queue("owner/repo", 1)
	ctx, stop := context.WithCancel(context.Background())
	now, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, now) }()
	t.Cleanup(stop)
	f.running(1)
	f.send(5, protocol.WorkerValues{Grace: ptr("50ms")})
	f.inForceAt(5)
	f.queue("owner/repo", 1)
	f.running(2)
	stop()
	// The second one ends after its grace, the first still has ten minutes.
	f.idleResults(1)
	f.dispatcher.snapshot(func() {
		if r := f.dispatcher.results[0]; r.Outcome != protocol.OutcomeCancelled {
			t.Errorf("result %+v", r)
		}
	})
	close(now)
	finish(t, done)
}

func TestADispatcherThatSendsNoSettingsChangesNothing(t *testing.T) {
	f := startSlots(t, 1)
	f.queue("owner/repo", 1)
	f.run()
	f.running(1)
	f.release("repo")
	f.idleResults(1)
	f.dispatcher.snapshot(func() {
		// A second one only says what the worker keeps.
		r := f.dispatcher.registrations
		if len(r) == 0 || len(r) > 2 || len(r) == 2 && r[1].KeptWorktrees == nil {
			t.Fatalf("registrations %+v", r)
		}
		for _, one := range r {
			if one.Slots != 1 || *one.Revision != 0 || one.Refused != nil {
				t.Errorf("registration %+v", one)
			}
		}
	})
	if in := f.worker.inForce(); in.slots != 1 {
		t.Errorf("%+v", in)
	}
}

func TestALaterAnswerIsNotUndoneByAnEarlierOne(t *testing.T) {
	f := newFixture(t)
	earlier := f.worker.asking()
	later := f.worker.asking()
	later(sent(2, protocol.WorkerValues{Slots: ptr(2)}), "1.2.0")
	earlier(sent(1, protocol.WorkerValues{Slots: ptr(7)}), "1.1.0")
	if v := f.worker.wanted.current(); v != "1.2.0" {
		t.Errorf("wanted version %q", v)
	}
	later(nil, "")
	if in := f.worker.inForce(); in.revision != 2 || in.slots != 2 {
		t.Errorf("%+v", in)
	}
}

func TestTheWorkerRegistersAgainAfterAChangeAndAFailureStopsNothing(t *testing.T) {
	f := startSlots(t, 2)
	f.queue("owner/repo", 1)
	f.run()
	f.running(1)
	f.dispatcher.snapshot(func() { f.dispatcher.refuseRegisters = 30 })
	f.send(7, protocol.WorkerValues{TimeLimit: ptr("no"), Grace: ptr("1m")})
	f.inForceAt(7)
	// Pulls go on while the registration fails, and the session runs.
	f.queue("owner/repo", 1)
	f.running(2)
	r := f.registered(7)
	if r.Slots != 2 || len(r.Refused) != 1 || r.Refused[0].Key != keyTimeLimit {
		t.Errorf("registration %+v", r)
	}
	f.release("repo")
	f.release("repo")
	f.idleResults(2)
	f.dispatcher.snapshot(func() {
		for _, r := range f.dispatcher.results {
			if r.Outcome != protocol.OutcomeSucceeded {
				t.Errorf("result %+v", r)
			}
		}
	})
}

// restarted is a second worker of the same configuration, as the process after
// an exchange or a restart.
func (f *fixture) restarted() {
	f.t.Helper()
	old := f.worker
	w, err := New(Options{Dispatcher: f.dispatcher.server.URL, Token: testToken, Config: old.config, Logger: old.log})
	if err != nil {
		f.t.Fatal(err)
	}
	w.repos.gh, w.timing = old.repos.gh, old.timing
	f.worker = w
}

func TestAfterAnExchangeTheSettingsAreAskedForAnew(t *testing.T) {
	r := startExchange(t)
	r.send(5, protocol.WorkerValues{Slots: ptr(3)})
	r.inForceAt(5)
	r.ask()
	r.release()
	r.wait()
	if r.execs.Load() != 1 {
		t.Fatalf("%d exchanges", r.execs.Load())
	}
	r.send(6, protocol.WorkerValues{Slots: ptr(4)})
	r.restarted()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.worker.Run(ctx, nil) }()
	if got := r.registered(6); got.Slots != 4 {
		t.Errorf("registration %+v", got)
	}
	stop()
	finish(t, done)
}

func TestTheAgeOfKeptWorktreesIsOnByDefaultAndChecked(t *testing.T) {
	f := newFixture(t)
	f.with("")
	const week = 168 * time.Hour
	if got := f.worker.inForce().removeKept; got != week {
		t.Errorf("without settings of the dispatcher: %v", got)
	}
	for i, tt := range []struct {
		value   *string
		want    time.Duration
		refused []string
	}{
		{nil, week, nil},
		{ptr("2h"), 2 * time.Hour, nil},
		// A refused value leaves the one before.
		{ptr("soon"), 2 * time.Hour, []string{keyKept}},
		{ptr(protocol.KeptOff), 0, nil},
		{ptr("-1h"), 0, []string{keyKept}},
		{nil, week, nil},
	} {
		in := f.apply(int64(i+1), protocol.WorkerValues{RemoveKeptAfter: tt.value})
		if in.removeKept != tt.want || !slices.Equal(refusedKeys(in), tt.refused) {
			t.Errorf("step %d: %v, refused %v", i, in.removeKept, refusedKeys(in))
		}
	}
}
