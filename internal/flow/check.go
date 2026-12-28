package flow

// DefaultV9 is the flow "default" v9. It decides like v8, except that an
// implement session is asked to check its work before it ends: the criteria
// and what reviews find. No decision depends on the check.
//
// The text, partCheck, stands before the push (withAdded). Its points are kinds
// of findings (protocol.FindingKinds); tests and design are left to the skill
// that holds their rules.
type DefaultV9 struct{ DefaultV8 }

// Version implements Flow.
func (DefaultV9) Version() int { return 9 }

// Decide implements Flow.
func (f DefaultV9) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}
