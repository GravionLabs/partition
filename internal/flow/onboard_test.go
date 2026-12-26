package flow

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnOnboardTaskAsksForNoReviewAndNoMerge(t *testing.T) {
	t.Parallel()
	task := Task{Kind: KindOnboard}
	policy := DefaultTaskPolicy("owner", "main", KindOnboard)
	if policy.Tier != policy.StrongTier {
		t.Errorf("tier %s", policy.Tier)
	}
	event := func(typ string, payload any) Event {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return Event{Source: SourceDispatcher, Type: typ, Payload: data}
	}
	item := Item{Repo: "o/r", Number: 3, Step: StepNew}
	if d := task.Decide(item, event(EventTaskRequested, TaskRequest{Kind: KindOnboard}), policy); d.Step != StepFailed || len(d.Jobs) != 0 {
		t.Errorf("without a line: %+v", d)
	}
	d := task.Decide(item, event(EventTaskRequested, TaskRequest{Kind: KindOnboard, Lines: []string{"a line"}}), policy)
	if len(d.Jobs) != 1 || d.Jobs[0].ResultSchema != "pull_request" || d.Jobs[0].Ref != "agent/task-3" {
		t.Fatalf("%+v", d)
	}
	item.Step, item.State = d.Step, d.State
	for result, want := range map[string]string{`{"number":4,"head_commit":"abc"}`: StepDone, `{"head_commit":"abc"}`: StepFailed} {
		d := task.Decide(item, event(EventJobResult, map[string]any{"outcome": "succeeded", "result": json.RawMessage(result)}), policy)
		if d.Step != want || len(d.Jobs) != 0 || len(d.Actions) != 0 {
			t.Errorf("%s: %+v", result, d)
		}
	}
}

// The session is told to run the gate it proposes and to report the run in the
// body, also of a gate that fails.
func TestThePromptOfAnOnboardTaskAsksForTheRunOfTheGate(t *testing.T) {
	policy := DefaultTaskPolicy("owner", "main", KindOnboard)
	text := policy.Prompt(KindOnboard)
	for _, want := range []string{"Run the gate, the one you wrote", "also when the gate fails",
		`heading "Result of the gate"`, "`passed` or `failed`", "at most 50 lines and 4000 characters", "no token, password, key",
		"the time you are stopped at", "10 minutes before that time"} {
		if !strings.Contains(text, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
}
