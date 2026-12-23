package github

// The proposals of the dispatcher: issues with the label of a proposal and
// nothing that releases them, found again by the first line of their body.

import (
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
	Body          string     `json:"body"`
	State         string     `json:"state"`
	StateReason   string     `json:"state_reason"`
	ClosedAt      *time.Time `json:"closed_at"`
	RepositoryURL string     `json:"repository_url"`
	PullRequest   *struct{}  `json:"pull_request"`
	User          *struct {
		Type string `json:"type"`
	} `json:"user"`
}

// proposal returns the issue as a proposal. Anybody can write the mark into an
// issue of their own, so only that of an app counts.
func (i proposalIssue) proposal() (events.ProposalIssue, bool) {
	if i.PullRequest != nil || i.User == nil || i.User.Type != "Bot" {
		return events.ProposalIssue{}, false
	}
	mark, ok := events.ParseProposalMark(i.Body)
	if !ok {
		return events.ProposalIssue{}, false
	}
	p := events.ProposalIssue{Number: i.Number, Open: i.State == "open", StateReason: i.StateReason, Mark: mark}
	if i.ClosedAt != nil {
		p.ClosedAt = i.ClosedAt.UTC()
	}
	return p, true
}

// Proposals returns the proposals of a repository: those with the label, and
// those of known that the list does not hold, since a person may take the
// label off. One of known that is gone or transferred is left out.
func (c *Client) Proposals(ctx context.Context, repo string, known []int) ([]events.ProposalIssue, error) {
	issues, err := list[proposalIssue](ctx, c, repo, "/issues", "/issues?state=all&labels="+
		url.QueryEscape(config.ProposalLabel)+"&sort=created&direction=asc&per_page=100")
	if err != nil {
		return nil, err
	}
	var out []events.ProposalIssue
	var listed []int
	for _, i := range issues {
		if p, ok := i.proposal(); ok {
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
		if p, ok := i.proposal(); ok {
			out = append(out, p)
		}
	}
	return out, nil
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
