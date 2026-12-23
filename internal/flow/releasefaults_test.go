package flow_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The counting of ADR 0008, "Limits and what ends the loop". A further
// candidate, also one built because main changed, is chosen with the state of
// the one before.
func TestWhichCandidatesCountTowardTheLimit(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "release/next")
	policy.Release = &flow.ReleaseSettings{CandidateWorkflow: "candidate.yml", Test: true, Faults: "propose"}
	written := func(result string) flow.FaultsWritten {
		return flow.FaultsWritten{Faults: []flow.WrittenFault{{Result: result, Issue: 20}}}
	}
	for name, tc := range map[string]struct {
		counted, limit, earlier int
		result                  string
		step                    string
		wantCounted             int
	}{
		"the 1st":                                  {result: flow.FaultCreated, step: flow.StepFixing, wantCounted: 1},
		"the 3rd":                                  {counted: 2, earlier: 2, result: flow.FaultCreated, step: flow.StepAsking, wantCounted: 3},
		"a comment counts too":                     {counted: 2, result: flow.FaultCommented, step: flow.StepAsking, wantCounted: 3},
		"only faults set aside earlier":            {counted: 2, result: flow.FaultSetAside, step: flow.StepPreparing, wantCounted: 2},
		"main changed after a 3rd that passed":     {counted: 2, earlier: 3, result: flow.FaultCreated, step: flow.StepAsking, wantCounted: 3},
		"main changed after faults then set aside": {counted: 2, earlier: 2, result: flow.FaultCreated, step: flow.StepAsking, wantCounted: 3},
		"main changed after an approved 3rd":       {counted: 3, earlier: 3, result: flow.FaultCreated, step: flow.StepAsking, wantCounted: 3},
		"the 4th after a continue":                 {counted: 3, limit: 6, earlier: 3, result: flow.FaultCreated, step: flow.StepFixing, wantCounted: 4},
		"the 6th after a continue":                 {counted: 5, limit: 6, earlier: 5, result: flow.FaultCreated, step: flow.StepAsking, wantCounted: 6},
	} {
		t.Run(name, func(t *testing.T) {
			state := flow.ReleaseState{
				Commit: commitA, Candidate: &flow.Candidate{Commit: commitA}, Writing: true, Report: &protocol.CandidateReportResult{},
				Counted: tc.counted, Limit: tc.limit, Earlier: tc.earlier,
				Faults: []flow.FaultIssue{{Issue: 20, SetAside: tc.result == flow.FaultSetAside}},
			}
			step, got := decideRelease(t, policy, flow.StepTesting, state, flow.EventFaultsWritten, written(tc.result))
			if step != tc.step || got.Counted != tc.wantCounted {
				t.Errorf("%s, counted %d", step, got.Counted)
			}
		})
	}
}

func TestOnlyAContinueForFaultsRaisesTheLimit(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "release/next")
	step, got := decideRelease(t, policy, flow.StepAsking,
		flow.ReleaseState{Commit: commitA, Counted: 3, Asks: flow.AsksFaults}, flow.EventReleaseContinue, nil)
	if step != flow.StepFixing || got.Limit != 6 || got.Asks != "" {
		t.Errorf("faults: %s %+v", step, got)
	}
	// Any other continue, here after a failed test, leaves the limit.
	step, got = decideRelease(t, policy, flow.StepAsking,
		flow.ReleaseState{Commit: commitA, Counted: 2, Tries: 2}, flow.EventReleaseContinue, nil)
	if step != flow.StepTesting || got.Limit != 0 || got.Counted != 2 {
		t.Errorf("test: %s %+v", step, got)
	}
}

func decideRelease(t *testing.T, policy flow.Policy, step string, state flow.ReleaseState, typ string, payload any) (string, flow.ReleaseState) {
	t.Helper()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	d := flow.Release{}.Decide(flow.Item{Repo: "GravionLabs/sandbox", Number: 3, Step: step, State: data},
		flow.Event{Source: "dispatcher", Type: typ, Time: time.Date(2030, 1, 2, 9, 0, 0, 0, time.UTC), Payload: body}, policy)
	var out flow.ReleaseState
	if err := json.Unmarshal(d.State, &out); err != nil {
		t.Fatal(err)
	}
	return d.Step, out
}
