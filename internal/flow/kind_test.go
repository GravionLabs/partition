package flow_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// A policy with a review prompt of its own cannot leave the kinds out, and
// older versions do not ask for them.
func TestEveryReviewOfV8IsAskedForTheKinds(t *testing.T) {
	own := flow.DefaultPolicy("owner", "main")
	own.Prompts[flow.RoleReview] = "Look at #{pull}."
	for name, policy := range map[string]flow.Policy{"default": flow.DefaultPolicy("owner", "main"), "own": own} {
		prompt := startReview(t, flow.DefaultV8{}, policy)
		for _, want := range []string{"Add the field `kind` to each finding", "Take the first of these that fits", "Add the field `evidence`"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: the prompt lacks %q:\n%s", name, want, prompt)
			}
		}
		at := 0
		for _, k := range protocol.FindingKinds {
			i := strings.Index(prompt, "- `"+string(k)+"`: ")
			if i <= at {
				t.Errorf("%s: the prompt does not explain %s in its place:\n%s", name, k, prompt)
			}
			at = i
		}
		if old := startReview(t, flow.DefaultV7{}, policy); strings.Contains(old, "`kind`") {
			t.Errorf("%s: v7 asks for kinds:\n%s", name, old)
		}
	}
	if latest, ok := flow.Builtin().Latest("default"); !ok || latest.Version() != 14 {
		t.Errorf("latest %v", latest)
	}
}

// withKinds gives every finding of a result a kind.
func withKinds(t *testing.T, ev flow.Event, kind any) (flow.Event, int) {
	t.Helper()
	var p map[string]any
	if json.Unmarshal(ev.Payload, &p) != nil {
		return ev, 0
	}
	result, _ := p["result"].(map[string]any)
	findings, _ := result["findings"].([]any)
	for _, f := range findings {
		if kind == nil {
			delete(f.(map[string]any), "kind")
		} else {
			f.(map[string]any)["kind"] = kind
		}
	}
	if len(findings) == 0 {
		return ev, 0
	}
	ev.Payload = must(json.Marshal(p))
	return ev, len(findings)
}

// The same results with and without kinds give the same decisions. Only the
// prompt of a fix session differs, by the kinds it names.
func TestTheKindChangesNoDecision(t *testing.T) {
	s := loadSuite(t, flow.DefaultV8{})
	compared, named := 0, 0
	compare := func(item flow.Item, ev flow.Event, policy flow.Policy, where string) {
		t.Helper()
		bare, n := withKinds(t, ev, nil)
		if n == 0 {
			return
		}
		want := string(must(json.Marshal(decide(flow.DefaultV8{}, item, bare, policy))))
		for _, kind := range []any{"test-weak", "no-such-kind", 7, []any{"design"}, nil} {
			with, _ := withKinds(t, ev, kind)
			got := string(must(json.Marshal(decide(flow.DefaultV8{}, item, with, policy))))
			if strings.Contains(got, "[test-weak] ") {
				named++
				got = strings.ReplaceAll(got, "[test-weak] ", "")
			}
			compared++
			if got != want {
				t.Errorf("%s with the kind %v: got\n%s\nwant\n%s", where, kind, got, want)
			}
		}
	}
	for i, item := range s.contract.Items {
		for _, ev := range s.contract.Events {
			compare(item, ev, s.policy, fmt.Sprintf("item %d (%s), %s at %d", i, item.Step, ev.Type, ev.Position))
		}
	}
	for _, seq := range s.sequences {
		policy, item := s.policy, seq.Item
		if seq.Policy != nil {
			policy = *seq.Policy
		}
		for i, st := range seq.Steps {
			compare(item, st.Event, policy, fmt.Sprintf("%s, event %d", seq.Name, i))
			item = flow.Apply(item, decide(flow.DefaultV8{}, item, st.Event, policy))
		}
	}
	if compared == 0 || named == 0 {
		t.Errorf("%d decisions compared, %d with a kind in a prompt, want some of each", compared, named)
	}
}
