package github

import (
	"context"
	"errors"
	"fmt"
	"strconv"
)

// Feature is an open issue of the level Feature with its sub-issues.
type Feature struct {
	Number      int
	Title, Body string
	SubIssues   []SubIssue
}

// SubIssue is one sub-issue of a Feature.
type SubIssue struct {
	Number       int
	Title, State string
}

// Feature reads a Feature to break down. An issue that is closed, a pull
// request or not a Feature is refused with the reason.
func (is *Issues) Feature(ctx context.Context, repo string, number int) (Feature, error) {
	i, err := is.client.issue(ctx, repo, number)
	if err != nil {
		return Feature{}, err
	}
	switch {
	case i.PullRequest != nil:
		return Feature{}, errors.New("it is a pull request, not a Feature")
	case i.State != "open":
		return Feature{}, errors.New("the issue is closed")
	case !i.isKind("feature"):
		return Feature{}, errors.New("the issue is not a Feature: its title does not begin with [Feature] and it has no label feature")
	}
	below, err := list[issue](ctx, is.client, repo, "/issues/{n}/sub_issues",
		"/issues/"+strconv.Itoa(number)+"/sub_issues?per_page=100")
	if err != nil {
		return Feature{}, fmt.Errorf("reading the sub-issues: %w", err)
	}
	f := Feature{Number: number, Title: i.Title, Body: i.Body}
	for _, s := range below {
		f.SubIssues = append(f.SubIssues, SubIssue{Number: s.Number, Title: s.Title, State: s.State})
	}
	return f, nil
}
