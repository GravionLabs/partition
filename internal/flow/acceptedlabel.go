// Whether a setting of the accepted label accepts an issue.

package flow

import "time"

// What an issue is that has the accepted label, LabelSetting.Kind; empty is an
// issue that can be accepted.
const (
	LabeledPull = "pull"
	// LabeledCollecting is the collecting issue of an open refine run. The
	// dispatcher writes its text, so a change of that counts for nothing.
	LabeledCollecting = "collecting"
	// LabeledOver is the collecting issue of a run that ended or was discarded,
	// LabeledNoRun one of no known run.
	LabeledOver  = "collecting_over"
	LabeledNoRun = "collecting_no_run"
)

// Why a setting of the accepted label accepts nothing.
const (
	WhyPull = "pull_request"
	// WhyRunOver: the run of the collecting issue ended or was discarded.
	WhyRunOver = "run_over"
	// WhyCollecting: it is a collecting issue of no known run.
	WhyCollecting = "collecting_issue"
	// WhyUnknownSetting: GitHub names no event that set the label.
	WhyUnknownSetting = "unknown_setting"
	// WhySetBefore: it was set before the repository had this accepted label.
	WhySetBefore = "set_before"
	// WhyNotPerson: an app or a bot set it.
	WhyNotPerson = "not_a_person"
	WhyNoAccess  = "no_write_access"
	// WhyTextChanged: the title or the text was changed at the time of the
	// label or later.
	WhyTextChanged = "text_changed"
)

// LabelSetting is one setting of the accepted label.
type LabelSetting struct {
	Kind string
	// At is when the label was set, zero when GitHub names no event of it.
	At time.Time
	// Since is when the accepted label was switched on or got its name, the
	// later of both, zero when that is not known.
	Since time.Time
	// Person says that a person set it, and no app or bot; WriteAccess that
	// they may write to the repository.
	Person, WriteAccess bool
	// EditedAt is the last edit of the text and RenamedAt the last change of
	// the title, zero for never.
	EditedAt, RenamedAt time.Time
}

// JudgeLabel says why the setting accepts nothing; empty when it accepts, or
// releases the issues of a collecting issue. GitHub
// gives times in whole seconds, so a change in the second of the label may have
// come after it, and so may the switch.
func JudgeLabel(s LabelSetting) string {
	switch {
	case s.Kind == LabeledPull:
		return WhyPull
	case s.Kind == LabeledOver:
		return WhyRunOver
	case s.Kind == LabeledNoRun:
		return WhyCollecting
	case s.At.IsZero():
		return WhyUnknownSetting
	case !s.At.After(s.Since):
		return WhySetBefore
	case !s.Person:
		return WhyNotPerson
	case !s.WriteAccess:
		return WhyNoAccess
	case s.Kind == LabeledCollecting:
		return ""
	case !s.EditedAt.Before(s.At) || !s.RenamedAt.Before(s.At):
		return WhyTextChanged
	}
	return ""
}
