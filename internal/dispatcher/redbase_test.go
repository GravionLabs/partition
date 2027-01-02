package dispatcher

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// base records that the base of repo turned red or green and returns the
// position of the event; after is that of the base event before.
func (e *reactEnv) base(typ, commit string, after int64) int64 {
	e.t.Helper()
	var payload any = events.GreenBase{Repo: repo, Branch: "main", Commit: commit}
	if typ == events.BaseRed {
		payload = events.RedBase{Repo: repo, Branch: "main", Commit: commit, LastGreen: headB,
			Failed: []events.FailedCheck{{Name: "ci @octocat", URL: "https://example.test/run/1"}},
			Merges: []events.BaseMerge{{Commit: commit, Pull: 12, Item: 3}, {Commit: headB}}}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatal(err)
	}
	position, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Key: events.BaseKey(repo, typ, commit, after), Type: typ, Payload: data,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return position
}

func (e *reactEnv) redTasks() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND flow_name = 'red-base'`)
}

func TestARedBaseStartsOneTaskPerRedPhase(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
	red := e.base(events.BaseRed, headA, 0)
	e.react()
	e.react()
	if n := e.redTasks(); n != 1 {
		t.Fatalf("%d tasks", n)
	}
	job := e.take()
	s := job.Session
	for _, want := range []string{repo, headA, headB, "`ci @octocat`: https://example.test/run/1", "pull request #12, item #3",
		"pushed without a pull request"} {
		if !strings.Contains(s.Prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	if s.Role != flow.KindRedBase || s.Tier != "strong" || s.Base != "main" || job.Item.Kind != store.KindTask ||
		strings.Contains(s.Prompt, "{repo}") || strings.Contains(s.Prompt, "{input}") {
		t.Errorf("claimed %+v", job)
	}
	e.finish(job, answered)
	e.react()
	// The phase had its task, also once that one is done.
	e.react()
	e.noJob()
	if got := e.task(job.Item); got.Step != flow.StepDone || e.redTasks() != 1 {
		t.Errorf("step %s, %d tasks", got.Step, e.redTasks())
	}

	// The next red phase has a task of its own, also for the same commit.
	green := e.base(events.BaseGreen, headA, red)
	e.react()
	e.base(events.BaseRed, headA, green)
	e.react()
	if next := e.take(); next.Item == job.Item || e.redTasks() != 2 {
		t.Errorf("claimed %+v, %d tasks", next, e.redTasks())
	}
	if len(e.tracker.Writes()) != 0 {
		t.Errorf("writes %+v", e.tracker.Writes())
	}
}

func TestABaseThatIsGreenBeforeAWorkerTakesTheTaskDropsIt(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
	red := e.base(events.BaseRed, headA, 0)
	e.react()
	// A task a person started is for no red phase.
	manual, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindRedBase, Repo: repo, Cause: "by hand"})
	if err != nil {
		t.Fatal(err)
	}
	e.base(events.BaseGreen, headB, red)
	e.react()
	e.react()
	if n := e.count(`SELECT count(*) FROM items WHERE kind = 'task' AND step = 'dropped'`); n != 1 {
		t.Errorf("%d tasks dropped", n)
	}
	if job := e.take(); job.Item != manual {
		t.Errorf("claimed %+v, want %s", job, manual)
	}
	e.noJob()
}

// A red phase that ended before the dispatcher saw it starts nothing, and one
// that replaced another drops the task of that one.
func TestOnlyTheCurrentRedPhaseHasATask(t *testing.T) {
	t.Parallel()
	e := newRoutineEnv(t, ReactorOptions{TaskPolicy: configured}, RoutineOptions{RedBaseRepos: []string{repo}})
	red := e.base(events.BaseRed, headA, 0)
	green := e.base(events.BaseGreen, headB, red)
	e.react()
	if n := e.redTasks(); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	red = e.base(events.BaseRed, headA, green)
	e.react()
	green = e.base(events.BaseGreen, headB, red)
	e.base(events.BaseRed, headB, green)
	e.react()
	job := e.take()
	if !strings.Contains(job.Session.Prompt, "seen red at "+headB) || e.redTasks() != 2 {
		t.Errorf("claimed %+v, %d tasks", job, e.redTasks())
	}
	e.noJob()
}

func TestARedBaseStartsNoTaskWithoutTheSetting(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	e.base(events.BaseRed, headA, 0)
	e.react()
	e.noJob()
	if n := e.redTasks(); n != 0 {
		t.Errorf("%d tasks", n)
	}
}
