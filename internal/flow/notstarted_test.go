package flow_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

const billing = "The job was not started because recent account payments have failed or your spending limit needs to be increased."

// approvedRun is an item of a flow whose review approved commitA, and the
// decision that asks for the merge.
func approvedRun(t *testing.T, f flow.Flow) (*run, flow.Decision) {
	t.Helper()
	r := reviewing(t, f)
	return r, r.approvedNaming(`[]`)
}

// refusedUnstarted refuses the merge of the decision for red checks that GitHub
// did not start.
func (r *run) refusedUnstarted(d flow.Decision, checks ...flow.NotStartedCheck) flow.Decision {
	r.t.Helper()
	if !slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge }) {
		r.t.Fatalf("no merge: %+v", d)
	}
	payload := must(json.Marshal(flow.MergeOutcome{Request: r.position, Pull: 12, Head: commitA,
		Reason: flow.RefusedChecksFailed, BaseChecks: "success", FailedChecks: []string{"test"}, NotStarted: checks}))
	return r.event(flow.EventMergeRefused, string(payload))
}

func mergeAction(d flow.Decision) *flow.Action {
	if i := slices.IndexFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionMerge }); i >= 0 {
		return &d.Actions[i]
	}
	return nil
}

func TestAJobGitHubDidNotStartHandsOverAtOnce(t *testing.T) {
	for _, base := range []string{"success", "failure", ""} {
		r, d := approvedRun(t, flow.DefaultV18{})
		payload := must(json.Marshal(flow.MergeOutcome{Request: r.position, Pull: 12, Head: commitA, Reason: flow.RefusedChecksFailed,
			BaseChecks: base, FailedChecks: []string{"test", "lint"},
			NotStarted: []flow.NotStartedCheck{{Name: "test"}, {Name: "lint", Message: billing}, {Name: "test", Message: "another"}}}))
		if mergeAction(d) == nil {
			t.Fatalf("no merge: %+v", d)
		}
		d = r.event(flow.EventMergeRefused, string(payload))
		h := d.Handover()
		if h == nil || h.Code != flow.CodeChecksNotStarted || d.Step != flow.StepHandover || len(d.Jobs) != 0 || mergeAction(d) != nil ||
			slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind != flow.ActionHandover && a.Kind != flow.ActionMirror }) ||
			slices.ContainsFunc(d.Events, func(e flow.NewEvent) bool { return e.Type == flow.EventRepairSession }) {
			t.Fatalf("base %q: decision %+v, want the handover alone", base, d)
		}
		want := "GitHub did not start these checks of " + commitA + ": `test`, `lint`; GitHub said: `" + billing +
			"`. Fix the cause, run the failed jobs again, then give the item back"
		if h.Reason != want {
			t.Errorf("reason %q, want %q", h.Reason, want)
		}
	}
}

// Version 17 takes such a refusal for a red check as before.
func TestItemsOnVersion17FixAJobGitHubDidNotStart(t *testing.T) {
	r, d := approvedRun(t, flow.DefaultV17{})
	d = r.refusedUnstarted(d, flow.NotStartedCheck{Name: "test", Message: billing})
	job(t, d, flow.RoleFix)
}

func TestTheMessageOfGitHubReachesTheReasonAsData(t *testing.T) {
	r, d := approvedRun(t, flow.DefaultV18{})
	d = r.refusedUnstarted(d, flow.NotStartedCheck{Name: "a`\n@owner", Message: "see\n`@owner` #1 " + strings.Repeat("x", 2000)})
	h := d.Handover()
	if h == nil || strings.Contains(h.Reason, "\n") || !strings.Contains(h.Reason, "`a' @owner`") ||
		!strings.Contains(h.Reason, "`see '@owner' #1 x") || strings.Contains(h.Reason, strings.Repeat("x", 500)) {
		t.Errorf("handover %+v", h)
	}
	r, d = approvedRun(t, flow.DefaultV18{})
	h = r.refusedUnstarted(d, flow.NotStartedCheck{Name: "test"}).Handover()
	if h == nil || !strings.Contains(h.Reason, "what GitHub said cannot be read") {
		t.Errorf("handover without a message %+v", h)
	}
}

func TestAGivenBackItemIsMergedAgainWithTheApproval(t *testing.T) {
	r, d := approvedRun(t, flow.DefaultV18{})
	r.refusedUnstarted(d, flow.NotStartedCheck{Name: "test"})
	d = r.event(flow.EventItemResumed, `{}`)
	m := mergeAction(d)
	if d.Step != flow.StepMerge || len(d.Jobs) != 0 || m == nil || m.Head != commitA || m.Pull != 12 || !d.ResetSessions ||
		!slices.ContainsFunc(d.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionResume }) {
		t.Fatalf("decision %+v, want the merge of %s without a review", d, commitA)
	}
	// Still not started: handed over again, and given back once more.
	d = r.refusedUnstarted(d, flow.NotStartedCheck{Name: "test"})
	if h := d.Handover(); h == nil || h.Code != flow.CodeChecksNotStarted {
		t.Fatalf("decision %+v, want the handover again", d)
	}
	d = r.event(flow.EventItemResumed, `{}`)
	d = r.event(flow.EventMergeDone, fmt.Sprintf(`{"request":%d,"pull":12}`, r.position))
	if d.Step != flow.StepMerged {
		t.Errorf("decision %+v, want merged", d)
	}
}

// Another head, or an issue accepted anew, is reviewed: the approval was not of
// it.
func TestTheApprovalDoesNotCountForWhatItDidNotSee(t *testing.T) {
	other := strings.Repeat("b", 40)
	for name, events := range map[string][][2]string{
		"a new head":     {{flow.EventPullHeadChanged, `{"pull":12,"head":"` + other + `"}`}, {flow.EventItemResumed, `{}`}},
		"accepted again": {{flow.EventItemWithdrawn, `{}`}, {flow.EventItemAccepted, `{}`}},
	} {
		r, d := approvedRun(t, flow.DefaultV18{})
		r.refusedUnstarted(d, flow.NotStartedCheck{Name: "test"})
		for _, ev := range events {
			d = r.event(ev[0], ev[1])
		}
		if d.Step != flow.StepReview || mergeAction(d) != nil {
			t.Errorf("%s: decision %+v, want a review", name, d)
		}
	}
}
