package flow_test

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// modelled gives every role of the flow a model of its own.
func modelled(f flow.Flow, p flow.Policy) flow.Policy {
	p.Roles = map[string]flow.RoleOverride{}
	for _, role := range f.Roles() {
		p.Roles[role] = flow.RoleOverride{Model: "model-of-" + role}
	}
	return p
}

// savedModel gives the job an item of a fixture holds the model it would have
// been saved with.
func savedModel(t *testing.T, item flow.Item, p flow.Policy) flow.Item {
	t.Helper()
	var state map[string]any
	if len(item.State) == 0 {
		return item
	}
	if err := json.Unmarshal(item.State, &state); err != nil {
		t.Fatal(err)
	}
	if job, ok := state["job"].(map[string]any); ok {
		role, _ := job["role"].(string)
		job["model"] = p.Roles[role].Model
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	item.State = data
	return item
}

// Every job of the fixtures of every flow names the model of its role, also the
// ones enqueued again from the state, and none without the key.
func TestTheJobsOfARoleNameItsModel(t *testing.T) {
	// Per flow, as not every version has a fixture that starts each role.
	started := map[string]bool{}
	for _, f := range flow.Builtin().All() {
		s := loadSuite(t, f)
		for _, seq := range s.sequences {
			policy := s.policy
			if seq.Policy != nil {
				policy = *seq.Policy
			}
			for _, with := range []bool{true, false} {
				p := policy
				if with {
					p = modelled(f, p)
				}
				item := savedModel(t, seq.Item, p)
				for i, step := range seq.Steps {
					d := decide(f, item, step.Event, p)
					for _, j := range d.Jobs {
						want := ""
						if with {
							want, started[f.Name()+" "+j.Role] = "model-of-"+j.Role, true
						}
						if j.Model != want {
							t.Errorf("%s v%d, %s, event %d: the %s job names %q, want %q",
								f.Name(), f.Version(), seq.Name, i, j.Role, j.Model, want)
						}
					}
					item = flow.Apply(item, d)
				}
			}
		}
	}
	for _, f := range flow.Builtin().All() {
		for _, role := range f.Roles() {
			if !started[f.Name()+" "+role] {
				t.Errorf("%s: no fixture starts a %s session", f.Name(), role)
			}
		}
	}
}

// A policy stored before the key names no model, and its jobs none.
func TestAStoredPolicyWithoutAModelIsStillRead(t *testing.T) {
	const stored = `{"user":"owner","base":"main","harness":"claude","tier":"standard","strong_tier":"strong",
		"budget":5,"strong_from":4,"prompts":{},"prompts_at_job":true,"roles":{"review":{"tier":"strong"}}}`
	if err := flow.Validate(flow.SchemaPolicy, []byte(stored)); err != nil {
		t.Fatal(err)
	}
	var p flow.Policy
	if err := json.Unmarshal([]byte(stored), &p); err != nil || p.Roles["review"] != (flow.RoleOverride{Tier: "strong"}) {
		t.Fatalf("%+v, %v", p.Roles, err)
	}
}
