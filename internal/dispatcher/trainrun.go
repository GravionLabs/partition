package dispatcher

import (
	"context"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/train"
)

// failedJobsTimeout bounds the read of the failed jobs of a run: the refusal
// waits no longer for them.
const failedJobsTimeout = 20 * time.Second

// failedRun is the run of CI in which the build of a decision failed, that of
// an earlier build for a known tree; nil when it is not known.
func (d *trainData) failedRun(q train.Decision) *flow.TrainRun {
	if d.RunTrain != q.Train || d.RunURL == "" {
		return nil
	}
	return &flow.TrainRun{URL: d.RunURL}
}

// readFailedJobs adds to the outcome of a red train the jobs of its run that
// failed. A failed read is logged and leaves them out.
func (r trainDriver) readFailedJobs(ctx context.Context, repo string, o *flow.MergeOutcome) {
	if o.TrainRun == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, failedJobsTimeout)
	defer cancel()
	jobs, err := r.trains.FailedJobs(ctx, repo, o.TrainRun.URL)
	if err != nil {
		r.log.Warn("reading the failed jobs of the run of a train failed", "repo", repo, "pull", o.Pull, "run", o.TrainRun.URL, "error", err)
		return
	}
	o.TrainRun.FailedJobs = jobs
}
