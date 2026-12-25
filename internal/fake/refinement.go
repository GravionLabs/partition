package fake

import (
	"context"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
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
