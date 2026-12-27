package protocol

// The preconditions for fenced sessions a worker reports about its machine
// (ADR 0015, docs/worker.md).
const (
	// PreconditionLogin: the login of gh is no owner or admin of the
	// repositories the worker works on.
	PreconditionLogin = "login_not_admin"
	// PreconditionReadyMark: a ready mark of that login does not count.
	PreconditionReadyMark = "ready_mark_not_counted"
	// PreconditionDispatcher: the user of the sessions cannot read the database
	// address, partition.yaml or the keys of the dispatcher, and cannot write
	// its binary.
	PreconditionDispatcher = "dispatcher_out_of_reach"
)

// Whether a precondition holds.
const (
	HoldsYes     = "yes"
	HoldsNo      = "no"
	HoldsUnknown = "unknown"
)

// MaxPreconditionReason bounds the characters of a reason.
const MaxPreconditionReason = 300

// Precondition is the result of one check. The reason names no token and no
// path of a key.
type Precondition struct {
	Check  string `json:"check"`
	Result string `json:"result"`
	Reason string `json:"reason"`
}
