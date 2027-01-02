package github

// The two steps of CI of partition's own repository (docs/gate.md, "The two
// steps"): which of them has tested a head, the commit status a green merge
// train gives it, and the label that starts the whole gate on it.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/GravionLabs/partition/internal/events"
)

// gateOf is events.PullState.Gate by the checks of a head. Only a check run
// counts, never a commit status: that of a train is not the gate of CI.
func gateOf(nodes []contextNode, order runOrder) string {
	gate := ""
	for _, n := range nodes {
		if n.Type != "CheckRun" || order.replaced[n.Suite.ID] || n.Status != "COMPLETED" {
			continue
		}
		switch {
		case n.Name == events.CheckFull:
			return events.GateFull
		case n.Name == events.CheckLight && n.Conclusion == "SUCCESS":
			gate = events.GateLight
		}
	}
	return gate
}

// MaySetStatus reports whether the app may write commit statuses of the
// repository. It sends nothing while the token for them is held.
func (cs *Checks) MaySetStatus(ctx context.Context, repo string) (bool, error) {
	_, err := cs.client.token(ctx, repo, scopeStatuses)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// SetVerified sets the commit status events.CheckFull of the commit to success
// and names the run of CI that tested it.
func (cs *Checks) SetVerified(ctx context.Context, repo, sha, run string) error {
	if !commit.MatchString(sha) {
		return fmt.Errorf("github: %q is no commit", sha)
	}
	if run == "" {
		return errors.New("github: a verified commit needs the run that tested it")
	}
	_, err := cs.client.writeRepo(ctx, scopeStatuses, http.MethodPost, repo, "/statuses/{sha}", "/statuses/"+sha, map[string]string{
		"state": "success", "context": events.CheckFull, "target_url": run, "description": "The merge train ran the whole gate",
	})
	return err
}

// RequestFullGate sets the label that starts the whole gate on the pull request.
// One that has it already stays as it is, and GitHub creates a missing label. It
// needs the right to write pull requests, which the merges need too.
func (cs *Checks) RequestFullGate(ctx context.Context, repo string, pull int) error {
	n := strconv.Itoa(pull)
	_, err := cs.client.writeRepo(ctx, scopePulls, http.MethodPost, repo, "/issues/{n}/labels", "/issues/"+n+"/labels",
		map[string][]string{"labels": {events.LabelFullGate}})
	return err
}
