package fake

import (
	"context"
	"fmt"
	"strconv"

	"github.com/GravionLabs/partition/internal/flow"
)

// releaseBranches is what the fake host holds of release candidates.
type releaseBranches struct {
	branches map[string]string // repo#branch to commit
	pulls    map[string]*ReleasePull
	next     int
	// What the next reads show of the default branch.
	changed, contained, workflows bool
	refuseBranch                  string
	failClose                     error
	deploys                       map[string]flow.ReleaseRunRead // repo@commit
}

// ReleasePull is the pull request of a release candidate.
type ReleasePull struct {
	Number                    int
	Branch, Head, Title, Body string
	Closed                    bool
	// Reason is why partition closed it.
	Reason string
}

// OpenRelease creates the branch and its pull request, once.
func (h *CodeHost) OpenRelease(_ context.Context, repo, branch, commit, title, body string) (flow.ReleaseOpened, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := &h.releases
	if f.branches == nil {
		f.branches, f.pulls = map[string]string{}, map[string]*ReleasePull{}
	}
	key := repo + "#" + branch
	if _, ok := f.branches[key]; !ok {
		if f.refuseBranch != "" {
			return flow.ReleaseOpened{Refused: f.refuseBranch}, nil
		}
		f.branches[key] = commit
	}
	p, ok := f.pulls[key]
	if !ok {
		f.next++
		p = &ReleasePull{Number: 500 + f.next, Branch: branch, Head: commit, Title: title, Body: body}
		f.pulls[key] = p
		h.pulls[pullKey(repo, p.Number)] = &pull{head: commit, branch: branch}
	}
	return flow.ReleaseOpened{Pull: p.Number, URL: "https://github.example/" + repo + "/pull/" + strconv.Itoa(p.Number)}, nil
}

// ReadRelease returns the pull request and what the knobs say of the default
// branch.
func (h *CodeHost) ReadRelease(_ context.Context, repo string, number int, _ string) (flow.ReleaseRead, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return flow.ReleaseRead{}, fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	f := h.releases
	merge := ""
	if p.merged {
		merge = MergeCommit(p.head)
	}
	return flow.ReleaseRead{Head: p.head, Checks: p.checks, Merged: p.merged, MergeCommit: merge, Closed: p.closed && !p.merged,
		Changed: f.changed, Contained: f.contained, Workflows: f.workflows}, nil
}

// CloseRelease closes the pull request of the branch and deletes the branch.
func (h *CodeHost) CloseRelease(_ context.Context, repo, branch, reason string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.releases.failClose != nil {
		return h.releases.failClose
	}
	key := repo + "#" + branch
	if p, ok := h.releases.pulls[key]; ok {
		if state := h.pulls[pullKey(repo, p.Number)]; !state.merged && !state.closed {
			state.closed, p.Closed, p.Reason = true, true, reason
		}
	}
	delete(h.releases.branches, key)
	return nil
}

// ReleasePullOf returns the pull request of a branch, nil for none.
func (h *CodeHost) ReleasePullOf(repo, branch string) *ReleasePull {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.releases.pulls[repo+"#"+branch]
	if !ok {
		return nil
	}
	out := *p
	return &out
}

// HasBranch says whether the branch of a release is there.
func (h *CodeHost) HasBranch(repo, branch string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.releases.branches[repo+"#"+branch]
	return ok
}

// SetReleaseChecks completes the checks of a release pull request.
func (h *CodeHost) SetReleaseChecks(repo string, number int, conclusion string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].checks = conclusion
}

// MergeByHand merges a release pull request as a person does.
func (h *CodeHost) MergeByHand(repo string, number int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].merged = true
}

// CloseByHand closes a release pull request as a person does.
func (h *CodeHost) CloseByHand(repo string, number int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].closed = true
}

// SetDefaultBranch says what reads show: changes of its own, the commit of the
// candidate already there, or workflow files that differ.
func (h *CodeHost) SetDefaultBranch(changed, contained, workflows bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.releases.changed, h.releases.contained, h.releases.workflows = changed, contained, workflows
}

// RefuseBranch makes new branches of releases refused with why; empty ends it.
func (h *CodeHost) RefuseBranch(why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.releases.refuseBranch = why
}

// CreateBranch creates a branch as a person does.
func (h *CodeHost) CreateBranch(repo, branch, commit string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.releases.branches == nil {
		h.releases.branches, h.releases.pulls = map[string]string{}, map[string]*ReleasePull{}
	}
	h.releases.branches[repo+"#"+branch] = commit
}

// FailCloses makes CloseRelease fail with err until it is called with nil.
func (h *CodeHost) FailCloses(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.releases.failClose = err
}

// ReadReleaseRun returns what SetReleaseRun holds for the commit, and no run
// without it.
func (h *CodeHost) ReadReleaseRun(_ context.Context, repo, _, commit string) (flow.ReleaseRunRead, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.releases.deploys[repo+"@"+commit], nil
}

// SetReleaseRun says what the release workflow shows for a commit.
func (h *CodeHost) SetReleaseRun(repo, commit string, read flow.ReleaseRunRead) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.releases.deploys == nil {
		h.releases.deploys = map[string]flow.ReleaseRunRead{}
	}
	h.releases.deploys[repo+"@"+commit] = read
}
