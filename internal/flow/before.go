// The version of the default flow before the latest one, as its differences from
// it. It stays while an item is open on it, and goes with its fixtures after that
// (docs/flow.md#registry-and-versions).

package flow

import (
	"encoding/json"
	"slices"
)

// DefaultV17 is the flow "default" v17. It decides like the latest version,
// except that it does not hear that GitHub did not start a failed check: that is a
// red check like any other, which a fix session looks at.
type DefaultV17 struct{ Default }

// Version implements Flow.
func (DefaultV17) Version() int { return 17 }

// Decide implements Flow.
func (f DefaultV17) Decide(item Item, ev Event, policy Policy) Decision {
	if ev.Type == EventMergeRefused {
		ev.Payload = withoutNotStarted(ev.Payload)
	}
	return f.Default.Decide(item, ev, policy)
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
	d := f.Default.Describe()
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
