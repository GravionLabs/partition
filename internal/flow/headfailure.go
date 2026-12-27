package flow

import (
	"slices"
	"strings"
)

// maxCheckName bounds, in characters, a check name in the findings of a fix.
const maxCheckName = 200

// DefaultV17 is the flow "default" v17. It decides like v16, except that a red
// head waits for a red base only when the base explains its failure: with a
// failed check on the head that is not failed on the base, a fix session starts
// at once and is told the names of those checks. Checks are told apart by
// their name alone; a check that sums up others is one like any other, and the
// budget bounds the fixes it asks for.
type DefaultV17 struct{ DefaultV16 }

// Version implements Flow.
func (DefaultV17) Version() int { return 17 }

// Decide implements Flow.
func (f DefaultV17) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// checksFailed follows a merge refused because a check of the head failed.
func (d *decider) checksFailed(o MergeOutcome) Decision {
	d.st.Checks = "failure"
	if d.version >= 18 && len(o.NotStarted) > 0 {
		return d.notStarted(o.NotStarted)
	}
	waiting := !d.st.BaseDeadline.IsZero()
	own := d.headOnly(o)
	named := ""
	if len(own) > 0 {
		named = ": " + checkNames(own)
	}
	red := d.version >= 4 && (o.BaseChecks == "failure" || (waiting && o.BaseChecks == ""))
	switch {
	case d.version < 4 && o.BaseChecks == "failure":
		return d.handover(CodeBaseRed, d.redBase())
	case red && len(own) > 0 && o.BaseChecks == "failure":
		return d.fix("- the checks of " + d.st.Head + " ended failure; these failed and are not failed on " + d.policy.Base + named +
			". The checks of " + d.policy.Base + " are red too: what fails there as well is not yours to fix\n")
	case red:
		// A base whose checks run again is not green yet, and nothing tells its
		// failures from those of the head. Without a wait an unknown base is
		// none to wait for: it may have no checks at all.
		return d.waitForBase(o)
	case waiting:
		return d.fix("- the checks of " + d.st.Head + " ended failure" + named + ". Those of " + d.policy.Base +
			" were red too and are green now: when the failure came from there, merge " + d.policy.Base + " into " + d.st.Branch + "\n")
	}
	return d.fix("- the checks of " + d.st.Head + " ended failure" + named + "\n")
}

// headOnly returns the checks that failed on the head and not on the base, from
// v17 on. It is empty when that cannot be told: the names of the head could not
// be read, or the base is red and those of the base could not.
func (d *decider) headOnly(o MergeOutcome) []string {
	if d.version < 17 || (o.BaseChecks == "failure" && len(o.BaseFailedChecks) == 0) {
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
