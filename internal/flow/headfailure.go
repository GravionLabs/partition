package flow

import (
	"slices"
	"strings"
)

// maxCheckName bounds, in characters, a check name in the findings of a fix.
const maxCheckName = 200

// checksFailed follows a merge refused because a check of the head failed. A red
// head waits for a red base only when the base explains its failure: with a
// failed check on the head that is not failed on the base, a fix session starts
// at once and is told the names of those checks. Checks are told apart by
// their name alone; a check that sums up others is one like any other, and the
// budget bounds the fixes it asks for. A head a fix session left as it was gets no
// other one (leftred.go).
func (d *decider) checksFailed(o MergeOutcome) Decision {
	d.st.Checks = "failure"
	if len(o.NotStarted) > 0 {
		return d.notStarted(o.NotStarted)
	}
	if d.staysRed() {
		return d.stillRed(o)
	}
	waiting := !d.st.BaseDeadline.IsZero()
	own := d.headOnly(o)
	named := ""
	if len(own) > 0 {
		named = ": " + checkNames(own)
	}
	red := o.BaseChecks == "failure" || (waiting && o.BaseChecks == "")
	switch {
	// A merge train names no check on a red base, so this is a direct merge.
	case red && len(own) > 0 && o.BaseChecks == "failure":
		return d.fix("- the checks of " + d.st.Head + " ended failure; these failed and are not failed on " + d.policy.Base + named +
			". The checks of " + d.policy.Base + " are red too: what fails there as well is not yours to fix\n")
	case red:
		// A base whose checks run again is not green yet, and nothing tells its
		// failures from those of the head. Without a wait an unknown base is
		// none to wait for: it may have no checks at all.
		return d.waitForBase(o)
	case waiting:
		return d.fix("- " + d.redChecks(o, named) + ". Those of " + d.policy.Base +
			" were red too and are green now: when the failure came from there, merge " + d.policy.Base + " into " + d.st.Branch + "\n")
	}
	return d.fix("- " + d.redChecks(o, named) + "\n")
}

// headOnly returns the checks that failed on the head and not on the base. It is
// empty when that cannot be told: the names of the head could not be read, or
// the base is red and those of the base could not.
func (d *decider) headOnly(o MergeOutcome) []string {
	if o.BaseChecks == "failure" && len(o.BaseFailedChecks) == 0 {
		return nil
	}
	var own []string
	for _, name := range o.FailedChecks {
		if !slices.Contains(o.BaseFailedChecks, name) {
			own = append(own, name)
		}
	}
	return own
}

// checkNames writes the names of checks as data: a repository chooses them.
func checkNames(names []string) string {
	written := make([]string, len(names))
	for i, name := range names {
		written[i] = dataLine(name, maxCheckName)
	}
	return strings.Join(written, ", ")
}
