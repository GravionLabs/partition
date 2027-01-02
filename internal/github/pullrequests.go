package github

// Pulls is what is read and written of pull requests, with the calls of the
// client: what a merge is decided by, the merge, the branch after it, the sync
// of a release and the revert.
type Pulls struct {
	client *Client
	checks *Checks
}

// NewPulls returns the pull requests on top of the client of the checks, which
// judge the base of a pull request.
func NewPulls(checks *Checks) *Pulls { return &Pulls{client: checks.client, checks: checks} }
