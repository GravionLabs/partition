// The branch and pull request of a release candidate (ADR 0008), and what
// stands between its commit and the default branch.

package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

type releasePull struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
}

func (c *Client) defaultBranch(ctx context.Context, repo string) (string, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.get(ctx, repo, "", "", &r); err != nil {
		return "", err
	}
	if r.DefaultBranch == "" {
		return "", fmt.Errorf("github: %s has no default branch", repo)
	}
	return r.DefaultBranch, nil
}

// branchHead returns the commit of a branch, empty when there is none.
func (rs *Releases) branchHead(ctx context.Context, repo, branch string) (string, error) {
	var ref struct {
		Object gitObject `json:"object"`
	}
	err := rs.client.get(ctx, repo, "/git/ref/heads/{branch}", "/git/ref/heads/"+branch, &ref)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return ref.Object.SHA, err
}

// releasePulls returns the pull requests of the branch into base, of the state.
func (rs *Releases) releasePulls(ctx context.Context, repo, branch, state string) ([]releasePull, error) {
	owner, _, _ := strings.Cut(repo, "/")
	return list[releasePull](ctx, rs.client, repo, "/pulls", "/pulls?state="+state+"&head="+url.QueryEscape(owner+":"+branch)+"&per_page=100")
}

// OpenRelease creates the branch at the commit, unless it is there, and the
// pull request from it into the default branch, unless one is there. A branch
// that GitHub does not let the app create is Refused; one at another commit is
// an error, since nothing is ever pushed to it.
func (rs *Releases) OpenRelease(ctx context.Context, repo, branch, sha, title, body string) (flow.ReleaseOpened, error) {
	var out flow.ReleaseOpened
	if !commit.MatchString(sha) {
		return out, fmt.Errorf("github: %q is no commit", sha)
	}
	head, err := rs.branchHead(ctx, repo, branch)
	if err != nil {
		return out, err
	}
	if head == "" {
		_, err := rs.client.writeRepo(ctx, scopeMerge, http.MethodPost, repo, "/git/refs", "/git/refs",
			map[string]string{"ref": "refs/heads/" + branch, "sha": sha})
		var limit *RateLimitError
		switch {
		case err == nil:
		case !errors.As(err, &limit) && (strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "HTTP 422")):
			out.Refused = err.Error()
			return out, nil
		default:
			return out, err
		}
	} else if head != sha {
		return out, fmt.Errorf("github: the branch %s of %s is at %s, not at %s", branch, repo, head, sha)
	}
	pulls, err := rs.releasePulls(ctx, repo, branch, "all")
	if err != nil {
		return out, err
	}
	if len(pulls) > 0 {
		out.Pull, out.URL = pulls[0].Number, pulls[0].HTMLURL
		return out, nil
	}
	base, err := rs.client.defaultBranch(ctx, repo)
	if err != nil {
		return out, err
	}
	a, err := rs.client.writeRepo(ctx, scopeMerge, http.MethodPost, repo, "/pulls", "/pulls",
		map[string]string{"title": title, "body": body, "head": branch, "base": base})
	if err != nil {
		return out, err
	}
	var created releasePull
	if err := json.Unmarshal(a.body, &created); err != nil {
		return out, fmt.Errorf("github: the release pull request of %s: %w", repo, err)
	}
	out.Pull, out.URL = created.Number, created.HTMLURL
	return out, nil
}

// ReadRelease reads the pull request of a candidate, the comparison
// <commit>...<default branch> and whether the commit changes workflow files.
func (rs *Releases) ReadRelease(ctx context.Context, repo string, pull int, sha string) (flow.ReleaseRead, error) {
	var out flow.ReleaseRead
	facts, err := NewPulls(rs.checks).PullFacts(ctx, repo, pull)
	if err != nil {
		return out, err
	}
	out.Head, out.Checks = facts.Head, facts.Checks
	out.Merged, out.Closed = facts.State == events.StateMerged, facts.State == events.StateClosed
	if out.Merged {
		var p struct {
			Commit string     `json:"merge_commit_sha"`
			At     *time.Time `json:"merged_at"`
		}
		if err := rs.client.get(ctx, repo, "/pulls/{number}", "/pulls/"+strconv.Itoa(pull), &p); err != nil {
			return out, err
		}
		out.MergeCommit = p.Commit
		if p.At != nil {
			out.MergedAt = p.At.UTC()
		}
		return out, nil
	}
	if out.Closed {
		return out, nil
	}
	base, err := rs.client.defaultBranch(ctx, repo)
	if err != nil {
		return out, err
	}
	var compare struct {
		Status string            `json:"status"`
		Files  []json.RawMessage `json:"files"`
	}
	if err := rs.client.get(ctx, repo, "/compare/{range}", "/compare/"+url.PathEscape(sha)+"..."+url.PathEscape(base)+"?per_page=1", &compare); err != nil {
		return out, err
	}
	switch compare.Status {
	case "ahead", "identical":
		out.Contained = true
	case "behind", "diverged":
		out.Changed = len(compare.Files) > 0
	default:
		return out, fmt.Errorf("github: the comparison of %s with %s of %s has no status", sha, base, repo)
	}
	at, main, err := rs.workflowTrees(ctx, repo, sha)
	if err != nil {
		return out, err
	}
	// A removed file counts as well.
	out.Workflows = !maps.Equal(at, main)
	return out, nil
}

// releaseMark starts the comment that says why partition closed a pull request.
const releaseMark = "<!-- partition:release-closed -->"

// CloseRelease closes the open pull request of the branch, with a comment of
// the reason, and deletes the branch. A repeated call repeats nothing.
func (rs *Releases) CloseRelease(ctx context.Context, repo, branch, reason string) error {
	if !strings.HasPrefix(branch, "partition/release-") {
		return fmt.Errorf("github: %q is no branch of a release", branch)
	}
	open, err := rs.releasePulls(ctx, repo, branch, "open")
	if err != nil {
		return err
	}
	for _, p := range open {
		n := strconv.Itoa(p.Number)
		comments, err := rs.client.comments(ctx, repo, p.Number)
		if err != nil {
			return err
		}
		said, err := rs.client.ownComment(ctx, comments, releaseMark)
		if err != nil {
			return err
		}
		if !said {
			if _, err := rs.client.writeRepo(ctx, scopeMerge, http.MethodPost, repo, "/issues/{n}/comments", "/issues/"+n+"/comments",
				map[string]string{"body": releaseMark + "\npartition closes this pull request: " + reason + "."}); err != nil {
				return err
			}
		}
		if _, err := rs.client.writeRepo(ctx, scopeMerge, http.MethodPatch, repo, "/pulls/{n}", "/pulls/"+n,
			map[string]string{"state": "closed"}); err != nil {
			return err
		}
	}
	head, err := rs.branchHead(ctx, repo, branch)
	if err != nil || head == "" {
		return err
	}
	_, err = rs.client.writeRepo(ctx, scopeMerge, http.MethodDelete, repo, "/git/refs/heads/{branch}", "/git/refs/heads/"+branch, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	// GitHub may have deleted it with the merge.
	if err != nil && strings.Contains(err.Error(), "Reference does not exist") {
		return nil
	}
	return err
}
