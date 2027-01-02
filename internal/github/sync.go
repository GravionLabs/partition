package github

// What the dispatcher asks for the sessions that resolve a conflict of a
// release pull request (#447): it reads and comments, and pushes nothing.

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Contains reports whether head contains the commit, as after a merge of it.
func (ps *Pulls) Contains(ctx context.Context, repo, commit, head string) (bool, error) {
	var compare struct {
		Status string `json:"status"`
	}
	if err := ps.client.get(ctx, repo, "/compare/{range}",
		"/compare/"+url.PathEscape(commit)+"..."+url.PathEscape(head)+"?per_page=1", &compare); err != nil {
		return false, err
	}
	return compare.Status == "ahead" || compare.Status == "identical", nil
}

// PullOpen reports whether the pull request is neither closed nor merged.
func (ps *Pulls) PullOpen(ctx context.Context, repo string, pull int) (bool, error) {
	var p struct {
		State string `json:"state"`
	}
	if err := ps.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(pull), &p); err != nil {
		return false, err
	}
	return p.State == "open", nil
}

// CommentRelease writes a comment that starts with mark on the pull request,
// unless one does already.
func (ps *Pulls) CommentRelease(ctx context.Context, repo string, pull int, mark, body string) error {
	return ps.client.commentOnce(ctx, scopePulls, repo, pull, mark, body)
}

// commentOnce writes a comment that starts with mark on an issue, with
// scopeIssues, or on a pull request, with scopePulls, unless the app has
// written one with the mark already.
func (c *Client) commentOnce(ctx context.Context, s scope, repo string, number int, mark, body string) error {
	comments, err := c.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	if said, err := c.ownComment(ctx, comments, mark); err != nil || said {
		return err
	}
	_, err = c.writeRepo(ctx, s, http.MethodPost, repo, "/issues/{n}/comments",
		"/issues/"+strconv.Itoa(number)+"/comments", map[string]any{"body": mark + "\n" + body})
	return err
}
