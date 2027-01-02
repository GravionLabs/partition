package github

// The open issues of a repository as a person reads them before they hand one
// over (docs/read.md). Both readers, rest and pinax, take them from here: the
// reads of the reader go by the accept label only.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// OpenIssues reads every open issue of a repository, by number, without the
// pull requests, each with the hash of its title and text. Refine and Refined
// are not set.
func (is *Issues) OpenIssues(ctx context.Context, repo string) ([]protocol.ReadListedIssue, error) {
	found, err := list[issue](ctx, is.client, repo, "/issues", "/issues?state=open&per_page=100")
	if err != nil {
		return nil, err
	}
	out := []protocol.ReadListedIssue{}
	seen := map[int]bool{}
	for _, i := range found {
		// A page may repeat one when an issue is opened during the read.
		if i.PullRequest != nil || seen[i.Number] {
			continue
		}
		seen[i.Number] = true
		out = append(out, protocol.ReadListedIssue{
			Number: i.Number, Title: i.Title, Labels: i.labelNames(), CreatedAt: i.CreatedAt.UTC(),
			TextSHA256: protocol.TextSHA256(i.Title, i.Body),
		})
	}
	slices.SortFunc(out, func(a, b protocol.ReadListedIssue) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}

// OpenIssue reads the text of an open issue, with the hash of the ready mark,
// and its labels. The error is ErrNotFound for none, for a closed one, a pull
// request and one that moved to another repository. Version, Repo, ReadAt and
// Refinement are not set.
func (is *Issues) OpenIssue(ctx context.Context, repo string, number int) (protocol.ReadOpenIssue, []string, error) {
	var none protocol.ReadOpenIssue
	i, err := is.client.issue(ctx, repo, number)
	if err != nil {
		return none, nil, err
	}
	if i.PullRequest != nil || i.State != "open" || i.repo() != "" && !strings.EqualFold(i.repo(), repo) {
		return none, nil, fmt.Errorf("github: %s is no open issue: %w", store.ItemRef{Repo: repo, Number: number}, ErrNotFound)
	}
	return protocol.ReadOpenIssue{
		Number: number, Title: i.Title, Body: i.Body, BodySHA256: bodyHash(i.Body),
	}, i.labelNames(), nil
}
