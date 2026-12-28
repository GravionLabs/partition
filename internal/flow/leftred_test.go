package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// redAgain refuses the merge d asks for, for these red checks of commitA.
func (r *run) redAgain(d flow.Decision, o flow.MergeOutcome) flow.Decision {
	r.t.Helper()
	if m := mergeAction(d); m == nil || m.Head != commitA || len(d.Jobs) != 0 {
		r.t.Fatalf("decision %+v, want the merge of %s and no session", d, commitA)
	}
	o.Request, o.Pull, o.Head, o.Reason = r.position, 12, commitA, flow.RefusedChecksFailed
	return r.event(flow.EventMergeRefused, string(must(json.Marshal(o))))
}

// leftRedRun is an item whose fix session for the red check test pushed nothing,
// and the decision that follows.
func leftRedRun(t *testing.T, f flow.Flow) (*run, flow.Decision) {
	t.Helper()
	r, d := approvedRun(t, f)
	job(t, r.redAgain(d, flow.MergeOutcome{BaseChecks: "success", FailedChecks: []string{"test"}}), flow.RoleFix)
	return r, r.fixEnds(commitA)
}

func stillRedReason(t *testing.T, d flow.Decision) string {
	t.Helper()
	h := d.Handover()
	if h == nil || h.Code != flow.CodeMergeRefused || d.Step != flow.StepHandover || len(d.Jobs) != 0 {
		t.Fatalf("decision %+v, want the handover %s without a session", d, flow.CodeMergeRefused)
	}
	return h.Reason
}

func TestTheReasonOfChecksStillRedSaysWhatIsKnown(t *testing.T) {
	for name, c := range map[string]struct {
		refusal flow.MergeOutcome
		want    string
	}{
		"names":          {flow.MergeOutcome{FailedChecks: []string{"a`\n@owner", "lint"}, Error: "red"}, "without a new commit: `a' @owner`, `lint`;"},
		"a merge train":  {flow.MergeOutcome{Error: "the train failed in ci"}, "without a new commit: `the train failed in ci`;"},
		"nothing at all": {flow.MergeOutcome{}, "without a new commit: their names are not known;"},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := leftRedRun(t, flow.Default{})
			reason := stillRedReason(t, r.redAgain(d, c.refusal))
			if !strings.Contains(reason, c.want) || !strings.HasSuffix(reason, "of that session it gave no summary") {
				t.Errorf("reason %q, want %q", reason, c.want)
			}
		})
	}
}

// Another disturbance between the two reads starts no further round.
func TestAConflictInBetweenDoesNotStartARoundAnew(t *testing.T) {
	r, d := leftRedRun(t, flow.Default{})
	job(t, r.refused(d, flow.RefusedConflict), flow.RoleFix)
	r.goesOn(r.fixEnds(commitA), commitA)
	stillRedReason(t, r.redAgain(r.result(approves(commitA)), flow.MergeOutcome{FailedChecks: []string{"test"}}))
}

// Given back, the item has its budgets anew: red checks get a fix session again.
func TestAnItemGivenBackAfterChecksStillRedGetsAFixAgain(t *testing.T) {
	r, d := leftRedRun(t, flow.Default{})
	stillRedReason(t, r.redAgain(d, flow.MergeOutcome{FailedChecks: []string{"test"}}))
	r.goesOn(r.event(flow.EventItemResumed, `{}`), commitA)
	job(t, r.redAgain(r.result(approves(commitA)), flow.MergeOutcome{BaseChecks: "success", FailedChecks: []string{"test"}}), flow.RoleFix)
}

func TestItemsBeforeVersion19AreReviewedAfterAFixThatLeftTheChecksRed(t *testing.T) {
	for name, f := range map[string]flow.Flow{"v17": flow.DefaultV17{}, "v18": flow.DefaultV18{}} {
		t.Run(name, func(t *testing.T) {
			r, d := leftRedRun(t, f)
			r.goesOn(d, commitA)
			job(t, r.redAgain(r.result(approves(commitA)), flow.MergeOutcome{BaseChecks: "success", FailedChecks: []string{"test"}}), flow.RoleFix)
		})
	}
}
