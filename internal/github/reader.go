package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// CountsEvery is the interval of the counts in the log, RecordEvery that of
// the calls in the event log.
const (
	CountsEvery = 10 * time.Minute
	RecordEvery = time.Hour
	// recordTimeout bounds the last record of a reader that stops.
	recordTimeout = 10 * time.Second
)

// Reconcile reads every repository once: the open issues with its accept label
// and the standing acceptances, the open pull requests with those the log
// still holds as open, the conflicts of its release pull requests, the checks
// of its base and its bug issues. A failure of one item does not stop the others; a rate
// limit stops the whole read. A read without an error is noted for LastRead.
func (s *Source) Reconcile(ctx context.Context) error {
	err := s.reconcile(ctx)
	if err == nil {
		now := s.client.now()
		s.lastRead.Store(&now)
	}
	return err
}

// LastRead is when Reconcile last ended without an error, zero before the
// first time. A read after a Wake does not count: it leaves out repositories.
// It never waits for a read and starts none.
func (s *Source) LastRead() time.Time {
	if at := s.lastRead.Load(); at != nil {
		return *at
	}
	return time.Time{}
}

// reconcile is one read of Reconcile.
func (s *Source) reconcile(ctx context.Context) error {
	ctx, set := s.pin(ctx)
	var failures []error
	for _, repo := range set.Repositories() {
		err := s.reconcileRepo(ctx, repo)
		var limit *RateLimitError
		if errors.As(err, &limit) {
			return limit
		}
		failures = append(failures, err)
	}
	return errors.Join(append(failures, s.reconcilePriorities(ctx))...)
}

// reconcileRepo is Reconcile for one repository. It is the read a Wake before
// it asked for; one during it asks for another. How it ended is noted for
// UnreadableOf, unless it met a rate limit.
func (s *Source) reconcileRepo(ctx context.Context, repo string) error {
	s.mu.Lock()
	delete(s.due, repo)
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

// Wake makes Run read a repository at once instead of at the next interval. It
// never blocks. Calls before the read begins are one read; during a rate limit
// the read after its reset is that one.
func (s *Source) Wake(repo string) {
	name, ok := s.current().Name(repo)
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
	ctx, _ = s.pin(ctx)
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
	return errors.Join(append(failures, s.reconcilePriorities(ctx))...)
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
// pinax fails. It keeps the list of Blocked: a failed read leaves what it held.
func (s *Source) reconcileItems(ctx context.Context, repo string) error {
	ctx, set := s.pin(ctx)
	accepting := set.Accepting(repo)
	mark := s.blockedMark()
	var numbers map[int]bool
	// A repository that accepts nothing has no candidates: only its items in
	// work are read, and it is not listed as blocked or as read.
	if !accepting {
		numbers = map[int]bool{}
		s.forgetBlocked(repo)
	}
	if accepting && s.pinax != nil {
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
	reopened, err := s.closable(ctx, repo, all, numbers)
	if err != nil {
		return err
	}
	// Issues to plan need no accept label; pinax is not asked for them.
	if names := set.PlanLabels(repo); accepting && len(names) > 0 {
		planned, err := s.listLabeled(ctx, repo, names...)
		if err != nil {
			return err
		}
		maps.Copy(numbers, planned)
	}
	// Nor do the Features to break down.
	if label := set.BreakdownLabel(repo); accepting {
		if err := s.listBreakdowns(ctx, repo, label, numbers); err != nil {
			return err
		}
	}
	// Nor do issues to refine.
	if label, on := set.RefineOnLabel(repo); accepting && on {
		labeled, err := s.listLabeled(ctx, repo, label)
		if err != nil {
			return err
		}
		maps.Copy(numbers, labeled)
	}
	// Nor do the collecting issues, whose comments are read.
	if s.collecting != nil {
		collecting, err := s.collecting(ctx, repo)
		if err != nil {
			return err
		}
		for _, n := range collecting {
			numbers[n] = true
		}
	}
	err = each(slices.Sorted(maps.Keys(numbers)), func(n int) error {
		err := s.ObserveItem(ctx, ViaReader, repo, n)
		if err == nil && reopened[n] {
			s.mu.Lock()
			delete(s.reopened[repo], n)
			s.mu.Unlock()
		}
		return err
	})
	var limit *RateLimitError
	if accepting && ctx.Err() == nil && !errors.As(err, &limit) {
		s.dropBlocked(ctx, repo, numbers, mark, err == nil)
	}
	return err
}

// closable adds to numbers the issues that may have been closed without being
// a candidate or a standing acceptance: those of the items of UseItems that no
// list of open issues holds and no close is logged for since their withdrawal,
// and those seen open after a close that are gone from the list again, which it
// also returns. It takes one list of the open issues.
func (s *Source) closable(ctx context.Context, repo string, all map[int]acceptance, numbers map[int]bool) (map[int]bool, error) {
	if s.items == nil {
		return nil, nil
	}
	items, err := s.items.WatchedItems(ctx, repo)
	if err != nil {
		return nil, err
	}
	closed, err := s.log.LatestPerSubject(ctx, events.SourceGitHub, repo, events.ItemClosed)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(n int) bool {
		ev, logged := closed[n]
		return numbers[n] || (logged && ev.Position > all[n].withdrawal)
	})
	if len(items) == 0 && len(closed) == 0 {
		return nil, nil
	}
	open, err := s.listOpen(ctx, repo)
	if err != nil {
		return nil, err
	}
	for _, n := range items {
		if !open[n] {
			numbers[n] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reopened[repo] == nil {
		s.reopened[repo] = map[int]bool{}
	}
	again := map[int]bool{}
	for n := range closed {
		switch {
		case open[n]:
			s.reopened[repo][n] = true
		case s.reopened[repo][n]:
			numbers[n], again[n] = true, true
		}
	}
	return again, nil
}

// listOpen reads the numbers of all open issues of the repository.
func (s *Source) listOpen(ctx context.Context, repo string) (map[int]bool, error) {
	issues, err := list[issue](ctx, s.client, repo, "/issues", "/issues?state=open&per_page=100")
	if err != nil {
		return nil, err
	}
	numbers := map[int]bool{}
	for _, i := range issues {
		numbers[i.Number] = true
	}
	return numbers, nil
}

// listCandidates reads the open issues with the accept label of the repository
// with REST.
func (s *Source) listCandidates(ctx context.Context, repo string) (map[int]bool, error) {
	_, set := s.pin(ctx)
	return s.listLabeled(ctx, repo, set.Labels(repo).Accepts()...)
}

// listLabeled reads the open issues of the repository with any of the names of
// a label, one list per name: GitHub lists those that have all it is asked for.
func (s *Source) listLabeled(ctx context.Context, repo string, names ...string) (map[int]bool, error) {
	numbers := map[int]bool{}
	for _, name := range names {
		found, err := list[issue](ctx, s.client, repo, "/issues",
			"/issues?state=open&labels="+url.QueryEscape(name)+"&per_page=100")
		if err != nil {
			return nil, err
		}
		for _, i := range found {
			if i.PullRequest == nil {
				numbers[i.Number] = true
			}
		}
	}
	return numbers, nil
}

func (s *Source) reconcilePulls(ctx context.Context, repo string) error {
	open, err := list[pull](ctx, s.client, repo, "/pulls", "/pulls?state=open&per_page=100")
	// Every repository has this list, so without it the repository is not there.
	if errors.Is(err, ErrNotFound) {
		return unreachableError{err}
	}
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
	return errors.Join(headsErr, goneErr, s.reconcileReleases(ctx, repo, open))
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
// repository in between after a Wake, writes the counts every CountsEvery and
// records the calls in the event log every RecordEvery and at its end. Beside
// these reads it reads the pull requests of the handed-over items every
// HandoverEvery, see watchHandovers, and the delivery log, see UseDeliveries.
// A read after a Wake leaves the interval as it is, unless it meets a rate
// limit: then the next reconcile comes at the reset, and none before it. A failed reconcile is logged and the next one
// runs as usual.
func (s *Source) Run(ctx context.Context, interval time.Duration) {
	counts := time.NewTicker(CountsEvery)
	defer counts.Stop()
	record := time.NewTicker(s.recordEvery)
	defer record.Stop()
	s.mu.Lock()
	s.recordedAt = s.client.now()
	s.mu.Unlock()
	var watching sync.WaitGroup
	watching.Go(func() { s.watchHandovers(ctx) })
	if s.deliveries != nil {
		watching.Go(func() { s.watchDeliveries(ctx) })
	}
	next := time.NewTimer(0)
	defer next.Stop()
	var limit *RateLimitError
	for {
		select {
		case <-ctx.Done():
			// Its calls belong to the last record.
			watching.Wait()
			s.LogCounts()
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
			defer cancel()
			s.recordCalls(last)
			return
		case <-counts.C:
			s.LogCounts()
		case <-record.C:
			s.LogCounts()
			s.recordCalls(ctx)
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
// token, one per path. It keeps the calls for the next record.
func (s *Source) LogCounts() {
	calls := s.client.TakeCounts()
	s.mu.Lock()
	s.unrecorded = addCounts(s.unrecorded, calls)
	s.mu.Unlock()
	for _, n := range calls {
		s.logger.Info("github calls", "route", n.Route, "token", n.Token, "calls", n.Calls, "not_modified", n.NotModified)
	}
	for via, n := range s.TakeCounts() {
		s.logger.Info("github events", "via", string(via), "new", n.New, "duplicate", n.Duplicate)
	}
}

// addCounts adds counts to a sum per route and token.
func addCounts(sum map[routeToken]CallCount, counts []CallCount) map[routeToken]CallCount {
	if sum == nil {
		sum = map[routeToken]CallCount{}
	}
	for _, n := range counts {
		key := routeToken{n.Route, n.Token}
		held := sum[key]
		sum[key] = CallCount{Route: n.Route, Token: n.Token, Calls: held.Calls + n.Calls, NotModified: held.NotModified + n.NotModified}
	}
	return sum
}

// recordCalls appends the calls since the last record to the event log, also
// when there were none: that is a count of zero, not a missing one. What could
// not be appended goes into the next record.
func (s *Source) recordCalls(ctx context.Context) {
	now := s.client.now().UTC()
	s.mu.Lock()
	sum, since := s.unrecorded, s.recordedAt.UTC()
	s.unrecorded = nil
	s.mu.Unlock()
	record := events.Calls{Since: since, Calls: []events.Call{}}
	for _, n := range sum {
		record.Calls = append(record.Calls, events.Call{Route: n.Route, Token: n.Token, Calls: n.Calls, NotModified: n.NotModified})
	}
	slices.SortFunc(record.Calls, func(a, b events.Call) int {
		return cmp.Or(cmp.Compare(a.Route, b.Route), cmp.Compare(a.Token, b.Token))
	})
	payload, err := json.Marshal(record)
	if err == nil {
		_, _, err = s.log.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "github_calls/" + strconv.FormatInt(time.Now().UnixNano(), 10),
			Type: store.EventGitHubCalls, Payload: payload,
		})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.logger.Warn("github calls not recorded", "error", err)
		counts := slices.Collect(maps.Values(sum))
		s.unrecorded = addCounts(s.unrecorded, counts)
		return
	}
	s.recordedAt = now
}
