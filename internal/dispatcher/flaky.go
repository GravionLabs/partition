package dispatcher

// The issues of flaky checks. A check that failed and passed on the same
// commit is in the log as check.flaky; from the second commit within the
// window on, the tracker gets one open issue per check. What was told is in the
// log as check.flaky_reported; the tracker itself says what it holds already,
// so a stop between a write and its record writes nothing twice.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// flakyWindow is how long a case counts towards an issue.
const flakyWindow = 14 * 24 * time.Hour

// keyFlakyReported is the prefix of the key of events.FlakyReported; the key of
// the check.flaky follows.
const keyFlakyReported = "reported/"

// IssueTracker writes the issues of flaky checks.
type IssueTracker interface {
	// ReportFlaky tells the open issue of the check the cases it does not
	// name yet, at most once a day. Without an open issue it creates one when
	// create is set.
	ReportFlaky(ctx context.Context, repo, check string, cases []events.FlakyCheck, create bool) (events.FlakyIssue, error)
}

type flakyCheck struct{ repo, check string }

type flakyReported struct {
	Repo   string `json:"repo"`
	Check  string `json:"check"`
	Commit string `json:"commit"`
	// Issue is 0 when there was no open issue and one case is too few for one.
	Issue int `json:"issue,omitempty"`
}

// flakyStore is what the issues of flaky checks need of the store.
type flakyStore interface {
	repoEventStore
	appendStore
}

// flakyReports writes the issues of flaky checks.
type flakyReports struct {
	store  flakyStore
	issues IssueTracker
	// on says whether a repository gets such issues.
	on  func(repo string) bool
	now func() time.Time
	log *slog.Logger
	// retries holds the reports that wait.
	retries map[flakyCheck]retry
}

// flakySettings say which repositories get such issues.
type flakySettings interface{ FlakyIssues(repo string) bool }

// routine writes the issues of flaky checks that are due.
func (f flakyReports) routine(every time.Duration, settings func() flakySettings) routine {
	return routine{name: "flaky", every: every, onEvent: true, run: func(ctx context.Context) error {
		if f.issues == nil {
			return nil
		}
		pass := f
		pass.on = settings().FlakyIssues
		return pass.run(ctx)
	}}
}

// flakyReport is a check with cases that were not told yet.
type flakyReport struct {
	flakyCheck
	cases []events.FlakyCheck
	// create says that there are enough cases for a new issue.
	create  bool
	pending []flakyCase
}

// flakyCase is a case that was not told yet, with the key of its event.
type flakyCase struct{ key, commit string }

// run writes the issues that are due.
func (f flakyReports) run(ctx context.Context) error {
	seen, err := f.store.RepoEventsSince(ctx, events.SourceGitHub, events.CheckFlaky, f.now().Add(-flakyWindow))
	if err != nil || len(seen) == 0 {
		return err
	}
	records, err := f.store.RepoEventsSince(ctx, store.SourceDispatcher, events.FlakyReported, time.Time{})
	if err != nil {
		return err
	}
	due, err := flakyReportsDue(seen, records)
	if err != nil {
		return err
	}
	var failed error
	for _, report := range due {
		c := report.flakyCheck
		if !f.on(c.repo) || f.waits(c) {
			continue
		}
		issue, err := f.issues.ReportFlaky(ctx, c.repo, c.check, report.cases, report.create)
		if err != nil {
			// The log keeps the case; the wait keeps a tracker that is down
			// from being asked at every sweep.
			f.log.Warn("reporting a flaky check failed", "repo", c.repo, "check", c.check, "error", err)
			f.tried(c, time.Time{}, true)
			failed = errors.Join(failed, ctx.Err())
			continue
		}
		f.tried(c, issue.Wait, false)
		if !issue.Wait.IsZero() {
			continue
		}
		if err := f.record(ctx, report, issue.Number); err != nil {
			return err
		}
		f.log.Info("flaky check reported", "repo", c.repo, "check", c.check, "issue", issue.Number)
	}
	return failed
}

// flakyReportsDue are the checks with something to tell, in the order of their
// first case: from the second commit within the window on, or a lone case of a
// check that was told before. Seen are the check.flaky of the window, one per
// commit by their key, records all the check.flaky_reported.
func flakyReportsDue(seen, records []store.Event) ([]flakyReport, error) {
	told, known := map[string]bool{}, map[flakyCheck]bool{}
	for _, ev := range records {
		var p flakyReported
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		told[ev.Key] = true
		known[flakyCheck{p.Repo, p.Check}] = true
	}
	var all []flakyReport
	for _, ev := range seen {
		var p events.FlakyCheck
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", ev.Position, err)
		}
		c := flakyCheck{p.Repo, p.Check}
		i := slices.IndexFunc(all, func(r flakyReport) bool { return r.flakyCheck == c })
		if i < 0 {
			i = len(all)
			all = append(all, flakyReport{flakyCheck: c})
		}
		all[i].cases = append(all[i].cases, p)
		all[i].create = len(all[i].cases) >= 2
		if !told[keyFlakyReported+ev.Key] {
			all[i].pending = append(all[i].pending, flakyCase{ev.Key, p.Commit})
		}
	}
	return slices.DeleteFunc(all, func(r flakyReport) bool {
		return len(r.pending) == 0 || !r.create && !known[r.flakyCheck]
	}), nil
}

// record writes to the log that the cases of a report were told.
func (f flakyReports) record(ctx context.Context, report flakyReport, issue int) error {
	for _, c := range report.pending {
		data, err := json.Marshal(flakyReported{Repo: report.repo, Check: report.check, Commit: c.commit, Issue: issue})
		if err != nil {
			return err
		}
		if _, _, err := f.store.AppendEvent(context.WithoutCancel(ctx), store.NewEvent{
			Source: store.SourceDispatcher, Key: keyFlakyReported + c.key, Type: events.FlakyReported, Payload: data,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (f flakyReports) waits(c flakyCheck) bool {
	return f.now().Before(f.retries[c].at)
}

// tried sets the wait of a report: the one the tracker asked for, or
// after a failure one that doubles, and none after a report that is done.
func (f flakyReports) tried(c flakyCheck, until time.Time, failed bool) {
	switch {
	case failed:
		wait := min(max(2*f.retries[c].wait, closeRetry), closeRetryMax)
		f.retries[c] = retry{at: f.now().Add(wait), wait: wait}
	case !until.IsZero():
		f.retries[c] = retry{at: until}
	default:
		delete(f.retries, c)
	}
}
