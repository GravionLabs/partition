package fake

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/flow"
)

// milestones is what the fake host holds of milestones.
type milestones struct {
	open map[string][]flow.Milestone
	// lacking are, by repo@ref, the commits the ref does not hold; an empty
	// ref is the default branch.
	lacking map[string][]string
	fail    error
	// failClose, when set, fails each close; closed holds repo#number of each
	// call that closed one.
	failClose error
	closed    []string
	// hold, when set, runs in each call of Milestones, without the lock.
	hold func(ctx context.Context)
}

// HoldMilestones runs hold in each read of the open milestones, which goes on
// once it returns.
func (h *CodeHost) HoldMilestones(hold func(ctx context.Context)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.milestones.hold = hold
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

// CloseMilestone takes the milestone out of the open ones.
func (h *CodeHost) CloseMilestone(_ context.Context, repo string, number int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.milestones.failClose != nil {
		return h.milestones.failClose
	}
	h.milestones.closed = append(h.milestones.closed, repo+"#"+strconv.Itoa(number))
	h.milestones.open[repo] = slices.DeleteFunc(slices.Clone(h.milestones.open[repo]),
		func(m flow.Milestone) bool { return m.Number == number })
	return nil
}

// FailCloseMilestone makes every close of a milestone fail; nil ends that.
func (h *CodeHost) FailCloseMilestone(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.milestones.failClose = err
}

// ClosedMilestones returns repo#number of each close, in order.
func (h *CodeHost) ClosedMilestones() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.milestones.closed)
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
func (h *CodeHost) Milestones(ctx context.Context, repo, _ string) ([]flow.Milestone, error) {
	h.mu.Lock()
	hold := h.milestones.hold
	h.mu.Unlock()
	if hold != nil {
		hold(ctx)
	}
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
