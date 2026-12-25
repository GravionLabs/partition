// The answers of persons in a collecting issue of a refine run (#513).

package github

import (
	"context"
	"slices"

	"github.com/GravionLabs/partition/internal/events"
)

// observeAnswers appends refine.commented for each new comment of an author
// with write access in an open collecting issue. A comment of anyone else or
// of an app appends nothing, and neither does a later edit, since the key is
// one per comment. The caller holds the lock of the issue.
func (s *Source) observeAnswers(ctx context.Context, via Via, repo string, number int, i issue) error {
	if s.collecting == nil || i.State != "open" {
		return nil
	}
	_, set := s.pin(ctx)
	if name, ok := set.Name(repo); ok {
		repo = name
	}
	collecting, err := s.collecting(ctx, repo)
	if err != nil || !slices.Contains(collecting, number) {
		return err
	}
	comments, err := s.client.comments(ctx, repo, number)
	if err != nil {
		return err
	}
	for _, co := range comments {
		if co.User == nil || co.User.Login == "" || co.User.Type == "Bot" || s.client.ownMark(co) {
			continue
		}
		key := events.RefineCommentKey(repo, number, co.ID)
		if seen, err := s.log.EventByKey(ctx, events.SourceGitHub, key); err != nil {
			return err
		} else if seen != nil {
			continue
		}
		writes, err := s.client.writeAccess(ctx, repo, co)
		if err != nil {
			return err
		}
		if !writes {
			continue
		}
		if err := s.emit(ctx, via, events.RefineCommented, key, nil, events.RefineComment{
			Repo: repo, Issue: number, ID: co.ID, Author: co.User.Login, Text: co.Body, At: co.CreatedAt.UTC(),
			Edited: co.UpdatedAt.After(co.CreatedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}
