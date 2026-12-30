package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// WorkflowFiles returns the paths below .github/workflows/ SetFiles set, and the
// reason NeedPerson set.
func (h *CodeHost) WorkflowFiles(_ context.Context, repo string, number int, _ events.PullState) ([]string, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFiles != nil {
		return nil, "", h.failFiles
	}
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return nil, "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	return slices.DeleteFunc(slices.Clone(p.files), func(name string) bool { return !strings.HasPrefix(name, ".github/workflows/") }), p.person, nil
}

// LackWorkflows takes the right to write workflow files from the app, for the
// reason; empty gives it back.
func (h *CodeHost) LackWorkflows(why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noWorkflows = why
}

// MayMergeWorkflows returns the reason LackWorkflows set.
func (h *CodeHost) MayMergeWorkflows(context.Context, string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.noWorkflows, nil
}
