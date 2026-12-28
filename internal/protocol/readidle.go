// What the state says of an idle instance.

package protocol

import "time"

// The reasons an item holds up released issues of an idle instance.
const (
	HolderHandedOver  = "handed_over"
	HolderNotReleased = "not_released"
	HolderMergedOpen  = "merged_open"
)

// ReadIdle is the idle time of the instance that has not ended.
type ReadIdle struct {
	Since time.Time `json:"since"`
	// Holders are the items that hold up released issues, those that hold up
	// the most first.
	Holders []ReadIdleHolder `json:"holders"`
}

// ReadIdleHolder is an item that waits for a person, or a blocker.
type ReadIdleHolder struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	// Title is empty when the dispatcher does not know it.
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
	// Holds is the number of released issues it holds up, over any number of
	// steps; 0 for a handed-over item nothing else waits for.
	Holds int `json:"holds"`
}
