package flow

import (
	"slices"
	"strings"
	"testing"
)

// takes is a rule that takes every event.
func takes(d *decider, to machineStep) (Decision, bool) { return d.to(to.Name, nil), true }

// smallMachine is a machine with nothing to refuse, a new one with every call.
func smallMachine() machine {
	return machine{
		steps: []machineStep{
			{Step: Step{Name: "new", Kind: StepKindStart}},
			{Step: Step{Name: "work", Kind: StepKindSession, Role: "r"}, prompt: "r", result: "report"},
			{Step: Step{Name: "ask", Kind: StepKindPerson}},
			{Step: Step{Name: "done", Kind: StepKindEnd}},
		},
		ways: []machineWay{
			{Transition: way("new", "work", "asked"), on: "a", rule: "takes"},
			{Transition: way("work", "done", "ready"), on: "b", rule: "takes"},
			{Transition: way("ask", "done", "answered")},
			{Transition: trouble(AnyStep, "ask", "stuck")},
		},
		rules: map[string]rule{"takes": takes},
	}
}

func TestTheDraftFlowIsAMachineWithoutFaults(t *testing.T) {
	for _, version := range []int{Draft{}.Version(), DraftV2{}.Version()} {
		if err := draftFlow.at(version).check(); err != nil {
			t.Errorf("v%d: %v", version, err)
		}
	}
}

func TestAMachineIsRefused(t *testing.T) {
	if err := smallMachine().check(); err != nil {
		t.Fatalf("the machine every case changes: %v", err)
	}
	tests := []struct {
		name   string
		change func(*machine)
		want   string
	}{
		{"a way to an unknown step", func(m *machine) { m.ways[1].To = "gone" }, `names the unknown step "gone"`},
		{"a way from an unknown step", func(m *machine) {
			m.ways = append(m.ways, machineWay{Transition: way("gone", "done", "c")})
		}, `names the unknown step "gone"`},
		{"a way to every step", func(m *machine) { m.ways[1].To = AnyStep }, `names the unknown step "*"`},
		{"a step nothing leads to", func(m *machine) {
			m.steps = append(m.steps, machineStep{Step: Step{Name: "island", Kind: StepKindEnd}})
		}, "the step island cannot be reached"},
		{"steps that lead only to each other", func(m *machine) {
			m.steps = append(m.steps, machineStep{Step: Step{Name: "x", Kind: StepKindWait}}, machineStep{Step: Step{Name: "y", Kind: StepKindWait}})
			m.ways = append(m.ways, machineWay{Transition: way("x", "y", "c")}, machineWay{Transition: way("y", "x", "c")})
		}, "the step x cannot be reached"},
		{"a step only the way from every step leaves", func(m *machine) { m.ways[1].From = "new" }, "the step work has no way out and is no end"},
		{"a step that only leads to itself", func(m *machine) {
			m.ways[1].To = "work"
		}, "the step work has no way out and is no end"},
		{"a rule that is not registered", func(m *machine) { m.ways[0].rule = "gone" }, `the function "gone", which is not registered`},
		{"an event without a rule", func(m *machine) { m.ways[0].rule = "" }, `the function "", which is not registered`},
		{"a rule without an event", func(m *machine) { m.ways[0].on = "" }, "has a function, but no event of one step"},
		{"a rule on the way from every step", func(m *machine) {
			m.ways[3].on, m.ways[3].rule = "c", "takes"
		}, "has a function, but no event of one step"},
		{"a function before a decision that is not registered", func(m *machine) {
			m.before = []machineBefore{{name: "gone"}}
		}, `the function "gone" before a decision is not registered`},
		{"a session without a prompt", func(m *machine) { m.steps[1].prompt = "" }, "the step work of the kind session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := smallMachine()
			tt.change(&m)
			if err := m.check(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

// Decide and Describe follow a change of the value, so neither has a copy.
func TestAMachineDecidesAndDescribesTheSameWays(t *testing.T) {
	m := smallMachine()
	m.ways[0].To = "done"
	if d := m.decide(Item{Step: "new"}, Event{Type: "a"}, Policy{}); d.Step != "done" {
		t.Errorf("decided the step %q, want done", d.Step)
	}
	if got := m.describe().Transitions[0]; got.From != "new" || got.To != "done" {
		t.Errorf("described %+v, want new>done", got)
	}
}

func TestTheNextWayIsTriedWhenARuleDoesNotTakeTheEvent(t *testing.T) {
	m := smallMachine()
	m.rules["passes"] = func(*decider, machineStep) (Decision, bool) { return Decision{}, false }
	m.ways = slices.Insert(m.ways, 0, machineWay{Transition: way("new", "ask", "c"), on: "a", rule: "passes"})
	if d := m.decide(Item{Step: "new"}, Event{Type: "a"}, Policy{}); d.Step != "work" {
		t.Errorf("decided the step %q, want work", d.Step)
	}
	m.ways = m.ways[:1]
	if d := m.decide(Item{Step: "new"}, Event{Type: "a"}, Policy{}); d.Step != "new" {
		t.Errorf("no rule takes the event: decided the step %q, want new", d.Step)
	}
}

func TestAWayHoldsFromItsVersionOn(t *testing.T) {
	want := []string{EventItemAccepted, EventJobResult, EventJobLeaseLost}
	if got := (Draft{}).Subscribes(); !slices.Equal(got, want) {
		t.Errorf("v1 subscribes to %v, want %v", got, want)
	}
	if got := (DraftV2{}).Subscribes(); !slices.Equal(got, append(want, EventJobDropped)) {
		t.Errorf("v2 subscribes to %v, want also %s", got, EventJobDropped)
	}
}
