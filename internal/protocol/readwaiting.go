package protocol

import "time"

// Why no worker takes a waiting job: the reason of a ReadWaitingJob, the first
// that applies.
const (
	WaitPaused       = "paused"
	WaitCostLimit    = "daily_cost_limit"
	WaitUserDisabled = "user_disabled"
	WaitNotGranted   = "not_granted"
	// WaitOpenItemsLimit: its repository is at a bound of its items in work, one
	// of the OpenItems codes, and no session of the item was started yet. It comes
	// before what the workers say.
	WaitOpenItemsLimit   = "open_items_limit"
	WaitNoWorker         = "no_worker"
	WaitNoWorkerSeen     = "no_worker_seen"
	WaitNoWorkerWithTags = "no_worker_with_tags"
	WaitNoFreeSlot       = "no_free_slot"
	WaitAccountsAtLimit  = "accounts_at_limit"
	WaitSlotLimit        = "slot_limit"
	WaitQueued           = "queued"
)

// Which bound of the items in work holds a job back that waits for
// WaitOpenItemsLimit: the open_items_bound of a ReadWaitingJob.
const (
	// OpenItemsPlaces: as many items as the limit take a place. One that only
	// waits for its merge takes none, unless the base is red.
	OpenItemsPlaces = "places"
	// OpenItemsAll: all items in work, those that wait for their merge included,
	// are twice the limit.
	OpenItemsAll = "all"
)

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
	// OpenItemsBound is one of the OpenItems codes, only with the Reason
	// WaitOpenItemsLimit. A dispatcher of an older release does not send it.
	OpenItemsBound string `json:"open_items_bound,omitempty"`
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
