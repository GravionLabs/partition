package flow

// What becomes of a refine run whose tasks have all ended.
const (
	// RunCollect writes a collecting issue for the issues that wait for a
	// person.
	RunCollect = "collect"
	// RunOpen leaves the run as it is.
	RunOpen = "open"
	// RunOver ends the run.
	RunOver = "over"
)

// RunIssue is an issue of a refine run as DecideRun sees it.
type RunIssue struct {
	// Version is the latest version of the issue, without a verdict when it has
	// none. Of the state of the issue only Started, Gone and Closed count here.
	Version RefinedVersion
	// Settled says that the issue was written, released or left out.
	Settled bool
	// Listed says that the collecting issue lists the issue. Before there is
	// one it says nothing.
	Listed bool
}

// Waits says that the issue waits for a person: its version has an open
// question, or none and may not be written without one (DecideRefined).
func (i RunIssue) Waits() bool {
	if i.Settled || i.Version.Gone || i.Version.Closed {
		return false
	}
	what, _ := DecideRefined(i.Version)
	return what == RefinedWait
}

// unfinished says that the dispatcher still has to write the issue, or to
// record why it does not.
func (i RunIssue) unfinished() bool {
	if i.Settled {
		return false
	}
	what, _ := DecideRefined(i.Version)
	return what == RefinedWrite || what == RefinedSplit || what == RefinedLeft
}

// DecideRun says what becomes of a run. collecting says that it has its
// collecting issue, comments that an answer or a release line recorded there is
// not dealt with yet.
func DecideRun(collecting bool, issues []RunIssue, comments bool) string {
	unfinished := false
	for _, i := range issues {
		switch {
		case !collecting && i.Waits():
			return RunCollect
		case collecting && i.Listed && i.Waits():
			return RunOpen
		}
		unfinished = unfinished || i.unfinished()
	}
	if unfinished || collecting && comments {
		return RunOpen
	}
	return RunOver
}
