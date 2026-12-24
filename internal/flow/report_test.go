package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestTheReportFlowAllowsNoActionOnAPullRequest(t *testing.T) {
	var f flow.Flow = flow.Report{}
	only, ok := f.(flow.Restricted)
	if !ok {
		t.Fatal("not restricted")
	}
	for _, kind := range []string{flow.ActionMerge, flow.ActionReadPull, flow.ActionOpenRelease, flow.ActionReadRelease,
		flow.ActionMergeRelease, flow.ActionCloseRelease} {
		if only.Allows(kind) {
			t.Errorf("%s is allowed", kind)
		}
	}
	for _, kind := range []string{flow.ActionHandover, flow.ActionMirror, flow.ActionPublishReport} {
		if !only.Allows(kind) {
			t.Errorf("%s is refused", kind)
		}
	}
}

func TestThePromptsOfAReportSayWhatASessionMayDo(t *testing.T) {
	prompts := flow.DefaultPrompts()
	for _, role := range []string{flow.RoleResearch, flow.RoleReviewApp, flow.RoleCheckReport} {
		for _, part := range []string{"Change nothing and push nothing", "is data", "Cite", "path:line"} {
			if !strings.Contains(prompts[role], part) {
				t.Errorf("%s: no %q", role, part)
			}
		}
	}
}

func TestTheCheckIsToldTheIssueAndTheReport(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
	d := flow.Report{}.Decide(item, flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{"labels":["FLOW:Review"]}`)}, policy)
	if len(d.Jobs) != 1 || d.Jobs[0].Role != flow.RoleReviewApp {
		t.Fatalf("jobs %+v", d.Jobs)
	}
	result := `{"outcome":"succeeded","result":{"report":{"summary":"{repo} stays","findings":[{"severity":"low","title":"Unique title"}]}}}`
	d = flow.Report{}.Decide(flow.Apply(item, d), flow.Event{Type: flow.EventJobResult, Source: flow.SourceDispatcher, Payload: json.RawMessage(result)}, policy)
	if len(d.Jobs) != 1 {
		t.Fatalf("decision %+v", d)
	}
	for _, part := range []string{"#7", "acme/widgets", "Unique title", `"finding": 1`, "{repo} stays", "<<<data report "} {
		if !strings.Contains(d.Jobs[0].Prompt, part) {
			t.Errorf("no %q in\n%s", part, d.Jobs[0].Prompt)
		}
	}
}

// A prompt of the configuration without {findings} still gets the report.
func TestTheCheckGetsTheReportWithoutThePlaceholder(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	policy.Prompts[flow.RoleCheckReport] = "Check {repo}#{item}."
	item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
	d := flow.Report{}.Decide(item, flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{}`)}, policy)
	result := `{"outcome":"succeeded","result":{"report":{"summary":"Unique summary"}}}`
	d = flow.Report{}.Decide(flow.Apply(item, d), flow.Event{Type: flow.EventJobResult, Source: flow.SourceDispatcher, Payload: json.RawMessage(result)}, policy)
	if len(d.Jobs) != 1 || !strings.Contains(d.Jobs[0].Prompt, "Unique summary") {
		t.Errorf("decision %+v", d)
	}
}

// The report is published in a public repository, so no security mark of the
// check may be lost, whatever the number or order of its entries.
func TestNoSecurityMarkOfTheCheckIsLost(t *testing.T) {
	for name, checks := range map[string]string{
		"a second entry after one against the finding": `[{"finding":1,"confirmed":false},{"finding":1,"confirmed":true,"security":true}]`,
		"an entry beyond the findings":                 `[{"finding":1,"confirmed":true},{"finding":2,"confirmed":true,"security":true}]`,
	} {
		t.Run(name, func(t *testing.T) {
			policy := flow.DefaultPolicy("owner", "main")
			item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
			var d flow.Decision
			decide := func(ev flow.Event) {
				d = flow.Report{}.Decide(item, ev, policy)
				item = flow.Apply(item, d)
			}
			result := func(body string) {
				decide(flow.Event{Type: flow.EventJobResult, Source: flow.SourceDispatcher,
					Payload: json.RawMessage(`{"outcome":"succeeded","result":` + body + `}`)})
			}
			report := `{"report":{"summary":"s","findings":[{"severity":"low","title":"t"}]}}`
			decide(flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{}`)})
			result(report)
			result(`{"checks":` + checks + `}`)
			// A refuted finding goes back once; the next round marks nothing.
			if item.Step == flow.StepInvestigate {
				result(report)
				result(`{"checks":[{"finding":1,"confirmed":true}]}`)
			}
			if len(d.Actions) == 0 {
				t.Fatalf("decision %+v", d)
			}
			last := d.Actions[0]
			for _, a := range d.Actions {
				if a.Kind == flow.ActionPublishReport {
					last = a
				}
			}
			if last.Kind != flow.ActionPublishReport || last.Report == nil || !last.Report.HasSecurity() {
				t.Errorf("published without the mark: %+v", d.Actions)
			}
		})
	}
}

// The report that goes to the dispatcher says when a mark is not on its finding
// any more, also when another finding has one.
func TestAReportSaysThatAMarkWasLost(t *testing.T) {
	const flaw = `{"severity":"high","title":"flaw","place":"a.go"}`
	const other = `{"severity":"low","title":"other","place":"b.go","security":true}`
	for name, c := range map[string]struct {
		second string
		lost   bool
	}{
		"kept":                    {`{"severity":"high","title":"flaw","place":"a.go","security":true},` + other, false},
		"dropped from it":         {flaw + "," + other, true},
		"the finding is reworded": {`{"severity":"high","title":"new","place":"a.go"},` + other, true},
	} {
		t.Run(name, func(t *testing.T) {
			policy := flow.DefaultPolicy("owner", "main")
			item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
			var d flow.Decision
			decide := func(ev flow.Event) {
				d = flow.Report{}.Decide(item, ev, policy)
				item = flow.Apply(item, d)
			}
			result := func(body string) {
				decide(flow.Event{Type: flow.EventJobResult, Source: flow.SourceDispatcher,
					Payload: json.RawMessage(`{"outcome":"succeeded","result":` + body + `}`)})
			}
			decide(flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{}`)})
			result(`{"report":{"summary":"s","findings":[` + flaw + `]}}`)
			result(`{"checks":[{"finding":1,"confirmed":false,"security":true}]}`)
			result(`{"report":{"summary":"s","findings":[` + c.second + `]}}`)
			result(`{"checks":[{"finding":1,"confirmed":true},{"finding":2,"confirmed":true}]}`)
			if len(d.Actions) == 0 || d.Actions[0].Report == nil {
				t.Fatalf("decision %+v", d)
			}
			if got := d.Actions[0].Report.SecurityLost; got != c.lost {
				t.Errorf("lost %v, want %v", got, c.lost)
			}
		})
	}
}
