package github

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

// CountsEvery is the interval of the counts in the log.
const CountsEvery = 10 * time.Minute

// Reconcile reads every repository once: the open issues with its accept label
// and the standing acceptances, the open pull requests with those the log
// still holds as open, and the checks of its base. A failure of one item does not stop the others; a rate
// limit stops the whole read.
func (s *Source) Reconcile(ctx context.Context) error {
	var failures []error
	for _, repo := range s.list {
		err := s.reconcileRepo(ctx, repo)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// reconcileRepo is Reconcile for one repository. It is the read a Wake before
// it asked for; one during it asks for another.
func (s *Source) reconcileRepo(ctx context.Context, repo string) error {
	s.mu.Lock()
	delete(s.due, repo)
	s.mu.Unlock()
	var failures []error
	for _, read := range []func(context.Context, string) error{s.reconcileItems, s.reconcilePulls, s.reconcileBase} {
		err := read(ctx, repo)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", repo, err))
		}
	}
	return errors.Join(failures...)
}

// Wake makes Run read a repository at once instead of at the next interval. It
// never blocks. Calls before the read begins are one read; during a rate limit
// the read after its reset is that one.
func (s *Source) Wake(repo string) {
	name, ok := s.repos[strings.ToLower(repo)]
	if !ok {
		return
	}
	s.mu.Lock()
	s.due[name] = true
	s.mu.Unlock()
	select {
	case s.woken <- struct{}{}:
	default:
	}
}

// reconcileWoken reads the repositories Wake named. A rate limit stops it.
func (s *Source) reconcileWoken(ctx context.Context) error {
	s.mu.Lock()
	repos := slices.Sorted(maps.Keys(s.due))
	s.mu.Unlock()
	var failures []error
	for _, repo := range repos {
		s.logger.Info("reading at once", "repo", repo)
		err := s.reconcileRepo(ctx, repo)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// each runs fn for every number and collects the failures; a rate limit ends
// it at once.
func each(numbers []int, fn func(int) error) error {
	var failures []error
	for _, n := range numbers {
		err := fn(n)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("#%d: %w", n, err))
		}
	}
	return errors.Join(failures...)
}

// reconcileItems observes the candidates of a repository and every standing
// acceptance. With pinax the candidates come from its copy, and from REST when
// pinax fails.
func (s *Source) reconcileItems(ctx context.Context, repo string) error {
	var numbers map[int]bool
	if s.pinax != nil {
		var err error
		numbers, err = s.copyCandidates(ctx, repo)
		var limit *RateLimitError
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &limit):
			return limit
		case err != nil:
			s.logger.Warn("pinax failed, reading with REST", "repo", repo, "error", err)
			numbers = nil
		}
	}
	if numbers == nil {
		var err error
		if numbers, err = s.listCandidates(ctx, repo); err != nil {
			return err
		}
	}
	all, err := s.acceptances(ctx, repo)
	if err != nil {
		return err
	}
	for n, last := range all {
		if last.standing {
			numbers[n] = true
		}
	}
	return each(slices.Sorted(maps.Keys(numbers)), func(n int) error {
		return s.ObserveItem(ctx, ViaReader, repo, n)
	})
}

// listCandidates reads the open issues with the accept label of the repository
// with REST.
func (s *Source) listCandidates(ctx context.Context, repo string) (map[int]bool, error) {
	ready, err := list[issue](ctx, s.client, repo, "/issues",
		"/issues?state=open&labels="+url.QueryEscape(s.labels(repo).Accept)+"&per_page=100")
	if err != nil {
		return nil, err
	}
	numbers := map[int]bool{}
	for _, i := range ready {
		if i.PullRequest == nil {
			numbers[i.Number] = true
		}
	}
	return numbers, nil
}

func (s *Source) reconcilePulls(ctx context.Context, repo string) error {
	open, err := list[pull](ctx, s.client, repo, "/pulls", "/pulls?state=open&per_page=100")
	if err != nil {
		return err
	}
	logged, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo,
		events.PullOpened, events.PullHeadChanged, events.PullMerged, events.PullClosed)
	if err != nil {
		return err
	}
	listed := map[int]pull{}
	for _, p := range open {
		listed[p.Number] = p
	}
	// Gone are the pull requests seen open, by the log or the last list, that
	// the list no longer holds.
	gone := map[int]bool{}
	for n, ev := range logged {
		if ev.Type == events.PullOpened || ev.Type == events.PullHeadChanged {
			gone[n] = true
		}
	}
	s.mu.Lock()
	for n := range s.open[repo] {
		gone[n] = true
	}
	s.mu.Unlock()
	for n := range listed {
		delete(gone, n)
	}

	still := map[int]bool{}
	headsErr := each(slices.Sorted(maps.Keys(listed)), func(n int) error {
		still[n] = true
		p := listed[n]
		if err := s.observeHead(ctx, ViaReader, repo, p); err != nil {
			return err
		}
		return s.observeChecks(ctx, ViaReader, repo, n, p.Head.SHA)
	})
	goneErr := each(slices.Sorted(maps.Keys(gone)), func(n int) error {
		var p pull
		err := s.client.get(ctx, repo, "/pulls/{n}", "/pulls/"+strconv.Itoa(n), &p)
		if err == nil && p.State == "closed" {
			err = s.observeClosed(ctx, ViaReader, repo, p)
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			still[n] = true
		}
		return err
	})
	s.mu.Lock()
	s.open[repo] = still
	s.mu.Unlock()
	return errors.Join(headsErr, goneErr)
}

// wait is the time to the next reconcile: the interval, or after a rate limit
// the time to its reset.
func (s *Source) wait(err error, interval time.Duration) time.Duration {
	var limit *RateLimitError
	if errors.As(err, &limit) {
		return max(limit.Reset.Sub(s.client.now()), 0)
	}
	return interval
}

// Run reconciles at once and then every interval until ctx ends, reads a
// repository in between after a Wake, and writes the counts every CountsEvery.
// A read after a Wake leaves the interval as it is, unless it meets a rate
// limit: then the next reconcile comes at the reset, and none before it. A failed reconcile is logged and the next one
// runs as usual.
func (s *Source) Run(ctx context.Context, interval time.Duration) {
	counts := time.NewTicker(CountsEvery)
	defer counts.Stop()
	next := time.NewTimer(0)
	defer next.Stop()
	var limit *RateLimitError
	for {
		select {
		case <-ctx.Done():
			s.LogCounts()
			return
		case <-counts.C:
			s.LogCounts()
		case <-s.woken:
			if limit != nil {
				continue
			}
			err := s.reconcileWoken(ctx)
			if err != nil && ctx.Err() == nil {
				s.logger.Error("reading at once failed", "error", err)
			}
			if errors.As(err, &limit) {
				next.Reset(s.wait(err, interval))
			}
		case <-next.C:
			err := s.Reconcile(ctx)
			limit = nil
			errors.As(err, &limit)
			wait := s.wait(err, interval)
			if err != nil && ctx.Err() == nil {
				s.logger.Error("reconcile failed", "error", err, "next_in", wait.Round(time.Second))
			}
			next.Reset(wait)
		}
	}
}

// LogCounts writes the counts since the last call: one line per route and
// token, one per path.
func (s *Source) LogCounts() {
	for _, n := range s.client.TakeCounts() {
		s.logger.Info("github calls", "route", n.Route, "token", n.Token, "calls", n.Calls, "not_modified", n.NotModified)
	}
	for via, n := range s.TakeCounts() {
		s.logger.Info("github events", "via", string(via), "new", n.New, "duplicate", n.Duplicate)
	}
}
