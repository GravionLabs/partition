package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// touchesOfTheMerge brings the run to the merge and returns what it carries.
func (r *run) touchesOfTheMerge() *flow.ProtectedMerge {
	r.t.Helper()
	r.implemented("")
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 {
		r.t.Fatalf("no merge in %+v", d)
	}
	return d.Actions[i].Protected
}

func TestTheMergeCarriesThePathsOfTheAcceptedTextFromV12(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	accept := func(f flow.Flow, paths string) *run {
		r, _ := newRunOf(t, f, policy)
		// The item starts anew with the paths of this text.
		r.item.Step, r.item.State = flow.StepNew, nil
		r.event(flow.EventItemAccepted, `{"paths":`+paths+`}`)
		return r
	}
	if p := accept(flow.DefaultV12{}, `["go.mod"]`).touchesOfTheMerge(); p == nil || !slices.Equal(p.Touches, []string{"go.mod"}) {
		t.Errorf("v12 carries %+v", p)
	}
	if p := accept(flow.DefaultV11{}, `["go.mod"]`).touchesOfTheMerge(); p != nil {
		t.Errorf("v11 carries %+v", p)
	}
	// A new text that is accepted brings its own paths.
	r := accept(flow.DefaultV12{}, `["go.mod"]`)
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
	r, _ := newRunOf(t, flow.DefaultV12{}, flow.DefaultPolicy("owner", "main"))
	r.item.Step, r.item.State = flow.StepNew, nil
	r.event(flow.EventItemAccepted, `{"paths":["go.mod"]}`)
	r.implemented("")
	r.item.Step = flow.StepClosed
	r.event(flow.EventItemAccepted, `{"paths":["go.sum"]}`)
	r.reviewed()
	d := r.result(approves(commitA))
	i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
	if i < 0 || d.Actions[i].Protected == nil || !slices.Equal(d.Actions[i].Protected.Touches, []string{"go.sum"}) {
		t.Errorf("after the acceptance from closed: %+v", d)
	}
}
