// The base of a repository moves while an approved head waits for its checks.
// The merge that moved it may have made a conflict, and the checks of a head
// that cannot be merged are for nothing.

package flow

import "encoding/json"

// EventBaseMoved says that a pull request was merged into the base of the item
// after the item last asked for its merge; its payload is a BaseMoved. The
// dispatcher writes it for items in the merge step of a flow that subscribes
// to it, once for all merges it finds at a time.
const EventBaseMoved = "item.base_moved"

// BaseMoved is the payload of EventBaseMoved.
type BaseMoved struct {
	// Merged is the newest of the merged pull requests.
	Merged  int    `json:"merged"`
	BaseRef string `json:"base_ref,omitempty"`
}

// DefaultV16 is the flow "default" v16. It decides like v15, except that an
// approved head that waits for its checks is read again when the base moves: a
// conflict goes to the session that solves it at once. Without a conflict, or
// while the code host does not know, the item waits as before.
type DefaultV16 struct{ DefaultV15 }

// Version implements Flow.
func (DefaultV16) Version() int { return 16 }

// Subscribes implements Flow.
func (f DefaultV16) Subscribes() []string {
	return append(f.DefaultV15.Subscribes(), EventBaseMoved)
}

// Decide implements Flow.
func (f DefaultV16) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// mergeEvent follows the events of the merge step that are neither an outcome
// of the merge nor a timer: the move of the base, the answer to the read after
// it, and those of the pull request.
func (d *decider) mergeEvent() Decision {
	switch d.ev.Type {
	case EventBaseMoved:
		return d.baseMoved()
	case EventPullRead:
		return d.mergeRead()
	}
	return d.pullEvent()
}

// awaitsChecks reports whether the approved head waits for its checks: no merge
// and no read is in flight, and the wait has not ended.
func (d *decider) awaitsChecks() bool {
	return d.st.Request == 0 && d.st.Read == 0 && d.st.Approved != "" && d.st.Checks == "" &&
		!d.st.Deadline.IsZero() && !d.st.Expired && !d.reviewOff()
}

// baseMoved asks whether the approved head, waiting for its checks, conflicts
// with the base now.
func (d *decider) baseMoved() Decision {
	var p BaseMoved
	if d.version < 16 || d.ev.Source != SourceDispatcher || json.Unmarshal(d.ev.Payload, &p) != nil || !d.awaitsChecks() {
		return d.stay()
	}
	d.st.Read = d.ev.Position
	return d.to(StepMerge, nil, Action{Kind: ActionReadPull, Pull: d.st.Pull, Head: d.st.Approved})
}

// mergeRead follows the answer to the read after the base moved. Only a
// conflict of the approved head changes anything; the deadline of the checks
// stays.
func (d *decider) mergeRead() Decision {
	var r PullRead
	if d.version < 16 || json.Unmarshal(d.ev.Payload, &r) != nil || d.ev.Source != SourceDispatcher ||
		d.st.Read == 0 || r.Request != d.st.Read || r.Pull != d.st.Pull {
		return d.stay()
	}
	d.st.Read = 0
	if r.Conflict && r.Head == d.st.Approved {
		d.st.Settled = d.st.Approved
		return d.solveConflict()
	}
	return d.to(StepMerge, nil)
}
