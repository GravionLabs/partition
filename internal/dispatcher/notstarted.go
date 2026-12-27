package dispatcher

import (
	"context"

	"github.com/GravionLabs/partition/internal/flow"
)

// readNotStarted adds to the outcome of a merge refused for a red check the
// checks the code host did not start; no other outcome costs a read. A failed
// read is logged and leaves them out, so the flow decides as without them.
func (r *Reactor) readNotStarted(ctx context.Context, repo string, o *flow.MergeOutcome) {
	if o.Reason != flow.RefusedChecksFailed || len(o.FailedChecks) == 0 {
		return
	}
	found, err := r.host.NotStartedChecks(ctx, repo, o.Head)
	if err != nil {
		r.log.Warn("reading the jobs of the failed checks failed", "repo", repo, "pull", o.Pull, "error", err)
	}
	o.NotStarted = found
}
