package flow

import (
	"encoding/json"
	"testing"
	"time"
)

// A stop that finds the release merging ends it once the answer of the merge
// shows that nothing was merged.
func TestAStopWhileMergingEndsTheReleaseUnlessItIsMerged(t *testing.T) {
	for name, tc := range map[string]struct {
		answer ReleaseRead
		want   []string
	}{
		"not merged":     {ReleaseRead{Head: "c", Checks: "success"}, []string{StepStopped}},
		"merged":         {ReleaseRead{Head: "c", Merged: true}, []string{StepReleased}},
		"refused":        {ReleaseRead{Head: "c", Checks: "success", Refused: "no"}, []string{StepPreparing, StepStopped}},
		"unknown, not":   {ReleaseRead{Error: "HTTP 502"}, []string{StepPreparing, StepStopped}},
		"checks pending": {ReleaseRead{Head: "c"}, []string{StepStopped}},
	} {
		t.Run(name, func(t *testing.T) {
			state, err := json.Marshal(ReleaseState{Commit: "c", Approved: "c", Branch: "b", Pull: 1})
			if err != nil {
				t.Fatal(err)
			}
			item := Item{Repo: "o/r", Number: 1, Step: StepMerging, State: state}
			decide := func(typ string, payload any) {
				t.Helper()
				data, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				d := Release{}.Decide(item, Event{Source: "dispatcher", Type: typ, Payload: data, Time: time.Unix(0, 0)},
					Policy{Release: &ReleaseSettings{}})
				item.Step, item.State = d.Step, d.State
			}
			decide(EventReleaseStop, struct{}{})
			if item.Step != StepMerging {
				t.Fatalf("after the stop: %s", item.Step)
			}
			decide(EventReleaseMergeAnswered, ReleaseRead{Pull: 1, Head: tc.answer.Head, Merged: tc.answer.Merged,
				Checks: tc.answer.Checks, Refused: tc.answer.Refused, Error: tc.answer.Error})
			if item.Step != tc.want[0] {
				t.Fatalf("after the answer: %s", item.Step)
			}
			if len(tc.want) > 1 {
				decide(EventReleaseRead, ReleaseRead{Pull: 1, Head: "c", Checks: "success"})
				if item.Step != tc.want[1] {
					t.Errorf("after the next read: %s", item.Step)
				}
			}
		})
	}
}
