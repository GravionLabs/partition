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
	// DependencyReported records what became of the news of a dependency
	// update. It is of no item.
	DependencyReported = "dependency.reported"
	// DependencyAlertsRead records that the alerts of a repository are
	// about to be read. It is of no item.
	DependencyAlertsRead = "dependency.alerts_read"
	// DependencyAlertsReported records the alerts an issue names. It is
	// of no item.
	DependencyAlertsReported = "dependency.alerts_reported"
	// CodeScanningRead records that the code scanning alerts of a
	// repository are about to be read. It is of no item.
	CodeScanningRead = "code_scanning.read"
	// CodeScanningDue records the alerts whose issue is about to be
	// written. It is of no item.
	CodeScanningDue = "code_scanning.due"
	// CodeScanningReported records the alerts an issue counts. It is of
	// no item.
	CodeScanningReported = "code_scanning.reported"
	// SecretScanningRead records that the secret scanning alerts of a
	// repository are about to be read. It is of no item.
	SecretScanningRead = "secret_scanning.read"
	// SecretScanningOpen records the open alerts of a repository after
	// they changed, and how many of them were not open before. It is of no
	// item.
	SecretScanningOpen = "secret_scanning.open"
	// FlakyReported records that a case of a flaky check needs no write any
	// more. It is of no item.
	FlakyReported = "check.flaky_reported"
)
