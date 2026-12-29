package flow

import "strings"

// TrainRun is the run of CI in which a merge train failed.
type TrainRun struct {
	// URL is the address of the run.
	URL string `json:"url"`
	// FailedJobs names its jobs that failed, absent when they cannot be read.
	FailedJobs []string `json:"failed_jobs,omitempty"`
}

// redChecks says which checks were red, for the finding of a fix session. Of a
// red merge train it names the run: that tested another commit than the head,
// whose own checks may be green. The names are data, as a repository chooses
// them.
func (d *decider) redChecks(o MergeOutcome, named string) string {
	if o.TrainRun == nil {
		return "the checks of " + d.st.Head + " ended failure" + named
	}
	jobs := ""
	if len(o.TrainRun.FailedJobs) > 0 {
		jobs = "; the jobs that failed: " + checkNames(o.TrainRun.FailedJobs)
	}
	return strings.Join([]string{
		"the merge train was red" + named,
		"its run " + o.TrainRun.URL + " tested " + d.st.Head + " merged with " + d.policy.Base + jobs,
		"the log of that run says what failed, read it with `gh run view <number of the run> --log-failed`",
		"the checks of the pull request leave out what failed there, so they may be green",
	}, "; ")
}

// inTrainRun names the run of a red merge train for the reason of a handover,
// empty without one.
func (o MergeOutcome) inTrainRun() string {
	if o.TrainRun == nil {
		return ""
	}
	return ", in the run " + o.TrainRun.URL + " of the merge train"
}
