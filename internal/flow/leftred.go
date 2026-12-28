package flow

import "fmt"

// leftRed is an approved head whose checks were red and that a fix session left
// as it was.
type leftRed struct {
	Commit string `json:"commit"`
	// Said is the summary of that session as data, empty without one.
	Said string `json:"said,omitempty"`
}

// fixed follows the head a fix session ended with; solving says that it solved a
// conflict. An approved head that a session for its red checks left where it was
// is not reviewed again: the merge is asked for, whose read says whether the
// checks are still red.
func (d *decider) fixed(r sessionResult, summary string, solving bool) Decision {
	if r.HeadCommit == "" {
		return d.handover(CodeResultUnusable, "the fix session named no head commit")
	}
	d.moveHead(r.HeadCommit)
	if d.changedNothing(r.HeadCommit) {
		return d.nothingFixed(summary)
	}
	if d.reviewsLeftRed || solving || d.st.Approved != r.HeadCommit {
		return d.review()
	}
	d.st.LeftRed = &leftRed{Commit: r.HeadCommit, Said: dataLine(summary, maxFixSummary)}
	return d.mergeApproved(r.HeadCommit)
}

// staysRed reports whether the head whose checks are red is one a fix session
// left as it was.
func (d *decider) staysRed() bool {
	return d.st.LeftRed != nil && d.st.LeftRed.Commit == d.st.Head
}

// stillRed hands over an item whose checks are red again after a fix session
// without a new commit, whatever the checks of the base are: another session
// would find the same.
func (d *decider) stillRed(o MergeOutcome) Decision {
	red := "their names are not known"
	if len(o.FailedChecks) > 0 {
		red = checkNames(o.FailedChecks)
	} else if text := dataLine(o.Error, maxFixSummary); text != "" {
		red = text // a merge train on a red base says it in words
	}
	said := "it gave no summary"
	if d.st.LeftRed.Said != "" {
		said = "it said: " + d.st.LeftRed.Said
	}
	return d.handover(CodeMergeRefused, fmt.Sprintf(
		"the merge was refused: %s: the checks of %s are still red after a fix session without a new commit: %s; "+
			"repair the branch or what the checks need before you give the item back; of that session %s",
		o.Reason, d.st.Head, red, said))
}
