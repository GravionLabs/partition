package protocol

import "time"

// ReadWaitingJob is a job no worker has taken.
type ReadWaitingJob struct {
	Job    string    `json:"job"`
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	User   string    `json:"user"`
	Role   string    `json:"role"`
	Since  time.Time `json:"since"`
	// Needs are the tags a worker must have; Reason is one of the Wait codes.
	// A dispatcher of an older release sends neither.
	Needs  []string `json:"needs"`
	Reason string   `json:"reason,omitempty"`
	// Place is the turn of the job among those of its user a worker can take
	// once a slot is free, from 1; a job that waits for another reason has none.
	Place int `json:"place,omitempty"`
	// Overlaps names the item in work, or at an earlier place, whose overlap
	// put a later job before this one, owner/repo#n.
	Overlaps string `json:"overlaps,omitempty"`
	// RepairsRedBase says that the item of the job repairs a red base of its
	// repository, which puts it ahead of the other work.
	RepairsRedBase bool `json:"repairs_red_base,omitempty"`
}
