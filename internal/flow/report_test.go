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
