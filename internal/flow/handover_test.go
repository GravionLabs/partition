package flow_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

const commitB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

// handoverCase is an item as an older dispatcher stored it, without any code,
// and the event that hands it over.
type handoverCase struct {
	name   string
	flow   flow.Flow
	step   string
	state  string
	typ    string
	source string
	body   string
	policy func(*flow.Policy)
	want   string
}

func (c handoverCase) decide(t *testing.T) flow.Decision {
	t.Helper()
	policy := flow.DefaultPolicy("owner", "main")
	if c.policy != nil {
		c.policy(&policy)
	}
	item := flow.Item{Repo: "o/r", Number: 7, Step: c.step}
	if c.state != "" {
		item.State = json.RawMessage(c.state)
	}
	source := c.source
	if source == "" {
		source = flow.SourceDispatcher
	}
	d := c.flow.Decide(item, flow.Event{Position: 20, Source: source, Type: c.typ, Payload: json.RawMessage(c.body)}, policy)
	if err := flow.Check(item, policy, d); err != nil {
		t.Fatal(err)
	}
	return d
}

const (
	stateRepair = `{"branch":"agent/7-delivery","job":{"role":"repair","prompt":"p","ref":"b","base":"main","tier":"strong",` +
		`"harness":"claude","result_schema":"verdict","user":"owner","counted":false},"repair":{"cause":"CAUSE","reason":"why it stopped"}}`
	stateReview = `{"pull":12,"head":"` + commitA + `","job":{"role":"review","prompt":"p","ref":"b","base":"main","tier":"strong",` +
		`"harness":"claude","result_schema":"verdict","user":"owner","counted":false}}`
	stateMerge = `{"pull":12,"head":"` + commitA + `","approved":"` + commitA + `","request":5}`

	noVerdict = `{"outcome":"succeeded","result":{"verdict":"unsure"}}`
)

func refused(reason string) string {
	return `{"request":5,"pull":12,"head":"` + commitA + `","reason":"` + reason + `"}`
}

func noReview(p *flow.Policy) { p.StepsOff = []string{flow.StepReview} }

// uncommonHandovers are the handovers no fixture of testdata/flow has.
func uncommonHandovers() []handoverCase {
	latest := flow.DefaultV14{}
	fix := `{"pull":12,"job":{"role":"fix","prompt":"p","ref":"b","base":"main","tier":"strong","harness":"claude","result_schema":"commits","user":"owner"}}`
	other := `{"pull":12,"job":{"role":"other","prompt":"p","ref":"b","base":"main","tier":"strong","harness":"claude","result_schema":"commits","user":"owner"}}`
	return []handoverCase{
		{name: "a workflow file", flow: latest, step: flow.StepMerge, state: stateMerge,
			typ: flow.EventMergeRefused, body: refused(flow.RefusedWorkflowFiles), want: flow.CodeWorkflowFiles},
		{name: "another refusal", flow: latest, step: flow.StepMerge, state: stateMerge,
			typ: flow.EventMergeRefused, body: refused("a rule of the repository"), want: flow.CodeMergeRefused},
		{name: "a state that cannot be read", flow: latest, step: flow.StepReview, state: `{"pull":"twelve"}`,
			typ: flow.EventJobResult, body: `{}`, want: flow.CodeStateUnreadable},
		{name: "a draft state that cannot be read", flow: flow.Draft{}, step: flow.StepImplement, state: `{"pull":"twelve"}`,
			typ: flow.EventJobResult, body: `{}`, want: flow.CodeStateUnreadable},
		{name: "a report state that cannot be read", flow: flow.Report{}, step: flow.StepCheck, state: `{"pull":"twelve"}`,
			typ: flow.EventJobResult, body: `{}`, want: flow.CodeStateUnreadable},
		{name: "a review without a verdict", flow: latest, step: flow.StepReview, state: stateReview,
			typ: flow.EventJobResult, body: noVerdict, want: flow.CodeNoVerdict},
		{name: "a session of an unknown role", flow: latest, step: flow.StepFix, state: other,
			typ: flow.EventJobResult, body: `{"outcome":"succeeded","result":{}}`, want: flow.CodeUnknownSession},
		{name: "a new head without a name", flow: latest, step: flow.StepMerge, state: stateMerge,
			typ: flow.EventMergeRefused, body: `{"request":5,"pull":12,"reason":"head_changed"}`, want: flow.CodeHeadUnknown},
		{name: "a session with the review off", flow: latest, step: flow.StepFix, state: fix,
			typ: flow.EventJobLeaseLost, body: `{}`, policy: noReview, want: flow.CodeSwitchedOff},
		{name: "a repair without a disturbance", flow: latest, step: flow.StepRepair,
			state: `{"pull":12,"job":{"role":"repair"}}`, typ: flow.EventJobResult,
			body: `{"outcome":"succeeded","result":{"verdict":"approve"}}`, want: flow.CodeRepairUnexpected},
		{name: "a report without a text", flow: flow.Report{}, step: flow.StepInvestigate,
			state: `{"job":{"role":"research"}}`, typ: flow.EventJobResult,
			body: `{"outcome":"succeeded","result":{}}`, want: flow.CodeResultUnusable},
		{name: "a report past its cost limit", flow: flow.Report{}, step: flow.StepInvestigate,
			state: `{"job":{"role":"research"},"cost_limit_usd":1}`, typ: flow.EventJobResult,
			body: `{"outcome":"failed","usage":{"cost_usd":1}}`, want: flow.CodeCostLimit},
		{name: "a draft without a pull request", flow: flow.Draft{}, step: flow.StepImplement,
			state: `{"job":{"role":"implement"}}`, typ: flow.EventJobResult,
			body: `{"outcome":"succeeded","result":{}}`, want: flow.CodeResultUnusable},
		{name: "a failed session before v4", flow: flow.Default{}, step: flow.StepImplement,
			state: `{"job":{"role":"implement"}}`, typ: flow.EventJobResult,
			body: `{"outcome":"failed"}`, want: flow.CodeSessionFailed},
		{name: "a cancelled session in v1", flow: flow.Default{}, step: flow.StepImplement,
			state: `{"job":{"role":"implement"}}`, typ: flow.EventJobResult,
			body: `{"outcome":"cancelled"}`, want: flow.CodeSessionsCancelled},
		{name: "a red base before v4", flow: flow.DefaultV3{}, step: flow.StepMerge, state: stateMerge,
			typ:  flow.EventMergeRefused,
			body: `{"request":5,"pull":12,"reason":"checks_failed","base_checks":"failure"}`, want: flow.CodeBaseRed},
	}
}

func TestEveryHandoverHasItsCode(t *testing.T) {
	for _, c := range uncommonHandovers() {
		t.Run(c.name, func(t *testing.T) {
			h := c.decide(t).Handover()
			if h == nil || h.Code != c.want || h.Reason == "" {
				t.Errorf("handover %+v, want the code %s", h, c.want)
			}
		})
	}
}

// An item in repair when the dispatcher is updated has no code in its state:
// its next handover takes it from the cause of the repair.
func TestARepairFromBeforeTheCodesHandsOverWithOne(t *testing.T) {
	causes := map[string]string{
		"base": flow.CodeBaseRed, "session": flow.CodeSessionFailed, "merge": flow.CodeMergeFailed,
		"checks": flow.CodeChecksTimeout, "conflict": flow.CodeConflictBudgetUsed,
	}
	for cause, code := range causes {
		c := handoverCase{
			flow: flow.DefaultV14{}, step: flow.StepRepair, typ: flow.EventJobResult,
			state: strings.Replace(stateRepair, "CAUSE", cause, 1),
		}
		// Without a verdict, and with an approval of an item that has nothing
		// to go back to: the reason it stopped for, so its code. With the
		// review off no wait for a red base comes first.
		for name, body := range map[string]string{
			"no verdict": noVerdict,
			"approve":    `{"outcome":"succeeded","result":{"verdict":"approve"}}`,
		} {
			c.body, c.policy = body, nil
			if cause == "base" && name == "no verdict" {
				c.policy = noReview
			}
			h := c.decide(t).Handover()
			if h == nil || h.Code != code {
				t.Errorf("%s, %s: handover %+v, want the code %s", cause, name, h, code)
			}
		}
		// What the repair session found is what a person now has.
		c.body, c.policy = `{"outcome":"succeeded","result":{"verdict":"changes"}}`, nil
		if h := c.decide(t).Handover(); h == nil || h.Code != flow.CodeRepairEscalated {
			t.Errorf("%s, changes: handover %+v, want the code %s", cause, h, flow.CodeRepairEscalated)
		}
	}
}

// Every code of the list is one a flow gives: the fixtures and the cases above
// reach all of them, and neither has another one.
func TestEveryCodeIsGivenByAFlow(t *testing.T) {
	given := map[string]bool{}
	for _, c := range uncommonHandovers() {
		given[c.want] = true
	}
	for _, f := range flow.Builtin().All() {
		for _, seq := range loadSuite(t, f).sequences {
			for _, st := range seq.Steps {
				var d flow.Decision
				if err := json.Unmarshal(st.Decision, &d); err != nil {
					t.Fatal(err)
				}
				if h := d.Handover(); h != nil {
					given[h.Code] = true
				}
			}
		}
	}
	for _, code := range flow.HandoverCodes {
		if !given[code] {
			t.Errorf("no fixture or case gives the code %s", code)
		}
		delete(given, code)
	}
	if len(given) > 0 {
		t.Errorf("codes that are not in the list: %v", given)
	}
}

func TestTheSchemaNamesTheCodesOfTheList(t *testing.T) {
	data, err := os.ReadFile("../../schema/flow/decision.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs struct {
			Action struct {
				Properties struct {
					Code struct {
						Enum []string `json:"enum"`
					} `json:"code"`
				} `json:"properties"`
			} `json:"action"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	got, want := slices.Clone(schema.Defs.Action.Properties.Code.Enum), slices.Clone(flow.HandoverCodes)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(slices.Compact(want)) != len(flow.HandoverCodes) {
		t.Errorf("the schema names %v, the list %v", got, flow.HandoverCodes)
	}
}
