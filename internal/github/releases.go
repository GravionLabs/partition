package github

import "sync"

// Releases is what a release reads and writes on GitHub, with the calls of the
// client: its commits, runs and candidates, the milestones, the pull request of
// a candidate, the issues of its faults and the withdrawal.
type Releases struct {
	client *Client
	checks *Checks

	mu sync.Mutex
	// held are the commits GitHub said a ref holds. A branch never loses one,
	// so only these answers are kept.
	held map[heldCommit]bool
}

// NewReleases returns the releases on top of the client of the checks, which
// judge the commits of a release.
func NewReleases(checks *Checks) *Releases {
	return &Releases{client: checks.client, checks: checks, held: map[heldCommit]bool{}}
}
