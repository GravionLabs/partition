package flow

import (
	"fmt"
	"slices"
)

// maxAnnotation bounds, in characters, what of the message of GitHub goes into
// the reason of a handover.
const maxAnnotation = 500

// notStarted hands over an item with checks GitHub did not start, at once: no
// session can change that. Given back with the same head, the merge is asked for
// again and the approval still counts. The names of the checks and the message of
// GitHub are data.
func (d *decider) notStarted(checks []NotStartedCheck) Decision {
	var names []string
	message := ""
	for _, c := range checks {
		if !slices.Contains(names, c.Name) {
			names = append(names, c.Name)
		}
		if message == "" {
			message = dataLine(c.Message, maxAnnotation)
		}
	}
	said := "what GitHub said cannot be read"
	if message != "" {
		said = "GitHub said: " + message
	}
	d.st.Unstarted = d.st.Approved
	return d.handover(CodeChecksNotStarted, fmt.Sprintf(
		"GitHub did not start these checks of %s: %s; %s. Fix the cause, run the failed jobs again, then give the item back",
		d.st.Head, checkNames(names), said))
}

// unstartedGivenBack reports whether a person gives back an item whose checks
// GitHub did not start, with the head that was approved then.
func (d *decider) unstartedGivenBack() bool {
	return d.ev.Type == EventItemResumed && d.st.Unstarted != "" &&
		d.st.Unstarted == d.st.Approved && d.st.Unstarted == d.st.Head
}

// mergeApproved asks for the merge of a head approved before, with the pictures
// that approval named. The checks are read anew with it.
func (d *decider) mergeApproved(head string, looked []string) Decision {
	d.st.Approved, d.st.Looked, d.st.Checks = head, looked, ""
	return d.requestMerge()
}
