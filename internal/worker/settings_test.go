package worker

import (
	"context"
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

// root makes the folder of the fixture the root of the worker.
func (f *fixture) root() string {
	f.worker.config.Root = filepath.Dir(filepath.Dir(filepath.Dir(f.clone)))
	f.worker.config.source = filepath.Join(f.worker.config.Root, "worker.yaml")
	return f.worker.config.Root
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

func TestRootAndMaxSlotsOfTheConfiguration(t *testing.T) {
	base := "slots: 2\nrepositories: /src/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) +
		"\nharnesses: [{harness: claude, accounts: [a]}]\n"
	load := func(extra string) (Config, error) {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		if err := os.WriteFile(path, []byte(base+extra), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadConfig(path)
	}
	if c, err := load(""); err != nil || c.Root != "" || c.MaxSlots != nil {
		t.Errorf("without both: %+v, %v", c, err)
	}
	t.Setenv("HOME", "/home/x")
	if c, err := load("root: ~/Source\nmax_slots: 2\n"); err != nil || c.Root != "/home/x/Source" || *c.MaxSlots != 2 {
		t.Errorf("with both: %+v, %v", c, err)
	}
	for extra, want := range map[string]string{
		"root: relative\n": "root must be", "max_slots: 0\n": "max_slots must be", "max_slots: 1\n": "above max_slots",
	} {
		if _, err := load(extra); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", extra, err)
		}
	}
}

func TestWithoutRootEveryPathIsRefusedAndWithoutMaxSlotsAnyNumberIsTaken(t *testing.T) {
	f := newFixture(t)
	file := f.worker.inForce().places
	in := f.apply(1, protocol.WorkerValues{Slots: ptr(1000), Repositories: ptr("New/{owner}/{repo}"), WorktreeDir: ptr("trees")})
	if in.slots != 1000 || !in.places.same(file) || in.places.root != "" {
		t.Errorf("%+v", in)
	}
	if got := refusedKeys(in); !slices.Equal(got, []string{keyRepositories, keyWorktreeDir}) || in.refused[0].Reason != noRoot || in.refused[1].Reason != noRoot {
		t.Errorf("refused %+v", in.refused)
	}
}

func TestASettingAboveMaxSlotsOrInvalidIsRefusedAndTheOthersApply(t *testing.T) {
	f := newFixture(t)
	f.worker.config.MaxSlots = ptr(3)
	if in := f.apply(1, protocol.WorkerValues{Slots: ptr(3)}); in.slots != 3 || len(in.refused) != 0 {
		t.Fatalf("at the bound: %+v", in)
	}
	in := f.apply(2, protocol.WorkerValues{Slots: ptr(4), Grace: ptr("1m"), TimeLimit: ptr("no"),
		Shares: &[]Share{{Repo: "owner/a", Slots: 4}}})
	if in.slots != 3 || in.grace != time.Minute || in.timeLimit != DefaultTimeLimit || in.shares != nil {
		t.Errorf("%+v", in)
	}
	if got := refusedKeys(in); !slices.Equal(got, []string{keySlots, keyShares, keyTimeLimit}) {
		t.Errorf("refused %v", got)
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

func TestAKeyOfTheFileHoldsOnlyWithoutAValueOfTheDispatcher(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Slots = 2
	if in := f.apply(1, protocol.WorkerValues{Slots: ptr(5), Grace: ptr("1m")}); in.slots != 5 || in.grace != time.Minute {
		t.Fatalf("%+v", in)
	}
	// The file sets no grace, so it is not named.
	if log := f.log(); !strings.Contains(log, "do not count") || !strings.Contains(log, "keys=slots\n") {
		t.Errorf("log: %s", log)
	}
	if in := f.apply(2, protocol.WorkerValues{}); in.slots != 2 || in.grace != DefaultGrace {
		t.Errorf("without a value: %+v", in)
	}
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
	if in := f.worker.inForce(); in.slots != 1 || in.places.root != "" {
		t.Errorf("%+v", in)
	}
}

func TestALaterAnswerIsNotUndoneByAnEarlierOne(t *testing.T) {
	f := newFixture(t)
	earlier := f.worker.asking()
	later := f.worker.asking()
	later(sent(2, protocol.WorkerValues{Slots: ptr(2)}))
	earlier(sent(1, protocol.WorkerValues{Slots: ptr(7)}))
	later(nil)
	if in := f.worker.inForce(); in.revision != 2 || in.slots != 2 {
		t.Errorf("%+v", in)
	}
}

func TestTheWorkerRegistersAgainAfterAChangeAndAFailureStopsNothing(t *testing.T) {
	f := startSlots(t, 2)
	f.worker.config.MaxSlots = ptr(4)
	f.queue("owner/repo", 1)
	f.run()
	f.running(1)
	f.dispatcher.snapshot(func() { f.dispatcher.refuseRegisters = 30 })
	f.send(7, protocol.WorkerValues{Slots: ptr(9), Grace: ptr("1m")})
	f.inForceAt(7)
	// Pulls go on while the registration fails, and the session runs.
	f.queue("owner/repo", 1)
	f.running(2)
	r := f.registered(7)
	if r.Slots != 2 || r.MaxSlots != 4 || len(r.Refused) != 1 || r.Refused[0].Key != keySlots {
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

func TestAPathIsRefusedOutsideRootOrWithoutWriteAccess(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	for name, tt := range map[string]struct {
		prepare      func(t *testing.T, f *fixture, root, outside string)
		repositories string
		worktreeDir  string
		key          string
		reason       string
	}{
		"clones behind a link out of root": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				symlink(t, outside, filepath.Join(root, "link"))
			},
			repositories: "link/{owner}/{repo}", key: keyRepositories, reason: outsideRoot,
		},
		"clones behind a link to nothing": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				symlink(t, filepath.Join(outside, "gone"), filepath.Join(root, "dangling"))
			},
			repositories: "dangling/{owner}/{repo}", key: keyRepositories, reason: unresolved,
		},
		"clones in a folder without write access": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				if err := os.Mkdir(filepath.Join(root, "locked"), 0o500); err != nil {
					t.Fatal(err)
				}
			},
			repositories: "locked/in/{owner}/{repo}", key: keyRepositories, reason: notWritable,
		},
		"an owner folder that is a link out of root": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				mkdir(t, filepath.Join(root, "New"), 0o755)
				symlink(t, outside, filepath.Join(root, "New", "owner"))
			},
			repositories: "New/{owner}/{repo}", key: keyRepositories, reason: outsideRoot,
		},
		"an owner folder without write access": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				mkdir(t, filepath.Join(root, "New"), 0o755)
				mkdir(t, filepath.Join(root, "New", "owner"), 0o500)
			},
			repositories: "New/{owner}/{repo}", key: keyRepositories, reason: notWritable,
		},
		"a clone that is a link out of root": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				git(t, outside, "init", "-q", "repo")
				mkdir(t, filepath.Join(root, "New"), 0o755)
				mkdir(t, filepath.Join(root, "New", "owner"), 0o755)
				symlink(t, filepath.Join(outside, "repo"), filepath.Join(root, "New", "owner", "repo"))
			},
			repositories: "New/{owner}/{repo}", key: keyRepositories, reason: outsideRoot,
		},
		"a clone without write access": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				mkdir(t, filepath.Join(root, "New"), 0o755)
				mkdir(t, filepath.Join(root, "New", "owner"), 0o755)
				clone := filepath.Join(root, "New", "owner", "repo")
				git(t, root, "init", "-q", clone)
				if err := os.Chmod(clone, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(clone, 0o755) })
			},
			repositories: "New/{owner}/{repo}", key: keyRepositories, reason: notWritable,
		},
		"worktrees behind a link out of root": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				f.prepare(job("ok"))
				symlink(t, outside, filepath.Join(f.clone, "away"))
			},
			worktreeDir: "away", key: keyWorktreeDir, reason: outsideRoot,
		},
		"worktrees in a folder without write access": {
			prepare: func(t *testing.T, f *fixture, root, outside string) {
				f.prepare(job("ok"))
				if err := os.Mkdir(filepath.Join(f.clone, "locked"), 0o500); err != nil {
					t.Fatal(err)
				}
			},
			worktreeDir: "locked", key: keyWorktreeDir, reason: notWritable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			root := f.root()
			tt.prepare(t, f, root, t.TempDir())
			before := f.worker.inForce().places
			v := protocol.WorkerValues{Slots: ptr(3)}
			if tt.repositories != "" {
				v.Repositories = &tt.repositories
			}
			if tt.worktreeDir != "" {
				v.WorktreeDir = &tt.worktreeDir
			}
			in := f.apply(1, v)
			if in.slots != 3 || !in.places.same(before) {
				t.Errorf("%+v", in)
			}
			if len(in.refused) != 1 || in.refused[0].Key != tt.key || in.refused[0].Reason != tt.reason {
				t.Errorf("refused %+v", in.refused)
			}
		})
	}
	t.Run("worktrees of clones that are not below root", func(t *testing.T) {
		f := newFixture(t)
		f.root()
		f.worker.config.Root = t.TempDir()
		in := f.apply(1, protocol.WorkerValues{WorktreeDir: ptr("trees")})
		if len(in.refused) != 1 || in.refused[0].Key != keyWorktreeDir || in.places.WorktreeDir != DefaultWorktreeDir {
			t.Errorf("%+v", in)
		}
	})
	t.Run("what is no folder of an owner does not count", func(t *testing.T) {
		f := newFixture(t)
		root := f.root()
		mkdir(t, filepath.Join(root, "New"), 0o755)
		mkdir(t, filepath.Join(root, "New", "lost+found"), 0o500)
		if err := os.WriteFile(filepath.Join(root, "New", "notes"), nil, 0o400); err != nil {
			t.Fatal(err)
		}
		if in := f.apply(1, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")}); len(in.refused) != 0 {
			t.Errorf("refused %+v", in.refused)
		}
	})
	t.Run("the path before of the dispatcher stays", func(t *testing.T) {
		f := newFixture(t)
		root := f.root()
		symlink(t, t.TempDir(), filepath.Join(root, "link"))
		f.apply(1, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")})
		in := f.apply(2, protocol.WorkerValues{Repositories: ptr("link/{owner}/{repo}")})
		if in.places.Repositories != filepath.Join(root, "New", "{owner}", "{repo}") || in.places.root != root {
			t.Errorf("%+v", in)
		}
	})
}

// mkdir makes one folder; the parent stays writable for the removal.
func mkdir(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(path, mode); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// A link that appears after the path was taken is found when the job starts and
// by the cleanup.
func TestAJobAndTheCleanupDoNotFollowALinkOutOfRoot(t *testing.T) {
	f := newFixture(t)
	root := f.root()
	in := f.apply(1, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")})
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "New"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, outside, filepath.Join(root, "New", "owner"))
	_, err := f.worker.repos.prepare(context.Background(), job("ok"), in.places)
	if causeOf(err) != "The clone or its worktree directory does not lie below the root of the worker." {
		t.Errorf("error %v", err)
	}
	if found, _ := os.ReadDir(outside); len(found) != 0 {
		t.Errorf("written outside: %v", found)
	}
	git(t, outside, "init", "-q", "repo")
	leftover := filepath.Join(outside, "repo", ".worktrees", "partition-a-b")
	if err := os.MkdirAll(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	f.worker.repos.sweep(context.Background(), in.places)
	if !strings.Contains(f.log(), "leftover worktrees not looked for") || !exists(leftover) {
		t.Errorf("log: %s", f.log())
	}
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

func TestAChangedPathLeavesTheOldOneAndNamesWhatIsThere(t *testing.T) {
	for name, tt := range map[string]struct {
		change protocol.WorkerValues
		where  func(f *fixture, root string) string
	}{
		"repositories": {
			change: protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")},
			where:  func(f *fixture, root string) string { return filepath.Join(root, "New", "owner", "repo", ".worktrees") },
		},
		"worktree_dir": {
			change: protocol.WorkerValues{WorktreeDir: ptr("trees")},
			where:  func(f *fixture, root string) string { return filepath.Join(f.clone, "trees") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			root := f.root()
			// Leaves a kept worktree with its branch.
			f.run(job("commit"))
			kept := f.worktrees()
			if len(kept) != 1 {
				t.Fatalf("worktrees %v", kept)
			}
			f.send(5, tt.change)

			start := func() (stop func()) {
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan error, 1)
				go func() { done <- f.worker.Run(ctx, nil) }()
				return func() {
					cancel()
					finish(t, done)
				}
			}
			named := func() {
				t.Helper()
				waitFor(t, "the log names what is left", func() bool {
					log := f.log()
					return strings.Contains(log, "left at a former path") && strings.Contains(log, kept[0]) &&
						strings.Contains(log, "partition/kept/job-17-lease-31")
				})
			}
			j := job("ok")
			j.JobID, j.LeaseID = "job-18", "lease-32"
			f.dispatcher.snapshot(func() { f.dispatcher.jobs = []protocol.Job{j} })
			stop := start()
			waitFor(t, "the next session", func() (done bool) {
				f.dispatcher.snapshot(func() { done = len(f.dispatcher.results) == 2 })
				return done
			})
			named()
			stop()
			if got, want := f.traced("pwd"), filepath.Join(tt.where(f, root), "partition-job-18-lease-32"); got != want {
				t.Errorf("the new session ran in %s, want %s", got, want)
			}

			f.logsMu.Lock()
			f.logs.Reset()
			f.logsMu.Unlock()
			f.restarted()
			stop = start()
			named()
			stop()
			if !exists(kept[0]) || git(t, f.clone, "branch", "--list", "partition/kept/*") == "" {
				t.Error("moved or deleted")
			}
		})
	}
}

// The first run after a restart removes only what is below the paths in force.
func TestTheCleanupAtTheStartLeavesTheFormerPaths(t *testing.T) {
	f := newFixture(t)
	f.root()
	tree := f.prepare(job("ok"))
	f.die()
	f.send(5, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")})
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, nil) }()
	waitFor(t, "the log names it", func() bool { return strings.Contains(f.log(), "left at a former path") })
	stop()
	finish(t, done)
	if !exists(tree.Path) || !exists(tree.Path+markerSuffix) {
		t.Error("the worktree at the former path was removed")
	}
}

func TestAPathChangedWhileTheWorkerRunsNamesWhatIsLeft(t *testing.T) {
	f := newFixture(t)
	f.root()
	// Leaves a kept worktree with its branch.
	f.run(job("commit"))
	kept := f.worktrees()
	if len(kept) != 1 {
		t.Fatalf("worktrees %v", kept)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, nil) }()
	t.Cleanup(func() {
		stop()
		finish(t, done)
	})
	waitFor(t, "the registration", func() (found bool) {
		f.dispatcher.snapshot(func() { found = len(f.dispatcher.registrations) > 0 })
		return found
	})
	if strings.Contains(f.log(), "left at a former path") {
		t.Fatalf("named before the change: %s", f.log())
	}
	f.send(5, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")})
	waitFor(t, "the log names what is left", func() bool {
		log := f.log()
		return strings.Contains(log, "left at a former path") && strings.Contains(log, kept[0]) &&
			strings.Contains(log, "partition/kept/job-17-lease-31")
	})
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

func TestARecordThatCannotBeReadIsNotWrittenOver(t *testing.T) {
	f := newFixture(t)
	f.root()
	record := f.worker.config.source + formerSuffix
	if err := os.WriteFile(record, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.apply(1, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")})
	if data, err := os.ReadFile(record); err != nil || string(data) != "broken" || !strings.Contains(f.log(), "former paths not read") {
		t.Errorf("%s, %v, log %s", data, err, f.log())
	}
}

// A worktree a died session left at the former worktree directory still has the
// branch: the next session frees it, and keeps the worktree where it is.
func TestTheBranchOfAWorktreeAtAFormerDirectoryIsFreed(t *testing.T) {
	f := newFixture(t)
	f.root()
	tree := f.prepare(job("ok"))
	f.die()
	in := f.apply(1, protocol.WorkerValues{WorktreeDir: ptr("trees")})
	next := nextJob("ok")
	if _, err := f.worker.repos.prepare(context.Background(), next, in.places); err != nil {
		t.Fatal(err)
	}
	if !exists(tree.Path) {
		t.Error("the former worktree was removed")
	}
}

func TestTheRecordDropsAPathWithNothingLeftAndARunningWorktreeIsNotNamed(t *testing.T) {
	f := newFixture(t)
	f.root()
	tree := f.prepare(job("ok"))
	now := f.apply(1, protocol.WorkerValues{Repositories: ptr("New/{owner}/{repo}")}).places
	recorded := func() int {
		t.Helper()
		all, err := f.worker.recorded()
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	f.worker.logLeft(context.Background(), now, true)
	if strings.Contains(f.log(), "left at a former path") || recorded() != 2 {
		t.Errorf("a running session: %d recorded, log %s", recorded(), f.log())
	}
	f.worker.repos.remove(context.Background(), tree)
	f.worker.logLeft(context.Background(), now, false)
	if recorded() != 2 {
		t.Error("dropped while the worker runs")
	}
	f.worker.logLeft(context.Background(), now, true)
	if recorded() != 1 {
		t.Errorf("%d recorded", recorded())
	}
}
