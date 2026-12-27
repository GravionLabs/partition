package flow_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// unshown are, by flow and version, the described transitions no sequence of
// the fixtures shows. One that is added to a description, or that a new fixture
// shows, changes this list.
var unshown = map[string][]string{
	"default-v1":  {"checks>merged", "closed>handover", "closed>implement", "fix>merged", "handover>closed", "review>merged"},
	"default-v2":  {"checks>handover", "checks>merged", "closed>handover", "closed>implement", "fix>merged", "handover>closed", "implement>checks", "merge>review", "new>implement", "review>merged"},
	"default-v3":  {"checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "handover>closed", "implement>checks", "merge>review", "new>implement", "review>merged"},
	"default-v4":  {"checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "handover>closed", "implement>checks", "merge>checks", "merge>implement", "new>implement", "review>merged"},
	"default-v5":  {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>review", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>review", "merge>checks", "merge>implement", "new>implement", "review>fix", "review>merged"},
	"default-v6":  {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>repair", "implement>review", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "new>implement", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v7":  {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>repair", "implement>review", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "new>implement", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v8":  {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>repair", "implement>review", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "new>implement", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v9":  {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>repair", "implement>review", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "new>implement", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v10": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v11": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>fix", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v12": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v13": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v14": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v15": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v16": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v17": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"default-v18": {"checks>handover", "checks>merged", "closed>checks", "closed>handover", "closed>implement", "closed>merged", "closed>review", "fix>merged", "fix>repair", "handover>checks", "handover>closed", "handover>implement", "handover>merged", "implement>checks", "implement>implement", "implement>merged", "implement>repair", "merge>checks", "merge>implement", "merge>merged", "merge>repair", "merge>review", "repair>fix", "repair>implement", "repair>merged", "review>merged"},
	"draft-v1":    {"handover>closed"},
	"draft-v2":    {"handover>closed"},
	"report-v1":   {"handover>closed"},
	"report-v2":   {"handover>closed"},
	"release-v1":  {"*>failed", "approval>preparing", "approval>released", "approval>releasing", "building>preparing", "fixing>stopped", "merging>stopped", "new>stopped", "preparing>released", "preparing>releasing", "releasing>failed"},
	"release-v2":  {"*>failed", "approval>preparing", "approval>released", "approval>releasing", "building>preparing", "fixing>stopped", "merging>stopped", "new>stopped", "preparing>released", "preparing>releasing", "releasing>failed"},
}

// TestEveryFlowDescribesItself holds the description of every registered flow
// to its rules and to what it decides over its fixtures.
func TestEveryFlowDescribesItself(t *testing.T) {
	for _, f := range flow.Builtin().All() {
		name := f.Name() + "-v" + strconv.Itoa(f.Version())
		t.Run(name, func(t *testing.T) {
			describer, ok := f.(flow.Describer)
			if !ok {
				t.Fatalf("%s does not implement flow.Describer", name)
			}
			d := describer.Describe()
			if again := describer.Describe(); !reflect.DeepEqual(d, again) {
				t.Errorf("two calls differ:\n%+v\n%+v", d, again)
			}
			wellFormed(t, f, d)
			shown(t, f, name, d, loadSuite(t, f))
		})
	}
}

// TestClosedItemIsHandedOverOnAcceptance decides a way no sequence shows and
// AnyStep does not cover, as closed ends an item.
func TestClosedItemIsHandedOverOnAcceptance(t *testing.T) {
	for _, f := range flow.Builtin().All() {
		if f.Name() != "default" {
			continue
		}
		t.Run("v"+strconv.Itoa(f.Version()), func(t *testing.T) {
			s := loadSuite(t, f)
			policy := s.policy
			policy.Prompts = maps.Clone(policy.Prompts)
			delete(policy.Prompts, flow.RoleImplement)
			policy.PromptsAtJob = false
			item := flow.Item{Repo: "acme/widgets", Number: 7, Step: flow.StepClosed}
			ev := flow.Event{Type: flow.EventItemAccepted, Payload: json.RawMessage(`{}`)}
			got := stepChanges(t, f.Decide(item, ev, policy))
			if want := [][2]string{{flow.StepClosed, flow.StepHandover}}; !slices.Equal(got, want) {
				t.Fatalf("step changes %v, want %v", got, want)
			}
			describer, ok := f.(flow.Describer)
			if !ok || !slices.ContainsFunc(describer.Describe().Transitions, func(tr flow.Transition) bool {
				return tr.From == flow.StepClosed && tr.To == flow.StepHandover
			}) {
				t.Error("closed>handover is not described")
			}
		})
	}
}

func wellFormed(t *testing.T, f flow.Flow, d flow.Description) {
	t.Helper()
	var optional []string
	if o, ok := f.(flow.OptionalSteps); ok {
		optional = o.OptionalSteps()
	}
	steps := map[string]flow.Step{}
	var off, roles []string
	for _, s := range d.Steps {
		if _, twice := steps[s.Name]; twice {
			t.Errorf("step %s twice", s.Name)
		}
		steps[s.Name] = s
		if !slices.Contains([]flow.StepKind{flow.StepKindStart, flow.StepKindSession, flow.StepKindWait,
			flow.StepKindMerge, flow.StepKindPerson, flow.StepKindEnd}, s.Kind) {
			t.Errorf("step %s has the kind %q", s.Name, s.Kind)
		}
		if (s.Kind == flow.StepKindSession) != (s.Role != "") {
			t.Errorf("step %s: kind %s with the role %q", s.Name, s.Kind, s.Role)
		}
		if s.Role != "" {
			roles = append(roles, s.Role)
		}
		roles = append(roles, s.OtherRoles...)
		if s.Optional {
			off = append(off, s.Name)
		}
		if (s.Name == flow.StepNew) != (s.Kind == flow.StepKindStart) {
			t.Errorf("step %s has the kind %s", s.Name, s.Kind)
		}
		if f.Name() == flow.NameRelease && (s.Kind == flow.StepKindPerson) != flow.ReleaseNeedsPerson(s.Name) {
			t.Errorf("step %s: kind %s against ReleaseNeedsPerson", s.Name, s.Kind)
		}
	}
	if !slices.Equal(sorted(off), sorted(optional)) {
		t.Errorf("optional steps %v, the flow says %v", off, optional)
	}
	if !slices.Equal(sorted(roles), sorted(f.Roles())) {
		t.Errorf("roles of the steps %v, the flow says %v", roles, f.Roles())
	}
	seen := map[string]bool{}
	for _, tr := range d.Transitions {
		key := tr.From + ">" + tr.To
		if seen[key] {
			t.Errorf("transition %s twice", key)
		}
		seen[key] = true
		if _, ok := steps[tr.From]; !ok && tr.From != flow.AnyStep {
			t.Errorf("transition %s: no step %s", key, tr.From)
		}
		if _, ok := steps[tr.To]; !ok {
			t.Errorf("transition %s: no step %s", key, tr.To)
		}
		// Only a further session of a step is a way back into it.
		again := tr.Disturbance && steps[tr.From].Kind == flow.StepKindSession
		if (tr.From == tr.To && !again) || tr.Cause == "" {
			t.Errorf("transition %s: a step to itself or no cause", key)
		}
	}
}

func sorted(s []string) []string { return slices.Sorted(slices.Values(s)) }

// stepChanges are the transitions of the item.step_changed of a decision.
func stepChanges(t *testing.T, d flow.Decision) [][2]string {
	t.Helper()
	var out [][2]string
	for _, ev := range d.Events {
		if ev.Type != flow.EventStepChanged {
			continue
		}
		var change struct{ From, To string }
		if err := json.Unmarshal(ev.Payload, &change); err != nil {
			t.Fatal(err)
		}
		out = append(out, [2]string{change.From, change.To})
	}
	return out
}

// shown checks that every change of a step in the fixtures is described and
// that the transitions no sequence shows are those of unshown. What the sample
// events of the contract lead to must be described too.
func shown(t *testing.T, f flow.Flow, name string, d flow.Description, s suite) {
	t.Helper()
	// described returns the transition of a change: that of the two steps, else
	// the one from every step, which stands for none of the kind end and not
	// for the target.
	described := func(from, to string) (string, bool) {
		starts := []string{from}
		if from != to && !slices.ContainsFunc(d.Steps, func(s flow.Step) bool { return s.Name == from && s.Kind == flow.StepKindEnd }) {
			starts = append(starts, flow.AnyStep)
		}
		for _, start := range starts {
			if slices.ContainsFunc(d.Transitions, func(tr flow.Transition) bool { return tr.From == start && tr.To == to }) {
				return start + ">" + to, true
			}
		}
		return "", false
	}
	seen := map[string]bool{}
	for _, seq := range s.sequences {
		for i, st := range seq.Steps {
			var decision flow.Decision
			if err := json.Unmarshal(st.Decision, &decision); err != nil {
				t.Fatal(err)
			}
			for _, c := range stepChanges(t, decision) {
				key, ok := described(c[0], c[1])
				if !ok {
					t.Errorf("%s, event %d: %s>%s is not described", seq.Name, i, c[0], c[1])
				}
				seen[key] = true
			}
		}
	}
	missing := map[string]bool{}
	for _, item := range s.contract.Items {
		for _, ev := range s.contract.Events {
			for _, c := range stepChanges(t, f.Decide(item, ev, s.policy)) {
				if _, ok := described(c[0], c[1]); !ok && !missing[c[0]+">"+c[1]] {
					missing[c[0]+">"+c[1]] = true
					t.Errorf("%s in step %s on %s: %s>%s is not described", name, item.Step, ev.Type, c[0], c[1])
				}
			}
		}
	}
	var never []string
	for _, tr := range d.Transitions {
		if key := tr.From + ">" + tr.To; !seen[key] {
			never = append(never, key)
		}
	}
	if !slices.Equal(sorted(never), sorted(unshown[name])) {
		t.Errorf("transitions no sequence shows:\n got %q\nwant %q", sorted(never), sorted(unshown[name]))
	}
}
