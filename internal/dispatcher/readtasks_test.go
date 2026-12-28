package dispatcher

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// For each kind the log names them for, a task has the issues and pull requests
// it wrote, with its times; only who sees the task sees them.
func TestTheStateSaysWhatATaskWroteAndWhen(t *testing.T) {
	t.Parallel()
	e := newEnv(t, readOptions())
	e.worker("owner", "mac", 2, repo)
	record := func(item *store.ItemRef, source, typ, key string, payload any) {
		t.Helper()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{Source: source, Key: key, Type: typ, Item: item, Payload: data}); err != nil {
			t.Fatal(err)
		}
	}
	task := func(kind, cause, step string) store.ItemRef {
		t.Helper()
		ref, _, err := e.store.StartTask(e.ctx, store.NewTask{
			Repo: repo, Flow: kind, Version: 1, Cause: cause, Requested: flow.EventTaskRequested, StepNew: step,
		})
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(flow.TaskSteps(), step) {
			record(&ref, store.SourceDispatcher, "item.step_changed", "end/"+ref.String(), map[string]string{"to": step})
		}
		return ref
	}
	proposal := func(ref store.ItemRef, issue int) {
		entry := ref.Name() + "/1/1"
		record(nil, store.SourceDispatcher, events.ProposalWritten, keyProposal+repo+"/"+entry,
			proposalRecord{Repo: repo, Entry: entry, Issue: issue})
	}
	planned := func(ref store.ItemRef, issue int) {
		record(nil, store.SourceDispatcher, EventPlanStarted, keyPlanStarted+ref.String(),
			planStarted{Plan: events.Plan{Repo: repo, Issue: issue}, Task: ref})
	}
	refined := func(ref store.ItemRef, issue int) {
		record(nil, store.SourceDispatcher, EventRefineEnded, "refine-ended/"+ref.String(),
			refineRecord{Repo: repo, Run: 1, Issue: issue, Task: ref.String(), Step: flow.StepDone})
	}
	fault := func(release, candidate, issue int) {
		ref := store.ItemRef{Repo: repo, Number: release, Kind: store.KindRelease}
		key := "fault/" + ref.String() + "/" + strconv.Itoa(candidate) + "/" + strconv.Itoa(issue)
		record(&ref, store.SourceDispatcher, EventFaultRecorded, key,
			faultRecord{Candidate: candidate, Fault: 1, WrittenFault: flow.WrittenFault{Issue: issue}})
	}
	result := func(ref store.ItemRef, key, outcome string, result any) {
		record(&ref, store.SourceDispatcher, store.EventJobResult, key+ref.String(),
			map[string]any{"outcome": outcome, "result": result})
	}

	want := map[int][]protocol.ReadWritten{}
	issues := func(ref store.ItemRef, numbers ...int) {
		for _, n := range numbers {
			want[ref.Number] = append(want[ref.Number], protocol.ReadWritten{Type: protocol.WrittenIssue, Number: n})
		}
	}
	for i, kind := range []string{flow.KindObserve, flow.KindLearn, flow.KindProjectReview, flow.KindReleaseCheck} {
		ref := task(kind, "p", flow.StepDone)
		proposal(ref, 10+i)
		issues(ref, 10+i)
	}
	plan := task(flow.KindPlan, "done", flow.StepDone)
	planned(plan, 20)
	issues(plan, 20)
	planned(task(flow.KindPlan, "failed", flow.StepFailed), 21)
	refine := task(flow.KindRefine, "done", flow.StepDone)
	refined(refine, 30)
	issues(refine, 30)
	refined(task(flow.KindRefine, "failed", flow.StepFailed), 31)
	sync := task(flow.KindSync, "s", "review")
	result(sync, "implement", "succeeded", map[string]any{"number": 40})
	result(sync, "review", "succeeded", map[string]any{"verdict": "approve"})
	result(sync, "lost", "failed", map[string]any{"number": 41})
	want[sync.Number] = []protocol.ReadWritten{{Type: protocol.WrittenPull, Number: 40}}
	candidate := task(flow.KindCandidate, "release-3/2/1", flow.StepDone)
	fault(3, 2, 50)
	fault(3, 1, 51)
	fault(4, 2, 52)
	issues(candidate, 50)
	// An earlier attempt at the same candidate gave no report.
	task(flow.KindCandidate, "release-3/2/0", flow.StepFailed)
	// The log names nothing these kinds wrote.
	for _, kind := range []string{flow.KindPlan, flow.KindRedBase, flow.KindAcceptance, flow.KindRefineAnswers} {
		task(kind, "a", flow.StepDone)
	}
	task(flow.KindPlan, "r", flow.StepRunning)

	state := e.state(e.readToken("owner", false))
	if len(state.Tasks) != 16 {
		t.Fatalf("%d tasks", len(state.Tasks))
	}
	for _, got := range state.Tasks {
		if !slices.Equal(got.Wrote, want[got.Number]) {
			t.Errorf("%s %d in %s wrote %+v, want %+v", got.Kind, got.Number, got.Step, got.Wrote, want[got.Number])
		}
		ended := slices.Contains(flow.TaskSteps(), got.Step)
		if got.RequestedAt == nil || (got.EndedAt != nil) != ended {
			t.Errorf("task %d in %s: requested %v, ended %v", got.Number, got.Step, got.RequestedAt, got.EndedAt)
		}
		if ended && got.EndedAt != nil && got.EndedAt.Before(*got.RequestedAt) {
			t.Errorf("task %d ended before it was requested", got.Number)
		}
	}
	e.token("someone", "pc")
	if other := e.state(e.readToken("someone", false)); len(other.Tasks) != 0 {
		t.Errorf("another user sees %+v", other.Tasks)
	}
}
