package fake

import (
	"context"
	"errors"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
)

// gates are the two steps of CI of the fake code host.
type gates struct {
	// noRight says that the app may not write commit statuses.
	noRight  bool
	verified []Verified
	// labeled are the pull requests with the label of the whole gate, by number.
	labeled []int
	// of is the step that has tested a head.
	of map[string]string
}

// Verified is a commit reported as tested by a run of CI. Merges is how many
// merges there were before it.
type Verified struct {
	Commit, Run string
	Merges      int
}

// SetGate sets which step of CI has tested the head of a pull request, and what
// its checks say, without an event: the log has each conclusion of a head once.
func (h *CodeHost) SetGate(repo string, number int, gate, checks string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.pulls[pullKey(repo, number)]
	p.checks = checks
	if h.train.gates.of == nil {
		h.train.gates.of = map[string]string{}
	}
	h.train.gates.of[p.head] = gate
}

// NoStatusRight takes the right to write commit statuses, or gives it back.
func (h *CodeHost) NoStatusRight(missing bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.train.gates.noRight = missing
}

// Verified returns the commits reported as tested, in order.
func (h *CodeHost) Verified() []Verified {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.gates.verified)
}

// FullGates returns the pull requests with the label of the whole gate, each once.
func (h *CodeHost) FullGates() []int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.train.gates.labeled)
}

// MaySetStatus reports whether the right is there.
func (h *CodeHost) MaySetStatus(context.Context, string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.train.gates.noRight, nil
}

// SetVerified records the commit.
func (h *CodeHost) SetVerified(_ context.Context, _, commit, run string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.train.gates.noRight {
		return errors.New("fake: no right to write commit statuses")
	}
	h.train.gates.verified = append(h.train.gates.verified, Verified{Commit: commit, Run: run, Merges: len(h.merges)})
	return nil
}

// RequestFullGate sets the label, which starts a run only the first time.
func (h *CodeHost) RequestFullGate(_ context.Context, repo string, number int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if slices.Contains(h.train.gates.labeled, number) {
		return nil
	}
	h.train.gates.labeled = append(h.train.gates.labeled, number)
	if p := h.pulls[pullKey(repo, number)]; p != nil && h.train.gates.of[p.head] == events.GateLight {
		p.checks = ""
	}
	return nil
}
