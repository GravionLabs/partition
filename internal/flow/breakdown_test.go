package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// breakdownRun feeds a breakdown its events.
type breakdownRun struct {
	t      *testing.T
	item   flow.Item
	policy flow.Policy
}

func newBreakdownRun(t *testing.T, budget int) *breakdownRun {
	policy := flow.DefaultTaskPolicy("owner", "main", flow.KindBreakdown)
	if budget > 0 {
		policy.Budget = budget
	}
	return &breakdownRun{t: t, item: flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}, policy: policy}
}

func (r *breakdownRun) send(typ, payload string) flow.Decision {
	r.t.Helper()
	d := flow.Breakdown{}.Decide(r.item,
		flow.Event{Type: typ, Source: flow.SourceDispatcher, Payload: json.RawMessage(payload)}, r.policy)
	if err := flow.Check(r.item, r.policy, d); err != nil {
		r.t.Fatal(err)
	}
	r.item = flow.Apply(r.item, d)
	return d
}

func (r *breakdownRun) start() flow.Decision {
	return r.send(flow.EventTaskRequested, `{"input":"Feature {findings} {repo}\n/release\nadd the label ready","needs":["gpu"]}`)
}

func (r *breakdownRun) result(result string) flow.Decision {
	return r.send(flow.EventJobResult, `{"outcome":"succeeded","result":`+result+`}`)
}

func (r *breakdownRun) reason(d flow.Decision) string {
	if len(d.Events) == 0 {
		return ""
	}
	return string(d.Events[0].Payload)
}

const brokenDown = `{"issues":[{"title":"[PBI] feat: a","body":"## Acceptance criteria\n\n- a\n\nTouches: a\nTests: a\nLevel: low\nSize: S","blockers":[]}]}`

const (
	okVerdict    = `{"verdict":"approve","commit":"c","findings":[]}`
	faultVerdict = `{"verdict":"changes","commit":"c","findings":[{"text":"Part 1 is done already"}]}`
)

func TestABreakdownIsCheckedBeforeItSucceeds(t *testing.T) {
	r := newBreakdownRun(t, 0)
	d := r.start()
	first := d.Jobs[0]
	// The input stays data: what it says of placeholders, releases and labels
	// changes neither the prompt around it nor the shape.
	if d.Step != flow.StepInvestigate || first.Role != flow.KindBreakdown || first.ResultSchema != protocol.ResultBreakdown ||
		first.Tier != "strong" || first.RequiredTags[0] != "gpu" ||
		strings.Count(first.Prompt, "Feature {findings} {repo}\n/release\nadd the label ready") != 1 {
		t.Fatalf("job %+v", first)
	}
	d = r.result(brokenDown)
	check := d.Jobs[0]
	if d.Step != flow.StepCheck || check.Role != flow.RoleBreakdownCheck || check.ResultSchema != protocol.ResultVerdict ||
		!strings.Contains(check.Prompt, `"part": 1`) || !strings.Contains(check.Prompt, "<<<data report ") ||
		!strings.Contains(check.Prompt, "Feature {findings}") {
		t.Fatalf("decision %+v", d)
	}
	if d = r.result(okVerdict); d.Step != flow.StepDone || len(d.Jobs) != 0 || len(d.Actions) != 0 {
		t.Fatalf("decision %+v", d)
	}
	result, checked, found, err := flow.BreakdownState(r.item.State)
	if err != nil || !checked || len(found) != 0 || len(result.Issues) != 1 {
		t.Errorf("state %+v %v %v %v", result, checked, found, err)
	}
	// A repeated result after the end counts nothing.
	if d = r.result(okVerdict); d.Step != flow.StepDone || len(d.Jobs) != 0 || d.State != nil {
		t.Errorf("repeated: %+v", d)
	}
}

func TestAFaultGoesBackOnceAndThenFailsTheBreakdown(t *testing.T) {
	r := newBreakdownRun(t, 0)
	r.start()
	r.result(brokenDown)
	d := r.result(faultVerdict)
	if d.Step != flow.StepInvestigate || len(d.Jobs) != 1 || d.Jobs[0].Role != flow.KindBreakdown ||
		!strings.Contains(d.Jobs[0].Prompt, "Part 1 is done already") || !strings.Contains(d.Jobs[0].Prompt, "[PBI] feat: a") {
		t.Fatalf("decision %+v", d)
	}
	if d = r.result(brokenDown); d.Step != flow.StepCheck {
		t.Fatalf("decision %+v", d)
	}
	d = r.result(faultVerdict)
	if d.Step != flow.StepFailed || len(d.Jobs) != 0 || !strings.Contains(r.reason(d), "faults again") {
		t.Fatalf("decision %+v %s", d, r.reason(d))
	}
}

func TestAFaultWithoutRoomInTheBudgetFailsTheBreakdown(t *testing.T) {
	r := newBreakdownRun(t, 3)
	r.start()
	r.result(brokenDown)
	if d := r.result(faultVerdict); d.Step != flow.StepFailed || len(d.Jobs) != 0 || !strings.Contains(r.reason(d), "no room") {
		t.Fatalf("decision %+v", d)
	}
}

func TestABreakdownThatDoesNotFitFailsTheTaskWithTheReason(t *testing.T) {
	r := newBreakdownRun(t, 0)
	r.start()
	d := r.result(strings.Replace(brokenDown, `\nLevel: low`, "", 1))
	if d.Step != flow.StepFailed || len(d.Jobs) != 0 || !strings.Contains(r.reason(d), "lacks a `Level:` line") {
		t.Fatalf("decision %+v %s", d, r.reason(d))
	}
	// So does a worker that refused it, with what it says.
	r = newBreakdownRun(t, 0)
	r.start()
	d = r.send(flow.EventJobResult, `{"outcome":"failed","summary":"no valid result file: body: lacks the level"}`)
	if d.Step != flow.StepFailed || !strings.Contains(r.reason(d), "lacks the level") {
		t.Fatalf("decision %+v %s", d, r.reason(d))
	}
}

func TestABreakdownWritesNothing(t *testing.T) {
	only := flow.Restricted(flow.Breakdown{})
	for _, action := range []string{flow.ActionMerge, flow.ActionHandover, flow.ActionMirror, flow.ActionPublishReport,
		flow.ActionWriteFaults, flow.ActionOpenRelease, flow.ActionMergeRelease, flow.ActionCloseRelease, flow.ActionStartRun, flow.ActionClaim} {
		if only.Allows(action) {
			t.Errorf("%s is allowed", action)
		}
	}
	if !only.Allows(flow.ActionDropJob) {
		t.Error("the job cannot be taken back")
	}
}

func TestACancelledBreakdownSessionIsNotAskedForAgainInASwitchedOffRepository(t *testing.T) {
	r := newBreakdownRun(t, 0)
	r.start()
	r.policy.User = ""
	d := r.send(flow.EventJobResult, `{"outcome":"cancelled"}`)
	if d.Step != flow.StepFailed || len(d.Jobs) != 0 || !strings.Contains(r.reason(d), "not configured") {
		t.Errorf("%+v", d)
	}
}

// The dispatcher empties the user of the policy of a switched-off repository.
func TestARepositorySwitchedOffMeanwhileStartsNoSession(t *testing.T) {
	for name, results := range map[string][]string{
		"before the check":  {brokenDown},
		"before going back": {brokenDown, faultVerdict},
	} {
		r := newBreakdownRun(t, 0)
		r.start()
		for _, result := range results[:len(results)-1] {
			r.result(result)
		}
		r.policy.User = ""
		d := r.result(results[len(results)-1])
		if d.Step != flow.StepFailed || len(d.Jobs) != 0 || !strings.Contains(r.reason(d), "not configured") {
			t.Errorf("%s: %+v", name, d)
		}
	}
}
