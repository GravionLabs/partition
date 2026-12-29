package fake

import (
	"context"
	"slices"
)

// TrainJobs sets the failed jobs of every run of a train and the error their
// read gives.
func (h *CodeHost) TrainJobs(err error, names ...string) {
	h.set(func(t *trains) { t.failedJobs, t.jobsErr = names, err })
}

// FailedJobs returns what TrainJobs set.
func (h *CodeHost) FailedJobs(context.Context, string, string) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.failedJobs), h.train.jobsErr
}
