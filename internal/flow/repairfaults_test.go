package flow_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// repairEnds is the decision after a repair session for the cause that ended
// with the verdict; more is added to its result.
func repairEnds(t *testing.T, f flow.Flow, cause, verdict, more string) flow.Decision {
	t.Helper()
	policy := flow.DefaultPolicy("owner", "main")
	item := flow.Item{Repo: "o/r", Number: 7, Step: flow.StepRepair, SessionsUsed: 1, State: json.RawMessage(
		`{"branch":"agent/7-delivery","pull":12,"head":"` + commitA + `","approved":"` + commitA + `",` +
			`"job":{"role":"repair","prompt":"p","ref":"b","base":"main","tier":"strong","harness":"claude","result_schema":"verdict","user":"owner","counted":false},` +
			`"repair":{"cause":"` + cause + `","reason":"why it stopped","head":"` + commitA + `"}}`)}
	d := f.Decide(item, flow.Event{Position: 10, Source: flow.SourceDispatcher, Type: flow.EventJobResult, Payload: json.RawMessage(
		`{"outcome":"succeeded","result":{"verdict":"` + verdict + `","commit":"` + commitA + `","findings":[{"text":"x"}]` + more + `}}`)}, policy)
	checkDecision(t, item, policy, d, cause)
	return d
}

// filed are the file_faults actions of a decision.
func filed(d flow.Decision) []flow.Action {
	return slices.DeleteFunc(slices.Clone(d.Actions), func(a flow.Action) bool { return a.Kind != flow.ActionFileFaults })
}

const twoFaults = `,"faults":[{"title":"TestB is flaky","check":"go","run":"https://x/1","error":"timeout","issue":40},{"title":"no disk"}]`

func TestARepairSessionReportsFaultsAndItsItemGoesOnAsWithout(t *testing.T) {
	want := []protocol.RepairFault{{Title: "TestB is flaky", Check: "go", Run: "https://x/1", Error: "timeout", Issue: 40}, {Title: "no disk"}}
	for _, f := range flow.Builtin().All() {
		if f.Name() != "default" || f.Version() < 5 {
			continue
		}
		t.Run("v"+strconv.Itoa(f.Version()), func(t *testing.T) {
			for cause, name := range map[string]string{"merge": "", "base": flow.ClaimBase} {
				for _, verdict := range []string{"approve", "changes"} {
					without, with := repairEnds(t, f, cause, verdict, ""), repairEnds(t, f, cause, verdict, twoFaults)
					got := filed(with)
					if len(got) != 1 || got[0].Name != name || !reflect.DeepEqual(got[0].Faults, want) {
						t.Errorf("%s, %s: %+v", cause, verdict, got)
					}
					with.Actions = slices.DeleteFunc(with.Actions, func(a flow.Action) bool { return a.Kind == flow.ActionFileFaults })
					if !reflect.DeepEqual(asJSON(t, with), asJSON(t, without)) {
						t.Errorf("%s, %s: the item goes on in another way:\n%+v\n%+v", cause, verdict, with, without)
					}
				}
			}
		})
	}
}

// A result is never lost for its faults.
func TestFaultsOfAnotherShapeAreLeftOut(t *testing.T) {
	for name, c := range map[string]struct {
		faults string
		want   []protocol.RepairFault
	}{
		"none":               {``, nil},
		"null":               {`,"faults":null`, nil},
		"empty":              {`,"faults":[]`, nil},
		"no list":            {`,"faults":"the runner"`, nil},
		"no object":          {`,"faults":["x",{"title":"a"}]`, []protocol.RepairFault{{Title: "a"}}},
		"says nothing":       {`,"faults":[{"title":" "},{"run":"1"}]`, nil},
		"without a title":    {`,"faults":[{"check":"go","error":"e"}]`, []protocol.RepairFault{{Title: "go", Check: "go", Error: "e"}}},
		"a run by its id":    {`,"faults":[{"title":"a","run":19900000001}]`, []protocol.RepairFault{{Title: "a", Run: "19900000001"}}},
		"an issue as text":   {`,"faults":[{"title":"a","issue":"#4"}]`, []protocol.RepairFault{{Title: "a", Issue: 4}}},
		"an issue of others": {`,"faults":[{"title":"a","issue":"x/y#4"}]`, []protocol.RepairFault{{Title: "a"}}},
	} {
		t.Run(name, func(t *testing.T) {
			d := repairEnds(t, flow.DefaultV18{}, "merge", "approve", c.faults)
			var got []protocol.RepairFault
			for _, a := range filed(d) {
				got = append(got, a.Faults...)
			}
			if d.Step != flow.StepMerge || !reflect.DeepEqual(got, c.want) {
				t.Errorf("step %s, faults %+v, want %+v", d.Step, got, c.want)
			}
		})
	}
}
