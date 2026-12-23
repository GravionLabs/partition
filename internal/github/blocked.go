package github

// The issues that wait only for open blockers. They are no items: nothing is
// appended for them, and the list is what the last read of each issue found.

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

type blockedIssue struct {
	store.BlockedIssue
	// seen is the value of Source.seen when the entry was written.
	seen uint64
}

// observeBlocked lists an issue with the accept label, a mark that holds and
// open blockers, unless a Requires: line holds it back too.
func (s *Source) observeBlocked(ctx context.Context, repo string, i issue, number int, blockers []issue) error {
	met, err := s.client.requiresMetBlocked(ctx, repo, i)
	if err != nil {
		return err
	}
	if !met {
		s.unblock(repo, number)
		return nil
	}
	refs := make([]string, 0, len(blockers))
	for _, b := range blockers {
		of := b.repo()
		if of == "" {
			of = repo
		}
		refs = append(refs, of+"#"+strconv.Itoa(b.Number))
	}
	slices.Sort(refs)
	// The configured spelling, which the user of the repository goes by.
	name := cmp.Or(s.repos[strings.ToLower(repo)], repo)
	now := s.client.now().UTC()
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

func (s *Source) unblock(repo string, number int) {
	name := cmp.Or(s.repos[strings.ToLower(repo)], repo)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocked[name], number)
}

// blockedMark is taken before a read of the candidates, for dropBlocked.
func (s *Source) blockedMark() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen
}

// dropBlocked removes the entries of issues that are no candidates any more:
// closed, or without the accept label. One written after the mark stays, as a
// webhook can list an issue that the read of the candidates did not see yet.
// complete says that every candidate was read, so the repository is known.
func (s *Source) dropBlocked(repo string, candidates map[int]bool, mark uint64, complete bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for number, entry := range s.blocked[repo] {
		if !candidates[number] && entry.seen <= mark {
			delete(s.blocked[repo], number)
		}
	}
	if complete {
		s.read[repo] = true
	}
}

// Blocked returns the issues that wait only for open blockers, by repository
// and number, and the repositories whose issues were not read completely yet.
func (s *Source) Blocked() ([]store.BlockedIssue, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	issues, unread := []store.BlockedIssue{}, []string{}
	for _, repo := range s.list {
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
