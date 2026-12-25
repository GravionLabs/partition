// The issues a refine run takes its tasks from (#509). A person starts a run,
// so these are read with their login.

package github

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// RefineIssue is an issue as a refine run sees it.
type RefineIssue struct {
	Number int
	Title  string
	Body   string
	State  string
	Labels []string
	// Pull says that the number is that of a pull request.
	Pull bool
}

func refineIssue(i issue) RefineIssue {
	return RefineIssue{Number: i.Number, Title: i.Title, Body: i.Body, State: i.State,
		Labels: i.labelNames(), Pull: i.PullRequest != nil}
}

// LabeledIssues returns the open issues of a repository with the label, the
// oldest first.
func (c *Client) LabeledIssues(ctx context.Context, repo, name string) ([]RefineIssue, error) {
	found, err := list[issue](ctx, c, repo, "/issues", "/issues?state=open&labels="+url.QueryEscape(name)+"&per_page=100")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(found, func(a, b issue) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Number, b.Number))
	})
	var out []RefineIssue
	for _, i := range found {
		if i.PullRequest == nil {
			out = append(out, refineIssue(i))
		}
	}
	return out, nil
}

// RefineIssue reads one issue. One that moved to another repository is an
// error that is ErrNotFound.
func (c *Client) RefineIssue(ctx context.Context, repo string, number int) (RefineIssue, error) {
	i, err := c.issue(ctx, repo, number)
	if err != nil {
		return RefineIssue{}, err
	}
	if i.repo() != "" && !strings.EqualFold(i.repo(), repo) {
		return RefineIssue{}, fmt.Errorf("github: %s#%d moved to %s: %w", repo, number, i.repo(), ErrNotFound)
	}
	return refineIssue(i), nil
}
