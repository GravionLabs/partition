// The writes of a replay run. Each is found again after a stop, so it happens
// once.

package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CreateReplayBranch creates the branch at the commit. A branch that is there
// at that commit is done; one at another commit is an error.
func (c *Client) CreateReplayBranch(ctx context.Context, repo, branch, commit string) error {
	_, err := c.writeRepo(ctx, scopeMerge, http.MethodPost, repo, "/git/refs", "/git/refs",
		map[string]string{"ref": "refs/heads/" + branch, "sha": commit})
	var refused *statusError
	if !errors.As(err, &refused) || refused.status != http.StatusUnprocessableEntity {
		return err
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	switch found := c.get(ctx, repo, "/git/ref/heads/{branch}", "/git/ref/heads/"+escapeBranch(branch), &ref); {
	case errors.Is(found, ErrNotFound):
		return err
	case found != nil:
		return found
	case !strings.EqualFold(ref.Object.SHA, commit):
		return fmt.Errorf("github: the branch %s of %s is there at another commit than %s", branch, repo, commit)
	}
	return nil
}

// CreateReplayIssue returns the issue of the app whose text ends with mark,
// changed since the time since, else it creates it with the title and body.
func (c *Client) CreateReplayIssue(ctx context.Context, repo, mark, title, body string, since time.Time) (int, error) {
	found, err := list[proposalIssue](ctx, c, repo, "/issues", "/issues?state=all&per_page=100&since="+
		url.QueryEscape(since.UTC().Format(time.RFC3339)))
	if err != nil {
		return 0, err
	}
	for _, i := range found {
		if i.PullRequest != nil || !strings.HasSuffix(strings.TrimSpace(i.Body), mark) {
			continue
		}
		// Anybody can write the mark into an issue of their own.
		own, err := c.own(ctx, i.User, i.App)
		if err != nil {
			return 0, err
		}
		if own {
			return i.Number, nil
		}
	}
	a, err := c.writeAnswer(ctx, http.MethodPost, repo, "/issues", "/issues", map[string]any{"title": title, "body": body})
	if err != nil {
		return 0, err
	}
	var created struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(a.body, &created); err != nil {
		return 0, fmt.Errorf("github: the new issue of %s: %w", repo, err)
	}
	return created.Number, nil
}

// ReplayText returns the title and the text of an issue of a replay set.
func (c *Client) ReplayText(ctx context.Context, repo string, number int) (title, body string, labels []string, err error) {
	i, err := c.issue(ctx, repo, number)
	if err != nil {
		return "", "", nil, err
	}
	for _, l := range i.Labels {
		labels = append(labels, l.Name)
	}
	return i.Title, i.Body, labels, nil
}
