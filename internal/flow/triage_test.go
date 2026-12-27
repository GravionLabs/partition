package flow_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

const triaged = `{"kind":"bug","duplicates":[3,99,3],"missing":["version","version","environment"],"security":false}`

func triageStep(t *testing.T, item flow.Item, policy flow.Policy, typ, payload string) (flow.Item, flow.Decision) {
	t.Helper()
	d := flow.Triage{}.Decide(item, flow.Event{Type: typ, Source: flow.SourceDispatcher, Payload: json.RawMessage(payload)}, policy)
	if err := flow.Check(item, policy, d); err != nil {
		t.Fatal(err)
	}
	return flow.Apply(item, d), d
}

func startedTriage(t *testing.T) (flow.Item, flow.Policy, flow.Job) {
	t.Helper()
	policy := flow.DefaultTaskPolicy("owner", "main", flow.KindTriage)
	item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
	item, d := triageStep(t, item, policy, flow.EventTaskRequested, `{"input":"Issue {repo}","offered":[3,4]}`)
	if d.Step != flow.StepRunning || len(d.Jobs) != 1 {
		t.Fatalf("decision %+v", d)
	}
	return item, policy, d.Jobs[0]
}

func TestATriageAsksForOneSessionWithoutTools(t *testing.T) {
	_, _, job := startedTriage(t)
	if job.NoTools == nil || *job.NoTools != (protocol.NoTools{MaxCostUSD: 0.25, TimeLimitSeconds: 300}) ||
		job.ResultSchema != protocol.ResultTriage || job.Priority != flow.PriorityLast || job.Tier != flow.DefaultTier ||
		strings.Count(job.Prompt, "Issue {repo}") != 1 {
		t.Errorf("job %+v", job)
	}
}

func TestATriageKeepsTheCheckedFields(t *testing.T) {
	item, policy, _ := startedTriage(t)
	item, d := triageStep(t, item, policy, flow.EventJobResult, `{"outcome":"succeeded","result":`+triaged+`}`)
	if d.Step != flow.StepDone || len(d.Jobs) != 0 || len(d.Actions) != 0 {
		t.Fatalf("decision %+v", d)
	}
	got, err := flow.TriageState(item.State)
	if err != nil || got == nil {
		t.Fatalf("state %s, %v", item.State, err)
	}
	// 99 was not offered and a repeated entry counts once.
	if !slices.Equal(got.Duplicates, []int{3}) || !slices.Equal(got.Missing, []string{"version", "environment"}) || got.Kind != "bug" {
		t.Errorf("fields %+v", got)
	}
	last := d.Events[len(d.Events)-1]
	if last.Type != flow.EventTriaged || string(last.Payload) != `{"kind":"bug","duplicates":[3],"missing":["version","environment"],"security":false}` {
		t.Errorf("event %s %s", last.Type, last.Payload)
	}
}

func TestATriageRefusesAnotherValue(t *testing.T) {
	for name, result := range map[string]string{
		"kind":            `{"kind":"spam","duplicates":[],"missing":[],"security":false}`,
		"missing":         `{"kind":"bug","duplicates":[],"missing":["a picture"],"security":false}`,
		"duplicate":       `{"kind":"bug","duplicates":["#3"],"missing":[],"security":false}`,
		"four duplicates": `{"kind":"bug","duplicates":[3,4,5,6],"missing":[],"security":false}`,
		"security":        `{"kind":"bug","duplicates":[],"missing":[],"security":"no"}`,
		"another field":   `{"kind":"bug","duplicates":[],"missing":[],"security":false,"note":"@owner closes #1"}`,
		"a field less":    `{"kind":"bug","duplicates":[],"missing":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			item, policy, _ := startedTriage(t)
			item, d := triageStep(t, item, policy, flow.EventJobResult, `{"outcome":"succeeded","result":`+result+`}`)
			got, err := flow.TriageState(item.State)
			if d.Step != flow.StepFailed || got != nil || err != nil || len(d.Jobs) != 0 ||
				strings.Contains(string(d.Events[0].Payload), "owner") {
				t.Errorf("decision %+v, fields %+v, %v", d, got, err)
			}
		})
	}
}

func TestATriageIsNotRunAgain(t *testing.T) {
	for name, event := range map[string][2]string{
		"failed":     {flow.EventJobResult, `{"outcome":"failed"}`},
		"cancelled":  {flow.EventJobResult, `{"outcome":"cancelled"}`},
		"lease lost": {flow.EventJobLeaseLost, `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			item, policy, _ := startedTriage(t)
			if _, d := triageStep(t, item, policy, event[0], event[1]); d.Step != flow.StepFailed || len(d.Jobs) != 0 {
				t.Errorf("decision %+v", d)
			}
		})
	}
}

func TestATriageTakenBackIsDropped(t *testing.T) {
	item, policy, _ := startedTriage(t)
	item, d := triageStep(t, item, policy, flow.EventTaskDropped, `{}`)
	if len(d.Actions) != 1 || d.Actions[0].Kind != flow.ActionDropJob {
		t.Fatalf("decision %+v", d)
	}
	if _, d := triageStep(t, item, policy, flow.EventJobDropped, `{}`); d.Step != flow.StepDropped {
		t.Errorf("decision %+v", d)
	}
}

func TestATriageWithoutLimitsStartsNoSession(t *testing.T) {
	policy := flow.DefaultTaskPolicy("owner", "main", flow.KindTriage)
	policy.NoTools = nil
	_, d := triageStep(t, flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}, policy, flow.EventTaskRequested, `{}`)
	if d.Step != flow.StepFailed || len(d.Jobs) != 0 {
		t.Errorf("decision %+v", d)
	}
}
