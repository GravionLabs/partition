package flow_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheTaskOnAnswersEndsDoneOnlyWithAResultWithinWhatItWasGiven(t *testing.T) {
	task := flow.Task{Kind: flow.KindRefineAnswers}
	policy := flow.DefaultTaskPolicy("owner", "main", flow.KindRefineAnswers)
	event := func(typ string, payload any) flow.Event {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return flow.Event{Source: flow.SourceDispatcher, Type: typ, Time: time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC), Payload: data}
	}
	item := flow.Item{Repo: "GravionLabs/sandbox", Number: 7, Step: flow.StepNew}
	without := task.Decide(item, event(flow.EventTaskRequested, flow.TaskRequest{Kind: task.Kind, Input: "data"}), policy)
	if without.Step != flow.StepFailed || len(without.Jobs) != 0 {
		t.Errorf("started without what it is given: %+v", without)
	}
	scope := &protocol.AnswerScope{Issues: []int{4}, Comments: []int64{1},
		Questions: []protocol.ScopeQuestion{{Number: 1, Issue: 4, Open: true}}}
	started := task.Decide(item, event(flow.EventTaskRequested,
		flow.TaskRequest{Kind: task.Kind, Input: "the data", Answers: scope}), policy)
	if started.Step != flow.StepRunning || len(started.Jobs) != 1 || started.Jobs[0].ResultSchema != protocol.ResultRefineAnswers ||
		started.Jobs[0].Tier != "strong" || !strings.Contains(started.Jobs[0].Prompt, "the data") {
		t.Fatalf("%+v", started)
	}
	item.Step, item.State, item.SessionsUsed = flow.StepRunning, started.State, 1
	for name, c := range map[string]struct{ result, step, reason string }{
		"within":  {`{"questions":[{"number":1,"state":"open","text":"Unclear."}],"issues":[],"new_questions":[]}`, flow.StepDone, ""},
		"outside": {`{"questions":[{"number":2,"state":"open","text":"x"}],"issues":[],"new_questions":[]}`, flow.StepFailed, "no question 2"},
		"shape":   {`{"questions":[]}`, flow.StepFailed, "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			d := task.Decide(item, event(flow.EventJobResult,
				map[string]any{"outcome": "succeeded", "result": json.RawMessage(c.result)}), policy)
			if d.Step != c.step || c.reason != "" && !strings.Contains(string(d.Events[0].Payload), c.reason) {
				t.Errorf("%+v: %s", d, d.Events[0].Payload)
			}
		})
	}
}
