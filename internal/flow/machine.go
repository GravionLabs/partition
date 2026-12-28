package flow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// This file holds a flow that is written as one value, which both decides and
// describes. It is a trial with the flow draft, and no other flow uses it.

// machine is a flow as one value: its steps, the ways between them, and the
// functions that decide whether a way is taken.
type machine struct {
	steps []machineStep
	// ways are tried in their order: the first whose rule takes an event decides.
	ways []machineWay
	// before are the names of the functions that run before every decision.
	before []machineBefore
	// rules and prepares are the registered functions, by name.
	rules    map[string]rule
	prepares map[string]func(*decider)
}

// machineStep is a step with what its session is asked for.
type machineStep struct {
	Step
	// prompt is the name of the prompt of the session, result the shape of its
	// result; both are empty for a step without a session.
	prompt, result string
}

// machineWay is a transition with what takes it. A way from a step to itself
// runs its session again and is not described.
type machineWay struct {
	Transition
	// on is the type of the event and rule the name of the function that
	// decides. Both are empty for a way another rule or the dispatcher takes.
	on, rule string
	// since is the first version of the flow with the way; zero is every one.
	since int
}

// machineBefore names a function that runs before every decision, from a
// version on.
type machineBefore struct {
	name  string
	since int
}

// rule follows an event on a way to the step to. It says false when the way is
// not the one of this event; the next one is tried then.
type rule func(d *decider, to machineStep) (Decision, bool)

// at returns the machine as a version of the flow has it.
func (m machine) at(version int) machine {
	m.ways = slices.DeleteFunc(slices.Clone(m.ways), func(w machineWay) bool { return w.since > version })
	m.before = slices.DeleteFunc(slices.Clone(m.before), func(b machineBefore) bool { return b.since > version })
	return m
}

// step returns the step of a name.
func (m machine) step(name string) (machineStep, bool) {
	i := slices.IndexFunc(m.steps, func(s machineStep) bool { return s.Name == name })
	if i < 0 {
		return machineStep{}, false
	}
	return m.steps[i], true
}

// roles are the roles of the sessions.
func (m machine) roles() []string {
	var roles []string
	for _, s := range m.steps {
		if s.Role != "" {
			roles = append(roles, s.Role)
		}
	}
	return roles
}

// subscribes are the types of the events that take a way.
func (m machine) subscribes() []string {
	var types []string
	for _, w := range m.ways {
		if w.on != "" && !slices.Contains(types, w.on) {
			types = append(types, w.on)
		}
	}
	return types
}

// describe returns the steps and the ways between two of them.
func (m machine) describe() Description {
	var d Description
	for _, s := range m.steps {
		d.Steps = append(d.Steps, s.Step)
	}
	for _, w := range m.ways {
		if w.From != w.To {
			d.Transitions = append(d.Transitions, w.Transition)
		}
	}
	return d
}

// decide follows the event on the first way that takes it. An item in a step
// that waits for a person, that ends it or that the machine does not have stays.
func (m machine) decide(item Item, ev Event, policy Policy) Decision {
	d := &decider{item: item, ev: ev, policy: policy}
	if s, ok := m.step(item.Step); !ok || s.Kind == StepKindPerson || s.Kind == StepKindEnd {
		return d.stay()
	}
	if len(item.State) > 0 {
		if err := json.Unmarshal(item.State, &d.st); err != nil {
			return d.handover(CodeStateUnreadable, "the state of the item cannot be read: "+err.Error())
		}
	}
	for _, b := range m.before {
		m.prepares[b.name](d)
	}
	for _, w := range m.ways {
		if w.From != item.Step || w.on != ev.Type || w.rule == "" {
			continue
		}
		to, _ := m.step(w.To)
		if dec, ok := m.rules[w.rule](d, to); ok {
			return dec
		}
	}
	return d.stay()
}

// check refuses a machine that names a step or a function it does not have, or
// has a step no item gets to or none gets out of. A way from every step brings
// an item to a step, but is no way out: it is for what cannot go on.
func (m machine) check() error {
	var errs []error
	refuse := func(format string, args ...any) { errs = append(errs, fmt.Errorf("flow: "+format, args...)) }
	reached, left := map[string]bool{}, map[string]bool{}
	for _, w := range m.ways {
		for _, name := range []string{w.From, w.To} {
			if _, ok := m.step(name); !ok && (name != AnyStep || name == w.To) {
				refuse("the way %s>%s names the unknown step %q", w.From, w.To, name)
			}
		}
		if _, ok := m.rules[w.rule]; !ok && (w.rule != "" || w.on != "") {
			refuse("the way %s>%s names the function %q, which is not registered", w.From, w.To, w.rule)
		}
		if w.rule != "" && (w.on == "" || w.From == AnyStep) {
			refuse("the way %s>%s has a function, but no event of one step", w.From, w.To)
		}
		if w.From != w.To {
			left[w.From] = true
		}
	}
	for _, b := range m.before {
		if m.prepares[b.name] == nil {
			refuse("the function %q before a decision is not registered", b.name)
		}
	}
	// An item gets on from a step that is reached, so this ends once a round
	// reaches no further one.
	for before := -1; before != len(reached); {
		before = len(reached)
		for _, s := range m.steps {
			if s.Kind == StepKindStart || slices.ContainsFunc(m.ways, func(w machineWay) bool {
				return w.To == s.Name && (reached[w.From] || w.From == AnyStep)
			}) {
				reached[s.Name] = true
			}
		}
	}
	for _, s := range m.steps {
		if !reached[s.Name] {
			refuse("the step %s cannot be reached", s.Name)
		}
		if !left[s.Name] && s.Kind != StepKindEnd {
			refuse("the step %s has no way out and is no end", s.Name)
		}
		if session := s.Kind == StepKindSession; session != (s.Role != "") || session != (s.prompt != "") || session != (s.result != "") {
			refuse("the step %s of the kind %s has the role %q, the prompt %q and the result %q", s.Name, s.Kind, s.Role, s.prompt, s.result)
		}
	}
	return errors.Join(errs...)
}
