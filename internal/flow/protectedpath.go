package flow

// DefaultV12 is the flow "default" v12. It decides like v11, except that its
// merge carries the paths of the Touches: line of the accepted text, so the
// dispatcher leaves a protected path the line does not cover to a person.
type DefaultV12 struct{ DefaultV11 }

// Version implements Flow.
func (DefaultV12) Version() int { return 12 }

// Decide implements Flow.
func (f DefaultV12) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// keepTouches keeps the paths of the text that was accepted.
func (d *decider) keepTouches(p acceptedPayload) {
	if d.version >= 12 {
		d.st.Touches = p.Paths
	}
}

// protectedMerge is what the merge of this item carries for the rule of the
// protected paths.
func (d *decider) protectedMerge() *ProtectedMerge {
	if d.version < 12 {
		return nil
	}
	return &ProtectedMerge{Touches: d.st.Touches}
}
