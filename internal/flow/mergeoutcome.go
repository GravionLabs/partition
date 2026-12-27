package flow

// MergeOutcome is the payload of the outcomes of a merge action.
type MergeOutcome struct {
	// Request is the position of the event whose decision asked for the
	// merge.
	Request int64 `json:"request"`
	Pull    int   `json:"pull"`
	// Head is the head of the pull request the read found.
	Head string `json:"head,omitempty"`
	// Commit is the commit the merge made, when it was this dispatcher's.
	Commit string `json:"commit,omitempty"`
	// Reason is one of the Refused reasons.
	Reason string `json:"reason,omitempty"`
	// BaseChecks is the conclusion of the checks of the base: success,
	// failure or empty while unknown.
	BaseChecks string `json:"base_checks,omitempty"`
	// FailedChecks names the checks of the head that failed, and
	// BaseFailedChecks those of the base, both from the read that found the
	// checks red. Only a refusal with RefusedChecksFailed has them. They are
	// absent when they are not known.
	FailedChecks     []string `json:"failed_checks,omitempty"`
	BaseFailedChecks []string `json:"base_failed_checks,omitempty"`
	// NotStarted are the checks of the head that failed because GitHub did not
	// start their job. Only a refusal with RefusedChecksFailed has them. They
	// are absent when there are none or the jobs cannot be read.
	NotStarted []NotStartedCheck `json:"not_started_checks,omitempty"`
	// BaseRef is the branch the pull request goes into, as the read found it.
	BaseRef string `json:"base_ref,omitempty"`
	// Error says why a call failed or why a gate does not hold.
	Error string `json:"error,omitempty"`
	// Allowed are the protected paths a merge changed that only the permission
	// of an admin covered, see PathsAllowed, and AllowedBy is who gave it.
	Allowed   []string `json:"allowed_paths,omitempty"`
	AllowedBy string   `json:"allowed_by,omitempty"`
}

// NotStartedCheck is a check of GitHub Actions whose job GitHub did not start,
// as when a payment failed or the spending limit of the account is reached.
type NotStartedCheck struct {
	Name string `json:"name"`
	// Message is what GitHub said about it, empty when that cannot be read.
	Message string `json:"message,omitempty"`
}
