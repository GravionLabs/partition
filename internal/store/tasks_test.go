package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func newTask(cause string) NewTask {
	return NewTask{
		Repo: repo, Flow: "acceptance", Version: 1, Cause: cause, Needs: []string{"gpu"},
		Requested: "task.requested", StepNew: "new", Ended: []string{"done", "failed", "dropped"},
	}
}

func (e *env) startTask(task NewTask) (ItemRef, bool) {
	e.t.Helper()
	ref, started, err := e.store.StartTask(e.ctx, task)
	if err != nil {
		e.t.Fatal(err)
	}
	return ref, started
}

func TestTheSameCauseStartsOneTask(t *testing.T) {
	e := newEnv(t)
	first, started := e.startTask(newTask("abc"))
	again, second := e.startTask(newTask("abc"))
	other, third := e.startTask(newTask("def"))
	if !started || second || !third || first != again || other == first || first.Kind != KindTask {
		t.Errorf("%v %t, %v %t, %v %t", first, started, again, second, other, third)
	}
	if keys := e.eventRefs(first); !slices.Equal(keys, []string{"task/" + repo + "/acceptance/abc"}) {
		t.Errorf("events: %v", keys)
	}
	item, err := e.store.GetItem(e.ctx, first)
	if err != nil || item.Step != "new" || item.FlowName != "acceptance" || item.FlowVersion != 1 {
		t.Errorf("item %+v, %v", item, err)
	}
}

func TestWithoutACauseTheOpenTaskIsMeant(t *testing.T) {
	e := newEnv(t)
	// A cause that is the number of the next task does not hide it.
	taken, _ := e.startTask(newTask("2"))
	item, err := e.store.GetItem(e.ctx, taken)
	if err != nil {
		t.Fatal(err)
	}
	item.Step = "done"
	e.put(item)
	first, started := e.startTask(newTask(""))
	again, second := e.startTask(newTask(""))
	if !started || second || first != again || first == taken {
		t.Errorf("%v %t, %v %t, taken %v", first, started, again, second, taken)
	}
	item.Ref, item.Step = first, "failed"
	e.put(item)
	if next, started := e.startTask(newTask("")); !started || next == first {
		t.Errorf("after the end: %v %t", next, started)
	}
}

func TestATaskTakesTheRepositoryAsItWasGranted(t *testing.T) {
	e := newEnv(t)
	e.worker("owner", "mac", []string{repo}, claude(1))
	task := newTask("x")
	task.Repo = "gravionlabs/PARTITION"
	if ref, _ := e.startTask(task); ref.Repo != repo {
		t.Errorf("repo %q", ref.Repo)
	}
}

// Each worker but the last misses one thing the job of a task asks for; with
// free(1) and a gpu claude worker of the owner it would be taken.
func TestATaskIsTakenByTheRulesOfEveryJob(t *testing.T) {
	e := newEnv(t)
	ref, _ := e.startTask(newTask("x"))
	var jobID int64
	err := e.store.InTx(e.ctx, func(ctx context.Context, tx Tx) error {
		var err error
		jobID, err = e.store.EnqueueJob(ctx, tx, JobSpec{User: "owner", Item: ref, Needs: []string{"gpu"}, Session: protocol.Session{
			Role: "writer", Prompt: "Answer it.", Ref: "main", Base: "main",
			Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultPullRequest,
		}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	refused := func(name string, worker Identity, caps Capabilities) {
		t.Helper()
		if job := e.claim(worker, caps); job != nil {
			t.Fatalf("%s took job %d", name, job.JobID)
		}
	}

	// The owner has no grant yet.
	ungranted := e.worker("owner", "ungranted", nil, claude(1, "gpu"))
	refused("a worker without the grant", ungranted, free(1))
	other := e.worker("other", "other", []string{repo}, claude(1, "gpu"))
	refused("a worker of another user", other, free(1))
	untagged := e.worker("owner", "untagged", []string{repo}, claude(1))
	refused("a worker without the tag", untagged, free(1))
	codex := claude(1, "gpu")
	codex.Harnesses = []protocol.Harness{{Harness: "codex", Accounts: []string{"personal"}}}
	refused("a worker without the harness", e.worker("owner", "codex", nil, codex), free(1))
	matching := e.worker("owner", "mac", nil, claude(1, "gpu"))
	limited := free(1)
	limited.Accounts = []protocol.Account{{Harness: "claude", Account: "personal", AtLimit: true}}
	refused("a worker with its accounts at the limit", matching, limited)

	if job := e.claim(matching, free(1)); job == nil || job.JobID != jobID || job.Item != ref {
		t.Errorf("the matching worker took %+v, want job %d of %v", job, jobID, ref)
	}
}

// A fix, review or implement session is taken before a task; a task that waited
// for an hour is ordered as priority 3, by age.
func TestATaskWaitsBehindTheItemsButNotForEver(t *testing.T) {
	e := newEnv(t)
	worker := e.worker("owner", "mac", []string{repo}, claude(1)).WorkerID
	task := ItemRef{Repo: repo, Number: 1, Kind: KindTask}
	job := func(ref ItemRef, priority int, age time.Duration) {
		id := e.enqueueRef(ref)
		if _, err := e.pool.Exec(e.ctx, `UPDATE river_job SET priority = $2, scheduled_at = now() - $3::interval WHERE id = $1`,
			id, priority, age); err != nil {
			t.Fatal(err)
		}
	}
	item := func(n int) ItemRef { return ItemRef{Repo: repo, Number: n} }
	var got []string
	take := func() {
		claimed, err := e.store.ClaimJob(e.ctx, worker, Capabilities{FreeSlots: 1})
		if err != nil || claimed == nil {
			t.Fatalf("claim: %+v, %v", claimed, err)
		}
		got = append(got, claimed.Item.Name())
		if err := e.store.Complete(e.ctx, worker, claimed.LeaseRef, Completion{Outcome: protocol.OutcomeSucceeded}); err != nil {
			t.Fatal(err)
		}
	}

	job(task, 4, 30*time.Minute)
	job(item(2), 3, 0)
	job(item(3), 2, 0)
	job(item(4), 1, 0)
	for range 4 {
		take()
	}
	// Old enough, it goes before newer implement sessions, but after fixes,
	// reviews and an older implement session.
	task.Number = 5
	job(task, 4, 2*time.Hour)
	job(item(6), 3, 0)
	job(item(7), 3, 90*time.Minute)
	job(item(8), 3, 3*time.Hour)
	job(item(9), 2, 0)
	for range 5 {
		take()
	}
	want := []string{"4", "3", "2", "task-1", "9", "8", "task-5", "7", "6"}
	if !slices.Equal(got, want) {
		t.Errorf("taken %v, want %v", got, want)
	}
}

func TestAPauseHoldsATask(t *testing.T) {
	e := newEnv(t)
	worker := e.worker("owner", "mac", []string{repo}, claude(1))
	task := ItemRef{Repo: repo, Number: 1, Kind: KindTask}
	e.put(Item{Ref: task, FlowName: "acceptance", FlowVersion: 1, Step: "running"})
	e.enqueueRef(task)
	e.pause(repo, "update")

	if job := e.claim(worker, free(1)); job != nil {
		t.Fatalf("a task of a paused repository was taken: %+v", job)
	}
	state, err := e.store.ReadState(e.ctx, Reader{All: true}, nil, InWork{})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Tasks) != 1 || state.Tasks[0].Waiting == nil || state.Tasks[0].Waiting.Reason != protocol.WaitPaused {
		t.Errorf("tasks: %+v", state.Tasks)
	}
	e.unpause(repo)
	if job := e.claim(worker, free(1)); job == nil || job.Item != task {
		t.Errorf("after the pause: %+v", job)
	}
}
