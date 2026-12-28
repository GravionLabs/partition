package flow

import "encoding/json"

// takenOver hands the item to the person who took it over, at once and whatever
// was in flight: the dispatcher has ended the session and the job by then. The
// waits end too; what is known of its pull request is kept, so it can be given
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
