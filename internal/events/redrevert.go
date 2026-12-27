package events

import "errors"

// The revert of a merge that turned the base red (docs/flow.md#a-merge-that-is-taken-back).
// All are events of the dispatcher and of no item, at most one of each per red
// phase, so they wake no flow.
const (
	// RedRevertOpened records the pull request of the revert.
	RedRevertOpened = "red_revert.opened"
	// RedRevertMerged says that the dispatcher or GitHub merged it.
	RedRevertMerged = "red_revert.merged"
	// RedRevertDone says that the issue is open again and handed over.
	RedRevertDone = "red_revert.done"
	// RedRevertAsked says that a person has to go on.
	RedRevertAsked = "red_revert.asked"
)

// RedRevert is the payload of the four events.
type RedRevert struct {
	Repo string `json:"repo"`
	// Phase is the key of the base.red event of the red phase.
	Phase string `json:"phase"`
	// Pull and Item are the merge that is the cause and Commit its commit.
	Pull   int    `json:"pull,omitempty"`
	Item   int    `json:"item,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Check is the failed check that proves the cause.
	Check FailedCheck `json:"check,omitzero"`
	// Revert is the pull request that takes it back, Head its head when it was
	// opened and MergeCommit the commit of its merge.
	Revert      int    `json:"revert_pull,omitempty"`
	URL         string `json:"url,omitempty"`
	Head        string `json:"head,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
	// Number is the issue or pull request a message about the event links, and
	// Reason why a person is asked.
	Number int    `json:"number,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// RedRevertKey is the key of one of the four events: one per red phase.
func RedRevertKey(phase, typ string) string { return phase + "/" + typ }

// CommitChecks is what the checks of a commit of the base show.
type CommitChecks struct {
	// Conclusion is ConclusionSuccess or ConclusionFailure, empty while no
	// finished run shows either.
	Conclusion string
	Failed     []FailedCheck
	// Passed are the names of the checks that passed.
	Passed []string
}

// RevertSource is what the dispatcher reads of a merged pull request before it
// takes it back.
type RevertSource struct {
	Merged bool
	Commit string
	// IsRevert says that the pull request is itself a revert.
	IsRevert bool
	// Files are the paths it touches, Gone those of them it takes away. Why
	// says why no whole list can be had.
	Files, Gone []string
	Why         string
}

// ErrRevertImpossible says that GitHub refused the revert or its merge, as for
// a conflict: a person has to go on, and another try would be refused too.
var ErrRevertImpossible = errors.New("GitHub refuses the revert")
