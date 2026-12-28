package dispatcher

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestAWorkerHoldsAnIssueAndATaskOfOneNumber(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	runStream(t, e)
	token := e.worker("owner", "mac", 2, repo)
	task := store.ItemRef{Repo: repo, Number: 7, Kind: store.KindTask}
	e.enqueue(7)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: task, Session: protocol.Session{
			Role: "acceptance", Prompt: "p", Ref: "agent/task-7", Base: "main",
			Tier: "standard", Harness: "claude", ResultSchema: protocol.ResultVerdict,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	first, second := e.pull(token, 2), e.pull(token, 1)
	if first == nil || second == nil || first.Session.Item != "7" || second.Session.Item != "task-7" {
		t.Fatalf("pulled %+v and %+v", first, second)
	}
	reader := e.readToken("owner", true)
	state := e.state(reader)
	if len(state.Leases) != 1 || state.Leases[0].Number != 7 || state.Leases[0].Role != "writer" ||
		len(state.Workers) != 1 || state.Workers[0].Used != 2 {
		t.Errorf("leases %+v, workers %+v; want the lease of the issue only", state.Leases, state.Workers)
	}
	for _, ev := range openStream(t, e.ctx, e.http.Client(), e.http.URL, reader, 0).drain() {
		if ev.Type == store.EventJobLeased && ev.Item == nil {
			t.Errorf("event %+v", ev)
		}
	}
	events, err := e.store.EventsAfter(e.ctx, ref(7), 0)
	if err != nil || len(events) != 1 {
		t.Errorf("events of the issue: %+v, %v", events, err)
	}
}

func TestTheReactionLoopKeepsAnIssueAndATaskOfOneNumberApart(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	task := store.ItemRef{Repo: repo, Number: 7, Kind: store.KindTask}
	if err := e.tracker.Accept(e.ctx, ref(7)); err != nil {
		t.Fatal(err)
	}
	e.react()
	issue := e.itemState(7)
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{Ref: task, FlowName: "default", FlowVersion: issue.FlowVersion, Step: flow.StepNew})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "for/" + task.String(), Type: "test.event", Item: &task,
	}); err != nil {
		t.Fatal(err)
	}
	e.react()
	if got := e.itemState(7); !reflect.DeepEqual(got, issue) {
		t.Errorf("the issue changed with an event of the task: %+v, was %+v", got, issue)
	}
	if got, err := e.store.GetItem(e.ctx, task); err != nil || got.ProcessedPosition == 0 || got.Step != flow.StepNew {
		t.Errorf("task %+v, %v", got, err)
	}
	if job := e.take(); job.Item != ref(7) {
		t.Errorf("claimed %+v", job)
	}
	if err := Resume(e.ctx, e.store, flow.Builtin(), task, "owner"); err == nil || !strings.Contains(err.Error(), "is a task") {
		t.Errorf("resume of a task: %v", err)
	}
}
