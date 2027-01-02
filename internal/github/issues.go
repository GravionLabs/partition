package github

// Issues is what is read and written of issues, with the calls of the client:
// the ready mark and what holds an issue back, its labels, the lists of open and
// known ones, the handover, the report and the close.
type Issues struct {
	client       *Client
	requirements *Requirements
}

// NewIssues returns the issues on top of the client of the requirements, which
// say whether an issue may start.
func NewIssues(requirements *Requirements) *Issues {
	return &Issues{client: requirements.client, requirements: requirements}
}
