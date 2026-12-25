package fake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Refinements is the part of the tracker a refine run is shown in: the issues
// of the run, the collecting issues and their comments. The zero value is
// ready; it is not safe for concurrent use.
type Refinements struct {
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
	marked   map[int64]bool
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
	i, ok := r.Issues[number]
	if !ok {
		if number >= 900 && number < 900+len(r.Created) {
			return events.RefinedIssue{Open: !r.Closed[number]}, nil
		}
		return events.RefinedIssue{Gone: true}, nil
	}
	return i, nil
}

// FindRefinement returns the collecting issue with the mark, or zero.
func (r *Refinements) FindRefinement(_ context.Context, _, mark string, _ time.Time) (int, error) {
	for i, issue := range r.Created {
		if events.FirstLine(issue.Body) == mark {
			return 900 + i, nil
		}
	}
	return 0, nil
}

// CreateProposal keeps a collecting issue.
func (r *Refinements) CreateProposal(_ context.Context, _ string, p events.NewProposal) (int, error) {
	if err := r.write(); err != nil {
		return 0, err
	}
	r.Created = append(r.Created, p)
	return 899 + len(r.Created), nil
}

// SetIssueBody replaces the body of a collecting issue.
func (r *Refinements) SetIssueBody(_ context.Context, _ string, number int, body string) error {
	if err := r.write(); err != nil {
		return err
	}
	r.Created[number-900].Body = body
	return nil
}

// CommentRefinement keeps a comment unless one has its first line.
func (r *Refinements) CommentRefinement(_ context.Context, _ string, number int, body string) error {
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
	i, ok := r.Issues[number]
	switch {
	case !ok:
		return events.Refused("the issue is gone")
	case !i.Open:
		return events.Refused("it is closed")
	}
	switch now := protocol.TextSHA256(i.Title, i.Body); {
	case now == protocol.TextSHA256(w.Title, w.Body):
	case now != w.FromSHA256:
		return events.Refused("its title or text is not the one its version was made from")
	default:
		if err := r.write(); err != nil {
			return err
		}
		i.Title, i.Body = w.Title, w.Body
		r.Issues[number] = i
		r.Log = append(r.Log, fmt.Sprintf("text #%d", number))
	}
	for _, b := range w.Blockers {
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

// RemoveIssueLabels takes labels off an issue of Issues, one write each.
func (r *Refinements) RemoveIssueLabels(_ context.Context, _ string, number int, names []string) ([]string, error) {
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
