// The version of the default flow before the latest one, as its differences from
// the latest. It stays while an item is open on it, and goes with its fixtures
// after that (docs/flow.md#registry-and-versions).

package flow

import "slices"

// DefaultV19 is the flow "default" v19. It decides like the latest version, except
// that it does not know the answer blocked: an implement session that gives it
// named no pull request.
type DefaultV19 struct{ Default }

// Version implements Flow.
func (DefaultV19) Version() int { return 19 }

// Decide implements Flow.
func (DefaultV19) Decide(item Item, ev Event, policy Policy) Decision {
	return (&decider{delivers: true, ignoresBlocked: true, item: item, ev: ev, policy: policy}).decide()
}

// Describe implements Describer.
func (f DefaultV19) Describe() Description {
	d := f.Default.Describe()
	d.Transitions = slices.DeleteFunc(d.Transitions, func(t Transition) bool {
		return t.From == StepImplement && t.To == StepHandover
	})
	return d
}
