package flow

import "github.com/GravionLabs/partition/internal/protocol"

// What becomes of a version of a refine run when its task has ended.
const (
	// RefinedNothing says that there is no version to write.
	RefinedNothing = "nothing"
	// RefinedWait says that the version waits in the collecting issue for a
	// person.
	RefinedWait = "wait"
	// RefinedWrite writes the version into its issue, RefinedSplit its first
	// part, and creates the others.
	RefinedWrite = "write"
	RefinedSplit = "split"
	// RefinedLeft says that the issue is not written, for the reason that comes
	// with it.
	RefinedLeft = "left"
)

// RefinedVersion is a version of a refine run, the settings of its repository
// and its issue as it is now.
type RefinedVersion struct {
	// Verdict is that of the result, empty when the task gave none.
	Verdict string
	// Questions is the number of open questions, Parts that of the split.
	Questions, Parts int
	// Write and Split are the settings of the repository.
	Write, Split bool
	// Shown says that a collecting issue shows the version and that it waits
	// there for its release.
	Shown bool
	// Started says that a write before this one reached the title and text. It
	// is finished whatever became of the settings, and Changed then compares
	// with the text that was written.
	Started bool

	// Gone to Changed are about the issue: whether it was deleted or moved, is
	// closed, was accepted or taken into work, and has another title or text
	// than the one the version was made from.
	Gone, Closed, Accepted, InWork, Changed bool
}

// DecideRefined says what becomes of a version without a person (ADR 0025), and
// for RefinedLeft why.
func DecideRefined(v RefinedVersion) (what, reason string) {
	switch {
	case v.Verdict == "" || v.Verdict == protocol.RefinementClosed:
		return RefinedNothing, ""
	case v.Started:
		return decideStarted(v)
	case v.Shown, v.Questions > 0, !v.Write, v.Parts > 0 && !v.Split, v.Parts > protocol.MaxRefinementParts:
		return RefinedWait, ""
	case v.Gone:
		return RefinedLeft, "the issue is gone"
	case v.Closed:
		return RefinedLeft, "it is closed"
	case v.Accepted:
		return RefinedLeft, "it is accepted"
	case v.InWork:
		return RefinedLeft, "it is in work"
	case v.Changed:
		return RefinedLeft, "its title or text is not the one its version was made from"
	case v.Parts > 0:
		return RefinedSplit, ""
	}
	return RefinedWrite, ""
}

// decideStarted says whether a write that stopped can be finished.
func decideStarted(v RefinedVersion) (what, reason string) {
	switch {
	case v.Gone:
		return RefinedLeft, "the issue is gone"
	case v.Closed:
		return RefinedLeft, "it is closed"
	case v.Changed:
		return RefinedLeft, "its title or text was changed after it was written"
	case v.Parts > 0:
		return RefinedSplit, ""
	}
	return RefinedWrite, ""
}
