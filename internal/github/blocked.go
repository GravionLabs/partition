package github

// The issues that wait only for open blockers, and beside them all those with
// the accept label that are not accepted, the held ones. Nothing is appended for
// these lists: they are what the last read of each issue found.

import (
	"cmp"
	"context"
	"slices"

	"github.com/GravionLabs/partition/internal/store"
)

type blockedIssue struct {
	store.BlockedIssue
	// seen is the value of Source.seen when the entry was written.
	seen uint64
}

type heldIssue struct {
	store.HeldIssue
	// seen is the value of Source.seen when the entry was written.
	seen uint64
}

// hold notes why an issue with the accept label is not accepted.
func (s *Source) hold(ctx context.Context, repo string, number int, i issue, code string) {
	_, set := s.pin(ctx)
	name := spelled(set, repo)
	now := s.client.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[name] == nil {
		s.held[name] = map[int]heldIssue{}
	}
	s.seen++
	s.held[name][number] = heldIssue{seen: s.seen, HeldIssue: store.HeldIssue{
		Ref: store.ItemRef{Repo: name, Number: number}, Title: i.Title, CreatedAt: i.CreatedAt.UTC(),
		ReadAt: now, Code: code,
	}}
}

// unhold drops the note of an issue that is accepted or no candidate.
func (s *Source) unhold(ctx context.Context, repo string, number int) {
	_, set := s.pin(ctx)
	name := spelled(set, repo)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held[name], number)
}

// observeBlocked lists an issue with the accept label, a mark that holds and
// open blockers, unless a Requires: line holds it back too.
func (s *Source) observeBlocked(ctx context.Context, repo string, i issue, number int, blockers []issue) error {
	met, err := s.issues.requirements.requiresMetBlocked(ctx, repo, i)
	if err != nil {
		return err
	}
	// The blockers come before the Requires: lines: the issue is held as
	// blocked either way.
	s.hold(ctx, repo, number, i, store.IntakeBlocked)
	if !met {
		s.unblock(ctx, repo, number)
		return nil
	}
	refs := blockerRefs(repo, blockers)
	// The configured spelling, which the user of the repository goes by.
	_, set := s.pin(ctx)
	name := spelled(set, repo)
	now := s.client.now().UTC()
	if p, ok := s.priorities(); ok {
		released := true
		if err := p.SaveBlockers(ctx, store.ItemRef{Repo: name, Number: number}, refs, &released); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocked[name] == nil {
		s.blocked[name] = map[int]blockedIssue{}
	}
	s.seen++
	s.blocked[name][number] = blockedIssue{seen: s.seen, BlockedIssue: store.BlockedIssue{
		Ref: store.ItemRef{Repo: name, Number: number}, Title: i.Title, Blockers: refs, ReadAt: now,
	}}
	return nil
}

func (s *Source) unblock(ctx context.Context, repo string, number int) {
	_, set := s.pin(ctx)
	name := spelled(set, repo)
	s.mu.Lock()
	delete(s.blocked[name], number)
	s.mu.Unlock()
	s.unrelease(ctx, name, number)
}

// spelled is the configured spelling of a repository, or repo itself.
func spelled(set Repositories, repo string) string {
	name, _ := set.Name(repo)
	return cmp.Or(name, repo)
}

// forgetBlocked drops what is known of the blocked and held issues of a
// repository: it is unread again once it accepts.
func (s *Source) forgetBlocked(repo string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocked, repo)
	delete(s.held, repo)
	delete(s.read, repo)
}

// blockedMark is taken before a read of the candidates, for dropBlocked.
func (s *Source) blockedMark() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

// dropBlocked removes the blocked and held entries of issues that are no candidates any more:
// closed, or without the accept label. One written after the mark stays, as a
// webhook can list an issue that the read of the candidates did not see yet.
// complete says that every candidate was read, so the repository is known.
func (s *Source) dropBlocked(ctx context.Context, repo string, candidates map[int]bool, mark uint64, complete bool) {
	s.mu.Lock()
	var dropped []int
	for number, entry := range s.blocked[repo] {
		if !candidates[number] && entry.seen <= mark {
			delete(s.blocked[repo], number)
			dropped = append(dropped, number)
		}
	}
	for number, entry := range s.held[repo] {
		if !candidates[number] && entry.seen <= mark {
			delete(s.held[repo], number)
		}
	}
	if complete {
		s.read[repo] = true
	}
	s.mu.Unlock()
	// No later read comes back to them, so a rate limit of another repository
	// that cancels ctx now must not leave them released in the store.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	for _, number := range dropped {
		s.unrelease(ctx, repo, number)
	}
}

// Blocked returns the issues that wait only for open blockers, by repository
// and number, and the repositories whose issues were not read completely yet.
func (s *Source) Blocked() ([]store.BlockedIssue, []string) {
	set := s.current()
	return s.BlockedOf(slices.DeleteFunc(slices.Clone(set.Repositories()), func(repo string) bool {
		return !set.Accepting(repo)
	}))
}

// BlockedOf is Blocked of the repositories the caller names, so that an answer
// that holds more than this list comes from one state of them.
func (s *Source) BlockedOf(repos []string) ([]store.BlockedIssue, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	issues, unread := []store.BlockedIssue{}, []string{}
	for _, repo := range repos {
		if !s.read[repo] {
			unread = append(unread, repo)
		}
		for _, entry := range s.blocked[repo] {
			b := entry.BlockedIssue
			b.Blockers = slices.Clone(b.Blockers)
			issues = append(issues, b)
		}
	}
	slices.SortFunc(issues, func(a, b store.BlockedIssue) int {
		return cmp.Or(cmp.Compare(a.Ref.Repo, b.Ref.Repo), cmp.Compare(a.Ref.Number, b.Ref.Number))
	})
	return issues, unread
}

// HeldOf returns the issues of the repositories that have the accept label and
// are not accepted, by repository and number, and those of the repositories
// whose issues were not read completely yet.
func (s *Source) HeldOf(repos []string) ([]store.HeldIssue, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	issues, unread := []store.HeldIssue{}, []string{}
	for _, repo := range repos {
		if !s.read[repo] {
			unread = append(unread, repo)
		}
		for _, entry := range s.held[repo] {
			issues = append(issues, entry.HeldIssue)
		}
	}
	slices.SortFunc(issues, func(a, b store.HeldIssue) int {
		return cmp.Or(cmp.Compare(a.Ref.Repo, b.Ref.Repo), cmp.Compare(a.Ref.Number, b.Ref.Number))
	})
	return issues, unread
}
