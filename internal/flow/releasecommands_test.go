package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestReleaseCommandsNameWhatAppliesNow(t *testing.T) {
	candidate := &flow.Candidate{Commit: "c"}
	for _, c := range []struct {
		step string
		st   flow.ReleaseState
		want []string
	}{
		{flow.StepBuilding, flow.ReleaseState{}, []string{"stop"}},
		{flow.StepFixing, flow.ReleaseState{Candidate: candidate}, []string{"stop"}},
		{flow.StepApproval, flow.ReleaseState{Candidate: candidate}, []string{"approve", "stop"}},
		{flow.StepAsking, flow.ReleaseState{Candidate: candidate}, []string{"continue", "stop"}},
		{flow.StepAsking, flow.ReleaseState{Candidate: candidate, Asks: flow.AsksFaults}, []string{"approve", "continue", "stop"}},
		{flow.StepAsking, flow.ReleaseState{Candidate: candidate, Asks: flow.AsksRun, Merge: "m"}, []string{"stop"}},
		{flow.StepMerging, flow.ReleaseState{Candidate: candidate}, nil},
		{flow.StepReleasing, flow.ReleaseState{Merge: "m"}, nil},
		{flow.StepReleasing, flow.ReleaseState{}, []string{"stop"}},
		{flow.StepReleased, flow.ReleaseState{Candidate: candidate}, nil},
		{flow.StepStopped, flow.ReleaseState{}, nil},
		{flow.StepFailed, flow.ReleaseState{}, nil},
		{flow.StepEmpty, flow.ReleaseState{}, nil},
	} {
		if got := flow.ReleaseCommands(c.step, c.st); !slices.Equal(got, c.want) {
			t.Errorf("%s asking %q: %v, want %v", c.step, c.st.Asks, got, c.want)
		}
	}
}
