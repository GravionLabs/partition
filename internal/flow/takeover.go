package flow

import "encoding/json"

// Resumed is the payload of EventItemResumed.
type Resumed struct {
	// By is the user who gave the item back.
	By string `json:"by"`
	// Owner and Via are as those of a TakenOver.
	Owner string `json:"owner,omitempty"`
	Via   string `json:"via,omitempty"`
}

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
