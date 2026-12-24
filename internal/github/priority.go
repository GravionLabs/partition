package github

// The priority of an issue passes to its open blockers, so their links are kept
// in the store: those of an issue that waits for blockers, and those reached
// from an issue with a priority.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

// Priorities is what a source tells the store for the priorities of issues;
// *store.Store is one. A source whose Items is none keeps nothing.
type Priorities interface {
	Priorities(ctx context.Context) ([]store.IssuePriority, error)
	EndPriority(ctx context.Context, ref store.ItemRef, reason string) error
	SaveBlockers(ctx context.Context, ref store.ItemRef, blockers []string, released *bool) error
	ForgetBlockers(ctx context.Context, ref store.ItemRef) error
	UnreleaseBlocked(ctx context.Context, ref store.ItemRef) error
}

func (s *Source) priorities() (Priorities, bool) {
	p, ok := s.items.(Priorities)
	return p, ok
}

// blockerRefs writes the blockers of an issue of repo, each as owner/repo#n.
func blockerRefs(repo string, blockers []issue) []string {
	refs := make([]string, 0, len(blockers))
	for _, b := range blockers {
		of := b.repo()
		if of == "" {
			of = repo
		}
		refs = append(refs, of+"#"+strconv.Itoa(b.Number))
	}
	slices.Sort(refs)
	return refs
}

// unrelease notes in the store that an issue is not released. A failure is
// only logged: the next read of the issue tries again.
func (s *Source) unrelease(ctx context.Context, repo string, number int) {
	if p, ok := s.priorities(); ok {
		if err := p.UnreleaseBlocked(ctx, store.ItemRef{Repo: repo, Number: number}); err != nil {
			s.logger.Warn("noting that an issue is not released failed", "repo", repo, "issue", number, "error", err)
		}
	}
}

// maxPriorityReads bounds the issues one read of the priorities asks for.
const maxPriorityReads = 100

// reconcilePriorities reads the issues with a priority and the open blockers of
// the high ones, over any number of steps, and ends the priority of those that
// are closed. An issue whose repository is not configured is not read.
func (s *Source) reconcilePriorities(ctx context.Context) error {
	p, ok := s.priorities()
	if !ok {
		return nil
	}
	ctx, set := s.pin(ctx)
	all, err := p.Priorities(ctx)
	if err != nil {
		return err
	}
	type node struct {
		ref    store.ItemRef
		expand bool
	}
	seen := map[string]bool{}
	var next []node
	add := func(ref store.ItemRef, expand bool) {
		key := strings.ToLower(ref.String())
		if !seen[key] {
			seen[key] = true
			next = append(next, node{ref, expand})
		}
	}
	// The high ones first, so a blocker that is also low is expanded.
	for _, high := range []bool{true, false} {
		for _, i := range all {
			if i.By != "" && (i.Priority == store.PriorityHigh) == high {
				add(i.Ref, high)
			}
		}
	}
	var failures []error
	for reads := 0; len(next) > 0 && reads < maxPriorityReads; reads++ {
		at := next[0]
		next = next[1:]
		repo, known := set.Name(at.ref.Repo)
		if !known {
			continue
		}
		at.ref.Repo = repo
		blockers, err := s.readPrioritized(ctx, p, at.ref, at.expand)
		var limit *RateLimitError
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &limit):
			return limit
		case err != nil:
			failures = append(failures, err)
		}
		for _, b := range blockers {
			if ref, err := store.ParseItemRef(b); err == nil {
				add(ref, true)
			}
		}
	}
	return errors.Join(failures...)
}

// readPrioritized reads one issue and, with expand, its open blockers, which it
// keeps and returns.
func (s *Source) readPrioritized(ctx context.Context, p Priorities, ref store.ItemRef, expand bool) ([]string, error) {
	defer s.lock(ref.Repo, ref.Number)()
	i, err := s.client.issue(ctx, ref.Repo, ref.Number)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if i.State == "closed" {
		return nil, p.EndPriority(ctx, ref, store.EndClosed)
	}
	if !expand {
		return nil, nil
	}
	open, err := s.client.openBlockers(ctx, ref.Repo, ref.Number)
	if err != nil {
		return nil, err
	}
	refs := blockerRefs(ref.Repo, open)
	return refs, p.SaveBlockers(ctx, ref, refs, nil)
}
