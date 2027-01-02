// The deletion of the branch of a merged pull request.

package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DeleteMergedBranch deletes the head branch of the merged pull request number
// with the token that may write contents and pull requests. It returns the
// name of the branch and, when it keeps the branch, why: it is of another
// repository, it is the default branch or base, it is protected, another open
// pull request is from it or into it, or it is no longer at the merged commit.
// A branch that is gone already, and a pull request that was closed without a
// merge, leave nothing to do. GitHub deletes a ref without a condition on its
// commit, so the ref is read right before.
func (ps *Pulls) DeleteMergedBranch(ctx context.Context, repo string, number int, base string) (string, string, error) {
	var p pull
	if err := ps.client.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return "", "", err
	}
	branch := p.Head.Ref
	switch {
	case !p.Merged && p.State == "open":
		// GitHub may not show a merge that just happened.
		return branch, "", errors.New("github: pull request " + repo + "#" + strconv.Itoa(number) + " is not shown as merged yet")
	case !p.Merged:
		return branch, "the pull request was closed without a merge", nil
	case p.fork(repo):
		return branch, "it is in another repository", nil
	case branch == base:
		return branch, "it is the base of the repository", nil
	}
	standard, err := ps.client.defaultBranch(ctx, repo)
	if err != nil {
		return branch, "", err
	}
	if branch == standard {
		return branch, "it is the default branch", nil
	}
	parts := strings.Split(branch, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	path := strings.Join(parts, "/")
	var info struct {
		// Protected is also set by a ruleset.
		Protected bool `json:"protected"`
	}
	switch err := ps.client.get(ctx, repo, "/branches/{branch}", "/branches/"+path, &info); {
	case errors.Is(err, ErrNotFound):
		return branch, "", nil
	case err != nil:
		return branch, "", err
	case info.Protected:
		return branch, "it is protected", nil
	}
	owner, _, _ := strings.Cut(repo, "/")
	for _, other := range []struct{ query, kept string }{
		{"base=" + url.QueryEscape(branch), "an open pull request is into it"},
		{"head=" + url.QueryEscape(owner+":"+branch), "an open pull request is from it"},
	} {
		open, err := list[pull](ctx, ps.client, repo, "/pulls", "/pulls?state=open&per_page=100&"+other.query)
		if err != nil {
			return branch, "", err
		}
		for _, o := range open {
			if o.Number != number {
				return branch, other.kept, nil
			}
		}
	}
	head, err := ps.client.refHead(ctx, repo, branch)
	switch {
	case errors.Is(err, ErrNotFound):
		return branch, "", nil
	case err != nil:
		return branch, "", err
	case head != p.Head.SHA:
		return branch, "it moved on to " + head + " since the merge of " + p.Head.SHA, nil
	}
	_, err = ps.client.writeRepo(ctx, scopeMerge, http.MethodDelete, repo, "/git/refs/heads/{branch}", "/git/refs/heads/"+path, nil)
	// GitHub may have deleted it meanwhile.
	if errors.Is(err, ErrNotFound) || err != nil && strings.Contains(err.Error(), "Reference does not exist") {
		err = nil
	}
	return branch, "", err
}
