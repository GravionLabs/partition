package fake

import (
	"context"
	"fmt"

	"github.com/GravionLabs/partition/internal/events"
)

// PassRequired makes the required checks of the head pass while others still
// run, and appends checks.completed as the source does for a repository whose
// merges wait only for the required ones.
func (h *CodeHost) PassRequired(ctx context.Context, repo string, number int) error {
	h.mu.Lock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.checks, p.required = "", events.ConclusionSuccess
	item, head := p.item, p.head
	h.mu.Unlock()
	return appendEvent(ctx, h.log, events.ChecksCompleted, events.ChecksKey(repo, number, head, events.ConclusionSuccess), &item,
		events.Checks{Pull: number, Head: head, Conclusion: events.ConclusionSuccess})
}

// RequiredChecks returns the conclusion of the checks, or that of the required
// ones while others run.
func (h *CodeHost) RequiredChecks(_ context.Context, repo string, number int, head string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	switch {
	case !ok:
		return "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	case p.head != head:
		return "", nil
	case p.checks == "":
		return p.required, nil
	}
	return p.checks, nil
}
