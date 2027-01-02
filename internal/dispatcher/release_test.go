package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

var (
	commitA = strings.Repeat("a", 40)
	commitB = strings.Repeat("b", 40)
	commitC = strings.Repeat("c", 40)
)

// releaseOptions configure repo with a release section.
func releaseOptions() ReactorOptions {
	return ReactorOptions{TaskPolicy: configured, ReleasePolicy: func(r string) (flow.Policy, error) {
		if r != repo {
			return flow.Policy{}, flow.ErrRepoNotConfigured
		}
		p := flow.DefaultPolicy("owner", "release/next")
		p.Prompts = map[string]string{}
		p.Release = &flow.ReleaseSettings{CandidateWorkflow: "candidate.yml", Test: true}
		return p, nil
	}}
}

// releaseEnv is a reaction loop that reads the base of the fake host.
type releaseEnv struct {
	*reactEnv
	opts ReactorOptions
}

func newReleaseEnv(t *testing.T) *releaseEnv {
	t.Helper()
	opts := releaseOptions()
	e := &releaseEnv{reactEnv: newReactEnv(t, opts), opts: opts}
	e.restart()
	e.configure(repo)
	return e
}

// restart replaces the reaction loop, as a restart of the dispatcher does.
func (e *releaseEnv) restart() {
	e.t.Helper()
	opts := e.opts
	opts.Store, opts.Route = e.store, fixedRoute("default", flow.DefaultPolicy("owner", "main"))
	opts.Tracker, opts.CodeHost, opts.Releases, opts.Now = e.tracker, e.host, e.host, e.clock.Now
	r, err := NewReactor(opts, e.routineOpts)
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
}

// configure records a start of the dispatcher with release sections.
func (e *releaseEnv) configure(repos ...string) {
	e.t.Helper()
	payload, err := json.Marshal(store.DispatcherStart{ReleaseRepos: repos})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "start/" + strings.Join(repos, ","), Type: store.EventDispatcherStarted, Payload: payload,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *releaseEnv) start() (store.ItemRef, bool) {
	e.t.Helper()
	ref, started, err := StartRelease(e.ctx, e.store, flow.Builtin(), repo)
	if err != nil {
		e.t.Fatal(err)
	}
	return ref, started
}

func (e *releaseEnv) release() (store.Item, flow.ReleaseState) {
	e.t.Helper()
	item, err := e.store.LatestRelease(e.ctx, repo)
	if err != nil {
		e.t.Fatal(err)
	}
	var st flow.ReleaseState
	if err := json.Unmarshal(item.State, &st); err != nil {
		e.t.Fatal(err)
	}
	return item, st
}

func (e *releaseEnv) reads() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM events WHERE type = $1`, EventReleaseReadRequested)
}

func (e *releaseEnv) stop() {
	e.t.Helper()
	if _, err := StopRelease(e.ctx, e.store, repo); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func TestAReleaseTakesTheNewestGreenCommitAndCanBeStopped(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo,
		flow.ReleaseCommit{Commit: commitC, Item: 9},
		flow.ReleaseCommit{Commit: commitB, Checks: "success", Item: 8},
		flow.ReleaseCommit{Commit: commitA, Checks: "failure", Item: 7})
	first, started := e.start()
	e.react()
	item, st := e.release()
	if !started || item.Step != flow.StepBuilding || st.Commit != commitB || !slices.Equal(st.Items, []int{7, 8}) ||
		st.Run == nil || item.Owner != "owner" {
		t.Fatalf("started %v, release %+v, state %+v", started, item, st)
	}
	if again, started := e.start(); started || again != first {
		t.Errorf("a second start: %v %v", again, started)
	}
	// A restart and further passes start nothing twice.
	e.restart()
	e.react()
	if e.reads() != 1 {
		t.Errorf("%d reads of the base, want one", e.reads())
	}
	e.noJob()
	if len(e.tracker.Writes()) != 0 || len(e.host.Merges()) != 0 {
		t.Errorf("the release wrote: %+v %+v", e.tracker.Writes(), e.host.Merges())
	}
	e.stop()
	if item, st = e.release(); item.Step != flow.StepStopped || st.Commit != commitB {
		t.Fatalf("after the stop: %s %+v", item.Step, st)
	}
	if _, err := StopRelease(e.ctx, e.store, repo); err == nil {
		t.Error("a release that ended was stopped")
	}
	// It ended without a merge: the next one takes the same commit.
	next, started := e.start()
	e.react()
	if _, st = e.release(); !started || next == first || st.Commit != commitB {
		t.Errorf("the next release %v: %+v", next, st)
	}
}

func TestAReleaseWaitsForGreenChecksOverRestarts(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA})
	e.start()
	e.react()
	item, st := e.release()
	if item.Step != flow.StepChoosing || !strings.Contains(st.Waiting, "green checks") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.restart()
	e.react()
	if e.reads() != 1 {
		t.Fatalf("%d reads before the wait is over", e.reads())
	}
	e.host.FailReleaseCommits(errors.New("HTTP 502"))
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	if _, st = e.release(); !strings.Contains(st.Waiting, "HTTP 502") {
		t.Errorf("waits for %q", st.Waiting)
	}
	e.host.FailReleaseCommits(nil)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	e.restart()
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	e.react()
	if item, st = e.release(); item.Step != flow.StepBuilding || st.Commit != commitA || e.reads() != 3 {
		t.Errorf("%s %+v after %d reads", item.Step, st, e.reads())
	}
}

func TestAReleaseIsStoppedWhileItWaitsOrBeforeItWasRead(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA})
	e.start()
	e.stop()
	if item, _ := e.release(); item.Step != flow.StepStopped {
		t.Errorf("stopped before the dispatcher saw it: %s", item.Step)
	}
	e.start()
	e.react()
	e.stop()
	reads := e.reads()
	e.clock.Advance(flow.ReleaseBaseWait)
	e.react()
	if item, _ := e.release(); item.Step != flow.StepStopped || e.reads() != reads {
		t.Errorf("%s with %d more reads", item.Step, e.reads()-reads)
	}
}

func TestAReleaseStartsAfterTheLastMergedOneAndIsEmptyWithoutNews(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo,
		flow.ReleaseCommit{Commit: commitB, Checks: "success", Item: 8},
		flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	ref, _ := e.start()
	e.react()
	e.stop()
	// A release merged the older commit, as a later step records it.
	merged := func(commit string) {
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: store.SourceDispatcher, Key: "merged/" + commit,
			Type: flow.EventReleaseMerged, Item: &ref, Payload: []byte(`{"commit":"` + commit + `"}`)}); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	merged(commitA)
	e.start()
	e.react()
	if _, st := e.release(); st.Commit != commitB || !slices.Equal(st.Items, []int{8}) {
		t.Errorf("state %+v", st)
	}
	e.stop()
	merged(commitB)
	e.start()
	e.react()
	if item, st := e.release(); item.Step != flow.StepEmpty || st.Commit != "" {
		t.Errorf("%s %+v", item.Step, st)
	}
}

func TestAReleaseOfARepositoryWithoutASectionIsRefused(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	_, _, err := StartRelease(e.ctx, e.store, flow.Builtin(), "GravionLabs/other")
	if !errors.Is(err, ErrNoReleaseSection) {
		t.Fatalf("error %v", err)
	}
	// The setting is in the store, which a running dispatcher goes by.
	text := err.Error()
	for _, want := range []string{"in the settings of the store", "partition settings repo set GravionLabs/other --release"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q does not say %q", text, want)
		}
	}
	for _, old := range []string{"partition.yaml", "restart"} {
		if strings.Contains(text, old) {
			t.Errorf("%q names %q", text, old)
		}
	}
	if n := e.count(`SELECT count(*) FROM items`); n != 0 {
		t.Errorf("%d items", n)
	}
}

func TestItemsGoOnBeingDeliveredWhileAReleaseRuns(t *testing.T) {
	t.Parallel()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success"})
	e.start()
	e.react()
	if err := e.tracker.Accept(e.ctx, ref(1)); err != nil {
		t.Fatal(err)
	}
	e.react()
	item, err := e.store.GetItem(e.ctx, ref(1))
	if err != nil || item.Step != flow.StepImplement || item.FlowName != "default" {
		t.Errorf("item %+v, %v", item, err)
	}
	if release, _ := e.release(); release.Step != flow.StepBuilding {
		t.Errorf("release in %s", release.Step)
	}
}

// building starts a release of commitA, which has green checks.
func building(t *testing.T) *releaseEnv {
	t.Helper()
	e := newReleaseEnv(t)
	e.host.SetReleaseCommits(repo, flow.ReleaseCommit{Commit: commitA, Checks: "success", Item: 7})
	e.start()
	return e
}

// later moves the clock on and reacts, which reads the run.
func (e *releaseEnv) later(d time.Duration) (store.Item, flow.ReleaseState) {
	e.t.Helper()
	e.clock.Advance(d)
	e.react()
	return e.release()
}

func TestAReleaseHasItsCandidateBuilt(t *testing.T) {
	t.Parallel()
	e := building(t)
	e.react()
	item, st := e.release()
	starts := e.host.Starts()
	want := fake.Start{Repo: repo, Workflow: "candidate.yml", Ref: "release/next",
		Inputs: map[string]string{"commit": commitA, "request": "release-" + strconv.Itoa(item.Ref.Number) + "-1"}}
	if len(starts) != 1 || !reflect.DeepEqual(starts[0], want) {
		t.Fatalf("starts %+v, want %+v", starts, want)
	}
	if item.Step != flow.StepBuilding || st.Run == nil || st.Run.ID != 1 {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = $1 AND payload->'run'->>'id' = '1'`, flow.EventRunStarted); n != 1 {
		t.Errorf("%d records of the run", n)
	}
	// Still running: read again, nothing started.
	if item, _ = e.later(flow.ReleaseRunWait); item.Step != flow.StepBuilding {
		t.Fatalf("running: %s", item.Step)
	}
	e.host.SetCandidate(flow.Candidate{Commit: commitA, Version: "1.4.0", URL: "https://github.example/candidate", Tag: "candidate/1.4.0"})
	e.host.FinishRun(1, "success", e.clock.Now())
	item, st = e.later(flow.ReleaseRunWait)
	if item.Step != flow.StepTesting || st.Candidate == nil || st.Candidate.Version != "1.4.0" {
		t.Fatalf("%s %+v", item.Step, st)
	}
	if len(e.host.Starts()) != 1 || len(e.tracker.Writes()) != 0 || len(e.host.Merges()) != 0 {
		t.Errorf("writes: %+v %+v %+v", e.host.Starts(), e.tracker.Writes(), e.host.Merges())
	}
}

func TestARestartBetweenTheStartOfARunAndItsRecordStartsNoSecondOne(t *testing.T) {
	t.Parallel()
	e := building(t)
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	// The dispatcher stops while GitHub answers.
	e.host.OnStart(cancel)
	_ = e.reactor.ProcessAll(ctx)
	if len(e.host.Starts()) != 1 || e.count(`SELECT count(*) FROM events WHERE type = $1`, flow.EventRunStarted) != 0 {
		t.Fatalf("starts %d, the record must be missing", len(e.host.Starts()))
	}
	e.host.OnStart(nil)
	e.restart()
	e.react()
	e.react()
	if _, st := e.release(); len(e.host.Starts()) != 1 || st.Run == nil || st.Run.ID != 1 {
		t.Errorf("%d starts, run %+v", len(e.host.Starts()), st.Run)
	}
}

func TestAStartThatFailsSaysWhyAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := building(t)
	e.host.FailStarts(errors.New("the app needs the permission Actions: write"))
	e.react()
	item, st := e.release()
	if item.Step != flow.StepBuilding || !strings.Contains(st.Waiting, "Actions: write") {
		t.Fatalf("%s %+v", item.Step, st)
	}
	e.host.FailStarts(nil)
	if _, st = e.later(flow.ReleaseStartWait); st.Run == nil || len(e.host.Starts()) != 1 {
		t.Errorf("%+v after %d starts", st, len(e.host.Starts()))
	}
}

func TestAFailedOrSlowRunEndsTheReleaseWithItsLink(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		finish string
		after  time.Duration
		reason string
	}{
		"failed":            {finish: "failure", after: flow.ReleaseRunWait, reason: "ended with failure"},
		"no candidate":      {finish: "success", after: flow.ReleaseRunWait, reason: "without a candidate"},
		"longer than 60min": {after: flow.ReleaseRunTimeout + time.Minute, reason: "longer than 60 minutes"},
	} {
		t.Run(name, func(t *testing.T) {
			e := building(t)
			e.react()
			if tc.finish != "" {
				e.host.FinishRun(1, tc.finish, e.clock.Now())
			}
			item, st := e.later(tc.after)
			if item.Step != flow.StepFailed || !strings.Contains(st.Reason, tc.reason) || !strings.Contains(st.Reason, "/actions/runs/1") {
				t.Errorf("%s %+v", item.Step, st)
			}
		})
	}
}

func TestAReleaseIsStoppedWhileItBuilds(t *testing.T) {
	t.Parallel()
	e := building(t)
	e.react()
	e.stop()
	if item, _ := e.later(flow.ReleaseRunWait); item.Step != flow.StepStopped || len(e.host.Starts()) != 1 {
		t.Errorf("%s after %d starts", item.Step, len(e.host.Starts()))
	}
}

func TestNoRunIsStartedDuringAPauseNorForAStoppedRelease(t *testing.T) {
	t.Parallel()
	e := building(t)
	if _, _, err := e.store.Pause(e.ctx, repo, "update", "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	if item, _ := e.release(); item.Step != flow.StepBuilding || len(e.host.Starts()) != 0 {
		t.Fatalf("%s with %d starts during a pause", item.Step, len(e.host.Starts()))
	}
	e.stop()
	if _, _, err := e.store.Unpause(e.ctx, repo, "owner"); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.react()
	if item, _ := e.release(); item.Step != flow.StepStopped || len(e.host.Starts()) != 0 {
		t.Errorf("%s with %d starts", item.Step, len(e.host.Starts()))
	}
}

// readSide serves the store of the environment on a read side that routes
// repo to "owner" and otherRepo to "guest".
func (e *releaseEnv) readSide() *env {
	e.t.Helper()
	opts := readOptions()
	opts.Store = e.store
	server, err := New(opts)
	if err != nil {
		e.t.Fatal(err)
	}
	ts := httptest.NewServer(server.Handler())
	e.t.Cleanup(ts.Close)
	return &env{t: e.t, ctx: e.ctx, store: e.store, server: server, http: ts}
}

func TestTheReadSideShowsTheReleaseOfARepository(t *testing.T) {
	t.Parallel()
	e := building(t)
	for _, user := range []string{"owner", "guest"} {
		if err := e.store.CreateUser(e.ctx, user); err != nil && !errors.Is(err, store.ErrExists) {
			t.Fatal(err)
		}
	}
	read := e.readSide()
	owner, guest := read.readToken("owner", false), read.readToken("guest", false)

	before := read.state(owner)
	e.react()
	releases := read.state(owner).Releases
	if len(releases) != 1 {
		t.Fatalf("releases %+v", releases)
	}
	r := releases[0]
	if r.Repo != repo || r.Step != flow.StepBuilding || !r.Open || r.User != "owner" || r.Commit != commitA ||
		!slices.Equal(r.Items, []int{7}) || r.RunURL == "" || r.Waiting == "" || r.NeedsPerson || r.Candidate != nil ||
		!slices.Equal(r.Commands, []string{flow.CommandStop}) || r.EndedAt != nil {
		t.Errorf("release %+v", r)
	}
	if other := read.state(guest).Releases; other == nil || len(other) != 0 {
		t.Errorf("another user sees %+v", other)
	}

	// Those who follow hear of it, and only those who may see it.
	stream := openStream(t, e.ctx, read.http.Client(), read.http.URL, owner, before.Position)
	ev, ok := stream.next()
	if !ok || ev.Item != nil || ev.Release == nil || ev.Release.Repo != repo || ev.Release.Number != r.Number {
		t.Errorf("event %+v", ev)
	}
	end, err := e.store.StreamEnd(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.AuthenticateReader(e.ctx, guest)
	if err != nil {
		t.Fatal(err)
	}
	events, _, err := e.store.ReadStream(e.ctx, other, readOptions().RepoUsers, 0, int(end))
	if err != nil || len(events) != 0 {
		t.Errorf("another user follows %+v, %v", events, err)
	}

	e.host.SetCandidate(flow.Candidate{Commit: commitA, Version: "1.4.0", URL: "https://github.example/candidate", Tag: "candidate/1.4.0"})
	e.host.FinishRun(1, "success", e.clock.Now())
	e.later(flow.ReleaseRunWait)
	r = read.state(owner).Releases[0]
	if r.Step != flow.StepTesting || r.NeedsPerson || r.Candidate == nil || r.Candidate.Version != "1.4.0" || r.Candidate.URL == "" {
		t.Errorf("tested: %+v", r)
	}

	// The last ended one stands beside the open one; an older one does not.
	e.stop()
	first := r.Number
	e.start()
	e.react()
	releases = read.state(owner).Releases
	if len(releases) != 2 || !releases[0].Open || releases[1].Open || releases[1].Number != first || releases[1].Reason == "" {
		t.Fatalf("after a second start: %+v", releases)
	}
	// An ended one says when it ended and takes no command.
	if at := releases[1].EndedAt; at == nil || at.IsZero() || len(releases[1].Commands) != 0 {
		t.Errorf("ended: %+v", releases[1])
	}
	e.stop()
	releases = read.state(owner).Releases
	if len(releases) != 1 || releases[0].Open || releases[0].Number <= first {
		t.Errorf("both ended: %+v", releases)
	}
}
