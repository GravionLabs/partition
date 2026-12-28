package flow

const (
	// EventPathsAllowed was appended until 2026-12-27, when an admin allowed an
	// issue every protected path (ADR 0009). Nothing writes it any more; the
	// flow still decides on it, so that a log with one replays.
	EventPathsAllowed = "item.paths_allowed"
	// EventPathsDisallowed took that back.
	EventPathsDisallowed = "item.paths_disallowed"
)

// pathsAllowed asks again for the merge a protected path kept from happening.
// The dispatcher then judges the gates and the permission anew.
func (d *decider) pathsAllowed() Decision {
	if d.ev.Source != SourceDispatcher || d.st.Withdrawn || d.st.Running ||
		d.st.Protected == "" || d.st.Protected != d.st.Approved || d.st.Protected != d.st.Head {
		return d.stay()
	}
	d.st.Protected = ""
	d.leaveMerge()
	dec := d.requestMerge()
	if dec.Step != StepHandover {
		dec.Actions = append(dec.Actions, Action{Kind: ActionResume})
	}
	return dec
}
