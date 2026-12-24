package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// shareFixture runs a worker of four slots whose sessions hang until release
// lets one end. Both repositories are clones of the same origin.
type shareFixture struct {
	*fixture
	stop func()
}

func newShareFixture(t *testing.T, shares []Share, lend *bool) *shareFixture {
	t.Helper()
	f := newFixture(t)
	f.worker.config.Slots = 4
	f.worker.config.Shares, f.worker.config.Lend = shares, lend
	script(t, f.worker.repos.gh, "#!/bin/sh\ngit clone -q '"+f.origin+"' \"$4\"\n")
	return &shareFixture{fixture: f}
}

var twoAndTwo = []Share{{Repo: "owner/a", Slots: 2}, {Repo: "Owner/B", Slots: 2}}

// queue adds n jobs of a repository, after those already there: the fake hands
// out the first that a pull asks for, so the order stands for the priority.
func (f *shareFixture) queue(repo string, n int) {
	f.dispatcher.snapshot(func() {
		for range n {
			id := len(f.dispatcher.jobs) + len(f.dispatcher.pulls)*100 + 1
			j := job("release")
			j.JobID, j.LeaseID, j.FencingToken = fmt.Sprintf("job-%d", id), fmt.Sprintf("lease-%d", id), int64(id)
			j.Session.Repo, j.Session.Ref = repo, fmt.Sprintf("feat/%d", id)
			f.dispatcher.jobs = append(f.dispatcher.jobs, j)
		}
	})
}

func (f *shareFixture) run() {
	f.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	now, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- f.worker.Run(ctx, now) }()
	f.stop = func() {
		stop()
		close(now)
		finish(f.t, done)
	}
	f.t.Cleanup(func() { f.stop() })
}

// started returns the sessions that began, per repository.
func (f *shareFixture) started() map[string]int {
	files, _ := filepath.Glob(filepath.Join(f.trace, "running-*"))
	out := map[string]int{}
	for _, file := range files {
		repo, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(file), "running-"), "-")
		out[repo]++
	}
	return out
}

func (f *shareFixture) await(a, b int) {
	f.t.Helper()
	waitFor(f.t, fmt.Sprintf("%d sessions of a and %d of b", a, b), func() bool {
		s := f.started()
		return s["a"] == a && s["b"] == b
	})
}

// release ends one session of a repository; its marker stays counted.
func (f *shareFixture) release(repo string) {
	f.t.Helper()
	files, _ := filepath.Glob(filepath.Join(f.trace, "running-"+repo+"-*"))
	for _, file := range files {
		goFile := strings.Replace(file, "running-", "go-", 1)
		if !exists(goFile) {
			if err := os.WriteFile(goFile, nil, 0o600); err != nil {
				f.t.Fatal(err)
			}
			return
		}
	}
	f.t.Fatalf("no session of %s", repo)
}

// idle waits for further pulls, so a job that could be taken would have been.
func (f *shareFixture) idle() {
	f.t.Helper()
	count := func() (n int) {
		f.dispatcher.snapshot(func() { n = len(f.dispatcher.pulls) })
		return n
	}
	after := count() + 10
	waitFor(f.t, "more pulls", func() bool { return count() >= after })
}

func TestWithoutSharesNoRepositoriesAreSent(t *testing.T) {
	f := newFixture(t)
	if _, err := f.worker.pullShared(context.Background(), f.worker.inForce(), 1, map[string]int{}); err != nil {
		t.Fatal(err)
	}
	f.dispatcher.snapshot(func() {
		if len(f.dispatcher.pulls) != 1 || f.dispatcher.pulls[0].Repos != nil || strings.Contains(f.dispatcher.bodies[0], "repos") {
			t.Errorf("pulls: %v", f.dispatcher.bodies)
		}
	})
}

func TestEachShareIsKept(t *testing.T) {
	for _, lend := range []bool{true, false} {
		t.Run(fmt.Sprintf("lend %t", lend), func(t *testing.T) {
			f := newShareFixture(t, twoAndTwo, &lend)
			// All of a has the better priority.
			f.queue("owner/a", 4)
			f.queue("owner/b", 4)
			f.run()
			f.await(2, 2)
		})
	}
}

func TestIdleSlotsAreLentAndComeBack(t *testing.T) {
	f := newShareFixture(t, twoAndTwo, nil)
	f.queue("owner/a", 8)
	f.run()
	f.await(4, 0)
	// All slots are in use, so the job waits for one.
	f.queue("owner/b", 1)
	f.release("a")
	f.await(4, 1)
}

func TestWithoutLendingTheSlotsStayFree(t *testing.T) {
	no := false
	f := newShareFixture(t, twoAndTwo, &no)
	f.queue("owner/a", 4)
	f.run()
	f.await(2, 0)
	f.idle()
	f.await(2, 0)
}

func TestSlotsWithoutAShare(t *testing.T) {
	for _, lend := range []bool{true, false} {
		t.Run(fmt.Sprintf("lend %t", lend), func(t *testing.T) {
			f := newShareFixture(t, []Share{{Repo: "owner/a", Slots: 2}}, &lend)
			// b has no share: it gets the two slots without one, and no more
			// while a has jobs.
			f.queue("owner/b", 4)
			f.queue("owner/a", 4)
			f.run()
			f.await(2, 2)
		})
	}
}

func TestAPullThatFindsNothingCostsAtMostOneMore(t *testing.T) {
	no := false
	for name, test := range map[string]struct {
		shares []Share
		lend   *bool
		want   [][]string
	}{
		"lend":                    {twoAndTwo, nil, [][]string{{"owner/a", "Owner/B"}, nil}},
		"no lending":              {twoAndTwo, &no, [][]string{{"owner/a", "Owner/B"}}},
		"no lending, unshared":    {twoAndTwo[:1], &no, [][]string{nil}},
		"lend, part of the share": {twoAndTwo[:1], nil, [][]string{{"owner/a"}, nil}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newShareFixture(t, test.shares, test.lend)
			if _, err := f.worker.pullShared(context.Background(), f.worker.inForce(), 4, map[string]int{}); err != nil {
				t.Fatal(err)
			}
			f.dispatcher.snapshot(func() {
				var got [][]string
				for _, p := range f.dispatcher.pulls {
					got = append(got, p.Repos)
				}
				if !slices.EqualFunc(got, test.want, slices.Equal) {
					t.Errorf("pulls %v, want %v", got, test.want)
				}
			})
		})
	}
}

func TestAnOlderDispatcherIsWarnedAboutOnce(t *testing.T) {
	no := false
	f := newShareFixture(t, []Share{{Repo: "owner/a", Slots: 4}}, &no)
	f.dispatcher.older = true
	f.queue("owner/b", 2)
	f.run()
	f.await(0, 2)
	f.release("b")
	f.release("b")
	waitFor(t, "results", func() bool {
		n := 0
		f.dispatcher.snapshot(func() { n = len(f.dispatcher.results) })
		return n == 2
	})
	f.stop()
	f.stop = func() {}
	f.dispatcher.snapshot(func() {
		for _, r := range f.dispatcher.results {
			if r.Outcome != protocol.OutcomeSucceeded {
				t.Errorf("result: %+v", r)
			}
		}
	})
	f.logsMu.Lock()
	defer f.logsMu.Unlock()
	if n := strings.Count(f.logs.String(), "not asked for"); n != 1 {
		t.Errorf("%d warnings, want 1", n)
	}
}

func TestShareConfig(t *testing.T) {
	valid, err := os.ReadFile("../../deploy/worker.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(extra string) (Config, error) {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		data := strings.Replace(string(valid), "slots: 2", "slots: 4", 1) + "\n" + extra
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadConfig(path)
	}
	c, err := load("shares:\n  - {repo: acme/shop, slots: 2}\n  - {repo: acme/website, slots: 2}\nlend: true\n")
	if err != nil || len(c.Shares) != 2 || c.Lend == nil || !*c.Lend {
		t.Fatalf("%+v, %v", c, err)
	}
	for name, test := range map[string][2]string{
		"sum above slots":  {"shares: [{repo: o/a, slots: 3}, {repo: o/b, slots: 2}]", "above slots"},
		"share below 1":    {"shares: [{repo: o/a, slots: 0}]", "at least 1"},
		"named twice":      {"shares: [{repo: o/a, slots: 1}, {repo: O/A, slots: 1}]", "named twice"},
		"no owner":         {"shares: [{repo: a, slots: 1}]", "owner/repo"},
		"too many parts":   {"shares: [{repo: o/a/b, slots: 1}]", "owner/repo"},
		"dots":             {"shares: [{repo: o/.., slots: 1}]", "owner/repo"},
		"lend alone":       {"lend: false", "lend needs shares"},
		"lend, no entries": {"shares: []\nlend: true", "lend needs shares"},
	} {
		if _, err := load(test[0] + "\n"); err == nil || !strings.Contains(err.Error(), test[1]) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
