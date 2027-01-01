package flow_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// fixtures is the directory of the JSON fixtures every flow is held to.
const fixtures = "../../testdata/flow"

// contract is contract.json of a flow: items in every step and a sample
// event of every subscribed type.
type contract struct {
	Items  []flow.Item  `json:"items"`
	Events []flow.Event `json:"events"`
}

// sequence is one entry of a file sequences*.json: an item and the events that
// follow, each with the decision it gives.
type sequence struct {
	Name string    `json:"name"`
	Item flow.Item `json:"item"`
	// Policy replaces the policy of policy.json for this sequence.
	Policy *flow.Policy `json:"policy"`
	Steps  []struct {
		Event    flow.Event      `json:"event"`
		Decision json.RawMessage `json:"decision"`
	} `json:"steps"`
}

type suite struct {
	dir       string
	policy    flow.Policy
	contract  contract
	sequences []sequence
}

// readJSON reads a fixture, checks each value of it against a schema of
// schema/flow and decodes it.
func readJSON(t *testing.T, path string, out any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func validate(t *testing.T, name string, v any, where string) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.Validate(name, data); err != nil {
		t.Errorf("%s: %v", where, err)
	}
}

func loadSuite(t *testing.T, f flow.Flow) suite {
	t.Helper()
	s := suite{dir: filepath.Join(fixtures, f.Name()+"-v"+strconv.Itoa(f.Version()))}
	readJSON(t, filepath.Join(s.dir, "policy.json"), &s.policy)
	readJSON(t, filepath.Join(s.dir, "contract.json"), &s.contract)
	files, err := filepath.Glob(filepath.Join(s.dir, "sequences*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%s has no sequences: %v", s.dir, err)
	}
	for _, file := range files {
		var some []sequence
		readJSON(t, file, &some)
		s.sequences = append(s.sequences, some...)
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := flow.Validate(flow.SchemaPolicy, raw); err != nil {
		t.Fatalf("policy.json: %v", err)
	}
	for i, item := range s.contract.Items {
		validate(t, flow.SchemaItem, item, fmt.Sprintf("contract item %d", i))
	}
	for i, ev := range s.contract.Events {
		validate(t, flow.SchemaEvent, ev, fmt.Sprintf("contract event %d", i))
	}
	for _, seq := range s.sequences {
		validate(t, flow.SchemaItem, seq.Item, seq.Name)
		if seq.Policy != nil {
			validate(t, flow.SchemaPolicy, seq.Policy, seq.Name)
		}
		for i, st := range seq.Steps {
			validate(t, flow.SchemaEvent, st.Event, fmt.Sprintf("%s, event %d", seq.Name, i))
			if err := flow.Validate(flow.SchemaDecision, st.Decision); err != nil {
				t.Errorf("%s, decision %d: %v", seq.Name, i, err)
			}
		}
	}
	return s
}

// decide is what the dispatcher does with an event: an event the flow does
// not subscribe to leaves the item as it is.
func decide(f flow.Flow, item flow.Item, ev flow.Event, policy flow.Policy) flow.Decision {
	if !flow.Subscribed(f, ev.Type) {
		return flow.Decision{Step: item.Step}
	}
	return f.Decide(item, ev, policy)
}

// asJSON decodes a value into generic JSON, so field order and spacing do not
// matter in a comparison.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	data, ok := v.(json.RawMessage)
	if !ok {
		var err error
		if data, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// checkDecision holds a decision to the rules of every flow and its schema.
func checkDecision(t *testing.T, item flow.Item, policy flow.Policy, d flow.Decision, where string) {
	t.Helper()
	if err := flow.Check(item, policy, d); err != nil {
		t.Errorf("%s: %v", where, err)
	}
	validate(t, flow.SchemaDecision, d, where)
}

// TestEveryFlowKeepsTheContract runs the contract tests of every registered
// flow from its fixtures in testdata/flow/<name>-v<version>.
func TestEveryFlowKeepsTheContract(t *testing.T) {
	for _, f := range flow.Builtin().All() {
		t.Run(f.Name()+"-v"+strconv.Itoa(f.Version()), func(t *testing.T) {
			s := loadSuite(t, f)
			t.Run("every subscribed event has a sample", func(t *testing.T) { samples(t, f, s) })
			t.Run("every subscribed event in every step gives a decision", func(t *testing.T) { everyStep(t, f, s) })
			if flow.IsTask(f) {
				for _, step := range flow.TaskSteps() {
					t.Run("the step "+step+" is final", func(t *testing.T) { final(t, f, s, step) })
				}
			} else if f.Name() == flow.NameRelease {
				for _, step := range flow.ReleaseEndSteps() {
					t.Run("the step "+step+" is final", func(t *testing.T) {
						s := s
						if step == flow.StepReleased {
							// With a release workflow the merge leads on to releasing.
							release := *s.policy.Release
							release.ReleaseWorkflow = ""
							s.policy.Release = &release
						}
						final(t, f, s, step)
					})
				}
			} else {
				t.Run("a handover is final", func(t *testing.T) { final(t, f, s, "handover") })
			}
			if f.Name() == "default" {
				t.Run("a merge is final", func(t *testing.T) { final(t, f, s, flow.StepMerged) })
			}
			t.Run("the sequences keep the rules and replay the same", func(t *testing.T) { replay(t, f, s) })
		})
	}
}

func samples(t *testing.T, f flow.Flow, s suite) {
	for _, typ := range f.Subscribes() {
		if !slices.ContainsFunc(s.contract.Events, func(ev flow.Event) bool { return ev.Type == typ }) {
			t.Errorf("no sample event of %s", typ)
		}
	}
	for _, ev := range s.contract.Events {
		if !flow.Subscribed(f, ev.Type) {
			t.Errorf("sample event %s is not subscribed", ev.Type)
		}
	}
}

// everyStep decides every sample event in every step of the fixtures, among
// them every step a decision leads to, at and below the budget.
func everyStep(t *testing.T, f flow.Flow, s suite) {
	steps := map[string]bool{}
	for _, item := range s.contract.Items {
		steps[item.Step] = true
	}
	if !steps[flow.StepNew] {
		t.Errorf("no item in step %s", flow.StepNew)
	}
	reached := map[string]bool{}
	for i, item := range s.contract.Items {
		for _, ev := range s.contract.Events {
			where := fmt.Sprintf("item %d (%s, %d sessions), %s at %d", i, item.Step, item.SessionsUsed, ev.Type, ev.Position)
			d := f.Decide(item, ev, s.policy)
			checkDecision(t, item, s.policy, d, where)
			reached[d.Step] = true
			if again := f.Decide(item, ev, s.policy); !reflect.DeepEqual(asJSON(t, d), asJSON(t, again)) {
				t.Errorf("%s: a second call decides differently", where)
			}
		}
	}
	for step := range reached {
		if !steps[step] {
			t.Errorf("a decision leads to step %s, which no contract item is in", step)
		}
	}
}

// leavesHandover are the events that move an item out of a handover in a flow
// where a person can give it back: the person does, or merged it.
var leavesHandover = []string{flow.EventItemResumed, flow.EventSolveRequested, flow.EventPullMerged, flow.EventMergeDone}

// final follows every decision that reaches a final step with every sample
// event: none of them enqueues a job, merges, hands over or leaves the step. A
// handover of a flow with item.resumed is left only by leavesHandover, and by
// a new acceptance when the flow follows withdrawals.
func final(t *testing.T, f flow.Flow, s suite, step string) {
	reached := 0
	for i, item := range s.contract.Items {
		for _, ev := range s.contract.Events {
			d := f.Decide(item, ev, s.policy)
			if d.Step != step || item.Step == step {
				continue
			}
			reached++
			after := flow.Apply(item, d)
			for _, next := range s.contract.Events {
				if step == flow.StepHandover && flow.Subscribed(f, flow.EventItemResumed) && slices.Contains(leavesHandover, next.Type) {
					continue
				}
				if step == flow.StepHandover && flow.Subscribed(f, flow.EventItemWithdrawn) && next.Type == flow.EventItemAccepted {
					continue
				}
				// A take-over says who has an item that was just handed over:
				// its comment is written again, and nothing else.
				takeOver := step == flow.StepHandover && next.Type == flow.EventItemTakenOver
				d2 := f.Decide(after, next, s.policy)
				if d2.Step != after.Step || len(d2.Jobs) > 0 || slices.ContainsFunc(d2.Actions, func(a flow.Action) bool {
					return a.Kind == flow.ActionMerge || (a.Kind == flow.ActionHandover && !takeOver) || a.Kind == flow.ActionTimer
				}) {
					t.Errorf("item %d after %s on %s: %s gives %+v", i, step, ev.Type, next.Type, d2)
				}
			}
		}
	}
	if reached == 0 {
		t.Errorf("no contract item and event gives the step %s", step)
	}
}

// replay runs each sequence twice from its item: each decision is the
// expected one and keeps the rules, and the second run decides the same.
func replay(t *testing.T, f flow.Flow, s suite) {
	if len(s.sequences) == 0 {
		t.Fatal("no sequences")
	}
	for _, seq := range s.sequences {
		t.Run(seq.Name, func(t *testing.T) {
			policy := s.policy
			if seq.Policy != nil {
				policy = *seq.Policy
			}
			var runs [2][]flow.Decision
			for run := range runs {
				item := seq.Item
				for i, st := range seq.Steps {
					d := decide(f, item, st.Event, policy)
					checkDecision(t, item, policy, d, fmt.Sprintf("step %d", i))
					if run == 0 && !reflect.DeepEqual(asJSON(t, d), asJSON(t, st.Decision)) {
						got, _ := json.MarshalIndent(d, "", "  ")
						t.Errorf("step %d (%s): got\n%s\nwant\n%s", i, st.Event.Type, got, st.Decision)
					}
					runs[run] = append(runs[run], d)
					item = flow.Apply(item, d)
					if item.SessionsUsed > policy.Budget {
						t.Errorf("step %d: %d sessions used, budget %d", i, item.SessionsUsed, policy.Budget)
					}
				}
			}
			if !reflect.DeepEqual(asJSON(t, runs[0]), asJSON(t, runs[1])) {
				t.Error("the replay decides differently")
			}
		})
	}
}
