package flow

import (
	"encoding/json"
	"testing"
)

func TestOnlyAPolicyWithATrainPutsItOnTheMerge(t *testing.T) {
	if got := (Policy{}).train(); got != nil {
		t.Errorf("without merge: %+v", got)
	}
	if got := (Policy{Merge: MergeDirect, TrainSize: 2}).train(); got != nil {
		t.Errorf("direct: %+v", got)
	}
	if got := (Policy{Merge: MergeTrain}).train(); got == nil || *got != (TrainRules{Size: 3, WaitMinutes: 10}) {
		t.Errorf("train: %+v", got)
	}
}

func TestAMergeThroughATrainFitsTheSchemas(t *testing.T) {
	policy := DefaultPolicy("owner", "main")
	policy.Merge, policy.TrainSize, policy.TrainWaitMinutes = MergeTrain, 3, 10
	decision := Decision{Step: StepMerge, Actions: []Action{{
		Kind: ActionMerge, Pull: 1, Head: "0123456789012345678901234567890123456789",
		Gates: []string{GateChecksGreen}, Method: "squash", Train: policy.train(),
	}}}
	for schema, value := range map[string]any{SchemaPolicy: policy, SchemaDecision: decision} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(schema, data); err != nil {
			t.Errorf("%s: %v", schema, err)
		}
	}
}
