package fake

import "fmt"

// Conflict makes a pull request conflict with its base, or no longer.
func (h *CodeHost) Conflict(repo string, number int, conflicting bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.conflicting = conflicting
	return nil
}

// Draft makes a pull request a draft, or marks it as ready for review.
func (h *CodeHost) Draft(repo string, number int, draft bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pulls[pullKey(repo, number)]
	if !ok {
		return fmt.Errorf("fake: no pull request %s#%d", repo, number)
	}
	p.draft = draft
	return nil
}
