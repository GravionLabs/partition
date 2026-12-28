// The versions of the default flow before the latest one, each as its differences
// from the one after it. A version stays while an item is open on it, and goes with
// its fixtures after that (docs/flow.md#registry-and-versions).

package flow

import (
	"encoding/json"
	"slices"
)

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

// DefaultV17 is the flow "default" v17. It decides like v18,
// except that it does not hear that GitHub did not start a failed check: that is a
// red check like any other, which a fix session looks at.
type DefaultV17 struct{ DefaultV18 }

// Version implements Flow.
func (DefaultV17) Version() int { return 17 }

// Decide implements Flow.
func (f DefaultV17) Decide(item Item, ev Event, policy Policy) Decision {
	if ev.Type == EventMergeRefused {
		ev.Payload = withoutNotStarted(ev.Payload)
	}
	return f.DefaultV18.Decide(item, ev, policy)
}

// withoutNotStarted is the payload of a refused merge without the checks GitHub
// did not start. One that cannot be read stays as it is.
func withoutNotStarted(payload json.RawMessage) json.RawMessage {
	var o MergeOutcome
	if json.Unmarshal(payload, &o) != nil || len(o.NotStarted) == 0 {
		return payload
	}
	o.NotStarted = nil
	data, err := json.Marshal(o)
	if err != nil {
		panic(err) // it was unmarshalled from JSON
	}
	return data
}

// Describe implements Describer.
func (f DefaultV17) Describe() Description {
	d := f.DefaultV18.Describe()
	d.Transitions = slices.DeleteFunc(d.Transitions, func(t Transition) bool {
		return t.From == StepMerge && t.To == StepHandover
	})
	for i, t := range d.Transitions {
		if t.From == StepHandover && t.To == StepMerge {
			d.Transitions[i].Cause = "an admin allowed the protected paths that kept the approved head from being merged"
		}
	}
	return d
}
