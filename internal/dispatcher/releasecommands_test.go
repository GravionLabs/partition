package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// The commands the read side names are those ApproveRelease, ContinueRelease
// and StopRelease accept, in every step and for each reason to ask.
func TestTheReadSideNamesTheCommandsTheDispatcherAccepts(t *testing.T) {
	t.Parallel()
	e := building(t)
	ctx := context.Background()
	type release struct {
		step string
		asks string
		// merged says that the commit is on the default branch.
		merged bool
		// bare is a release without a candidate.
		bare bool
	}
	var cases []release
	for _, step := range []string{flow.StepNew, flow.StepChoosing, flow.StepBuilding, flow.StepTesting, flow.StepPreparing,
		flow.StepFixing, flow.StepApproval, flow.StepMerging, flow.StepReleasing} {
		cases = append(cases, release{step: step}, release{step: step, merged: true})
	}
	cases = append(cases, release{step: flow.StepApproval, bare: true})
	for _, asks := range []string{"", flow.AsksChecks, flow.AsksMain, flow.AsksHead, flow.AsksRefused, flow.AsksBranch,
		flow.AsksPerson, flow.AsksFaults, flow.AsksRun} {
		cases = append(cases, release{step: flow.StepAsking, asks: asks}, release{step: flow.StepAsking, asks: asks, bare: true})
	}
	for _, step := range flow.ReleaseEndSteps() {
		cases = append(cases, release{step: step})
	}
	for i, c := range cases {
		st := flow.ReleaseState{Asks: c.asks}
		if !c.bare {
			st.Candidate = &flow.Candidate{Commit: commitA, Version: "1.4.0"}
		}
		if c.merged {
			st.Merge = commitA
		}
		state, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("owner/release%d", i)
		ref := store.ItemRef{Repo: name, Number: 1000 + i, Kind: store.KindRelease}
		err = e.store.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{Ref: ref, Owner: "owner", FlowName: flow.NameRelease, FlowVersion: 1,
				Step: c.step, State: state})
		})
		if err != nil {
			t.Fatal(err)
		}
		sent := readRelease(store.ReleaseRow{Ref: ref, User: "owner", Step: c.step, State: state}).Commands
		var accepted []string
		if _, err := ApproveRelease(ctx, e.store, "owner", name, "1.4.0"); err == nil {
			accepted = append(accepted, flow.CommandApprove)
		}
		if _, err := ContinueRelease(ctx, e.store, name); err == nil {
			accepted = append(accepted, flow.CommandContinue)
		}
		if _, err := StopRelease(ctx, e.store, name); err == nil {
			accepted = append(accepted, flow.CommandStop)
		}
		if !slices.Equal(sent, accepted) {
			t.Errorf("%+v: the state names %v, the dispatcher accepts %v", c, sent, accepted)
		}
	}
}

func TestTheReadSideNamesTheReleasedVersion(t *testing.T) {
	t.Parallel()
	state, err := json.Marshal(flow.ReleaseState{Version: "v0.3.0",
		Candidate: &flow.Candidate{Commit: "c", Version: "0.3.0-rc017"}})
	if err != nil {
		t.Fatal(err)
	}
	for step, want := range map[string]string{flow.StepReleased: "v0.3.0", flow.StepStopped: "", flow.StepAsking: ""} {
		got := readRelease(store.ReleaseRow{Step: step, State: state})
		if got.ReleasedVersion != want || got.Candidate == nil || got.Candidate.Version != "0.3.0-rc017" {
			t.Errorf("%s: released version %q, candidate %+v", step, got.ReleasedVersion, got.Candidate)
		}
	}
}
