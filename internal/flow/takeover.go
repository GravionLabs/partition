package flow

import "encoding/json"

// DefaultV7 is the flow "default" v7. It decides like v6, except that a person
// may take over an item in work: it is handed over at once, whatever was in
// flight. The dispatcher has ended the session and the job by then, so nothing
// is waited for.
type DefaultV7 struct{ DefaultV6 }

// Version implements Flow.
func (DefaultV7) Version() int { return 7 }

// Subscribes implements Flow.
func (f DefaultV7) Subscribes() []string {
	return append(f.DefaultV6.Subscribes(), EventItemTakenOver)
}

// Decide implements Flow.
func (f DefaultV7) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// takenOver hands the item to the person who took it over. Its sessions and
// waits end; what is known of its pull request is kept, so it can be given
// back. An item that was handed over by an event decided just before gets the
// reason of the take-over too.
func (d *decider) takenOver() Decision {
	var p TakenOver
	if err := json.Unmarshal(d.ev.Payload, &p); err != nil || d.ev.Source != SourceDispatcher || p.By == "" {
		return d.stay()
	}
	d.st.Job, d.st.Repair, d.st.Claim, d.st.Read = nil, nil, 0, 0
	d.st.Running, d.st.Again, d.st.Solving = false, false, false
	d.leaveMerge()
	return d.handover(CodeTakenOver, TakenOverReason+p.By)
}
