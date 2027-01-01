package protocol

import "time"

// ReadVersions is what the state says about versions and updates
// (docs/read.md, "Versions").
type ReadVersions struct {
	// DispatcherVersion is empty when the dispatcher names none.
	DispatcherVersion string `json:"dispatcher_version,omitempty"`
	// NewestRelease is nil until the dispatcher asked for it, and for one that
	// is no release itself.
	NewestRelease *ReadNewestRelease `json:"newest_release,omitempty"`
	// Update is nil before the first update of the instance.
	Update *ReadUpdate `json:"update,omitempty"`
	// WorkersUpdate is nil when the dispatcher names no version. A dispatcher
	// of an older release sends none.
	WorkersUpdate *ReadWorkersUpdate `json:"workers_update,omitempty"`
	// PartitionUpdate is nil without the web app, and from a dispatcher of an
	// older release.
	PartitionUpdate *ReadPartitionUpdate `json:"partition_update,omitempty"`
}

// ReadNewestRelease is the newest release of partition.
type ReadNewestRelease struct {
	// Version is that of the last read that succeeded, empty without one.
	Version string `json:"version,omitempty"`
	// Newer says that it is newer than the dispatcher.
	Newer bool `json:"newer"`
	// Unread says that the last read failed.
	Unread bool `json:"unread"`
	// ReadAt is when it was last asked for.
	ReadAt time.Time `json:"read_at"`
}

// Where an update stands.
const (
	// UpdateGoesOn: a worker that follows still lacks the version.
	UpdateGoesOn = "goes_on"
	// UpdateStopped: no further worker is asked until it is started again.
	UpdateStopped = "stopped"
	// UpdateDone: every worker that follows has the version.
	UpdateDone = "done"
	// UpdateHeld: the dispatcher has another version, so it asks nobody.
	UpdateHeld = "held"
)

// ReadUpdate is the update of the instance a person asked for last
// (docs/updating.md).
type ReadUpdate struct {
	// Version is the wanted version.
	Version string    `json:"version"`
	By      string    `json:"by"`
	Since   time.Time `json:"since"`
	// State is one of the Update codes.
	State string `json:"state"`
	// Stopped says that no further worker is asked until a person starts the
	// update again.
	Stopped bool `json:"stopped"`
	// Turn is the worker that is asked now, or the one the update stopped at,
	// and Reason why it stopped; both only when the reader may see that worker.
	Turn   *ReadWorkerRef `json:"turn,omitempty"`
	Reason string         `json:"reason,omitempty"`
	// Lacking are the reader's workers without the version.
	Lacking []ReadLacking `json:"lacking"`
	// Before is the update before this one, when that one stopped.
	Before *ReadStoppedUpdate `json:"before,omitempty"`
}

// ReadStoppedUpdate is an update that stopped and was followed by another one.
// Turn and Reason are as in ReadUpdate.
type ReadStoppedUpdate struct {
	Version string         `json:"version"`
	By      string         `json:"by"`
	Since   time.Time      `json:"since"`
	Turn    *ReadWorkerRef `json:"turn,omitempty"`
	Reason  string         `json:"reason,omitempty"`
}

// ReadLacking is a worker without the wanted version, and why.
type ReadLacking struct {
	User   string `json:"user"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ReadWorkersUpdate is what an update of the workers to the version of the
// dispatcher would do.
type ReadWorkersUpdate struct {
	// Offered says that one can be started: a worker of the reader that follows
	// lacks the version, and no update to it goes on.
	Offered bool `json:"offered"`
	// Refused says why none can be started, whoever asks.
	Refused string `json:"refused,omitempty"`
	// Lacking are the reader's workers without the version of the dispatcher.
	Lacking []ReadBehind `json:"lacking"`
}

// ReadBehind is a worker without the version of the dispatcher, and why.
type ReadBehind struct {
	ReadLacking
	// Asked says that an update asks it for the version.
	Asked bool `json:"asked"`
}

// PathCheckUpdate is the write that has the newest release read at once, a POST
// on the web listener only (docs/read.md). Its body is an empty object.
const PathCheckUpdate = "/v1/check-update"

// CheckUpdateRequest asks to read the newest release.
type CheckUpdateRequest struct{}

// CheckUpdateResponse is the answer of a check: what the read found, which may
// be one of less than a minute ago.
type CheckUpdateResponse struct {
	Version       int               `json:"version"`
	NewestRelease ReadNewestRelease `json:"newest_release"`
}

// DecodeCheckUpdate reads the body of a check. Anything in it is refused.
func DecodeCheckUpdate(data []byte) (CheckUpdateRequest, error) {
	return decodeWrite[CheckUpdateRequest]("check-update.schema.json", data)
}

// ValidateCheckUpdateResponse checks the answer of a check.
func ValidateCheckUpdateResponse(data []byte) error {
	_, err := check("check-update-response.schema.json", data)
	return err
}

// PathUpdateWorkers is the write that starts the update of the workers, a POST
// on the web listener only (docs/read.md). Its body is an empty object: the
// version is that of the dispatcher.
const PathUpdateWorkers = "/v1/update-workers"

// Why a start is refused, beside RefusedNoRight and RefusedGitHubRead.
const (
	// RefusedNoRelease: the dispatcher is no release.
	RefusedNoRelease = "no_release"
	// RefusedReleaseWithdrawn: the release of the dispatcher is withdrawn.
	RefusedReleaseWithdrawn = "release_withdrawn"
)

// UpdateWorkersRequest asks to start the update of the workers.
type UpdateWorkersRequest struct{}

// UpdateWorkersResponse is the answer of a start. Changed is false when that
// update goes on already.
type UpdateWorkersResponse struct {
	Version       int    `json:"version"`
	WantedVersion string `json:"wanted_version"`
	Changed       bool   `json:"changed"`
}

// DecodeUpdateWorkers reads the body of a start. A version or anything else in
// it is refused.
func DecodeUpdateWorkers(data []byte) (UpdateWorkersRequest, error) {
	return decodeWrite[UpdateWorkersRequest]("update-workers.schema.json", data)
}

// ValidateUpdateWorkersResponse checks the answer of a start.
func ValidateUpdateWorkersResponse(data []byte) error {
	_, err := check("update-workers-response.schema.json", data)
	return err
}
