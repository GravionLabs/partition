// What a release of a split (#604) reads and writes besides the text: the
// parent, the blockers in both directions and the link of a sub-issue.

package github

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// linkedIssue is an issue with its author, of which the mark of a part counts
// only when the app wrote it.
type linkedIssue struct {
	issue
	User *author `json:"user"`
	App  *viaApp `json:"performed_via_github_app"`
}

// refName names an issue as <owner>/<repo>#<n>; one that names no repository is
// one of repo.
func refName(repo string, i issue) string {
	if of := i.repo(); of != "" {
		repo = of
	}
	return repo + "#" + strconv.Itoa(i.Number)
}

// SplitContext returns the parent of an issue and the open issues that block it
// or that it blocks, without the issues of the parts of its split.
func (c *Client) SplitContext(ctx context.Context, repo string, number int) (events.SplitContext, error) {
	var out events.SplitContext
	path := "/issues/" + strconv.Itoa(number)
	var parent issue
	err := c.get(ctx, repo, "/issues/{n}/parent", path+"/parent", &parent)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return out, err
	default:
		out.Parent = refName(repo, parent)
		for _, kind := range []string{"Feature", "Objective"} {
			if parent.isKind(strings.ToLower(kind)) {
				out.ParentKind = kind
			}
		}
	}
	for way, into := range map[string]*[]string{"blocked_by": &out.Blockers, "blocking": &out.Blocking} {
		found, err := list[linkedIssue](ctx, c, repo, "/issues/{n}/dependencies/"+way,
			path+"/dependencies/"+way+"?per_page=100")
		if err != nil {
			return events.SplitContext{}, err
		}
		for _, i := range found {
			part := false
			if strings.HasPrefix(i.Body, events.SplitPartPrefix(repo, number)) {
				if part, err = c.own(ctx, i.User, i.App); err != nil {
					return events.SplitContext{}, err
				}
			}
			if i.State == "open" && !part {
				*into = append(*into, refName(repo, i.issue))
			}
		}
	}
	return out, nil
}

// LinkSubIssue makes the issue a sub-issue of parent, <owner>/<repo>#<n>,
// unless it is one already.
func (c *Client) LinkSubIssue(ctx context.Context, parent, repo string, number int) error {
	m := blockerName.FindStringSubmatch(parent)
	if m == nil || m[1] == "" {
		return events.Refused("its parent " + strconv.Quote(parent) + " names no issue")
	}
	var has issue
	err := c.get(ctx, repo, "/issues/{n}/parent", "/issues/"+strconv.Itoa(number)+"/parent", &has)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return err
	case strings.EqualFold(refName(repo, has), parent):
		return nil
	default:
		return events.Refused("#" + strconv.Itoa(number) + " has another parent than the issue")
	}
	child, err := c.issue(ctx, repo, number)
	if errors.Is(err, ErrNotFound) {
		return events.Refused("#" + strconv.Itoa(number) + " is gone")
	}
	if err != nil {
		return err
	}
	err = c.post(ctx, m[1], "/issues/{n}/sub_issues", "/issues/"+m[2]+"/sub_issues",
		map[string]any{"sub_issue_id": child.ID})
	if invalid(err) {
		return events.Refused("GitHub refuses #" + strconv.Itoa(number) + " as a sub-issue of " + parent)
	}
	return err
}
