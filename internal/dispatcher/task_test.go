package dispatcher

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

const answered = `{"verdict":"approve","commit":"` + headA + `","findings":[]}`

// configured gives the built-in policy of a task in repo and nowhere else.
func configured(r, kind string) (flow.Policy, error) {
	if r != repo {
		return flow.Policy{}, flow.ErrRepoNotConfigured
	}
	return flow.DefaultTaskPolicy("owner", "main", kind), nil
}

func (e *reactEnv) startTask(repo, cause string) store.ItemRef {
	e.t.Helper()
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindAcceptance, Repo: repo, Cause: cause})
	if err != nil {
		e.t.Fatal(err)
	}
	return ref
}

func (e *reactEnv) task(ref store.ItemRef) store.Item {
	e.t.Helper()
	item, err := e.store.GetItem(e.ctx, ref)
	if err != nil {
		e.t.Fatal(err)
	}
	return item
}

// reason is that of the last step change of the task in the log.
func (e *reactEnv) reason(ref store.ItemRef) string {
	e.t.Helper()
	all, err := e.store.EventsAfter(e.ctx, ref, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	var change struct {
		Reason string `json:"reason"`
	}
	for _, ev := range all {
		if ev.Type == flow.EventStepChanged {
			change.Reason = ""
			if err := json.Unmarshal(ev.Payload, &change); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	return change.Reason
}

func (e *reactEnv) end(job *store.ClaimedJob, outcome protocol.Outcome) {
	e.t.Helper()
	if err := e.store.Complete(e.ctx, e.worker, job.LeaseRef, store.Completion{Outcome: outcome, Summary: "it ended"}); err != nil {
		e.t.Fatal(err)
	}
	e.react()
}

func (e *reactEnv) noJob() {
	e.t.Helper()
	if job, err := e.store.ClaimJob(e.ctx, e.worker, store.Capabilities{FreeSlots: 1}); err != nil || job != nil {
		e.t.Fatalf("claim: %+v, %v; want none", job, err)
	}
}

func TestATaskRunsOneSessionAndIsDone(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref := e.startTask(repo, "c")
	if again := e.startTask(repo, "c"); again != ref {
		t.Errorf("a second start gives %s, the first %s", again, ref)
	}
	e.react()
	job := e.take()
	s := job.Session
	// The prompt has braces of its own, in its example of the result.
	unfilled := slices.ContainsFunc([]string{"{repo}", "{item}", "{base}", "{ref}", "{input}"},
		func(p string) bool { return strings.Contains(s.Prompt, p) })
	if job.Item != ref || s.Item != ref.Name() || s.Role != "acceptance" || s.Ref != "agent/"+ref.Name() || s.Base != "main" ||
		s.ResultSchema != protocol.ResultVerdict || !strings.Contains(s.Prompt, repo) || unfilled {
		t.Errorf("claimed %+v", job)
	}
	if got := e.task(ref); got.Step != flow.StepRunning || got.SessionsUsed != 1 || got.Owner != "owner" || len(got.Policy) == 0 {
		t.Errorf("task %+v", got)
	}
	e.finish(job, answered)
	e.react()
	e.noJob()
	if got := e.task(ref); got.Step != flow.StepDone {
		t.Errorf("step %s", got.Step)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type IN ('tracker.write', 'item.merge_requested', 'item.pull_read_requested')`); n != 0 {
		t.Errorf("%d writes", n)
	}
}

func TestATaskOfARepositoryThatIsNotConfiguredFails(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref := e.startTask("other/repo", "c")
	e.react()
	if got := e.task(ref); got.Step != flow.StepFailed || !strings.Contains(e.reason(ref), "not configured") {
		t.Errorf("task %+v, reason %q", got, e.reason(ref))
	}
}

// Lost leases and cancelled sessions run again within their limits; then the
// task fails, with the reason in the log, and no issue is labeled.
func TestATaskRunsAgainWithinALimitAndThenFails(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})

	lost := e.startTask(repo, "lost")
	e.react()
	for range flow.DefaultTaskBudget {
		e.take()
		e.clock.Advance(store.DefaultLeaseDuration)
		if _, err := e.store.ExpireLeases(e.ctx, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		e.react()
	}
	e.noJob()
	if got := e.task(lost); got.Step != flow.StepFailed || got.SessionsUsed != flow.DefaultTaskBudget ||
		!strings.Contains(e.reason(lost), "lease") {
		t.Errorf("task %+v, reason %q", got, e.reason(lost))
	}

	cancelled := e.startTask(repo, "cancelled")
	e.react()
	for range flow.MaxCancelled {
		e.end(e.take(), protocol.OutcomeCancelled)
	}
	e.noJob()
	if got := e.task(cancelled); got.Step != flow.StepFailed || got.SessionsUsed != 1 ||
		!strings.Contains(e.reason(cancelled), "cancelled") {
		t.Errorf("task %+v, reason %q", got, e.reason(cancelled))
	}

	failed := e.startTask(repo, "failed")
	e.react()
	e.end(e.take(), protocol.OutcomeFailed)
	e.noJob()
	if got := e.task(failed); got.Step != flow.StepFailed {
		t.Errorf("task %+v", got)
	}
	if n := e.count(`SELECT count(*) FROM events WHERE type = 'tracker.write'`); n != 0 || len(e.tracker.Writes()) != 0 {
		t.Errorf("%d writes requested, %+v made", n, e.tracker.Writes())
	}
}

func TestATaskNoWorkerHasTakenIsDropped(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{TaskPolicy: configured})
	ref := e.startTask(repo, "c")
	e.react()
	if err := DropTask(e.ctx, e.store, ref); err != nil {
		t.Fatal(err)
	}
	e.react()
	e.noJob()
	if got := e.task(ref); got.Step != flow.StepDropped {
		t.Errorf("step %s", got.Step)
	}
	if err := DropTask(e.ctx, e.store, store.ItemRef{Repo: repo, Number: 999, Kind: store.KindTask}); err == nil {
		t.Error("a task that does not exist is dropped")
	}
}

func TestOnlyAKindOfTaskIsStarted(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	for _, kind := range []string{"default", "nothing"} {
		if _, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: kind, Repo: repo}); err == nil ||
			!strings.Contains(err.Error(), "acceptance") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// writingTask is a task flow that asks for what no task may do.
type writingTask struct{ action flow.Action }

func (writingTask) Name() string         { return "writing" }
func (writingTask) Version() int         { return 1 }
func (writingTask) TaskKind() string     { return "writing" }
func (writingTask) Roles() []string      { return []string{"writing"} }
func (writingTask) Subscribes() []string { return []string{flow.EventTaskRequested} }

func (w writingTask) Decide(flow.Item, flow.Event, flow.Policy) flow.Decision {
	return flow.Decision{Step: flow.StepDone, Actions: []flow.Action{w.action}}
}

func TestADecisionOfATaskThatWritesIsRefused(t *testing.T) {
	t.Parallel()
	for _, action := range []flow.Action{
		{Kind: flow.ActionMerge, Pull: 1, Head: headA, Gates: []string{"checks-green"}, Method: "squash"},
		{Kind: flow.ActionReadPull, Pull: 1, Head: headA},
		{Kind: flow.ActionHandover, Reason: "r"},
		{Kind: flow.ActionResume},
		{Kind: flow.ActionMirror, Step: "done"},
		{Kind: writeClose, Pull: 1},
	} {
		t.Run(action.Kind, func(t *testing.T) {
			flows, err := flow.NewRegistry(writingTask{action})
			if err != nil {
				t.Fatal(err)
			}
			e := newReactEnv(t, ReactorOptions{Flows: flows, TaskPolicy: func(string, string) (flow.Policy, error) {
				return flow.DefaultTaskPolicy("owner", "main", "writing"), nil
			}})
			ref, _, err := StartTask(e.ctx, e.store, flows, TaskRequest{Kind: "writing", Repo: repo})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.reactor.ProcessAll(e.ctx); err == nil || !strings.Contains(err.Error(), "a task may not "+action.Kind) {
				t.Errorf("ProcessAll: %v", err)
			}
			if got := e.task(ref); got.Step != flow.StepNew || got.ProcessedPosition != 0 {
				t.Errorf("task %+v", got)
			}
			if n := e.count(`SELECT count(*) FROM events WHERE type <> 'task.requested'`); n != 0 || len(e.tracker.Writes()) != 0 {
				t.Errorf("%d events, writes %+v", n, e.tracker.Writes())
			}
		})
	}
}

// The state lists a task apart from the items, their jobs and their leases.
func TestTheStateListsTasksApartFromTheItems(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	token := e.worker("owner", "mac", 2, repo)
	ref, _, err := StartTask(e.ctx, e.store, flow.Builtin(), TaskRequest{Kind: flow.KindAcceptance, Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	reactor, err := NewReactor(ReactorOptions{Store: e.store, Route: fixedRoute("default", flow.DefaultPolicy("owner", "main")),
		TaskPolicy: configured, Now: e.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	react := func() {
		if err := reactor.ProcessAll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	react()
	reader := e.readToken("owner", false)
	state := e.state(reader)
	if len(state.Items)+len(state.WaitingJobs)+len(state.Leases) != 0 || len(state.Tasks) != 1 {
		t.Fatalf("state %+v", state)
	}
	task := state.Tasks[0]
	if task.Number != ref.Number || task.Kind != "acceptance" || task.Step != "running" || task.User != "owner" ||
		task.Budget != flow.DefaultTaskBudget || task.Waiting == nil || task.Lease != nil || task.Waiting.Reason == "" {
		t.Errorf("task %+v", task)
	}
	if e.pull(token, 2) == nil {
		t.Fatal("no job")
	}
	react()
	state = e.state(reader)
	if len(state.Leases) != 0 || state.Tasks[0].Lease == nil || state.Tasks[0].Waiting != nil || state.Tasks[0].Lease.Worker != "mac" {
		t.Errorf("state %+v", state)
	}
	e.token("someone", "pc")
	if other := e.state(e.readToken("someone", false)); len(other.Tasks) != 0 {
		t.Errorf("another user sees %+v", other.Tasks)
	}
	if got := types(e.taskEvents(ref)); !slices.Contains(got, "task.requested") {
		t.Errorf("events %v", got)
	}
}

func (e *env) taskEvents(ref store.ItemRef) []store.Event {
	e.t.Helper()
	all, err := e.store.EventsAfter(e.ctx, ref, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	return all
}
