package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestTheCostLimitOfAnIssueEndsTheSessionsOfAReport(t *testing.T) {
	const report = `"result":{"report":{"summary":"s","findings":[{"severity":"low","title":"t"}]}}`
	succeeded := func(cost string) string {
		return `{"outcome":"succeeded","usage":{"cost_usd":` + cost + `},` + report + `}`
	}
	refuted := `{"outcome":"succeeded","usage":{"cost_usd":1},"result":{"checks":[{"finding":1,"confirmed":false}]}}`
	for name, c := range map[string]struct {
		accepted string
		results  []string
		// step is where the item ends up, jobs the sessions started in all.
		step string
		jobs int
	}{
		"reached by the first session":  {`{"cost_limit_usd":2}`, []string{succeeded("2")}, flow.StepHandover, 1},
		"passed by the first session":   {`{"cost_limit_usd":2}`, []string{succeeded("7.5")}, flow.StepHandover, 1},
		"not reached":                   {`{"cost_limit_usd":2}`, []string{succeeded("1.99")}, flow.StepCheck, 2},
		"reached before the send back":  {`{"cost_limit_usd":2}`, []string{succeeded("1"), refuted}, flow.StepHandover, 2},
		"reached by a failed session":   {`{"cost_limit_usd":2}`, []string{`{"outcome":"failed","usage":{"cost_usd":2}}`}, flow.StepHandover, 1},
		"reached by a cancelled one":    {`{"cost_limit_usd":2}`, []string{`{"outcome":"cancelled","usage":{"cost_usd":2}}`}, flow.StepHandover, 1},
		"a sum in binary reaches it":    {`{"cost_limit_usd":0.8}`, []string{`{"outcome":"failed","usage":{"cost_usd":0.7}}`, `{"outcome":"failed","usage":{"cost_usd":0.1}}`}, flow.StepHandover, 2},
		"a cost that is not known":      {`{"cost_limit_usd":2}`, []string{`{"outcome":"failed"}`}, flow.StepInvestigate, 2},
		"an issue without a cost limit": {`{}`, []string{succeeded("100")}, flow.StepCheck, 2},
	} {
		t.Run(name, func(t *testing.T) {
			policy := flow.DefaultPolicy("owner", "main")
			item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
			var d flow.Decision
			jobs := 0
			decide := func(ev flow.Event) {
				d = flow.Report{}.Decide(item, ev, policy)
				if err := flow.Check(item, policy, d); err != nil {
					t.Fatal(err)
				}
				item = flow.Apply(item, d)
				jobs += len(d.Jobs)
			}
			decide(flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(c.accepted)})
			for _, result := range c.results {
				decide(flow.Event{Type: flow.EventJobResult, Source: flow.SourceDispatcher, Payload: json.RawMessage(result)})
			}
			if item.Step != c.step || jobs != c.jobs {
				t.Fatalf("step %s after %d sessions, want %s after %d", item.Step, jobs, c.step, c.jobs)
			}
			if c.step != flow.StepHandover {
				return
			}
			handover := d.Handover()
			if handover == nil || handover.Code != flow.CodeCostLimit {
				t.Fatalf("handover %+v", handover)
			}
			limit := "$2.00"
			if strings.Contains(c.accepted, "0.8") {
				limit = "$0.80"
			}
			if !strings.Contains(handover.Reason, limit) {
				t.Errorf("reason %q lacks %s", handover.Reason, limit)
			}
		})
	}
}

// A report that needs no further session is published, whatever it cost.
func TestAReportPastItsCostLimitIsPublishedAfterTheLastSession(t *testing.T) {
	policy := flow.DefaultPolicy("owner", "main")
	item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepNew}
	var d flow.Decision
	for _, ev := range []flow.Event{
		{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{"cost_limit_usd":2}`)},
		{Type: flow.EventJobResult, Source: flow.SourceDispatcher,
			Payload: json.RawMessage(`{"outcome":"succeeded","usage":{"cost_usd":1},"result":{"report":{"summary":"s","findings":[]}}}`)},
		{Type: flow.EventJobResult, Source: flow.SourceDispatcher,
			Payload: json.RawMessage(`{"outcome":"succeeded","usage":{"cost_usd":9},"result":{"checks":[]}}`)},
	} {
		d = flow.Report{}.Decide(item, ev, policy)
		item = flow.Apply(item, d)
	}
	if item.Step != flow.StepPublish {
		t.Fatalf("decision %+v", d)
	}
}
