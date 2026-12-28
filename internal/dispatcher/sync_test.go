package dispatcher

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/store"
)

// syncOptions configure a reaction loop whose conflict budget is budget, zero
// for the default.
func syncOptions(budget int) ReactorOptions {
	policy := flow.DefaultPolicy("owner", "main")
	policy.ConflictBudget = budget
	return ReactorOptions{TaskPolicy: configured, Route: fixedRoute("default", policy)}
}

// head is the n-th commit of a test.
func head(n int) string { return strings.Repeat("0", 38) + strconv.Itoa(10+n) }

// conflict records that the release pull request conflicts, with the heads of
// the release and the default branch.
func (e *reactEnv) conflict(pull int, release, base string) {
	e.t.Helper()
	e.releaseEvent(events.ReleaseConflicting, events.ReleaseConflictKey(repo, pull, release, base), pull, release, base)
}

func (e *reactEnv) clean(pull int, after int64) {
	e.t.Helper()
	e.releaseEvent(events.ReleaseClean, events.ReleaseCleanKey(repo, pull, after), pull, head(90), head(91))
}

func (e *reactEnv) releaseEvent(typ, key string, pull int, release, base string) {
	e.t.Helper()
	data, err := json.Marshal(events.ReleasePull{Repo: repo, Pull: pull, Branch: "release/next", Head: release,
		BaseBranch: "main", Base: base})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: key, Type: typ, Payload: data,
	}); err != nil {
		e.t.Fatal(err)
	}
}

// opened ends the session of a sync with its pull request, whose checks are
// not done, and returns the session that reviews it.
func (e *reactEnv) opened(job *store.ClaimedJob, pull int, commit string) *store.ClaimedJob {
	e.t.Helper()
	e.host.OpenSync(repo, pull, commit, job.Session.Ref, job.Session.Base, false)
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+commit+`"}`)
	e.react()
	return e.take()
}

// verdict ends a review and lets the loop follow.
func (e *reactEnv) verdict(review *store.ClaimedJob, verdict, commit string) {
	e.t.Helper()
	e.finish(review, `{"verdict":"`+verdict+`","commit":"`+commit+`","findings":[]}`)
	e.react()
	e.react()
}

// resolve takes a sync to its end: the session opens a pull request with green
// checks and the review approves it.
func (e *reactEnv) resolve(job *store.ClaimedJob, pull int, commit string) {
	e.t.Helper()
	review := e.opened(job, pull, commit)
	e.host.SyncChecks(repo, pull, events.ConclusionSuccess)
	e.verdict(review, "approve", commit)
}

// restartSync replaces the reaction loop by a new one on the same store.
func (e *reactEnv) restartSync(opts ReactorOptions) {
	e.t.Helper()
	opts.Store, opts.Tracker, opts.CodeHost, opts.Sync, opts.Now = e.store, e.tracker, e.host, e.host, e.clock.Now
	r, err := NewReactor(opts)
	if err != nil {
		e.t.Fatal(err)
	}
	e.reactor = r
}

func (e *reactEnv) syncTasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'sync'`)
}

func TestAConflictStartsOneSessionPerPullRequestAndPairOfHeads(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	e.conflict(3, head(1), head(2))
	e.react()
	e.react()
	job := e.take()
	s := job.Session
	if s.Role != flow.KindSync || s.Base != "release/next" || s.Ref != "partition/sync-3-000000000000-000000000000" ||
		s.ResultSchema != "pull_request" || s.Tier != "strong" || job.Item.Kind != store.KindTask {
		t.Errorf("claimed %+v", job)
	}
	for _, want := range []string{"#3", head(1), head(2), "into the default branch `main`", "git merge --no-ff",
		"--base release/next --head " + s.Ref} {
		if !strings.Contains(s.Prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	// While one is open, a conflict of new heads waits.
	e.conflict(3, head(1), head(3))
	e.react()
	if n := e.syncTasks(); n != 1 {
		t.Fatalf("%d tasks of one pull request", n)
	}
	// It starts once the first task has ended.
	e.resolve(job, 21, head(5))
	next := e.take()
	if !strings.Contains(next.Session.Prompt, head(3)) || e.syncTasks() != 2 {
		t.Errorf("claimed %+v, %d tasks", next, e.syncTasks())
	}
	e.resolve(next, 22, head(6))
	// Another pull request does not wait for an open task.
	e.conflict(3, head(1), head(4))
	e.react()
	e.conflict(4, head(1), head(2))
	e.react()
	if n := e.syncTasks(); n != 4 {
		t.Fatalf("%d tasks of two pull requests", n)
	}
	// Both sessions come before their reviews.
	third := e.take()
	e.host.OpenSync(repo, 23, head(7), third.Session.Ref, third.Session.Base, false)
	e.finish(third, `{"number":23,"head_commit":"`+head(7)+`"}`)
	e.react()
	fourth := e.take()
	e.host.OpenSync(repo, 31, head(8), fourth.Session.Ref, fourth.Session.Base, false)
	e.finish(fourth, `{"number":31,"head_commit":"`+head(8)+`"}`)
	e.react()
	e.host.SyncChecks(repo, 23, events.ConclusionSuccess)
	e.host.SyncChecks(repo, 31, events.ConclusionSuccess)
	for range 2 {
		review := e.take()
		e.verdict(review, "approve", review.Session.Ref)
	}
	// The last pair had its session.
	e.react()
	e.none()
	if n := e.syncTasks(); n != 4 || len(e.host.Merges()) != 4 || len(e.tracker.Writes()) != 0 {
		t.Errorf("%d tasks, merges %+v, writes %+v", n, e.host.Merges(), e.tracker.Writes())
	}
}

func TestAPullRequestThatIsCleanAgainGetsNoSession(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	e.conflict(3, head(1), head(2))
	e.clean(3, 1)
	e.react()
	e.none()
}

func TestAPauseAndARestartStartNoSecondSession(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	e.pause(repo)
	e.conflict(3, head(1), head(2))
	e.react()
	if n := e.syncTasks(); n != 0 {
		t.Fatalf("%d tasks during a pause", n)
	}
	e.unpause(repo)
	e.react()
	e.restartSync(syncOptions(0))
	e.react()
	job := e.take()
	e.pause(repo)
	e.restartSync(syncOptions(0))
	e.react()
	e.unpause(repo)
	e.react()
	e.none()
	e.resolve(job, 21, head(5))
	e.restartSync(syncOptions(0))
	e.react()
	e.none()
	if n := e.syncTasks(); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

func TestPastTheConflictBudgetAPersonIsAskedOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ configured, budget int }{{0, flow.DefaultConflictBudget}, {2, 2}} {
		t.Run(strconv.Itoa(tc.budget), func(t *testing.T) {
			e := newReactEnv(t, syncOptions(tc.configured))
			sender := &fakeSender{}
			notifier, err := NewNotifier(NotifierOptions{Store: e.store, Sender: sender, Now: e.clock.Now})
			if err != nil {
				t.Fatal(err)
			}
			once := func() []string {
				t.Helper()
				if err := notifier.Once(e.ctx); err != nil {
					t.Fatal(err)
				}
				return sender.take()
			}
			once()
			for i := range tc.budget {
				e.conflict(3, head(1), head(2+i))
				e.react()
				e.resolve(e.take(), 21+i, head(40+i))
			}
			e.host.FailComments(errors.New("down"))
			e.conflict(3, head(1), head(20))
			if err := e.reactor.ProcessAll(e.ctx); err == nil {
				t.Error("a failed comment is no error")
			}
			e.none()
			if got := once(); !slices.Equal(got, []string{notify.ReasonReleaseConflict + " 3"}) {
				t.Errorf("sent %q", got)
			}
			// The comment waits before it is tried again, then is written once.
			e.host.FailComments(nil)
			e.react()
			if c := e.host.Comments(repo, 3); len(c) != 0 {
				t.Errorf("comments before the wait is over: %q", c)
			}
			e.clock.Advance(2 * time.Minute)
			e.react()
			e.conflict(3, head(1), head(21))
			e.restartSync(syncOptions(tc.configured))
			e.react()
			e.react()
			e.none()
			comments := e.host.Comments(repo, 3)
			if len(comments) != 1 || !strings.Contains(comments[0], "budget of "+strconv.Itoa(tc.budget)+" sessions") {
				t.Errorf("comments %q", comments)
			}
			if got := once(); len(got) != 0 || e.events(events.SyncStopped) != 1 {
				t.Errorf("sent %q, %d stops", got, e.events(events.SyncStopped))
			}
			// Clean again: the sessions are counted anew, and so is the stop.
			e.clean(3, 100)
			e.react()
			for i := range tc.budget {
				e.conflict(3, head(30), head(31+i))
				e.react()
				e.resolve(e.take(), 31+i, head(50+i))
			}
			e.conflict(3, head(30), head(60))
			e.react()
			e.none()
			if e.events(events.SyncStopped) != 2 || len(e.host.Comments(repo, 3)) != 2 {
				t.Errorf("%d stops, comments %q", e.events(events.SyncStopped), e.host.Comments(repo, 3))
			}
		})
	}
}

// Every counted session counts, also one that ran again, and the last of the
// budget is not run again.
func TestALostSessionCountsAgainstTheConflictBudget(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(2))
	e.conflict(3, head(1), head(2))
	e.react()
	lose := func() {
		t.Helper()
		e.take()
		e.clock.Advance(store.DefaultLeaseDuration)
		if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		e.react()
		e.react()
	}
	lose()
	lose()
	e.none()
	// No head moved: the failed session of the current conflict is enough.
	e.react()
	e.restartSync(syncOptions(2))
	e.react()
	e.none()
	if n, c := e.syncTasks(), e.host.Comments(repo, 3); n != 1 || e.events(events.SyncStopped) != 1 || len(c) != 1 {
		t.Fatalf("%d tasks, %d stops, comments %q", n, e.events(events.SyncStopped), c)
	}
	e.conflict(3, head(1), head(3))
	e.react()
	e.react()
	e.none()
	if n := e.syncTasks(); n != 1 || e.events(events.SyncStopped) != 1 {
		t.Errorf("%d tasks, %d stops", n, e.events(events.SyncStopped))
	}
}

func TestAClosedReleasePullRequestGetsNoSessionAndNoStop(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(2))
	e.conflict(3, head(1), head(2))
	e.react()
	job := e.take()
	// A conflict waits, and a person closes the pull request meanwhile.
	e.conflict(3, head(1), head(3))
	e.host.SetReleaseOpen(repo, 3, false)
	e.resolve(job, 21, head(5))
	e.react()
	e.none()
	if n := e.syncTasks(); n != 1 {
		t.Fatalf("%d tasks of a closed pull request", n)
	}
	// Reopened, it is found after a wait.
	e.host.SetReleaseOpen(repo, 3, true)
	e.clock.Advance(closeRetryMax)
	e.react()
	job = e.take()
	// The budget is used by the session of a pull request that is closed.
	e.host.SetReleaseOpen(repo, 3, false)
	e.host.Lack(head(1), head(6))
	e.resolve(job, 22, head(6))
	e.conflict(3, head(1), head(4))
	e.react()
	e.react()
	e.none()
	if n, c := e.syncTasks(), e.host.Comments(repo, 3); n != 2 || e.events(events.SyncStopped) != 0 || len(c) != 0 {
		t.Errorf("%d tasks, %d stops, comments %q", n, e.events(events.SyncStopped), c)
	}
}

func TestAPullRequestWithoutAMergeOfBothHeadsIsToldOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		lack int
	}{{"a squash loses the default branch", 2}, {"a rebase loses the release branch", 1}, {"both heads are kept", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newReactEnv(t, syncOptions(0))
			if tc.lack != 0 {
				e.host.Lack(head(tc.lack), head(5))
			}
			e.conflict(3, head(1), head(2))
			e.react()
			e.resolve(e.take(), 21, head(5))
			e.restartSync(syncOptions(0))
			e.react()
			comments := e.host.Comments(repo, 3)
			want := 0
			if tc.lack != 0 {
				want = 1
			}
			if len(comments) != want || e.events(events.SyncStopped) != want || e.events(EventSyncChecked) != 1 {
				t.Fatalf("comments %q, %d stops, %d checks", comments, e.events(events.SyncStopped), e.events(EventSyncChecked))
			}
			if want == 1 && !strings.Contains(comments[0], "#21") {
				t.Errorf("comment %q", comments[0])
			}
		})
	}
}

// toSyncReview starts the session of a conflict and takes it to its review.
func (e *reactEnv) toSyncReview() *store.ClaimedJob {
	e.t.Helper()
	e.conflict(3, head(1), head(2))
	e.react()
	return e.opened(e.take(), 21, head(5))
}

// syncStep is the step of the only task of a sync.
func (e *reactEnv) syncStep() string {
	e.t.Helper()
	tasks, err := e.store.CauseTasks(e.ctx, repo, flow.KindSync, flow.EventTaskRequested, "")
	if err != nil || len(tasks) != 1 {
		e.t.Fatalf("tasks %+v, %v", tasks, err)
	}
	return tasks[0].Step
}

// squashing is a configuration that squashes and closes issues: neither holds
// for the merge of a sync.
func squashing() ReactorOptions {
	o := syncOptions(0)
	o.TaskPolicy = func(repo, kind string) (flow.Policy, error) {
		p, err := configured(repo, kind)
		p.MergeMethod = "squash"
		return p, err
	}
	o.CloseIssues = func(string) bool { return true }
	return o
}

func TestAnApprovedSolutionIsMergedWithAMergeCommitOnceItsChecksAreGreen(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, squashing())
	review := e.toSyncReview()
	s := review.Session
	if s.Role != flow.RoleSyncReview || s.Ref != head(5) || s.Base != "release/next" || s.ResultSchema != "verdict" || s.Tier != "strong" {
		t.Errorf("review %+v", s)
	}
	for _, want := range []string{"#21", head(1), head(2), head(5), "Nothing of either side is lost", "nothing else is changed"} {
		if !strings.Contains(s.Prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if len(e.host.Merges()) != 0 {
		t.Fatalf("merged before the review: %+v", e.host.Merges())
	}
	e.verdict(review, "approve", head(5))
	if step := e.syncStep(); step != flow.StepMerge || len(e.host.Merges()) != 0 {
		t.Fatalf("step %s, merges %+v while the checks run", step, e.host.Merges())
	}
	e.host.SyncChecks(repo, 21, events.ConclusionSuccess)
	// A pause holds the merge back.
	e.pause(repo)
	e.clock.Advance(flow.MergeRetryDelay)
	e.react()
	if len(e.host.Merges()) != 0 {
		t.Fatalf("merged during a pause: %+v", e.host.Merges())
	}
	e.unpause(repo)
	e.restartSync(squashing())
	e.react()
	e.react()
	want := []fake.Merge{{Repo: repo, Pull: 21, Head: head(5), Method: "merge"}}
	if got := e.host.Merges(); !slices.Equal(got, want) || e.syncStep() != flow.StepDone {
		t.Errorf("merges %+v, step %s", got, e.syncStep())
	}
	e.react()
	if len(e.tracker.Writes()) != 0 || e.events(events.SyncStopped) != 0 || len(e.host.Merges()) != 1 {
		t.Errorf("writes %+v, %d stops, merges %+v", e.tracker.Writes(), e.events(events.SyncStopped), e.host.Merges())
	}
}

func TestWhatASyncDoesNotMergeIsToldToAPerson(t *testing.T) {
	t.Parallel()
	const workflow = "pull request #21 changes `.github/workflows/ci.yml`"
	green := func(e *reactEnv) { e.host.SyncChecks(repo, 21, events.ConclusionSuccess) }
	for _, tc := range []struct {
		name     string
		before   func(e *reactEnv)
		verdict  string
		approved string
		why      string
	}{
		{"the review asks for changes", green, "changes", head(5), "the review asked for changes"},
		{"the review approves another commit", green, "approve", head(6), "another commit"},
		{"a push after the review", func(e *reactEnv) {
			e.host.OpenSync(repo, 21, head(6), "partition/sync-3-000000000000-000000000000", "release/next", false)
			green(e)
		}, "approve", head(5), flow.RefusedHeadChanged},
		{"a pull request into another branch", func(e *reactEnv) {
			e.host.OpenSync(repo, 21, head(5), "partition/sync-3-000000000000-000000000000", "main", false)
			green(e)
		}, "approve", head(5), flow.RefusedNotTheSync},
		{"a workflow file that is not of the default branch", func(e *reactEnv) {
			if err := e.host.NeedPerson(repo, 21, workflow); err != nil {
				e.t.Fatal(err)
			}
			green(e)
		}, "approve", head(5), workflow},
		{"a draft", func(e *reactEnv) {
			if err := e.host.Draft(repo, 21, true); err != nil {
				e.t.Fatal(err)
			}
			green(e)
		}, "approve", head(5), "is a draft; mark it as ready for review and merge it"},
		{"checks that fail", func(e *reactEnv) { e.host.SyncChecks(repo, 21, events.ConclusionFailure) },
			"approve", head(5), "the checks of " + head(5) + " failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newReactEnv(t, syncOptions(0))
			review := e.toSyncReview()
			tc.before(e)
			e.verdict(review, tc.verdict, tc.approved)
			e.restartSync(syncOptions(0))
			e.react()
			e.react()
			comments := e.host.Comments(repo, 3)
			if len(e.host.Merges()) != 0 || e.syncStep() != flow.StepFailed || e.events(events.SyncStopped) != 1 ||
				len(comments) != 1 || !strings.Contains(comments[0], "#21") || !strings.Contains(comments[0], tc.why) {
				t.Errorf("merges %+v, step %s, comments %q", e.host.Merges(), e.syncStep(), comments)
			}
			e.none()
		})
	}
}

// The workflow files of the default branch come over with the merge.
func TestWorkflowFilesOfTheDefaultBranchDoNotStopTheMergeOfASync(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	e.conflict(3, head(1), head(2))
	e.react()
	job := e.take()
	e.host.OpenSync(repo, 21, head(5), job.Session.Ref, job.Session.Base, true)
	if err := e.host.NeedPerson(repo, 21, "pull request #21 changes `.github/workflows/ci.yml`"); err != nil {
		t.Fatal(err)
	}
	e.host.SyncChecks(repo, 21, events.ConclusionSuccess)
	e.finish(job, `{"number":21,"head_commit":"`+head(5)+`"}`)
	e.react()
	e.verdict(e.take(), "approve", head(5))
	if len(e.host.Merges()) != 1 || e.syncStep() != flow.StepDone {
		t.Errorf("merges %+v, step %s", e.host.Merges(), e.syncStep())
	}
}

func TestASyncTakenBackWhileItsMergeWaitsMergesNothing(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, syncOptions(0))
	e.verdict(e.toSyncReview(), "approve", head(5))
	tasks, err := e.store.CauseTasks(e.ctx, repo, flow.KindSync, flow.EventTaskRequested, "")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks %+v, %v", tasks, err)
	}
	if err := DropTask(e.ctx, e.store, tasks[0].Ref); err != nil {
		t.Fatal(err)
	}
	e.host.SyncChecks(repo, 21, events.ConclusionSuccess)
	e.clock.Advance(flow.MergeRetryDelay)
	e.react()
	e.react()
	if len(e.host.Merges()) != 0 || e.syncStep() != flow.StepDropped || e.events(events.SyncStopped) != 0 {
		t.Errorf("merges %+v, step %s", e.host.Merges(), e.syncStep())
	}
}

// Only the flow of a sync may merge for a task, and no other flow may say that
// its merge is that of a sync, which loosens the guard of workflow files.
func TestOnlyTheFlowOfASyncMergesForATask(t *testing.T) {
	t.Parallel()
	merge := flow.Decision{Actions: []flow.Action{{Kind: flow.ActionMerge, Sync: &flow.SyncMerge{}}}}
	if err := refuseWrites(store.KindTask, flow.Sync{}, merge); err != nil {
		t.Error(err)
	}
	if err := refuseWrites(store.KindTask, flow.Task{Kind: flow.KindSync}, merge); err == nil {
		t.Error("v1 may merge")
	}
	plain := flow.Decision{Actions: []flow.Action{{Kind: flow.ActionMerge}}}
	if err := refuseWrites(store.KindTask, flow.Sync{}, plain); err == nil {
		t.Error("a sync may merge without saying what it merges")
	}
}
