package github

import (
	"context"
	"errors"
	"strconv"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// heads returns the last head event of each pull request.
func (s *Source) heads(ctx context.Context, repo string) (map[int]store.Event, error) {
	return s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.PullOpened, events.PullHeadChanged)
}

// observePull reads a pull request and appends its head, or how it ended. A
// delivery may be old: its payload would set the head back to one before.
func (s *Source) observePull(ctx context.Context, via Via, repo string, number int) error {
	defer s.lock(repo, number)()
	return s.appendPull(ctx, via, repo, number)
}

// appendPull is observePull with the lock of the pull request held.
func (s *Source) appendPull(ctx context.Context, via Via, repo string, number int) error {
	var p pull
	err := s.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(number), &p)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil
	case err != nil:
		return err
	case p.Number != number || p.Head.SHA == "":
		return errors.New("github: a pull request needs a number and a head")
	case p.State == "closed":
		return s.appendClosed(ctx, via, repo, p)
	}
	return s.appendHead(ctx, via, repo, p)
}

// observeHead appends the head of an open pull request: pull_request.opened
// for the first one the log sees, else pull_request.head_changed.
func (s *Source) observeHead(ctx context.Context, via Via, repo string, p pull) error {
	if p.Number <= 0 || p.Head.SHA == "" {
		return errors.New("github: a pull request needs a number and a head")
	}
	defer s.lock(repo, p.Number)()
	return s.appendHead(ctx, via, repo, p)
}

// appendHead is observeHead with the lock of the pull request held.
func (s *Source) appendHead(ctx context.Context, via Via, repo string, p pull) error {
	heads, err := s.heads(ctx, repo)
	if err != nil {
		return err
	}
	typ := events.PullOpened
	if _, seen := heads[p.Number]; seen {
		typ = events.PullHeadChanged
	}
	item, err := s.itemOf(ctx, repo, p)
	if err != nil {
		return err
	}
	return s.emit(ctx, via, typ, events.HeadKey(repo, p.Number, p.Head.SHA), item, p.payload(repo))
}

func (s *Source) observeClosed(ctx context.Context, via Via, repo string, p pull) error {
	if p.Number <= 0 || p.Head.SHA == "" {
		return errors.New("github: a pull request needs a number and a head")
	}
	defer s.lock(repo, p.Number)()
	return s.appendClosed(ctx, via, repo, p)
}

// appendClosed is observeClosed with the lock of the pull request held.
func (s *Source) appendClosed(ctx context.Context, via Via, repo string, p pull) error {
	item, err := s.itemOf(ctx, repo, p)
	if err != nil {
		return err
	}
	if p.Merged || p.MergedAt != nil {
		return s.emit(ctx, via, events.PullMerged, events.MergedKey(repo, p.Number), item, p.payload(repo))
	}
	return s.emit(ctx, via, events.PullClosed, events.ClosedKey(repo, p.Number, p.Head.SHA), item, p.payload(repo))
}
