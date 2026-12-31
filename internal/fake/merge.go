package fake

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// Merge merges a pull request when head is its head, records the call and
// appends pull_request.merged.
func (h *CodeHost) Merge(ctx context.Context, repo string, number int, head, method string) (string, error) {
	return h.merge(ctx, Merge{Repo: repo, Pull: number, Head: head, Method: method})
}

// MergeWorkflows is Merge, recorded as one with the right to write workflow
// files. Without that right it fails.
func (h *CodeHost) MergeWorkflows(ctx context.Context, repo string, number int, head, method string) (string, error) {
	if why, _ := h.MayMergeWorkflows(ctx, repo); why != "" {
		return "", errors.New(why)
	}
	return h.merge(ctx, Merge{Repo: repo, Pull: number, Head: head, Method: method, Workflows: true})
}

func (h *CodeHost) merge(ctx context.Context, m Merge) (string, error) {
	repo, number, head := m.Repo, m.Pull, m.Head
	h.mu.Lock()
	h.merges = append(h.merges, m)
	p, ok := h.pulls[pullKey(repo, number)]
	switch {
	case !ok:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: no pull request %s#%d", repo, number)
	case h.failMerge != nil && !h.mergeAnyway:
		h.mu.Unlock()
		return "", h.failMerge
	case p.merged || p.closed:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: pull request %s#%d is not open", repo, number)
	case p.head != head:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: HTTP 409: head branch was modified")
	case p.draft:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: HTTP 405: Pull Request is still a draft")
	case p.conflicting:
		h.mu.Unlock()
		return "", fmt.Errorf("fake: HTTP 405: pull request is not mergeable")
	}
	p.merged = true
	fail := h.failMerge
	item, branch := p.item, p.branch
	h.mu.Unlock()
	// The pull request of a release belongs to no item.
	if item != (store.ItemRef{}) {
		if err := appendEvent(ctx, h.log, events.PullMerged, events.MergedKey(repo, number), &item,
			events.Pull{Pull: number, Head: head, HeadRef: branch, BaseRef: "main"}); err != nil {
			return "", err
		}
	}
	if fail != nil {
		return "", fail
	}
	// The base of a train moves with the merge.
	h.mergeTrainBase(repo, head)
	return MergeCommit(head), nil
}

// into is the branch the pull request goes into.
func (p *pull) into() string { return cmp.Or(p.base, "main") }

// Retarget changes the branch the pull request goes into, as a person does on
// GitHub.
func (h *CodeHost) Retarget(repo string, number int, base string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p, ok := h.pulls[pullKey(repo, number)]; ok {
		p.base = base
	}
}
