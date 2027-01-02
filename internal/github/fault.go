package github

// The issues of the faults of a release candidate or a repair session: issues
// with the label bug and nothing that releases them, and comments on the issues
// that have a fault already, both found again by the first line of their text.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// FaultIssues returns the issues of the app with the mark of a fault of the
// release or item that the mark of names, updated since, and those of known
// with or without it. A zero since lists none. One that is gone, transferred or
// a pull request is left out.
func (rs *Releases) FaultIssues(ctx context.Context, repo string, of events.FaultMark, since time.Time, known []int) ([]events.FaultIssue, error) {
	var out []events.FaultIssue
	var listed []int
	add := func(i proposalIssue) error {
		f := events.FaultIssue{Number: i.Number, Open: i.State == "open"}
		// Anybody can write the mark into an issue of their own.
		if mark, ok := events.ParseFaultMark(i.Body); ok && mark.SameSource(of) {
			own, err := rs.client.own(ctx, i.User, i.App)
			if err != nil {
				return err
			}
			if own {
				f.Mark = mark
			}
		}
		out, listed = append(out, f), append(listed, f.Number)
		return nil
	}
	if !since.IsZero() {
		issues, err := list[proposalIssue](ctx, rs.client, repo, "/issues",
			"/issues?state=all&since="+url.QueryEscape(since.UTC().Format(time.RFC3339))+"&per_page=100")
		if err != nil {
			return nil, err
		}
		for _, i := range issues {
			if _, ok := events.ParseFaultMark(i.Body); ok && i.PullRequest == nil {
				if err := add(i); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, n := range known {
		if slices.Contains(listed, n) {
			continue
		}
		var i proposalIssue
		err := rs.client.get(ctx, repo, "/issues/{n}", "/issues/"+strconv.Itoa(n), &i)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if _, after, ok := strings.Cut(i.RepositoryURL, "/repos/"); i.PullRequest != nil || ok && !strings.EqualFold(after, repo) {
			continue
		}
		if err := add(i); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CreateFault creates the issue of a fault and returns its number.
func (rs *Releases) CreateFault(ctx context.Context, repo string, issue events.NewProposal) (int, error) {
	return rs.client.CreateProposal(ctx, repo, issue)
}

// CommentFault comments on an issue, unless a comment of the app starts with the
// mark already, so a repeated call repeats nothing.
func (rs *Releases) CommentFault(ctx context.Context, repo string, number int, mark events.FaultMark, body string) error {
	comments, err := rs.client.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	for _, co := range comments {
		if found, ok := events.ParseFaultMark(co.Body); !ok || found != mark {
			continue
		}
		if own, err := rs.client.own(ctx, co.User, co.App); err != nil || own {
			return err
		}
	}
	n := strconv.Itoa(number)
	if err := rs.client.post(ctx, repo, "/issues/{n}/comments", "/issues/"+n+"/comments", map[string]any{"body": body}); err != nil {
		return fmt.Errorf("github: the comment on #%d of %s: %w", number, repo, err)
	}
	return nil
}
