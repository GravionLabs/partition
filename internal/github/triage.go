package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// MaxTriageIssues is the most other issues a triage is given, of which the
// closed ones have at least closedTriageIssues when there are that many.
const (
	MaxTriageIssues    = 100
	closedTriageIssues = 30
)

// TriageIssue is an open issue a triage sorts, with other issues of its
// repository that may ask for the same. It has no comments.
type TriageIssue struct {
	Number      int
	Title, Body string
	// Others are open issues, the newest first, then closed ones, those closed
	// last first; never the issue itself.
	Others []KnownIssue
}

// TriageIssue reads what a triage of an issue is given. An issue that is
// closed or a pull request is refused with the reason.
func (c *Client) TriageIssue(ctx context.Context, repo string, number int) (TriageIssue, error) {
	i, err := c.issue(ctx, repo, number)
	if err != nil {
		return TriageIssue{}, err
	}
	switch {
	case i.PullRequest != nil:
		return TriageIssue{}, errors.New("it is a pull request, not an issue")
	case i.State != "open":
		return TriageIssue{}, errors.New("the issue is closed")
	}
	open, err := c.otherIssues(ctx, repo, "/issues?state=open&sort=created&direction=desc&per_page=100", number, MaxTriageIssues)
	if err != nil {
		return TriageIssue{}, fmt.Errorf("reading the open issues: %w", err)
	}
	closed, err := c.otherIssues(ctx, repo, "/issues?state=closed&sort=updated&direction=desc&per_page=100", number, MaxKnownIssues)
	if err != nil {
		return TriageIssue{}, fmt.Errorf("reading the closed issues: %w", err)
	}
	slices.SortStableFunc(closed, func(a, b issue) int { return cmp.Compare(closedAt(b).Unix(), closedAt(a).Unix()) })
	open = open[:min(len(open), MaxTriageIssues-min(len(closed), closedTriageIssues))]
	closed = closed[:min(len(closed), MaxTriageIssues-len(open))]
	out := TriageIssue{Number: number, Title: i.Title, Body: i.Body}
	for _, o := range append(open, closed...) {
		out.Others = append(out.Others, KnownIssue{Number: o.Number, Title: o.Title})
	}
	return out, nil
}

func closedAt(i issue) time.Time {
	if i.ClosedAt == nil {
		return time.Time{}
	}
	return *i.ClosedAt
}

// otherIssues returns at most limit issues of a list, without pull requests and
// the issue of the number. GitHub sorts by no time of closing, so more closed
// ones are read than a triage is given.
func (c *Client) otherIssues(ctx context.Context, repo, path string, number, limit int) ([]issue, error) {
	var out []issue
	err := c.pages(ctx, repo, "/issues", path, false, func(body []byte) error {
		var page []issue
		if err := json.Unmarshal(body, &page); err != nil {
			return err
		}
		for _, i := range page {
			if i.PullRequest != nil || i.Number == number {
				continue
			}
			if len(out) == limit {
				return errEnough
			}
			out = append(out, i)
		}
		if len(out) == limit {
			return errEnough
		}
		return nil
	})
	if errors.Is(err, errEnough) {
		err = nil
	}
	return out, err
}
