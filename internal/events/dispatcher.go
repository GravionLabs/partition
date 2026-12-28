package events

// Types of the events the reactions of the dispatcher write and its API reads
// too. Those only the reactions use are declared beside them.
const (
	// TrackerWrite asks for a write to the tracker, a handover, a mirror
	// or a close, done after the commit.
	TrackerWrite = "tracker.write"
	// TrackerWriteDone and TrackerWriteFailed are its outcomes. A
	// failed write is tried again after the next event of the item.
	TrackerWriteDone   = "tracker.write_done"
	TrackerWriteFailed = "tracker.write_failed"
	// MergeWaits records that a merge that was asked for waits for that
	// of another item; the request stays open.
	MergeWaits = "item.merge_waits"
	// ProposalWritten records the issue of an entry of a report.
	ProposalWritten = "proposal.written"
	// ProposalState records that a proposal was seen open or closed.
	ProposalState = "proposal.state"
	// SyncStopped says that a person has to look at a release pull
	// request: the conflict budget is used, the pull request of a session is not
	// merged, or one of v1 of the flow does not contain both heads. The owner is
	// notified of it.
	SyncStopped = "release.sync_stopped"
	// DependencyAlertsRead records that the alerts of a repository are
	// about to be read. It is of no item.
	DependencyAlertsRead = "dependency.alerts_read"
	// DependencyAlertsReported records the alerts an issue names. It is
	// of no item.
	DependencyAlertsReported = "dependency.alerts_reported"
	// FlakyReported records that a case of a flaky check needs no write any
	// more. It is of no item.
	FlakyReported = "check.flaky_reported"
)
