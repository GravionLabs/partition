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
	"strconv"
	"strings"
	"time"
)

// CreateReplayBranch creates the branch at the commit. A branch that is there
// at that commit is done; one at another commit is an error.
func (r *Replays) CreateReplayBranch(ctx context.Context, repo, branch, commit string) error {
	_, err := r.client.writeRepo(ctx, scopeMerge, http.MethodPost, repo, "/git/refs", "/git/refs",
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
	switch found := r.client.get(ctx, repo, "/git/ref/heads/{branch}", "/git/ref/heads/"+escapeBranch(branch), &ref); {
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
func (r *Replays) CreateReplayIssue(ctx context.Context, repo, mark, title, body string, since time.Time) (int, error) {
	if number, err := r.FindReplayIssue(ctx, repo, mark, since); err != nil || number != 0 {
		return number, err
	}
	a, err := r.client.writeAnswer(ctx, http.MethodPost, repo, "/issues", "/issues", map[string]any{"title": title, "body": body})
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

// FindReplayIssue returns the issue of the app whose text ends with mark,
// changed since the time since; zero when there is none.
func (r *Replays) FindReplayIssue(ctx context.Context, repo, mark string, since time.Time) (int, error) {
	found, err := list[proposalIssue](ctx, r.client, repo, "/issues", "/issues?state=all&per_page=100&since="+
		url.QueryEscape(since.UTC().Format(time.RFC3339)))
	if err != nil {
		return 0, err
	}
	for _, i := range found {
		if i.PullRequest != nil || !strings.HasSuffix(strings.TrimSpace(i.Body), mark) {
			continue
		}
		// Anybody can write the mark into an issue of their own.
		own, err := r.client.own(ctx, i.User, i.App)
		if err != nil {
			return 0, err
		}
		if own {
			return i.Number, nil
		}
	}
	return 0, nil
}

// openReplayPulls returns the open pull requests of the repository that the
// query of its head or base names.
func (r *Replays) openReplayPulls(ctx context.Context, repo, side, branch string) ([]pull, error) {
	if side == "head" {
		owner, _, _ := strings.Cut(repo, "/")
		branch = owner + ":" + branch
	}
	return list[pull](ctx, r.client, repo, "/pulls", "/pulls?state=open&per_page=100&"+side+"="+url.QueryEscape(branch))
}

// CloseReplayPulls closes the open pull requests from the branch of the
// repository.
func (r *Replays) CloseReplayPulls(ctx context.Context, repo, head string) error {
	open, err := r.openReplayPulls(ctx, repo, "head", head)
	if err != nil {
		return err
	}
	for _, p := range open {
		if p.Head.Ref != head || p.fork(repo) {
			continue
		}
		if _, err := r.client.writeRepo(ctx, scopeMerge, http.MethodPatch, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(p.Number),
			map[string]string{"state": "closed"}); err != nil {
			return err
		}
	}
	return nil
}

// CloseReplayIssue closes the issue as not planned. One that is closed, gone or
// transferred is left alone.
func (r *Replays) CloseReplayIssue(ctx context.Context, repo string, number int) error {
	i, err := r.client.issue(ctx, repo, number)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if i.State != "open" || (i.repo() != "" && !strings.EqualFold(i.repo(), repo)) {
		return nil
	}
	return r.client.write(ctx, http.MethodPatch, repo, "/issues/{n}", "/issues/"+strconv.Itoa(number),
		map[string]any{"state": "closed", "state_reason": "not_planned"})
}

// DeleteReplayBranch deletes the branch; one that is gone is done. With a
// commit it deletes the branch only when it is at that commit. An open pull
// request from or into the branch keeps it, as GitHub would close that one.
func (r *Replays) DeleteReplayBranch(ctx context.Context, repo, branch, commit string) error {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	switch err := r.client.get(ctx, repo, "/git/ref/heads/{branch}", "/git/ref/heads/"+escapeBranch(branch), &ref); {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	case commit != "" && !strings.EqualFold(ref.Object.SHA, commit):
		return nil
	}
	for _, side := range []string{"base", "head"} {
		open, err := r.openReplayPulls(ctx, repo, side, branch)
		if err != nil {
			return err
		}
		if len(open) != 0 {
			return fmt.Errorf("github: the branch %s of %s is kept: the pull request #%d is open", branch, repo, open[0].Number)
		}
	}
	return r.client.deleteRef(ctx, repo, branch)
}

// ReplayText returns the title and the text of an issue of a replay set.
func (r *Replays) ReplayText(ctx context.Context, repo string, number int) (title, body string, labels []string, err error) {
	i, err := r.client.issue(ctx, repo, number)
	if err != nil {
		return "", "", nil, err
	}
	for _, l := range i.Labels {
		labels = append(labels, l.Name)
	}
	return i.Title, i.Body, labels, nil
}
