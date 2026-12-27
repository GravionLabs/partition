// The collecting issue of a refine run (#511), written with the app. Its body
// is only written, never read: only the first lines of the bodies count, by
// which it and its comments are found again.

package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// RefinedIssue reads an issue of a run as it is now. One that is gone or moved
// is no error.
func (c *Client) RefinedIssue(ctx context.Context, repo string, number int) (events.RefinedIssue, error) {
	i, err := c.RefineIssue(ctx, repo, number)
	if errors.Is(err, ErrNotFound) {
		return events.RefinedIssue{Gone: true}, nil
	}
	if err != nil {
		return events.RefinedIssue{}, err
	}
	return events.RefinedIssue{Title: i.Title, Body: i.Body, Open: i.State == "open",
		Labels: i.Labels}, nil
}

// FindRefinement returns the number of the issue of the app, updated since the
// time, whose first line is mark, or zero. It asks for no label, since a person
// may take it off.
func (c *Client) FindRefinement(ctx context.Context, repo, mark string, since time.Time) (int, error) {
	issues, err := list[proposalIssue](ctx, c, repo, "/issues",
		"/issues?state=all&since="+url.QueryEscape(since.UTC().Format(time.RFC3339))+"&per_page=100")
	if err != nil {
		return 0, err
	}
	found := 0
	for _, i := range issues {
		if i.PullRequest != nil || events.FirstLine(i.Body) != mark || found != 0 && i.Number >= found {
			continue
		}
		own, err := c.own(ctx, i.User, i.App)
		if err != nil {
			return 0, err
		}
		if own {
			found = i.Number
		}
	}
	return found, nil
}

// SetIssueBody writes the body of an issue anew.
func (c *Client) SetIssueBody(ctx context.Context, repo string, number int, body string) error {
	return c.write(ctx, http.MethodPatch, repo, "/issues/{n}", "/issues/"+strconv.Itoa(number),
		map[string]any{"body": body})
}

// CommentRefinement writes a comment, unless a comment of the app has its first
// line already, so a repeated call repeats nothing.
func (c *Client) CommentRefinement(ctx context.Context, repo string, number int, body string) error {
	comments, err := c.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	for _, co := range comments {
		if events.FirstLine(co.Body) != events.FirstLine(body) {
			continue
		}
		if own, err := c.own(ctx, co.User, co.App); err != nil || own {
			return err
		}
	}
	return c.post(ctx, repo, "/issues/{n}/comments", "/issues/"+strconv.Itoa(number)+"/comments",
		map[string]any{"body": body})
}
