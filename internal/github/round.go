package github

// A round of the reader reads several repositories at the same time. Which one
// begins and when the round ends is decided here without GitHub and the store.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// readsAtOnce is how many repositories a round reads at the same time. GitHub
// asks to avoid many calls at once and has a secondary rate limit for them;
// each read sends one call at a time, or runs one pinax, so four stays far
// below it and still keeps a slow repository from holding up the others.
const readsAtOnce = 4

// readRound calls read once for each of the repositories, at most atOnce of
// them at the same time, and begins them in their order. A read that fails
// holds up no other one. A rate limit ends the round: no further read begins,
// the context of those that run is canceled, and the RateLimitError is the
// error of the round. The end of ctx ends it too. It returns once no read runs
// any more, with the failures in the order of the repositories.
func readRound(ctx context.Context, repos []string, atOnce int, read func(ctx context.Context, repo string) error) error {
	repos = eachOnce(repos)
	reading, stop := context.WithCancel(ctx)
	defer stop()
	var (
		mu       sync.Mutex
		next     int
		limit    *RateLimitError
		failures = make([]error, len(repos))
	)
	begin := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if next == len(repos) || reading.Err() != nil {
			return 0, false
		}
		next++
		return next - 1, true
	}
	end := func(i int, err error) {
		mu.Lock()
		defer mu.Unlock()
		failures[i] = err
		// The first limit counts: the reads it cancels say nothing.
		if limit == nil && errors.As(err, &limit) {
			stop()
		}
	}
	var running sync.WaitGroup
	for range min(atOnce, len(repos)) {
		running.Go(func() {
			for i, ok := begin(); ok; i, ok = begin() {
				end(i, read(reading, repos[i]))
			}
		})
	}
	running.Wait()
	if limit != nil {
		return limit
	}
	return errors.Join(append(failures, ctx.Err())...)
}

// eachOnce drops a repository that is named before, compared without case.
func eachOnce(repos []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, repo := range repos {
		if key := strings.ToLower(repo); !seen[key] {
			seen[key] = true
			out = append(out, repo)
		}
	}
	return out
}

// reconcile is one read of Reconcile. It logs how long it took and how many
// repositories it read, which are fewer than all after a rate limit.
func (s *Source) reconcile(ctx context.Context) error {
	ctx, set := s.pin(ctx)
	repos := eachOnce(set.Repositories())
	began := s.client.now()
	read, err := s.readRepos(ctx, repos, s.reconcileRepo)
	s.logger.Info("reader round", "took", s.client.now().Sub(began).Round(time.Millisecond),
		"repositories", read, "of", len(repos))
	return err
}

// readRepos reads the repositories in a round with read and after its last one,
// unless a rate limit ended it, the priorities. It returns how many it began.
func (s *Source) readRepos(ctx context.Context, repos []string, read func(context.Context, string) error) (int, error) {
	var begun atomic.Int64
	err := readRound(ctx, repos, readsAtOnce, func(ctx context.Context, repo string) error {
		begun.Add(1)
		return read(ctx, repo)
	})
	var limit *RateLimitError
	if !errors.As(err, &limit) {
		err = errors.Join(err, s.reconcilePriorities(ctx))
	}
	return int(begun.Load()), err
}

// reconcileWoken reads the repositories Wake named. A rate limit stops it.
func (s *Source) reconcileWoken(ctx context.Context) error {
	ctx, _ = s.pin(ctx)
	s.mu.Lock()
	repos := slices.Sorted(maps.Keys(s.wake.due))
	s.mu.Unlock()
	_, err := s.readRepos(ctx, repos, func(ctx context.Context, repo string) error {
		s.logger.Info("reading at once", "repo", repo)
		return s.reconcileRepo(ctx, repo)
	})
	return err
}

// reconcileRepo is Reconcile for one repository. It is the read a Wake before
// it asked for; one during it asks for another. How it ended is noted for
// UnreadableOf, unless it met a rate limit.
func (s *Source) reconcileRepo(ctx context.Context, repo string) error {
	s.mu.Lock()
	delete(s.wake.due, repo)
	s.mu.Unlock()
	var failures []error
	for _, read := range []func(context.Context, string) error{s.reconcileItems, s.reconcilePulls, s.reconcileBase, s.reconcileDefects} {
		err := read(ctx, repo)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", repo, err))
		}
	}
	err := errors.Join(failures...)
	s.noteRead(ctx, repo, err)
	return err
}
