package fake

// BaseChecks sets the conclusion of the checks of the base and the names of
// those that failed.
func (h *CodeHost) BaseChecks(conclusion string, failed ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.baseChecks, h.baseFailed = conclusion, failed
}

// FailedChecks names the checks of a pull request that failed, as PullFacts
// reads them.
func (h *CodeHost) FailedChecks(repo string, number int, names ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls[pullKey(repo, number)].failed = names
}
