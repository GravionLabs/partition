package github

// The issues of the repairs of a red base that the dispatcher writes itself
// (ADR 0017), found again by the first line of their body.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// FindRedRepair returns the number of the issue that an app wrote with mark as
// its first line, and whether it is open; 0 when there is none.
func (c *Client) FindRedRepair(ctx context.Context, repo, mark string) (number int, open bool, err error) {
	found, err := list[proposalIssue](ctx, c, repo, "/issues", "/issues?state=all&labels=bug&sort=created&direction=desc&per_page=100")
	if err != nil {
		return 0, false, err
	}
	i := slices.IndexFunc(found, func(i proposalIssue) bool {
		return i.PullRequest == nil && i.User != nil && i.User.Type == "Bot" &&
			strings.HasPrefix(strings.ReplaceAll(i.Body, "\r\n", "\n"), mark+"\n")
	})
	if i < 0 {
		return 0, false, nil
	}
	return found[i].Number, found[i].State == "open", nil
}

// WithdrawRedRepair writes text on the issue and closes it as not planned.
// An issue that is closed or gone is left as it is.
func (c *Client) WithdrawRedRepair(ctx context.Context, repo string, number int, text string) error {
	i, err := c.issue(ctx, repo, number)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if i.State != "open" {
		return nil
	}
	n := strconv.Itoa(number)
	comments, err := c.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(comments, func(co comment) bool { return co.Body == text }) {
		if err := c.post(ctx, repo, "/issues/{n}/comments", "/issues/"+n+"/comments", map[string]any{"body": text}); err != nil {
			return err
		}
	}
	return c.write(ctx, http.MethodPatch, repo, "/issues/{n}", "/issues/"+n,
		map[string]any{"state": "closed", "state_reason": "not_planned"})
}
