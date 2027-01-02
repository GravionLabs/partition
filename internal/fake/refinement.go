package fake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Refinements is the part of the tracker a refine run is shown in: the issues
// of the run, the collecting issues and their comments. The zero value is
// ready. Its methods may be called at the same time, as the routines do; its
// fields are for a test that knows that none runs.
type Refinements struct {
	mu sync.Mutex
	// Issues are those of the runs by number; one that is missing is gone.
	Issues map[int]events.RefinedIssue
	// Created are the collecting issues, numbered from 900 in this order, with
	// the body as written last.
	Created []events.NewProposal
	// Comments are those of the collecting issues by number.
	Comments map[int][]string
	// Writes counts the writes of bodies and comments, the creations included.
	Writes int
	// Fail, when set, is asked before each write.
	Fail func() error
	// Blockers are the native blockers of the issues, Closed the collecting
	// issues the dispatcher closed, and Log the writes of releases in order.
	Blockers map[int][]string
	Closed   map[int]bool
	Log      []string
	// Links are what SplitContext returns by number, SubIssues the sub-issues
	// linked to each parent. Parts are the numbers of the issues created for
	// parts of a split and for breakdowns, from 600, which are also in Issues.
	Links     map[int]events.SplitContext
	SubIssues map[string][]int
	Parts     []int
	// Lose, when set, is asked after the issue of a part was created: an error
	// loses the answer, as a stop right after the write does.
	Lose   func() error
	marked map[int64]bool
}

func (r *Refinements) write() error {
	if r.Fail != nil {
		if err := r.Fail(); err != nil {
			return err
		}
	}
	r.Writes++
	return nil
}

// RefinedIssue returns an issue of Issues.
func (r *Refinements) RefinedIssue(_ context.Context, _ string, number int) (events.RefinedIssue, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, ok := r.Issues[number]
	if !ok {
		if number >= 900 && number < 900+len(r.Created) {
			return events.RefinedIssue{Open: !r.Closed[number]}, nil
		}
		return events.RefinedIssue{Gone: true}, nil
	}
	return i, nil
}

// FindRefinement returns the collecting issue or the issue of a part with the
// mark, or zero.
func (r *Refinements) FindRefinement(_ context.Context, _, mark string, _ time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, issue := range r.Created {
		if events.FirstLine(issue.Body) == mark {
			return 900 + i, nil
		}
	}
	for _, n := range r.Parts {
		if events.FirstLine(r.Issues[n].Body) == mark {
			return n, nil
		}
	}
	return 0, nil
}

// CreateProposal keeps a collecting issue, or the issue of a part or of a
// breakdown, which are numbered alike.
func (r *Refinements) CreateProposal(_ context.Context, _ string, p events.NewProposal) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.write(); err != nil {
		return 0, err
	}
	if strings.HasPrefix(p.Body, "<!-- split-part ") || strings.HasPrefix(p.Body, "<!-- partition:breakdown ") {
		n := 600 + len(r.Parts)
		r.Parts = append(r.Parts, n)
		r.Issues[n] = events.RefinedIssue{Title: p.Title, Body: p.Body, Open: true, Labels: slices.Clone(p.Labels)}
		r.Log = append(r.Log, fmt.Sprintf("create #%d %s", n, strings.Join(p.Labels, ",")))
		if r.Lose != nil {
			if err := r.Lose(); err != nil {
				return 0, err
			}
		}
		return n, nil
	}
	r.Created = append(r.Created, p)
	return 899 + len(r.Created), nil
}

// SetIssueBody replaces the body of a collecting issue.
func (r *Refinements) SetIssueBody(_ context.Context, _ string, number int, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.write(); err != nil {
		return err
	}
	r.Created[number-900].Body = body
	return nil
}

// CommentRefinement keeps a comment unless one has its first line.
func (r *Refinements) CommentRefinement(_ context.Context, _ string, number int, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.Comments[number], func(c string) bool { return events.FirstLine(c) == events.FirstLine(body) }) {
		return nil
	}
	if err := r.write(); err != nil {
		return err
	}
	if r.Comments == nil {
		r.Comments = map[int][]string{}
	}
	r.Comments[number] = append(r.Comments[number], body)
	return nil
}

// WriteRefined writes a released version into an issue of Issues, with the
// checks of the real tracker on the text and on the state.
func (r *Refinements) WriteRefined(_ context.Context, _ string, number int, w events.RefinedWrite) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, ok := r.Issues[number]
	switch {
	case !ok:
		return events.Refused("the issue is gone")
	case !i.Open:
		return events.Refused("it is closed")
	}
	now := protocol.TextSHA256(i.Title, i.Body)
	written := now == protocol.TextSHA256(w.Title, w.Body)
	if !written && now != w.FromSHA256 {
		return events.Refused("its title or text is not the one its version was made from")
	}
	if err := r.addBlockers(number, w.Blockers); err != nil || written {
		return err
	}
	if err := r.write(); err != nil {
		return err
	}
	i.Title, i.Body = w.Title, w.Body
	r.Issues[number] = i
	r.Log = append(r.Log, fmt.Sprintf("text #%d", number))
	return nil
}

func (r *Refinements) addBlockers(number int, blockers []string) error {
	for _, b := range blockers {
		if slices.Contains(r.Blockers[number], b) {
			continue
		}
		if err := r.write(); err != nil {
			return err
		}
		if r.Blockers == nil {
			r.Blockers = map[int][]string{}
		}
		r.Blockers[number] = append(r.Blockers[number], b)
		r.Log = append(r.Log, fmt.Sprintf("blocker #%d %s", number, b))
	}
	return nil
}

// SplitContext returns the Links of an issue.
func (r *Refinements) SplitContext(_ context.Context, _ string, number int) (events.SplitContext, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Links[number], nil
}

// LinkSubIssue makes an issue a sub-issue, once.
func (r *Refinements) LinkSubIssue(_ context.Context, parent, _ string, number int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.Contains(r.SubIssues[parent], number) {
		return nil
	}
	if err := r.write(); err != nil {
		return err
	}
	if r.SubIssues == nil {
		r.SubIssues = map[string][]int{}
	}
	r.SubIssues[parent] = append(r.SubIssues[parent], number)
	r.Log = append(r.Log, fmt.Sprintf("sub-issue #%d of %s", number, parent))
	return nil
}

// AddBlockers adds the blockers that are missing, one write each.
func (r *Refinements) AddBlockers(_ context.Context, _ string, number int, blockers []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.addBlockers(number, blockers)
}

// RemoveIssueLabels takes labels off an issue of Issues, one write each.
func (r *Refinements) RemoveIssueLabels(_ context.Context, _ string, number int, names []string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.Issues[number]
	for _, l := range slices.Clone(i.Labels) {
		if !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, l) }) {
			continue
		}
		if err := r.write(); err != nil {
			return nil, err
		}
		i.Labels = slices.DeleteFunc(slices.Clone(i.Labels), func(other string) bool { return other == l })
		r.Issues[number] = i
		r.Log = append(r.Log, fmt.Sprintf("unlabel #%d %s", number, l))
	}
	return i.Labels, nil
}

// CloseRefinement closes a collecting issue.
func (r *Refinements) CloseRefinement(_ context.Context, _ string, number int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.Closed[number] {
		if err := r.write(); err != nil {
			return err
		}
	}
	if r.Closed == nil {
		r.Closed = map[int]bool{}
	}
	r.Closed[number] = true
	return nil
}

// WriteReleaseMark records the release of an issue of Issues; a repeated call
// of one record repeats nothing.
func (r *Refinements) WriteReleaseMark(_ context.Context, item store.ItemRef, bodySHA256 string, accept []string, record int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i, ok := r.Issues[item.Number]
	sum := sha256.Sum256([]byte(strings.ReplaceAll(i.Body, "\r\n", "\n")))
	if !ok || !i.Open || hex.EncodeToString(sum[:]) != bodySHA256 {
		return events.ErrReleaseEnded
	}
	if r.marked[record] {
		return nil
	}
	if err := r.write(); err != nil {
		return err
	}
	if r.marked == nil {
		r.marked = map[int64]bool{}
	}
	r.marked[record] = true
	if len(accept) > 0 && !slices.Contains(i.Labels, accept[0]) {
		i.Labels = append(i.Labels, accept[0])
		r.Issues[item.Number] = i
		r.Log = append(r.Log, fmt.Sprintf("accept #%d", item.Number))
	}
	r.Log = append(r.Log, fmt.Sprintf("mark #%d", item.Number))
	return nil
}
