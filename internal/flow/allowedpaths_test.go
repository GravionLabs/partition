package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

const permission = `{"by":"owner","via":"web","body_sha256":"x","at":"2030-01-02T10:00:00Z"}`

// leftForPaths brings an item to the handover for a protected path.
func leftForPaths(t *testing.T, f flow.Flow) *run {
	t.Helper()
	r, _ := newRunOf(t, f, flow.DefaultPolicy("owner", "main"))
	r.implemented("")
	r.reviewed()
	r.refused(r.result(approves(commitA)), flow.RefusedProtectedPath)
	if r.item.Step != flow.StepHandover {
		t.Fatalf("the item is in %s", r.item.Step)
	}
	return r
}

func merges(d flow.Decision) bool {
	return slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge })
}

func TestThePermissionGoesOnWithTheMergeOfTheApprovedHead(t *testing.T) {
	r := leftForPaths(t, flow.DefaultV14{})
	d := r.event(flow.EventPathsAllowed, permission)
	if d.Step != flow.StepMerge || !merges(d) || len(d.Jobs) != 0 ||
		!slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionResume }) {
		t.Fatalf("decision %+v", d)
	}
	// Refused again, it is handed over again, and a new permission counts anew.
	d = r.refused(d, flow.RefusedProtectedPath)
	if d.Step != flow.StepHandover {
		t.Errorf("after another refusal: %+v", d)
	}
}

func TestThePermissionMergesNothingAReviewDidNotSee(t *testing.T) {
	for name, before := range map[string]func(r *run){
		"a new head": func(r *run) {
			r.event(flow.EventPullHeadChanged, `{"pull":12,"head":"`+commitB+`","head_ref":"agent/7-delivery"}`)
		},
		"a closed pull request": func(r *run) { r.event(flow.EventPullClosed, `{"pull":12}`) },
		"a withdrawn issue":     func(r *run) { r.event(flow.EventItemWithdrawn, `{}`) },
	} {
		t.Run(name, func(t *testing.T) {
			r := leftForPaths(t, flow.DefaultV14{})
			before(r)
			if d := r.event(flow.EventPathsAllowed, permission); d.Step != flow.StepHandover || merges(d) || len(d.Jobs) != 0 {
				t.Errorf("decision %+v", d)
			}
		})
	}
	t.Run("an earlier version", func(t *testing.T) {
		r := leftForPaths(t, flow.DefaultV13{})
		if d := r.event(flow.EventPathsAllowed, permission); merges(d) {
			t.Errorf("decision %+v", d)
		}
	})
	t.Run("an event of a worker", func(t *testing.T) {
		r := leftForPaths(t, flow.DefaultV14{})
		ev := flow.Event{Source: "worker:owner/box", Type: flow.EventPathsAllowed, Payload: []byte(permission), Position: 999}
		if d := r.flow.Decide(r.item, ev, r.policy); merges(d) {
			t.Errorf("decision %+v", d)
		}
	})
	t.Run("another handover", func(t *testing.T) {
		r, _ := newRunOf(t, flow.DefaultV14{}, flow.DefaultPolicy("owner", "main"))
		r.implemented("")
		r.reviewed()
		r.refused(r.result(approves(commitA)), flow.RefusedWorkflowFiles)
		if d := r.event(flow.EventPathsAllowed, permission); d.Step != flow.StepHandover || merges(d) {
			t.Errorf("decision %+v", d)
		}
	})
}
