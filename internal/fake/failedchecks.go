package fake

import (
	"context"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
)

// BaseChecks sets the conclusion of the checks of the base and the names of
// those that failed.
func (h *CodeHost) BaseChecks(conclusion string, failed ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.baseChecks, h.baseFailed = conclusion, failed
}

// jobStub answers NotStartedChecks and counts its calls.
type jobStub struct {
	notStarted []flow.NotStartedCheck
	err        error
	reads      int
}

// NotStarted sets the checks of a commit GitHub did not start and the error
// their read gives.
func (h *CodeHost) NotStarted(err error, checks ...flow.NotStartedCheck) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.jobs.notStarted, h.jobs.err = checks, err
}

// NotStartedChecks returns what NotStarted set.
func (h *CodeHost) NotStartedChecks(context.Context, string, string) ([]flow.NotStartedCheck, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.jobs.reads++
	return slices.Clone(h.jobs.notStarted), h.jobs.err
}

// JobReads returns the number of NotStartedChecks calls so far.
func (h *CodeHost) JobReads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.jobs.reads
}

// FailedChecks names the checks of a pull request that failed, as PullFacts
// reads them.
func (h *CodeHost) FailedChecks(repo string, number int, names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].failed = names
}

// Reads returns the number of PullFacts calls so far.
func (h *CodeHost) Reads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reads
}
