package github

// The ready mark the dispatcher writes with the app for a release it recorded
// (ADR 0009). The reader counts it in countingMark (tracker.go).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// releaseLine ends the mark of the release whose record is at the position.
func releaseLine(record int64) string { return fmt.Sprintf("(record %d)", record) }

// ownMark reports whether the app of the client wrote the comment. Its id is
// the App ID or the client ID, whichever the client was given.
func (c *Client) ownMark(co comment) bool {
	return c.appID != "" && co.User != nil && co.User.Type == "Bot" && co.App != nil &&
		(strconv.FormatInt(co.App.ID, 10) == c.appID || co.App.ClientID == c.appID)
}

// WriteReleaseMark writes the accept label, the first of the names unless the
// issue has one of them or none is named, and then, with the app, the ready
// mark of the release recorded at the position. A mark of this record that is
// there already says that both were written: nothing is added, so a label a
// person removed since stays off. An issue that is closed, gone or has another
// text than released gets nothing; the error is then events.ErrReleaseEnded.
func (c *Client) WriteReleaseMark(ctx context.Context, item store.ItemRef, bodySHA256 string, accept []string, record int64) error {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: the issue is gone", events.ErrReleaseEnded)
	}
	if err != nil {
		return err
	}
	switch {
	case i.PullRequest != nil:
		return fmt.Errorf("%w: it is a pull request", events.ErrReleaseEnded)
	case i.repo() != "" && !strings.EqualFold(i.repo(), item.Repo):
		return fmt.Errorf("%w: the issue moved", events.ErrReleaseEnded)
	case i.State != "open":
		return fmt.Errorf("%w: the issue is closed", events.ErrReleaseEnded)
	case bodyHash(i.Body) != bodySHA256:
		return fmt.Errorf("%w: the text changed", events.ErrReleaseEnded)
	}
	comments, err := c.comments(ctx, item.Repo, item.Number)
	if err != nil {
		return err
	}
	for _, co := range comments {
		if c.ownMark(co) && markedHash(co.Body) == bodySHA256 && strings.HasSuffix(co.Body, releaseLine(record)) {
			return nil
		}
	}
	n := strconv.Itoa(item.Number)
	// The label comes first, so that the mark says that both are there.
	if len(accept) > 0 && !slices.ContainsFunc(accept, i.hasLabel) {
		if err := c.post(ctx, item.Repo, "/issues/{n}/labels", "/issues/"+n+"/labels",
			map[string]any{"labels": accept[:1]}); err != nil {
			return err
		}
	}
	// A new comment each time: the last mark that counts decides.
	body := fmt.Sprintf("<!-- ready: sha256=%s -->\nReady: released by a person, marked by the dispatcher of partition %s",
		bodySHA256, releaseLine(record))
	return c.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments", map[string]any{"body": body})
}
