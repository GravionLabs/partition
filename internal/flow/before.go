// The version of the default flow before the latest one, as its differences from
// the latest. It stays while an item is open on it, and goes with its fixtures
// after that (docs/flow.md#registry-and-versions).

package flow

import "slices"

// DefaultV20 is the flow "default" v20. It decides like the latest version,
// except that it waits for no cause that ends by itself and asks no session for
// one.
type DefaultV20 struct{ Default }

// Version implements Flow.
func (DefaultV20) Version() int { return 20 }

// Decide implements Flow.
func (DefaultV20) Decide(item Item, ev Event, policy Policy) Decision {
	return (&decider{delivers: true, ignoresWaits: true, item: item, ev: ev, policy: policy}).decide()
}

// Describe implements Describer.
func (f DefaultV20) Describe() Description {
	d := f.Default.Describe()
	d.Steps = slices.DeleteFunc(d.Steps, func(s Step) bool { return s.Name == StepWait })
	d.Transitions = slices.DeleteFunc(d.Transitions, func(t Transition) bool {
		return t.From == StepWait || t.To == StepWait
	})
	return d
}
