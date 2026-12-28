package flow_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// removedPolicyKeys are keys a policy no longer has, as an item accepted
// before may have them stored.
var removedPolicyKeys = map[string]any{
	"gates": []string{"checks-green"}, "steps_off": []string{"review", "repair"},
	"reproduction": "required", "pictures": []string{"web/"},
}

// A stored policy with a removed key is read, and each decision is the one
// without the key.
func TestARemovedKeyOfAStoredPolicyHasNoEffect(t *testing.T) {
	for _, key := range slices.Sorted(maps.Keys(removedPolicyKeys)) {
		var stored map[string]any
		if err := json.Unmarshal(must(json.Marshal(flow.DefaultPolicy("owner", "main"))), &stored); err != nil {
			t.Fatal(err)
		}
		stored[key] = removedPolicyKeys[key]
		data := must(json.Marshal(stored))
		if err := flow.Validate(flow.SchemaPolicy, data); err != nil {
			t.Errorf("%s: %v", key, err)
		}
		var policy flow.Policy
		if err := json.Unmarshal(data, &policy); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got, want := delivered(t, policy), delivered(t, flow.DefaultPolicy("owner", "main")); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the item is decided differently:\n%+v\nwant\n%+v", key, got, want)
		}
	}
}

// delivered are the decisions of an item from its acceptance to its merge, by the
// policy.
func delivered(t *testing.T, policy flow.Policy) []flow.Decision {
	t.Helper()
	r, d := newRunOf(t, flow.Default{}, policy)
	all := []flow.Decision{d, r.implemented(), r.reviewed()}
	merge := r.result(approves(commitA))
	if merge.Step != flow.StepMerge || len(merge.Actions) == 0 ||
		!slices.Equal(merge.Actions[0].Gates, []string{flow.GateChecksGreen, flow.GateApprovedCommit}) {
		t.Fatalf("decision %+v, want a merge with both gates", merge)
	}
	all = append(all, merge)
	return append(all, r.event(flow.EventMergeDone, `{"request":4,"pull":12}`))
}
