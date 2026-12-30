package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// touchesOfTheMerge brings the run to the merge and returns what it carries.
func (r *run) touchesOfTheMerge() *flow.ProtectedMerge {
	r.t.Helper()
	r.implemented()
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 {
		r.t.Fatalf("no merge in %+v", d)
	}
	return d.Actions[i].Protected
}

func TestTheMergeCarriesThePathsOfTheAcceptedText(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	accept := func(f flow.Flow, paths string) *run {
		r, _ := newRunOf(t, f, policy)
		// The item starts anew with the paths of this text.
		r.item.Step, r.item.State = flow.StepNew, nil
		r.event(flow.EventItemAccepted, `{"paths":`+paths+`}`)
		return r
	}
	if p := accept(flow.Default{}, `["go.mod"]`).touchesOfTheMerge(); p == nil || !slices.Equal(p.Touches, []string{"go.mod"}) {
		t.Errorf("the merge carries %+v", p)
	}
	// A new text that is accepted brings its own paths.
	r := accept(flow.Default{}, `["go.mod"]`)
	r.event(flow.EventItemWithdrawn, `{}`)
	r.event(flow.EventItemAccepted, `{"paths":["go.sum"]}`)
	r.result(`{"number":12,"head_commit":"` + commitA + `"}`)
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || d.Actions[i].Protected == nil || !slices.Equal(d.Actions[i].Protected.Touches, []string{"go.sum"}) {
		t.Errorf("after the new acceptance: %+v", d)
	}
}

// A closed issue that is reopened and accepted with a changed text is reviewed
// again, and the merge carries the paths of the new text.
func TestAnAcceptanceFromStepClosedBringsItsOwnPaths(t *testing.T) {
	r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
	r.item.Step, r.item.State = flow.StepNew, nil
	r.event(flow.EventItemAccepted, `{"paths":["go.mod"]}`)
	r.implemented()
	r.item.Step = flow.StepClosed
	r.event(flow.EventItemAccepted, `{"paths":["go.sum"]}`)
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || d.Actions[i].Protected == nil || !slices.Equal(d.Actions[i].Protected.Touches, []string{"go.sum"}) {
		t.Errorf("after the acceptance from closed: %+v", d)
	}
}

// Only the text a person released lets its line release workflow files.
func TestTheMergeSaysWhetherAPersonReleasedTheText(t *testing.T) {
	for payload, want := range map[string]bool{
		`{"paths":["a"],"released_by":"owner","released_by_kind":"github"}`: true,
		`{"paths":["a"],"released_by":"bert","released_by_kind":"user"}`:    true,
		`{"paths":["a"],"released_by":"partition"}`:                         false,
		`{"paths":["a"],"released_by":"x","released_by_kind":"other"}`:      false,
		`{"paths":["a"]}`: false,
	} {
		r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
		r.item.Step, r.item.State = flow.StepNew, nil
		r.event(flow.EventItemAccepted, payload)
		if p := r.touchesOfTheMerge(); p == nil || p.Released != want {
			t.Errorf("%s: the merge carries %+v, want released %v", payload, p, want)
		}
	}
}

// A person's release does not outlive its text.
func TestANewAcceptanceBringsItsOwnRelease(t *testing.T) {
	r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
	r.item.Step, r.item.State = flow.StepNew, nil
	r.event(flow.EventItemAccepted, `{"paths":["a"],"released_by":"owner","released_by_kind":"github"}`)
	r.implemented()
	r.item.Step = flow.StepClosed
	r.event(flow.EventItemAccepted, `{"paths":["a"],"released_by":"partition"}`)
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || d.Actions[i].Protected == nil || d.Actions[i].Protected.Released {
		t.Errorf("after the acceptance from closed: %+v", d)
	}
}
