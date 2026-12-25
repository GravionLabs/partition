// Which commands of a person apply to a release. The dispatcher refuses the
// others by these rules, and the read side names those that apply.

package flow

import "slices"

// The commands of partition release that bring a release on.
const (
	CommandApprove  = "approve"
	CommandContinue = "continue"
	CommandStop     = "stop"
)

// ReleaseApproves reports whether a release waits for the approval of its
// candidate: in approval, and in asking when the faults are what it asks about.
func ReleaseApproves(step string, st ReleaseState) bool {
	return st.Candidate != nil && (step == StepApproval || step == StepAsking && st.Asks == AsksFaults)
}

// ReleaseContinues reports whether a release goes on by release continue: it
// asks a person, and not about its release run.
func ReleaseContinues(step string, st ReleaseState) bool {
	return step == StepAsking && st.Asks != AsksRun
}

// ReleaseStopRefused says why a running release cannot be stopped: it merges,
// or it is merged and its release run has not failed. It is empty when a stop
// is taken.
func ReleaseStopRefused(step string, st ReleaseState) string {
	switch {
	case step == StepMerging:
		return "is merging: a merge that was asked for cannot be taken back"
	case step == StepReleasing && st.Merge != "":
		return "is merged and its release run is followed: only a failed run is given up"
	}
	return ""
}

// ReleaseCommands are the names of the commands that apply to a release now,
// none for an ended one.
func ReleaseCommands(step string, st ReleaseState) []string {
	if slices.Contains(ReleaseEndSteps(), step) {
		return nil
	}
	var commands []string
	if ReleaseApproves(step, st) {
		commands = append(commands, CommandApprove)
	}
	if ReleaseContinues(step, st) {
		commands = append(commands, CommandContinue)
	}
	if ReleaseStopRefused(step, st) == "" {
		commands = append(commands, CommandStop)
	}
	return commands
}
