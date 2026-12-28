package flow

// DefaultV8 is the flow "default" v8. It decides like v7, except that a review
// is asked for the kind of each finding and a fix session is told it. No
// decision depends on the kind. The text, partKind, names the field for a worker
// whose shape does not.
type DefaultV8 struct{ DefaultV7 }

// Version implements Flow.
func (DefaultV8) Version() int { return 8 }

// Decide implements Flow.
func (f DefaultV8) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}
