package protocol

import "time"

// ReadPartitionUpdate is what the state says about an update of partition
// itself, the dispatcher first, that a person starts in the web app
// (docs/read.md, "Versions").
type ReadPartitionUpdate struct {
	// Offered says that one to the newest release can be started.
	Offered bool `json:"offered"`
	// Refused says why the web app starts none although there is a newer
	// release, and Command is what a person runs on server then. Only a reader
	// of everything gets both.
	Refused string `json:"refused,omitempty"`
	Command string `json:"command,omitempty"`
	// AutoRefused says why the dispatcher does not start one by itself
	// although update.auto asks for it, for a reader of everything.
	AutoRefused string `json:"auto_refused,omitempty"`
	// Last is the one that was started last, in the web app or by the
	// dispatcher itself, nil without one.
	Last *ReadPartitionUpdateRun `json:"last,omitempty"`
}

// UpdateFailed is the state of an update of partition that did not get
// through; the others it has are UpdateGoesOn and UpdateDone.
const UpdateFailed = "failed"

// ReadPartitionUpdateRun is one update of partition.
type ReadPartitionUpdateRun struct {
	// Version is the one to install, From the one the dispatcher had.
	Version string    `json:"version"`
	From    string    `json:"from"`
	By      string    `json:"by"`
	Since   time.Time `json:"since"`
	// State is UpdateGoesOn, UpdateDone or UpdateFailed.
	State string `json:"state"`
	// Ended is nil while it goes on.
	Ended *time.Time `json:"ended,omitempty"`
	// Reason is why it failed, for a reader of everything.
	Reason string `json:"reason,omitempty"`
}

// PathUpdatePartition is the write that starts the update of partition, a POST
// on the web listener only (docs/read.md).
const PathUpdatePartition = "/v1/update-partition"

// Why the start of an update of partition is refused, beside RefusedNoRight,
// RefusedNoRelease, RefusedReleaseWithdrawn and RefusedGitHubRead.
const (
	// RefusedUpdateOff: partition.yaml does not allow it.
	RefusedUpdateOff = "update_off"
	// RefusedUpdateUnsafe: this dispatcher cannot be exchanged safely.
	RefusedUpdateUnsafe = "update_unsafe"
	// RefusedNotNewest: another release is the newest one, or it is not newer
	// than the dispatcher.
	RefusedNotNewest = "not_newest"
	// RefusedNotSigned: the release has no signature.
	RefusedNotSigned = "not_signed"
	// RefusedUpdateRuns: an update goes on, also one by hand.
	RefusedUpdateRuns = "update_runs"
	// RefusedBackupRuns: a backup goes on.
	RefusedBackupRuns = "backup_runs"
	// RefusedRestartRuns: the dispatcher is asked to exchange itself.
	RefusedRestartRuns = "restart_runs"
	// RefusedNotStarted: the process of the update did not begin.
	RefusedNotStarted = "update_not_started"
)

// UpdatePartitionRequest asks to start the update to the version the browser
// showed. The dispatcher takes no other than the newest release.
type UpdatePartitionRequest struct {
	Version string `json:"version"`
}

// UpdatePartitionResponse is the answer of a start.
type UpdatePartitionResponse struct {
	Version       int    `json:"version"`
	WantedVersion string `json:"wanted_version"`
}

// DecodeUpdatePartition reads the body of a start.
func DecodeUpdatePartition(data []byte) (UpdatePartitionRequest, error) {
	return decodeWrite[UpdatePartitionRequest]("update-partition.schema.json", data)
}

// ValidateUpdatePartitionResponse checks the answer of a start.
func ValidateUpdatePartitionResponse(data []byte) error {
	_, err := check("update-partition-response.schema.json", data)
	return err
}
