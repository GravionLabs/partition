package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// FaultIssue is one issue of the host that a release knows of: one it created
// for a fault, or one AddIssue set.
type FaultIssue struct {
	Repo string
	events.NewProposal
	events.FaultIssue
	// Comments are the comments of releases, with their marks.
	Comments []string
}

// FaultIssues returns the issues of the release or item by their marks and the known
// ones.
func (h *CodeHost) FaultIssues(_ context.Context, repo string, of events.FaultMark, since time.Time, known []int) ([]events.FaultIssue, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFaults != nil && !h.lose {
		return nil, h.failFaults
	}
	var out []events.FaultIssue
	for _, f := range h.faults {
		if f.Repo == repo && (!since.IsZero() && f.Mark.SameSource(of) || slices.Contains(known, f.Number)) {
			out = append(out, f.FaultIssue)
		}
	}
	return out, nil
}

// CreateFault keeps the issue, numbered from 700.
func (h *CodeHost) CreateFault(_ context.Context, repo string, issue events.NewProposal) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFaults != nil && !h.lose {
		return 0, h.failFaults
	}
	number := 700 + len(h.faults)
	mark, _ := events.ParseFaultMark(issue.Body)
	h.faults = append(h.faults, &FaultIssue{Repo: repo, NewProposal: issue,
		FaultIssue: events.FaultIssue{Number: number, Open: true, Mark: mark}})
	if h.lose {
		// The issue is there and the answer is lost.
		h.lose = false
		err := h.failFaults
		h.failFaults = nil
		return 0, err
	}
	return number, nil
}

// CommentFault adds the comment, once per mark.
func (h *CodeHost) CommentFault(_ context.Context, repo string, number int, mark events.FaultMark, body string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failFaults != nil {
		return h.failFaults
	}
	for _, f := range h.faults {
		if f.Repo != repo || f.Number != number {
			continue
		}
		if !slices.ContainsFunc(f.Comments, func(c string) bool {
			found, ok := events.ParseFaultMark(c)
			return ok && found == mark
		}) {
			f.Comments = append(f.Comments, body)
		}
		return nil
	}
	return fmt.Errorf("fake: no issue %d of %s", number, repo)
}

// FailFaults makes the writes and reads of fault issues fail until it is
// called with nil.
func (h *CodeHost) FailFaults(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failFaults, h.lose = err, false
}

// LoseFault lets the next CreateFault create its issue and fail all the same.
func (h *CodeHost) LoseFault() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failFaults, h.lose = errors.New("HTTP 502"), true
}

// AddIssue adds an open issue that no release wrote.
func (h *CodeHost) AddIssue(repo string, number int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.faults = append(h.faults, &FaultIssue{Repo: repo, FaultIssue: events.FaultIssue{Number: number, Open: true}})
}

// Faults returns the issues, in the order they came.
func (h *CodeHost) Faults() []FaultIssue {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]FaultIssue, len(h.faults))
	for i, f := range h.faults {
		out[i] = *f
		out[i].Comments = slices.Clone(f.Comments)
	}
	return out
}

// SetOpen closes or reopens an issue, as a person does.
func (h *CodeHost) SetOpen(number int, open bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, f := range h.faults {
		if f.Number == number {
			f.Open = open
			return
		}
	}
	panic(fmt.Sprintf("fake: no issue #%d", number))
}
