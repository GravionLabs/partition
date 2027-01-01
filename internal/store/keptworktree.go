package store

// KeptWorktree is a kept worktree of a worker and the item of its lease.
type KeptWorktree struct {
	KeptLease
	// Item is nil when no lease of a worker of the same user is this one, or
	// the reader may not see its item.
	Item  *ItemRef
	Title string
	// Ended is protocol.EndedMerged, protocol.EndedClosed or empty.
	Ended string
	// Waiting is set while a removal of it waits for the worker.
	Waiting bool
}
