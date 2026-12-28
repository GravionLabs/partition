// The version of the default flow before the latest one, as its differences from
// the latest. It stays while an item is open on it, and goes with its fixtures
// after that (docs/flow.md#registry-and-versions).

package flow

import "slices"

// DefaultV18 is the flow "default" v18. It decides like the latest version, except
// that a fix session for red checks without a new commit is followed by a review of
// the commit that is approved already, and red checks after it by another fix.
type DefaultV18 struct{ Default }

// Version implements Flow.
func (DefaultV18) Version() int { return 18 }

// Decide implements Flow.
func (DefaultV18) Decide(item Item, ev Event, policy Policy) Decision {
	return (&decider{delivers: true, reviewsLeftRed: true, item: item, ev: ev, policy: policy}).decide()
}

// Describe implements Describer.
func (f DefaultV18) Describe() Description {
	d := f.Default.Describe()
	d.Transitions = slices.DeleteFunc(d.Transitions, func(t Transition) bool {
		return t.From == StepFix && t.To == StepMerge
	})
	for i, t := range d.Transitions {
		if t.From == StepMerge && t.To == StepHandover {
			d.Transitions[i].Cause = causeNotStarted
		}
	}
	return d
}
