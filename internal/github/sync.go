package github

// What the dispatcher asks for the sessions that resolve a conflict of a
// release pull request (#447): it reads and comments, and pushes nothing.

import (
	"context"
	"net/url"
	"strconv"
)

// Contains reports whether head contains the commit, as after a merge of it.
func (c *Client) Contains(ctx context.Context, repo, commit, head string) (bool, error) {
	var compare struct {
		Status string `json:"status"`
	}
	if err := c.get(ctx, repo, "/compare/{range}",
		"/compare/"+url.PathEscape(commit)+"..."+url.PathEscape(head)+"?per_page=1", &compare); err != nil {
		return false, err
	}
	return compare.Status == "ahead" || compare.Status == "identical", nil
}

// PullOpen reports whether the pull request is neither closed nor merged.
func (c *Client) PullOpen(ctx context.Context, repo string, pull int) (bool, error) {
	var p struct {
		State string `json:"state"`
	}
	if err := c.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(pull), &p); err != nil {
		return false, err
	}
	return p.State == "open", nil
}

// CommentRelease writes a comment that starts with mark on the pull request,
// unless one does already.
func (c *Client) CommentRelease(ctx context.Context, repo string, pull int, mark, body string) error {
	comments, err := c.comments(ctx, repo, pull)
	if err != nil {
		return err
	}
	if said, err := c.ownComment(ctx, comments, mark); err != nil || said {
		return err
	}
	path := "/issues/" + strconv.Itoa(pull) + "/comments"
	return c.post(ctx, repo, "/issues/{n}/comments", path, map[string]any{"body": mark + "\n" + body})
}
