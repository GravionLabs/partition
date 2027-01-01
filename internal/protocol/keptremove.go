// The removal of kept worktrees by a worker (docs/worker.md#kept-branches).

package protocol

// KeptOrders are the kept worktrees the answers of register, pull and
// heartbeat name to a worker.
type KeptOrders struct {
	// RemoveKept are those a person asked to remove.
	RemoveKept []KeptLease `json:"remove_kept,omitempty"`
	// SafeKept are those whose item is merged or ended with its issue closed.
	// The worker removes them by itself once they are old enough.
	SafeKept []KeptLease `json:"safe_kept,omitempty"`
}

// PathKeptRemoved is where a worker says what became of the removals.
const PathKeptRemoved = "/v1/kept-removed"

// The outcomes of a removal.
const (
	KeptOutcomeRemoved = "removed"
	KeptOutcomeRefused = "refused"
)

// KeptResult is what became of the removal of one kept worktree.
type KeptResult struct {
	KeptLease
	Outcome string `json:"outcome"`
	// Reason is a fixed sentence about a refusal, or about what stayed of a
	// removal: it names no path.
	Reason string `json:"reason,omitempty"`
}

// KeptRemovedRequest reports removals of kept worktrees.
type KeptRemovedRequest struct {
	Header
	Results []KeptResult `json:"results"`
}

// KeptRemovedResponse answers a KeptRemovedRequest.
type KeptRemovedResponse struct {
	Header
	Status LeaseStatus `json:"status"`
}

func (*KeptRemovedRequest) definition() string {
	return "kept-removed.schema.json#/$defs/request"
}

func (*KeptRemovedResponse) definition() string {
	return "kept-removed.schema.json#/$defs/response"
}

// PathKeptRemove is the write of an admin that removes kept worktrees, a POST
// on the web listener.
const PathKeptRemove = "/v1/kept-remove"

// RefusedNoKept: the worker keeps no worktree that the request names.
const RefusedNoKept = "no_kept"

// KeptRemove asks a worker to remove one kept worktree, named by Job and
// Lease, or with AllSafe every one that is safe to remove.
type KeptRemove struct {
	User    string `json:"user"`
	Worker  string `json:"worker"`
	Job     string `json:"job,omitempty"`
	Lease   string `json:"lease,omitempty"`
	AllSafe bool   `json:"all_safe,omitempty"`
}

// KeptRemoveResponse answers a KeptRemove. Asked is how many removals now wait
// for the worker because of it.
type KeptRemoveResponse struct {
	Version int    `json:"version"`
	User    string `json:"user"`
	Worker  string `json:"worker"`
	Asked   int    `json:"asked"`
}

// DecodeKeptRemove reads the body of a removal.
func DecodeKeptRemove(data []byte) (KeptRemove, error) {
	return decodeWrite[KeptRemove]("kept-remove.schema.json", data)
}
