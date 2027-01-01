package protocol

// Why the commits of a kept worktree are of no use any more.
const (
	// EndedMerged: its item is merged.
	EndedMerged = "merged"
	// EndedClosed: its item ended with its issue closed.
	EndedClosed = "closed"
)

// ReadKept is a kept worktree of a worker and the item of its session.
type ReadKept struct {
	Job   string `json:"job"`
	Lease string `json:"lease"`
	// Repo and Number name the item; both are absent when the dispatcher does
	// not know the lease or the reader may not see the item. Kind is that of
	// an item that is no issue, "task" or "release".
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Title  string `json:"title,omitempty"`
	// Ended is EndedMerged or EndedClosed, absent for every other item.
	Ended string `json:"ended,omitempty"`
	// Waiting is set while a removal a person asked for waits for the worker.
	Waiting bool `json:"waiting,omitempty"`
}
