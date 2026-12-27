// What the state says of a repository and of the store beside its items: a red
// base, an untold release, secret scanning alerts, a repository that cannot be read, a breakdown
// label that starts nothing and the last backup.

package protocol

import "time"

// ReadRedBase is the base branch of a repository that is red.
type ReadRedBase struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Commit is the head of the base when it was seen red.
	Commit string    `json:"commit"`
	Since  time.Time `json:"since"`
	// URL is that of the first failed check, absent when it has none.
	URL string `json:"url,omitempty"`
}

// ReadUntoldRelease is an open release pull request that needs a person, on
// which the comment that says so cannot be written.
type ReadUntoldRelease struct {
	Repo string `json:"repo"`
	Pull int    `json:"pull"`
	// Text is what the comment would have said.
	Text string `json:"text"`
	// Code says why it is not written, forbidden or not_found; Reason is the
	// fixed sentence of the code.
	Code   string `json:"code"`
	Reason string `json:"reason"`
	// Since is when partition stopped to try.
	Since time.Time `json:"since"`
}

// ReadSecretAlerts is how many secret scanning alerts of a repository are
// open. It says nothing of any of them.
type ReadSecretAlerts struct {
	Repo string `json:"repo"`
	Open int    `json:"open"`
}

// ReadUnreadableRepo is a repository whose last read by the reader of GitHub
// failed.
type ReadUnreadableRepo struct {
	Repo string `json:"repo"`
	Code string `json:"code"`
	// Reason is the fixed sentence of the code.
	Reason string `json:"reason"`
	// Branch is the missing base branch, only of base_branch_missing.
	Branch string `json:"branch,omitempty"`
	// Since is the first failure in a row.
	Since time.Time `json:"since"`
}

// ReadRefusedBreakdown is an issue whose breakdown label starts nothing.
type ReadRefusedBreakdown struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Reason string `json:"reason"`
}

// ReadBackup is the last good backup of the store.
type ReadBackup struct {
	// At is when it ended; absent when none is recorded.
	At *time.Time `json:"at,omitempty"`
	// TooOld says that it is older than warn_after of the setting backup; false without that
	// key and without a backup.
	TooOld bool `json:"too_old"`
}
