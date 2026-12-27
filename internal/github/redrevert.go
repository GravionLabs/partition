package github

// The reads and writes of the revert the dispatcher makes itself
// (docs/github-app.md#a-merge-that-is-taken-back): opened and merged with the
// token that may write contents and pull requests.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// revertBranch is the branch GitHub names for a revert.
var revertBranch = regexp.MustCompile(`^revert-[0-9]+-`)

// CommitChecks reads the checks of a commit as readBase does of the head.
func (c *Client) CommitChecks(ctx context.Context, repo, sha string) (events.CommitChecks, error) {
	if !commit.MatchString(sha) {
		return events.CommitChecks{}, fmt.Errorf("github: %q is no commit", sha)
	}
	state, err := c.readChecks(ctx, repo, sha)
	if err != nil {
		return events.CommitChecks{}, err
	}
	return events.CommitChecks{Conclusion: baseConclusion(state.states), Failed: state.failed, Passed: state.passed}, nil
}

// RevertSource reads a merged pull request and the files it touches. A branch
// GitHub named revert-<n>-… makes it a revert itself.
func (c *Client) RevertSource(ctx context.Context, repo string, number int) (events.RevertSource, error) {
	var p restPull
	if err := c.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return events.RevertSource{}, err
	}
	out := events.RevertSource{Merged: p.revert().State == RevertMerged, IsRevert: revertBranch.MatchString(p.Head.Ref)}
	if out.Merged {
		out.Commit = p.MergeSHA
	}
	facts, err := c.PullFacts(ctx, repo, number)
	if err != nil {
		return out, err
	}
	out.Files, out.Gone, out.Why, err = c.PullFiles(ctx, repo, number, facts)
	return out, err
}

// ownRevert finds the revert of m the app opened. A pull request of anybody
// else with the mark is none: it would be merged without a review.
func (c *Client) ownRevert(ctx context.Context, m MergedPull) (*RevertPull, error) {
	var pulls []restPull
	if err := c.get(ctx, m.repo, "/pulls", "/pulls?state=all&sort=created&direction=desc&per_page=100&base="+
		url.QueryEscape(m.Base), &pulls); err != nil {
		return nil, err
	}
	for _, p := range pulls {
		if !strings.HasPrefix(p.Body, revertMark(m.Number)) || p.fork(m.repo) || p.User == nil {
			continue
		}
		own, err := c.own(ctx, &author{Login: p.User.Login, Type: p.User.Type}, nil)
		if err != nil {
			return nil, err
		}
		if r := p.revert(); own && r.State != RevertClosed {
			return &r, nil
		}
	}
	return nil, nil
}

// OpenRevert is Revert for the dispatcher: it finds the revert the app opened
// before, and any answer of GitHub that refuses it, as a conflict, is
// events.ErrRevertImpossible.
func (c *Client) OpenRevert(ctx context.Context, repo string, pull int, item store.ItemRef, reason string) (int, string, error) {
	m, err := c.MergedPull(ctx, repo, pull)
	if err != nil {
		return 0, "", err
	}
	found, err := c.ownRevert(ctx, m)
	if err != nil {
		return 0, "", err
	}
	if found != nil {
		return found.Number, found.URL, nil
	}
	opened, err := c.Revert(ctx, m, item, reason)
	var conflict *ConflictError
	var answered *graphqlError
	if errors.As(err, &conflict) || errors.As(err, &answered) {
		return 0, "", fmt.Errorf("%w: %w", events.ErrRevertImpossible, err)
	}
	if err != nil {
		return 0, "", err
	}
	return opened.Number, opened.URL, nil
}

// MergeRevert is Merge; a refusal of GitHub, such as for a review a ruleset
// requires, is events.ErrRevertImpossible.
func (c *Client) MergeRevert(ctx context.Context, repo string, number int, head, method string) (string, error) {
	if method == "" {
		method = "squash"
	}
	sha, err := c.Merge(ctx, repo, number, head, method)
	var refused *statusError
	if errors.As(err, &refused) && (refused.status == http.StatusMethodNotAllowed ||
		refused.status == http.StatusConflict || refused.status == http.StatusUnprocessableEntity) {
		return "", fmt.Errorf("%w: %w", events.ErrRevertImpossible, err)
	}
	return sha, err
}

// PutBackReverted is PutBack with the revert by its number and address.
func (c *Client) PutBackReverted(ctx context.Context, item store.ItemRef, labels []string, revert int, link, reason string) error {
	return c.PutBack(ctx, item, labels, RevertPull{Number: revert, URL: link}, reason)
}
