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

// resolve ends the session of a sync with its pull request and lets the loop
// follow.
func (e *reactEnv) resolve(job *store.ClaimedJob, pull int, commit string) {
	e.t.Helper()
	e.finish(job, `{"number":`+strconv.Itoa(pull)+`,"head_commit":"`+commit+`"}`)
	e.react()
	e.react()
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
	// While one is open, a conflict of new heads waits; another pull request
	// does not.
	e.conflict(3, head(1), head(3))
	e.react()
	if n := e.syncTasks(); n != 1 {
		t.Fatalf("%d tasks of one pull request", n)
	}
	e.conflict(4, head(1), head(2))
	e.react()
	if n := e.syncTasks(); n != 2 {
		t.Fatalf("%d tasks of two pull requests", n)
	}
	e.resolve(job, 21, head(5))
	// The sessions of the other pull request and of the new heads of the first.
	other := e.take()
	e.resolve(other, 31, head(7))
	next := e.take()
	if !strings.Contains(other.Session.Prompt+next.Session.Prompt, head(3)) || e.syncTasks() != 3 {
		t.Errorf("claimed %+v and %+v, %d tasks", other, next, e.syncTasks())
	}
	e.resolve(next, 22, head(6))
	// The last pair had its session.
	e.react()
	e.none()
	if n := e.syncTasks(); n != 3 || len(e.host.Merges()) != 0 || len(e.tracker.Writes()) != 0 {
		t.Errorf("%d tasks, merges %+v, writes %+v", n, e.host.Merges(), e.tracker.Writes())
	}
}

func TestAPullRequestThatIsCleanAgainGetsNoSession(t *testing.T) {
	e := newReactEnv(t, syncOptions(0))
	e.conflict(3, head(1), head(2))
	e.clean(3, 1)
	e.react()
	e.none()
}

func TestAPauseAndARestartStartNoSecondSession(t *testing.T) {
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
			if got := once(); len(got) != 0 || e.events(EventSyncStopped) != 1 {
				t.Errorf("sent %q, %d stops", got, e.events(EventSyncStopped))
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
			if e.events(EventSyncStopped) != 2 || len(e.host.Comments(repo, 3)) != 2 {
				t.Errorf("%d stops, comments %q", e.events(EventSyncStopped), e.host.Comments(repo, 3))
			}
		})
	}
}

// Every counted session counts, also one that ran again, and the last of the
// budget is not run again.
func TestALostSessionCountsAgainstTheConflictBudget(t *testing.T) {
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
	if n, c := e.syncTasks(), e.host.Comments(repo, 3); n != 1 || e.events(EventSyncStopped) != 1 || len(c) != 1 {
		t.Fatalf("%d tasks, %d stops, comments %q", n, e.events(EventSyncStopped), c)
	}
	e.conflict(3, head(1), head(3))
	e.react()
	e.react()
	e.none()
	if n := e.syncTasks(); n != 1 || e.events(EventSyncStopped) != 1 {
		t.Errorf("%d tasks, %d stops", n, e.events(EventSyncStopped))
	}
}

func TestAClosedReleasePullRequestGetsNoSessionAndNoStop(t *testing.T) {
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
	if n, c := e.syncTasks(), e.host.Comments(repo, 3); n != 2 || e.events(EventSyncStopped) != 0 || len(c) != 0 {
		t.Errorf("%d tasks, %d stops, comments %q", n, e.events(EventSyncStopped), c)
	}
}

func TestAPullRequestWithoutAMergeOfBothHeadsIsToldOnce(t *testing.T) {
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
			if len(comments) != want || e.events(EventSyncStopped) != want || e.events(EventSyncChecked) != 1 {
				t.Fatalf("comments %q, %d stops, %d checks", comments, e.events(EventSyncStopped), e.events(EventSyncChecked))
			}
			if want == 1 && !strings.Contains(comments[0], "#21") {
				t.Errorf("comment %q", comments[0])
			}
		})
	}
}
