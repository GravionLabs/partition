package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// RevertHost is the code host of the revert of a merge that turned the base
// red. A test sets what it reads and looks at what was written.
type RevertHost struct {
	mu sync.Mutex
	// Commits are the checks by commit; one that is missing has no finished run.
	Commits map[string]events.CommitChecks
	// Sources are the merged pull requests by number.
	Sources map[int]events.RevertSource
	// Revert is what PullFacts, PullFiles and RequiredChecks answer of the
	// pull request of the revert, which gets the number RevertNumber.
	RevertNumber        int
	State, Head         string
	Mergeable, Required string
	Files               []string
	// OpenError and MergeError fail the writes.
	OpenError, MergeError error
	// Opened, Merged and PutBack count the writes; Labels are those taken off.
	Opened, Merged, PutBack int
	Labels                  []string
}

// NewRevertHost returns a host that opens the revert as pull request 50.
func NewRevertHost() *RevertHost {
	return &RevertHost{Commits: map[string]events.CommitChecks{}, Sources: map[int]events.RevertSource{},
		RevertNumber: 50, State: "OPEN", Head: "head-of-revert"}
}

// Change changes the host under its lock.
func (h *RevertHost) Change(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
}

// CommitChecks returns the checks of a commit.
func (h *RevertHost) CommitChecks(_ context.Context, _, commit string) (events.CommitChecks, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Commits[commit], nil
}

// RevertSource returns a merged pull request.
func (h *RevertHost) RevertSource(_ context.Context, repo string, pull int) (events.RevertSource, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if pull == h.RevertNumber {
		return events.RevertSource{Merged: true, Commit: "merge-of-revert"}, nil
	}
	s, ok := h.Sources[pull]
	if !ok {
		return s, fmt.Errorf("fake: no pull request %s#%d", repo, pull)
	}
	return s, nil
}

// OpenRevert opens the revert.
func (h *RevertHost) OpenRevert(context.Context, string, int, store.ItemRef, string) (int, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.OpenError != nil {
		return 0, "", h.OpenError
	}
	h.Opened++
	return h.RevertNumber, "https://example.test/revert", nil
}

// PullFacts returns the state of the revert.
func (h *RevertHost) PullFacts(context.Context, string, int) (events.PullState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return events.PullState{State: h.State, Head: h.Head, Mergeable: h.Mergeable}, nil
}

// PullFiles returns the files of the revert.
func (h *RevertHost) PullFiles(context.Context, string, int, events.PullState) ([]string, []string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.Files), nil, "", nil
}

// RequiredChecks returns Required.
func (h *RevertHost) RequiredChecks(context.Context, string, int, string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Required, nil
}

// MergeRevert merges the revert.
func (h *RevertHost) MergeRevert(context.Context, string, int, string, string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.MergeError != nil {
		return "", h.MergeError
	}
	h.Merged++
	h.State = "MERGED"
	return "merge-of-revert", nil
}

// PutBackReverted records the labels.
func (h *RevertHost) PutBackReverted(_ context.Context, _ store.ItemRef, labels []string, _ int, _, _ string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.PutBack++
	h.Labels = slices.Clone(labels)
	return nil
}
