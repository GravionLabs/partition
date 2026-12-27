// What the state says of a repository and of the store beside its items: a red
// base, secret scanning alerts and the last backup.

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

// ReadSecretAlerts is how many secret scanning alerts of a repository are
// open. It says nothing of any of them.
type ReadSecretAlerts struct {
	Repo string `json:"repo"`
	Open int    `json:"open"`
}

// ReadBackup is the last good backup of the store.
type ReadBackup struct {
	// At is when it ended; absent when none is recorded.
	At *time.Time `json:"at,omitempty"`
	// TooOld says that it is older than warn_after of the setting backup; false without that
	// key and without a backup.
	TooOld bool `json:"too_old"`
}
