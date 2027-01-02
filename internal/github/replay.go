package github

// The reads of partition replay check. None of them writes.

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// Replays is what a replay run reads and writes on GitHub, with the calls of the
// client.
type Replays struct {
	client *Client
	pulls  *Pulls
}

// NewReplays returns the replays on top of the client of the pull requests.
func NewReplays(pulls *Pulls) *Replays { return &Replays{client: pulls.client, pulls: pulls} }

// ReplayIssue is what a replay asks of an issue.
type ReplayIssue struct {
	Closed, PullRequest bool
}

// ReplayIssue reads an issue of a replay set; ErrNotFound when the repository
// has none of that number, also one that was moved away.
func (r *Replays) ReplayIssue(ctx context.Context, repo string, number int) (ReplayIssue, error) {
	i, err := r.client.issue(ctx, repo, number)
	if err != nil {
		return ReplayIssue{}, err
	}
	if from := i.repo(); from != "" && !strings.EqualFold(from, repo) {
		return ReplayIssue{}, ErrNotFound
	}
	return ReplayIssue{Closed: i.State == "closed", PullRequest: i.PullRequest != nil}, nil
}

// HasCommit says whether the repository has the commit with this full id.
func (r *Replays) HasCommit(ctx context.Context, repo, sha string) (bool, error) {
	found, _, err := r.pulls.Commit(ctx, repo, sha)
	// GitHub answers 422 to an id that names no commit.
	var status *statusError
	switch {
	case errors.Is(err, ErrNotFound), errors.As(err, &status) && status.status == http.StatusUnprocessableEntity:
		return false, nil
	case err != nil:
		return false, err
	}
	// A branch can be named as a commit id.
	return strings.EqualFold(found, sha), nil
}
