package github

import (
	"context"
	"encoding/json"
	"errors"
)

// MaxKnownIssues bounds each of the two lists of KnownIssues.
const MaxKnownIssues = 500

// KnownIssue is an issue of a repository by number and title.
type KnownIssue struct {
	Number int
	Title  string
}

// KnownIssueList is the issues of one kind, the newest first; More says that
// there are others that were left out.
type KnownIssueList struct {
	Issues []KnownIssue
	More   bool
}

// errEnough ends a reading of pages.
var errEnough = errors.New("github: enough issues")

// KnownIssues returns what is known of a repository: its open issues and those
// closed as not planned, each at most MaxKnownIssues.
func (is *Issues) KnownIssues(ctx context.Context, repo string) (open, declined KnownIssueList, err error) {
	if open, err = is.knownIssues(ctx, repo, "open", ""); err != nil {
		return open, declined, err
	}
	declined, err = is.knownIssues(ctx, repo, "closed", "not_planned")
	return open, declined, err
}

func (is *Issues) knownIssues(ctx context.Context, repo, state, reason string) (KnownIssueList, error) {
	var out KnownIssueList
	err := is.client.pages(ctx, repo, "/issues", "/issues?state="+state+"&sort=created&direction=desc&per_page=100", false,
		func(body []byte) error {
			var page []struct {
				Number      int    `json:"number"`
				Title       string `json:"title"`
				StateReason string `json:"state_reason"`
				// PullRequest is set for a pull request, which the list holds too.
				PullRequest *struct{} `json:"pull_request"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			for _, i := range page {
				if i.PullRequest != nil || (reason != "" && i.StateReason != reason) {
					continue
				}
				if len(out.Issues) == MaxKnownIssues {
					out.More = true
					return errEnough
				}
				out.Issues = append(out.Issues, KnownIssue{Number: i.Number, Title: i.Title})
			}
			return nil
		})
	if errors.Is(err, errEnough) {
		err = nil
	}
	return out, err
}
