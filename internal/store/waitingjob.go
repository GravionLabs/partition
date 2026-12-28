package store

import "time"

// WaitingJob is a job no worker has taken.
type WaitingJob struct {
	JobID int64
	Item  ItemRef
	User  string
	Role  string
	Since time.Time
	Needs []string
	// Reason is one of the protocol.Wait codes.
	Reason string
	// OpenItemsBound is the protocol.OpenItems code of the bound that holds back
	// a job with the reason protocol.WaitOpenItemsLimit; empty for another one.
	OpenItemsBound string
	// Place is the turn of the job among those of its user a worker can take
	// once a slot is free, from 1; zero for a job that waits for another reason.
	Place int
	// Overlaps is the item in work, or at an earlier place, whose overlap put a
	// later job before this one; nil when none did or the reader may not see it.
	Overlaps *ItemRef
	// RepairsRedBase says that the item of the job repairs a red base, which
	// puts it ahead.
	RepairsRedBase bool
	// takeable says that a worker can take the job once it has a free slot.
	takeable bool
}
