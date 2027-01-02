package github

import "context"

// Checks is what CI says about a commit, a head or a base, with the calls of the
// client, and what the two steps of CI are told.
type Checks struct {
	client *Client
	// trainSteps names the commits of a repository that were merged inside a
	// merge train and never tested by themselves; nil names none.
	trainSteps func(ctx context.Context, repo string) (map[string]bool, error)
}

// NewChecks returns the checks on top of the client. trainSteps names the
// commits of a repository that were merged inside a merge train and never tested
// by themselves, which count as untested; nil is for a command that judges no
// base and no release.
func NewChecks(c *Client, trainSteps func(ctx context.Context, repo string) (map[string]bool, error)) *Checks {
	return &Checks{client: c, trainSteps: trainSteps}
}
