package fake

import (
	"context"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
)

// milestones is what the fake host holds of milestones.
type milestones struct {
	open map[string][]flow.Milestone
	// lacking are, by repo@ref, the commits the ref does not hold; an empty
	// ref is the default branch.
	lacking map[string][]string
	fail    error
}

// SetMilestones sets the open milestones of a repository.
func (h *CodeHost) SetMilestones(repo string, open ...flow.Milestone) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.milestones.open == nil {
		h.milestones.open = map[string][]flow.Milestone{}
	}
	h.milestones.open[repo] = open
}

// SetLacking sets the commits that ref does not hold; an empty ref is the
// default branch, which holds none of the others, as every ref does.
func (h *CodeHost) SetLacking(repo, ref string, commits ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.milestones.lacking == nil {
		h.milestones.lacking = map[string][]string{}
	}
	h.milestones.lacking[repo+"@"+ref] = commits
}

// FailMilestones makes every read of milestones and of what a ref holds fail;
// nil ends that.
func (h *CodeHost) FailMilestones(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.milestones.fail = err
}

// Milestones returns the open milestones.
func (h *CodeHost) Milestones(_ context.Context, repo, _ string) ([]flow.Milestone, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.milestones.open[repo]), h.milestones.fail
}

// Milestone returns one of them.
func (h *CodeHost) Milestone(_ context.Context, repo, _ string, number int) (flow.Milestone, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.milestones.open[repo] {
		if m.Number == number {
			return m, h.milestones.fail
		}
	}
	return flow.Milestone{}, fmt.Errorf("fake: no milestone %d of %s", number, repo)
}

// Lacking returns those of the commits that SetLacking names for the ref.
func (h *CodeHost) Lacking(_ context.Context, repo, ref string, commits []string) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, c := range commits {
		if slices.Contains(h.milestones.lacking[repo+"@"+ref], c) {
			out = append(out, c)
		}
	}
	return out, h.milestones.fail
}
