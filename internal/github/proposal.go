package github

// The proposals of the dispatcher: issues with the label of a proposal and
// nothing that releases them, found again by the first line of their body.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
)

type proposalIssue struct {
	Number        int        `json:"number"`
	Title         string     `json:"title"`
	CreatedAt     time.Time  `json:"created_at"`
	Labels        []label    `json:"labels"`
	Body          string     `json:"body"`
	State         string     `json:"state"`
	StateReason   string     `json:"state_reason"`
	ClosedAt      *time.Time `json:"closed_at"`
	RepositoryURL string     `json:"repository_url"`
	PullRequest   *struct{}  `json:"pull_request"`
	User          *author    `json:"user"`
	App           *viaApp    `json:"performed_via_github_app"`
}

// proposal returns the issue as a proposal. Anybody can write the mark into an
// issue of their own, so only that of the app counts.
func (c *Client) proposal(ctx context.Context, i proposalIssue) (events.ProposalIssue, bool, error) {
	mark, ok := events.ParseProposalMark(i.Body)
	if !ok || i.PullRequest != nil {
		return events.ProposalIssue{}, false, nil
	}
	if own, err := c.own(ctx, i.User, i.App); err != nil || !own {
		return events.ProposalIssue{}, false, err
	}
	p := i.state()
	p.Mark = mark
	return p, true, nil
}

// state is the issue without a mark.
func (i proposalIssue) state() events.ProposalIssue {
	p := events.ProposalIssue{Number: i.Number, Open: i.State == "open", StateReason: i.StateReason,
		IssueTitle: i.Title, CreatedAt: i.CreatedAt.UTC(),
		Refining: issue{Labels: i.Labels}.hasLabel(config.RefinementLabel)}
	if i.ClosedAt != nil {
		p.ClosedAt = i.ClosedAt.UTC()
	}
	return p
}

// Proposals returns the proposals of a repository: those with one of the names
// of the label and the mark, and those of known, with or without either, since a person may take the
// label off or change the body. One of known may come without a mark: the
// caller has recorded what it held. One that is gone or transferred is left out.
func (c *Client) Proposals(ctx context.Context, repo string, names []string, known []int) ([]events.ProposalIssue, error) {
	var issues []proposalIssue
	seen := map[int]bool{}
	for _, name := range names {
		found, err := list[proposalIssue](ctx, c, repo, "/issues", "/issues?state=all&labels="+
			url.QueryEscape(name)+"&sort=created&direction=asc&per_page=100")
		if err != nil {
			return nil, err
		}
		for _, i := range found {
			if !seen[i.Number] {
				seen[i.Number], issues = true, append(issues, i)
			}
		}
	}
	slices.SortStableFunc(issues, func(a, b proposalIssue) int { return cmp.Compare(a.Number, b.Number) })
	var out []events.ProposalIssue
	var listed []int
	for _, i := range issues {
		p, ok, err := c.proposal(ctx, i)
		if err != nil {
			return nil, err
		}
		if !ok && slices.Contains(known, i.Number) {
			p, ok = i.state(), true
		}
		if ok {
			out, listed = append(out, p), append(listed, p.Number)
		}
	}
	for _, n := range known {
		if slices.Contains(listed, n) {
			continue
		}
		var i proposalIssue
		err := c.get(ctx, repo, "/issues/{n}", fmt.Sprintf("/issues/%d", n), &i)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if _, after, ok := strings.Cut(i.RepositoryURL, "/repos/"); ok && !strings.EqualFold(after, repo) {
			continue
		}
		p, ok, err := c.proposal(ctx, i)
		if err != nil {
			return nil, err
		}
		if !ok {
			p = i.state()
		}
		out = append(out, p)
	}
	return out, nil
}

// CommentProposal writes a comment that starts with mark on the issue of a
// proposal, unless one does already.
func (c *Client) CommentProposal(ctx context.Context, repo string, number int, mark, body string) error {
	if err := c.commentOnce(ctx, scopeIssues, repo, number, mark, body); err != nil {
		return fmt.Errorf("github: the comment on #%d of %s: %w", number, repo, err)
	}
	return nil
}

// CreateProposal creates the issue of a proposal and returns its number.
func (c *Client) CreateProposal(ctx context.Context, repo string, p events.NewProposal) (int, error) {
	a, err := c.writeAnswer(ctx, http.MethodPost, repo, "/issues", "/issues",
		map[string]any{"title": p.Title, "body": p.Body, "labels": p.Labels})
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
