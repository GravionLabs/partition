package dispatcher

// The issues of red dependency updates. A pull request of a bot that updates
// dependencies belongs to no item, so nothing happens when its checks fail.
// With dependency_issues the tracker gets one issue for it, which a person
// releases, and later news as comments. What is due follows from the log, what
// was told is in the log as dependency.reported, and the tracker itself says
// what it holds already, so a stop between a write and its record writes
// nothing twice.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// EventDependencyReported records what became of the news of a dependency
// update. It is of no item.
const EventDependencyReported = "dependency.reported"

// The News of a record besides those of events.DependencyReport: a write is
// about to create an issue, there is none to tell, and the pull request is no
// update of a bot.
const (
	dependencyDue    = "due"
	dependencyNone   = "none"
	dependencyNotOne = "not_one"
)

// DependencyTracker writes the issues of red dependency updates.
type DependencyTracker interface {
	// ReportDependency tells the issue of the pull request what is new, in a
	// comment at most once a day. It creates the issue when there is none and
	// Create is set. A repeated call repeats nothing, and a closed issue gets
	// nothing.
	ReportDependency(ctx context.Context, repo string, report events.DependencyReport) (events.DependencyIssue, error)
	// DependencyAlerts reads the open alerts that have a fixed version.
	DependencyAlerts(ctx context.Context, repo string) (events.DependencyAlerts, error)
	// ReportAlerts writes one issue for the alerts that no issue names, unless
	// an issue of alerts is open. It returns what the issues it read name, the
	// new one among them. A repeated call writes nothing twice.
	ReportAlerts(ctx context.Context, repo string, report events.AlertReport) ([]events.NamedAlerts, error)
}

type dependencyPull struct {
	repo string
	pull int
}

type dependencyReported struct {
	Repo string `json:"repo"`
	Pull int    `json:"pull"`
	Head string `json:"head,omitempty"`
	// News is red, green, merged, closed, due, none or not_one.
	News  string `json:"news"`
	Issue int    `json:"issue,omitempty"`
}

// dependencyTold is what the records say of one pull request.
type dependencyTold struct {
	issue int
	// due says that an issue was about to be created and no record since says
	// what came of it.
	due, notOne, ended bool
	heads              map[string]bool
}

// reportDependencies writes what is due for the dependency updates.
func (r *Reactor) reportDependencies(ctx context.Context) error {
	ctx, set := r.pin(ctx)
	if r.dependencies == nil || len(set.DependencyRepositories()) == 0 {
		return nil
	}
	records, err := r.store.RepoEventsSince(ctx, store.SourceDispatcher, EventDependencyReported, time.Time{})
	if err != nil {
		return err
	}
	told := map[dependencyPull]*dependencyTold{}
	for _, ev := range records {
		var p dependencyReported
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		key := dependencyPull{p.Repo, p.Pull}
		t := told[key]
		if t == nil {
			t = &dependencyTold{heads: map[string]bool{}}
			told[key] = t
		}
		if p.Issue != 0 {
			t.issue = p.Issue
		}
		t.due = p.News == dependencyDue
		switch p.News {
		case events.DependencyRed:
			t.heads[p.Head] = true
		case events.DependencyGreen, events.DependencyMerged, events.DependencyClosed:
			// Without an issue there was nothing to end.
			t.ended = t.ended || p.Issue != 0
		case dependencyNotOne:
			t.notOne = true
		}
	}
	var failed error
	for _, repo := range set.DependencyRepositories() {
		if err := r.reportDependencyRepo(ctx, repo, told); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the dependency updates of %s: %w", repo, err))
		}
	}
	return failed
}

func (r *Reactor) reportDependencyRepo(ctx context.Context, repo string, told map[dependencyPull]*dependencyTold) error {
	_, set := r.pin(ctx)
	pulls, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo,
		events.PullOpened, events.PullHeadChanged, events.PullMerged, events.PullClosed)
	if err != nil {
		return err
	}
	checks, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.ChecksCompleted)
	if err != nil {
		return err
	}
	base, err := r.store.LatestPerSubject(ctx, events.SourceGitHub, repo, events.BaseRed, events.BaseGreen)
	if err != nil {
		return err
	}
	baseRed := base[0].Type == events.BaseRed
	for _, number := range slices.Sorted(maps.Keys(pulls)) {
		ev := pulls[number]
		var p events.Pull
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("event %d: %w", ev.Position, err)
		}
		key := dependencyPull{repo, number}
		t := told[key]
		if t == nil {
			t = &dependencyTold{}
		}
		if t.notOne {
			continue
		}
		var sum events.Checks
		if c, ok := checks[number]; ok {
			if err := json.Unmarshal(c.Payload, &sum); err != nil {
				return fmt.Errorf("event %d: %w", c.Position, err)
			}
			if sum.Head != p.Head {
				sum = events.Checks{}
			}
		}
		news := ""
		switch {
		case ev.Type == events.PullMerged:
			news = events.DependencyMerged
		case ev.Type == events.PullClosed:
			news = events.DependencyClosed
		case sum.Conclusion == events.ConclusionSuccess:
			news = events.DependencyGreen
		case sum.Conclusion == events.ConclusionFailure:
			news = events.DependencyRed
		default:
			continue
		}
		report := events.DependencyReport{Pull: number, Head: p.Head, Base: set.Base(repo), News: news, Issue: t.issue}
		if news == events.DependencyRed {
			// An event of before the author was logged has none: the tracker
			// reads the pull request and says.
			if p.Fork || !events.DependencyBranch(p.HeadRef) || p.BaseRef != report.Base ||
				(p.AuthorType != "" && p.AuthorType != events.AuthorBot) {
				continue
			}
			report.Failed = sum.Failed
			if t.heads[p.Head] {
				continue
			}
			if t.issue == 0 {
				if baseRed || !set.Accepting(repo) {
					continue
				}
				report.Create = true
			}
		} else if t.ended || (t.issue == 0 && !t.due) {
			continue
		}
		if r.dependencyWaits(key) {
			continue
		}
		if report.Create {
			// Recorded before the write, so that the end of the pull request
			// finds an issue whose record a stop cut off.
			if err := r.recordDependency(ctx, dependencyReported{Repo: repo, Pull: number, Head: p.Head, News: dependencyDue}); err != nil {
				return err
			}
		}
		issue, err := r.dependencies.ReportDependency(ctx, repo, report)
		if err != nil {
			r.log.Warn("reporting a dependency update failed", "repo", repo, "pull", number, "error", err)
			r.dependencyTried(key, time.Time{}, true)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		r.dependencyTried(key, issue.Wait, false)
		if !issue.Wait.IsZero() {
			continue
		}
		record := dependencyReported{Repo: repo, Pull: number, Head: p.Head, News: news, Issue: issue.Number}
		switch {
		case issue.NotOne:
			record.News = dependencyNotOne
		case issue.Number == 0:
			record.News = dependencyNone
		}
		if err := r.recordDependency(ctx, record); err != nil {
			return err
		}
		if issue.Number != 0 {
			r.log.Info("dependency update reported", "repo", repo, "pull", number, "news", news, "issue", issue.Number)
		}
	}
	return nil
}

func (r *Reactor) recordDependency(ctx context.Context, p dependencyReported) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, _, err = r.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
		Source: store.SourceDispatcher, Type: EventDependencyReported, Payload: data,
		Key: "dependency/" + p.Repo + "#" + strconv.Itoa(p.Pull) + "/" + p.News + "/" + p.Head,
	})
	return err
}

func (r *Reactor) dependencyWaits(key dependencyPull) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now().Before(r.dependencyRetries[key].at)
}

// dependencyTried sets the wait of a report as flakyTried does.
func (r *Reactor) dependencyTried(key dependencyPull, until time.Time, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case failed:
		wait := min(max(2*r.dependencyRetries[key].wait, closeRetry), closeRetryMax)
		r.dependencyRetries[key] = retry{at: r.now().Add(wait), wait: wait}
	case !until.IsZero():
		r.dependencyRetries[key] = retry{at: until}
	default:
		delete(r.dependencyRetries, key)
	}
}
